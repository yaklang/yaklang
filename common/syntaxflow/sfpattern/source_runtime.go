package sfpattern

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/yaklang/minirehs"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/utils/memedit"
	regexp_utils "github.com/yaklang/yaklang/common/utils/regexp-utils"
)

// SourceScanPlan is an immutable, scan-local index of direct file searches.
// It deliberately does not rewrite SFVM code: a PatternRoot can consult a
// runtime for raw hits while assignments, set operations and alerts run as usual.
// The owner must close runtimes before closing their shared plan.
type SourceScanPlan struct {
	searches  map[string]sourceSearch
	patterns  []sourcePattern
	db        minirehs.Database
	pathIndex *pathIndex
}

type sourcePattern struct {
	expr     string
	flags    minirehs.Flag
	captures bool // legacy single-pattern searches also expose capture ranges
}

func isBlanketPath(expr string) bool {
	return expr == "*" || expr == "*.*"
}

type sourceSearch struct {
	path      string
	positive  []int
	negative  []int
	matchPath func(string) bool
	// lang is the file ceiling of a blanket search ("" means no ceiling).
	lang string
}

// SourceScanStats describes the work shared by all rules on one source snapshot.
// Read it after Wait returns. Lookups counts cached searches, including misses.
type SourceScanStats struct {
	Patterns      int
	Searches      int
	Workers       int
	Files         int
	Bytes         int64
	Hits          int
	FallbackFiles int
	// DegradedPatterns counts (file, pattern) pairs skipped because PCRE2
	// exceeded its backtracking match or depth budget. The file still
	// publishes every other pattern's hits; the skipped pair contributes no
	// hits rather than aborting the scan.
	DegradedPatterns int
	Lookups          int64
}

// NewSourceScanPlan collects every named OpFileFilterReg, not just the first
// statement of each rule. Chained searches have no path and are not collected.
// Invalid searches stay on the legacy matcher without poisoning valid patterns.
func NewSourceScanPlan(frames []*sfvm.SFFrame) (*SourceScanPlan, error) {
	p := &SourceScanPlan{searches: make(map[string]sourceSearch)}
	ids := make(map[sourcePattern]int)
	// One search key can be shared by rules of different languages. When that
	// happens the ceiling must widen, never narrow: a shared search keeps the
	// no-ceiling behavior of the general rule.
	seenLanguage := make(map[string]string)
	languageConflict := make(map[string]bool)
	for _, frame := range frames {
		if !sfvm.FrameIsSourceMode(frame) {
			continue
		}
		language := ""
		if rule := frame.GetRule(); rule != nil {
			language = normalizeSourceLanguage(string(rule.Language))
		}
		for _, code := range frame.Codes {
			if code.OpCode != sfvm.OpFileFilterReg || code.UnaryStr == "" || cSourceProfile(code.FileFilterMethodItem) != "" {
				continue
			}
			key := directSearchKey(code.UnaryStr, code.FileFilterMethodItem, code.Values)
			if existing, ok := p.searches[key]; ok {
				if isBlanketPath(code.UnaryStr) && !languageConflict[key] {
					if seen := seenLanguage[key]; seen != language {
						languageConflict[key] = true
						existing.lang = ""
						existing.matchPath = compilePathMatcher(existing.path)
						p.searches[key] = existing
					}
				}
				continue
			}
			positive, negative := code.Values, []string(nil)
			if sfvm.FileFilterParamOn(code.FileFilterMethodItem, sfvm.FileFilterParamPatternNotList) {
				if len(positive) < 2 {
					continue
				}
				positive, negative = positive[:1], positive[1:]
			}
			positive, negative = cleanPatterns(positive), cleanPatterns(negative)
			if len(positive) == 0 || !usablePatterns(positive) || !usablePatterns(negative) {
				continue
			}
			add := func(exprs []string) []int {
				// Preserve compileContentMatchers' existing multi-pattern flags.
				var flags minirehs.Flag
				if len(exprs) >= 2 {
					flags = minirehs.FlagMultiline
				}
				var out []int
				for _, expr := range exprs {
					pattern := sourcePattern{expr: expr, flags: flags}
					if len(exprs) == 1 {
						if re, err := regexp.Compile(expr); err == nil {
							pattern.captures = re.NumSubexp() > 0
						} else {
							pattern.captures = true // PCRE2 uses the same legacy locator
						}
					}
					id, ok := ids[pattern]
					if !ok {
						id = len(p.patterns)
						ids[pattern] = id
						p.patterns = append(p.patterns, pattern)
					}
					out = append(out, id)
				}
				return out
			}
			search := sourceSearch{
				path: code.UnaryStr, positive: add(positive), negative: add(negative),
				matchPath: compilePathMatcher(code.UnaryStr),
			}
			if isBlanketPath(code.UnaryStr) && language != "" {
				search.lang = language
				base := search.matchPath
				search.matchPath = func(path string) bool {
					return base(path) && languageAllowsPath(language, path)
				}
			}
			seenLanguage[key] = language
			p.searches[key] = search
		}
	}
	if len(p.patterns) == 0 {
		return p, nil
	}
	patterns := make([]minirehs.Pattern, len(p.patterns))
	for id, pattern := range p.patterns {
		patterns[id] = minirehs.Pattern{ID: minirehs.PatternID(id), Expr: pattern.expr, Flags: pattern.flags}
	}
	// Engine retains FindAll's leftmost-first, non-overlapping byte offsets.
	// MVS location semantics differ; existence-only matches need a locator.
	var err error
	p.db, err = minirehs.Compile(patterns, minirehs.WithBackend(minirehs.BackendEngine))
	if err != nil {
		return nil, fmt.Errorf("compile source pre-scan: %w", err)
	}
	p.pathIndex = buildPathIndex(p.searches)
	return p, nil
}

func cleanPatterns(patterns []string) []string {
	var out []string
	for _, expr := range patterns {
		if strings.TrimSpace(expr) != "" {
			out = append(out, expr)
		}
	}
	return out
}

func usablePatterns(patterns []string) bool {
	for _, expr := range patterns {
		// Go's regexp rejects lookaround, backrefs and \Z, but the PCRE2 engine
		// in regexp-utils accepts them. The pre-scan locates such a match with
		// the same locator the legacy path used, so keep the whole search in the
		// plan instead of rescanning it file by file outside the shared scan.
		if !regexp_utils.NewYakRegexpUtils(expr).CanUse() {
			return false
		}
	}
	return true
}

func directSearchKey(path string, params map[string]string, patterns []string) string {
	return sourceSearchKey(path, sfvm.FileFilterParamOn(params, sfvm.FileFilterParamPatternNotList), patterns)
}

// sourceSearchKey identifies one content search. NotList keeps a
// negative-filtered result apart from a plain union of the same expressions:
// they hold different hits and must never share a cache entry.
func sourceSearchKey(path string, notList bool, patterns []string) string {
	key, _ := json.Marshal(struct {
		Path     string
		Patterns []string
		NotList  bool
	}{path, patterns, notList})
	return string(key)
}

// StartFrameRuntime scans one frame's direct file searches once. The root's
// current source is captured before the runtime replaces it, so the cache reads
// the original bodies and every later read goes through that cache. A frame
// with no direct file search returns a nil runtime and keeps the root's matcher.
func StartFrameRuntime(ctx context.Context, frame *sfvm.SFFrame, root *sfvm.PatternRoot) (*SourceScanRuntime, *SourceScanPlan, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if frame == nil || root == nil || root.Source() == nil {
		return nil, nil, nil
	}
	plan, err := NewSourceScanPlan([]*sfvm.SFFrame{frame})
	if err != nil || plan == nil || len(plan.patterns) == 0 {
		if plan != nil {
			_ = plan.Close()
		}
		return nil, nil, err
	}
	rt := plan.StartStore(ctx, storeFromSource(root.Source()))
	root.SetSource(rt)
	return rt, plan, nil
}

type capturedSource struct {
	paths  []string
	source sfvm.Source
}

func storeFromSource(source sfvm.Source) SourceStore {
	return &capturedSource{paths: append([]string(nil), source.Paths()...), source: source}
}

func (c *capturedSource) Paths() []string {
	if c == nil {
		return nil
	}
	return c.paths
}

func (c *capturedSource) Read(path string) (string, func(), error) {
	if c == nil || c.source == nil {
		return "", nil, fmt.Errorf("source body %q is not available", path)
	}
	text, err := c.source.Read(path)
	return text, nil, err
}

func (c *capturedSource) SharedBody(path string) (*memedit.SafeString, bool) {
	shared, ok := c.source.(sfvm.SharedBodySource)
	if !ok || shared == nil {
		return nil, false
	}
	return shared.SharedBody(path)
}

func (p *SourceScanPlan) Close() error {
	if p == nil {
		return nil
	}
	var err error
	if p.pathIndex != nil {
		err = p.pathIndex.Close()
	}
	if p.db != nil {
		if closeErr := p.db.Close(); err == nil {
			err = closeErr
		}
	}
	return err
}

type storedSpan struct {
	Start, End int
	Text       string
}

// SharedBodySource is optional. A store that already owns an immutable body
// (a compiled program editor, for example) lets the runtime reuse it.
type SharedBodySource interface {
	SharedBody(path string) (*memedit.SafeString, bool)
}

// SourceScanRuntime precomputes raw offsets for one immutable files snapshot.
// It publishes only complete results by closing done. SFVM roots, values,
// editors and batch cursors remain query-local, never shared between rules.
// The first read of a path, including an empty body or a read error, is kept
// for this scan only. Direct search, fallback, chained search and editors all
// use that snapshot.
type SourceScanRuntime struct {
	plan    *SourceScanPlan
	store   SourceStore
	done    chan struct{}
	cancel  context.CancelFunc
	err     error
	matches []map[string][]storedSpan
	stats   SourceScanStats
	lookups atomic.Int64
	mu      sync.Mutex
	close   sync.Once

	bodyMu sync.Mutex
	bodies map[string]*sourceBody
}

// sourceBody is the one snapshot of a path. once publishes text, raw and err
// together; later readers wait for that publication.
type sourceBody struct {
	once sync.Once
	text string
	raw  *memedit.SafeString
	err  error
}

// Start begins the shared scan independently of any individual rule's context.
// Closing the runtime cancels and joins its worker; no detached scan survives.
// The map adapter keeps existing callers working. Live scans use StartStore.
func (p *SourceScanPlan) Start(ctx context.Context, files map[string]string) *SourceScanRuntime {
	return p.StartStore(ctx, MapSource(files))
}

// StartStore scans store.Paths() and reads each body through store.Read.
func (p *SourceScanPlan) StartStore(ctx context.Context, store SourceStore) *SourceScanRuntime {
	ctx, cancel := context.WithCancel(ctx)
	r := &SourceScanRuntime{
		plan: p, store: store, done: make(chan struct{}), cancel: cancel,
		matches: make([]map[string][]storedSpan, len(p.patterns)),
		stats:   SourceScanStats{Patterns: len(p.patterns), Searches: len(p.searches)},
	}
	go func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				r.err = fmt.Errorf("source pre-scan panic: %v", recovered)
			}
			close(r.done)
		}()
		r.err = r.scan(ctx)
	}()
	return r
}

func (r *SourceScanRuntime) Wait(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-r.done:
		return r.err
	}
}

func (r *SourceScanRuntime) Close() {
	if r == nil {
		return
	}
	r.close.Do(func() {
		r.cancel()
		<-r.done
	})
}

func (r *SourceScanRuntime) Stats() SourceScanStats {
	<-r.done
	stats := r.stats
	stats.Lookups = r.lookups.Load()
	return stats
}

func (r *SourceScanRuntime) scan(ctx context.Context) error {
	if r.plan.db == nil {
		return nil
	}
	locators := make([]*regexp_utils.YakRegexpUtils, len(r.plan.patterns))
	for id, pattern := range r.plan.patterns {
		expr := pattern.expr
		if pattern.flags&minirehs.FlagMultiline != 0 {
			expr = "(?m)" + expr
		}
		locators[id] = regexp_utils.NewYakRegexpUtils(expr)
	}
	if r.store == nil {
		return nil
	}
	paths := append([]string(nil), r.store.Paths()...)
	sort.Strings(paths)
	workers := runtime.GOMAXPROCS(0)
	if workers < 1 {
		workers = 1
	}
	if workers > len(paths) {
		workers = len(paths)
	}
	if workers == 0 {
		return nil
	}
	r.stats.Workers = workers
	log.Infof("source pre-scan workers=%d files=%d", workers, len(paths))

	// The compiled databases are immutable and shared. Each worker owns its
	// path and content scratch plus one reusable allow buffer, and handles a
	// file from path selection through content scan. The queue carries paths
	// only, so ineligible files never materialize an allow slice.
	pathCh := make(chan string)
	var wg sync.WaitGroup
	var scanErr error
	recordErr := func(err error) {
		if err == nil {
			return
		}
		r.mu.Lock()
		if scanErr == nil {
			scanErr = err
		}
		r.mu.Unlock()
	}
	failed := func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		return scanErr != nil
	}
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() {
				if recovered := recover(); recovered != nil {
					recordErr(fmt.Errorf("source pre-scan panic: %v", recovered))
				}
			}()
			scratch, err := r.plan.db.NewScratch()
			if err != nil {
				recordErr(err)
				for range pathCh {
				}
				return
			}
			defer scratch.Close()
			pathState, err := r.plan.pathIndex.newPathState()
			if err != nil {
				recordErr(fmt.Errorf("source path index scratch: %w", err))
				for range pathCh {
				}
				return
			}
			defer pathState.Close()
			allowed := make([]bool, len(r.plan.patterns))
			for path := range pathCh {
				if ctx.Err() != nil || failed() {
					continue
				}
				func() {
					clear(allowed)
					// Positive and negative content patterns are both enabled: a
					// negative regexp still has to produce ranges before overlap
					// filtering. RestrictScratch skips patterns this path cannot see.
					r.plan.pathIndex.fillAllow(path, pathState, allowed)
					eligible := false
					for _, on := range allowed {
						if on {
							eligible = true
							break
						}
					}
					if !eligible {
						return
					}
					content, _, err := r.body(path)
					if err != nil {
						log.Warnf("source pre-scan: skip %s: %v", path, err)
						return
					}
					hits, fallback, err := r.scanFile(ctx, scratch, locators, path, content, allowed, failed)
					if err != nil {
						recordErr(err)
						return
					}
					if ctx.Err() != nil || failed() {
						return
					}
					r.publish(path, len(content), hits, fallback)
				}()
			}
		}()
	}
	sendErr := func() error {
		defer close(pathCh)
		for _, path := range paths {
			if failed() {
				return nil
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case pathCh <- path:
			}
		}
		return nil
	}()
	wg.Wait()
	if sendErr != nil {
		return sendErr
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return scanErr
}

func (r *SourceScanRuntime) scanFile(ctx context.Context, scratch minirehs.Scratch, locators []*regexp_utils.YakRegexpUtils, path, content string, allowed []bool, stop func() bool) ([][]storedSpan, bool, error) {
	fileHits := make([][]storedSpan, len(r.plan.patterns))
	located := make([]bool, len(r.plan.patterns))
	var locateErr error
	// Skip patterns whose path glob cannot match this file. The engine would
	// otherwise rescan the whole record for every triggered pattern.
	minirehs.RestrictScratch(scratch, allowed)
	err := r.plan.db.Scan([]byte(content), scratch, func(m minirehs.Match) bool {
		if ctx.Err() != nil || stop() {
			return false
		}
		id := int(m.ID)
		if !allowed[id] {
			return true
		}
		if m.From < 0 || r.plan.patterns[id].captures {
			// PCRE2 needs exact location; single-pattern legacy searches also
			// report captures. Locate once per candidate, not once per match.
			if !located[id] {
				located[id] = true
				var locatedHits []byteIndex
				locatedHits, locateErr = locateContent(locators[id], content, r.plan.patterns[id].captures)
				fileHits[id] = ownSpans(content, locatedHits)
			}
			return locateErr == nil
		}
		fileHits[id] = append(fileHits[id], ownSpan(content, m.From, m.To))
		return true
	})
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if stop() {
		return nil, false, nil
	}
	if err != nil || locateErr != nil {
		// The batch may have stopped after a prefix. Discard it and use the
		// original locator for this entire file, so unrelated rules don't lose
		// findings because one PCRE2 expression hit an execution limit.
		log.Warnf("source pre-scan: file %s uses per-pattern fallback: scan=%v locate=%v", path, err, locateErr)
		for id, locator := range locators {
			fileHits[id] = nil
			if !allowed[id] {
				continue
			}
			if err := ctx.Err(); err != nil {
				return nil, false, err
			}
			var locatedHits []byteIndex
			locatedHits, locateErr = locateContent(locator, content, r.plan.patterns[id].captures)
			if locateErr != nil {
				// One pattern exhausting PCRE2's budget is a property of that
				// pattern on this file, not of the scan. Skipping it keeps the
				// other patterns' hits; failing here used to abort the whole
				// project scan after every rule had already finished.
				if minirehs.IsExecutionLimit(locateErr) {
					r.recordDegraded(path, id, locateErr)
					continue
				}
				return nil, false, fmt.Errorf("source pre-scan %s pattern %d: %w", path, id, locateErr)
			}
			fileHits[id] = ownSpans(content, locatedHits)
		}
		return fileHits, true, nil
	}
	return fileHits, false, nil
}

func ownSpan(content string, start, end int) storedSpan {
	if start < 0 || end < start || end > len(content) {
		return storedSpan{Start: start, End: end}
	}
	return storedSpan{Start: start, End: end, Text: detachString(content[start:end])}
}

func ownSpans(content string, spans []byteIndex) []storedSpan {
	out := make([]storedSpan, len(spans))
	for i, span := range spans {
		out[i] = ownSpan(content, span.Start, span.End)
	}
	return out
}

// recordDegraded keeps the degradation observable without failing the scan.
// The pattern keeps its hits on other files; this file simply contributes none
// for it.
func (r *SourceScanRuntime) recordDegraded(path string, pattern int, err error) {
	r.mu.Lock()
	r.stats.DegradedPatterns++
	r.mu.Unlock()
	log.Warnf("source pre-scan: skip %s pattern %d: %v", path, pattern, err)
}

func (r *SourceScanRuntime) publish(path string, size int, fileHits [][]storedSpan, fallback bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stats.Files++
	r.stats.Bytes += int64(size)
	if fallback {
		r.stats.FallbackFiles++
	}
	for id, hits := range fileHits {
		if len(hits) == 0 {
			continue
		}
		if r.matches[id] == nil {
			r.matches[id] = make(map[string][]storedSpan)
		}
		r.matches[id][path] = hits
		r.stats.Hits += len(hits)
	}
}

func locateContent(locator *regexp_utils.YakRegexpUtils, content string, captures bool) ([]byteIndex, error) {
	var indexes [][]int
	var err error
	if captures {
		indexes, err = locator.FindAllSubmatchIndex(content)
	} else {
		indexes, err = locator.FindAllMatchIndex(content)
	}
	if err != nil {
		return nil, err
	}
	var hits []byteIndex
	for _, index := range indexes {
		if len(index) >= 2 && index[0] >= 0 && index[1] >= index[0] && index[1] <= len(content) {
			hits = append(hits, byteIndex{index[0], index[1]})
		}
	}
	return hits, nil
}

// body returns the scan's one snapshot of path. The first caller reads the
// store; everyone else, including a later rule, waits for that result.
func (r *SourceScanRuntime) body(path string) (string, *memedit.SafeString, error) {
	if r == nil || r.store == nil {
		return "", nil, fmt.Errorf("source body %q is not available", path)
	}
	r.bodyMu.Lock()
	if r.bodies == nil {
		r.bodies = make(map[string]*sourceBody)
	}
	cached := r.bodies[path]
	if cached == nil {
		cached = &sourceBody{}
		r.bodies[path] = cached
	}
	r.bodyMu.Unlock()
	cached.once.Do(func() {
		if shared, ok := r.store.(SharedBodySource); ok {
			if raw, ok := shared.SharedBody(path); ok && raw != nil {
				cached.raw = raw
				cached.text = raw.String()
				return
			}
		}
		content, release, err := r.store.Read(path)
		if release != nil {
			defer release()
		}
		if err != nil {
			cached.err = err
			return
		}
		cached.raw = memedit.NewSafeString(content)
		cached.text = cached.raw.String()
	})
	return cached.text, cached.raw, cached.err
}

// Paths implements sfvm.Source. The list is the store's list, not a copy of
// each rule's root.
func (r *SourceScanRuntime) Paths() []string {
	if r == nil || r.store == nil {
		return nil
	}
	return r.store.Paths()
}

// Read implements sfvm.Source through the scan's one cached body.
func (r *SourceScanRuntime) Read(path string) (string, error) {
	text, _, err := r.body(path)
	return text, err
}

// SharedBody implements sfvm.SharedBodySource. Editors share the cached
// SafeString instead of copying the file into another editor.
func (r *SourceScanRuntime) SharedBody(path string) (*memedit.SafeString, bool) {
	_, raw, err := r.body(path)
	if err != nil || raw == nil {
		return nil, false
	}
	return raw, true
}

// Use installs this runtime as the root's only source. Direct search, fallback,
// chained search and editors then read the same cached body.
func (r *SourceScanRuntime) Use(root *sfvm.PatternRoot) {
	if r == nil || root == nil {
		return
	}
	root.SetSource(r)
}

// Matcher decorates only PatternRoot's direct searches. Unknown requests still
// use the existing matcher, reading the same cached body. A completed empty
// result is handled, not a miss. Cancellation stops this caller's wait, not
// the shared scan.
func (r *SourceScanRuntime) Matcher(ctx context.Context) sfvm.FileFilterFunc {
	return func(root *sfvm.PatternRoot, path, matchType string, params map[string]string, patterns []string) (sfvm.Values, error) {
		r.Use(root)
		key := directSearchKey(path, params, patterns)
		search, ok := r.plan.searches[key]
		matchType = strings.ToLower(matchType)
		if !ok || cSourceProfile(params) != "" || (matchType != "regexp" && matchType != "re" && matchType != "pattern_regex" && matchType != "pattern-regex" && matchType != "") {
			return MatchFileFilter(root, path, matchType, params, patterns)
		}
		if err := r.Wait(ctx); err != nil {
			return nil, err
		}
		r.lookups.Add(1)
		cacheKey := "source-runtime:" + key
		hits, cached := root.SourceHits(cacheKey)
		if !cached {
			for _, id := range search.positive {
				for path, spans := range r.matches[id] {
					if !search.matchPath(path) {
						continue
					}
					for _, span := range spans {
						overlaps := false
						for _, negID := range search.negative {
							for _, negative := range r.matches[negID][path] {
								if span.Start < negative.End && negative.Start < span.End {
									overlaps = true
									break
								}
							}
							if overlaps {
								break
							}
						}
						if !overlaps {
							hits = append(hits, Hit{Path: path, Text: span.Text, Start: span.Start, End: span.End})
						}
					}
				}
			}
			// Stable windows are important when different rules reuse one pattern.
			sort.SliceStable(hits, func(i, j int) bool {
				if hits[i].Path != hits[j].Path {
					return hits[i].Path < hits[j].Path
				}
				if hits[i].Start != hits[j].Start {
					return hits[i].Start < hits[j].Start
				}
				return hits[i].End < hits[j].End
			})
			root.SetSourceHits(cacheKey, hits)
		}
		if len(hits) == 0 {
			// A blanket filter matches by definition; it only skips manifests,
			// and a manifest-only store is not a broken filter.
			matchedFile := search.path == "*" || search.path == "*.*"
			for _, path := range r.store.Paths() {
				if matchedFile {
					break
				}
				if search.matchPath(path) {
					matchedFile = true
					break
				}
			}
			if !matchedFile {
				return nil, fmt.Errorf("no file matched by path %s", search.path)
			}
			return nil, fmt.Errorf("no file contains data matching rule %v", patterns)
		}
		return sourceHitsToValues(root, hits)
	}
}
