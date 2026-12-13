// Package sfpattern implements non-IR pattern matching for SyntaxFlow.
//
// OpFileFilterReg in sfvm delegates here when the feed root is a PatternRoot.
// Results are sfvm.SimpleValue hits — no ssaapi / Program dependency.
package sfpattern

import (
	"io/fs"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/gobwas/glob"
	"github.com/yaklang/minirehs"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/filesys"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/utils/memedit"
	regexp_utils "github.com/yaklang/yaklang/common/utils/regexp-utils"
)

func init() {
	// Default matcher for PatternRoot created via NewRoot.
	defaultMatcher = MatchFileFilter
}

var defaultMatcher sfvm.FileFilterFunc

// MatchFileFilter is the sfvm.FileFilterFunc implementation for regexp (and
// rejects unsupported match types so xpath/json stay on other backends).
func MatchFileFilter(root *sfvm.PatternRoot, pathPattern, matchType string, paramMap map[string]string, patterns []string) (sfvm.Values, error) {
	// pattern_regex_not: first pattern is positive, remaining are negative
	// (Semgrep pattern-regex + pattern-not-regex combined in one call).
	if sfvm.FileFilterParamOn(paramMap, sfvm.FileFilterParamPatternNotList) {
		if len(patterns) < 2 {
			return nil, utils.Error("sfpattern: pattern_regex_not requires at least one positive and one negative pattern")
		}
		if profile := cSourceProfile(paramMap); profile != "" {
			return matchCSource(root, pathPattern, profile, patterns, true)
		}
		return matchRegexpWithNegatives(root, pathPattern, patterns[0], patterns[1:])
	}
	switch strings.ToLower(matchType) {
	case "regexp", "re", "pattern_regex", "pattern-regex", "":
		if profile := cSourceProfile(paramMap); profile != "" {
			return matchCSource(root, pathPattern, profile, patterns, false)
		}
		return matchRegexp(root, pathPattern, patterns)
	default:
		return nil, utils.Errorf("sfpattern: unsupported match type %q (use regexp)", matchType)
	}
}

// MatchRegexpWithNegatives finds hits of the positive pattern and removes any
// hit whose range overlaps a match of a negative pattern in the same file.
// This mirrors Semgrep's pattern-regex + pattern-not-regex semantics.
func MatchRegexpWithNegatives(files map[string]string, pathPattern string, positive string, negatives []string) (sfvm.Values, error) {
	root := sfvm.NewPatternRoot(files)
	return matchRegexpWithNegatives(root, pathPattern, positive, negatives)
}

func matchRegexpWithNegatives(root *sfvm.PatternRoot, pathPattern string, positive string, negatives []string) (sfvm.Values, error) {
	// A negative-filtered result is a completed search: cache it, including a
	// zero-hit result. The source executor replays a rule once per bounded hit
	// window, so an uncached empty result rescans every file for every window.
	// NotList keeps this entry apart from a plain union of the same expressions.
	resultKey := sourceSearchKey(pathPattern, true, append([]string{positive}, negatives...))
	kept, err := root.SourceHitsOrLoad(resultKey, func() ([]Hit, error) {
		return filterNegativeHits(root, pathPattern, positive, negatives)
	})
	if err != nil {
		return nil, err
	}
	if len(kept) == 0 {
		return nil, noNegativeMatchError(positive)
	}
	return sourceHitsToValues(root, kept)
}

// positiveHits returns the hits of one positive pattern, scanning at most once
// while several callers wait. The plain search and the negative filter use the
// same key, so a rule that mentions the pattern twice scans it once.
func positiveHits(root *sfvm.PatternRoot, pathPattern string, patterns []string) ([]Hit, error) {
	return root.SourceHitsOrLoad(sourceHitKey(pathPattern, patterns), func() ([]Hit, error) {
		hits, _, err := scanRegexpHitsWithReason(root, pathPattern, patterns)
		// A completed search is returned even when it is empty; the flight stores it.
		return hits, err
	})
}

// filterNegativeHits computes one pattern_regex_not result. It runs inside the
// result key's flight, so concurrent windows share one positive scan and one
// negative filter instead of repeating both.
//
// This is the only nested flight in the file: the result flight may enter the
// positive flight, and no path enters the result key from inside the positive
// one. The two keys are also distinct (NotList differs), so neither can wait
// on itself.
func filterNegativeHits(root *sfvm.PatternRoot, pathPattern string, positive string, negatives []string) ([]Hit, error) {
	// Reuse the regular regexp cache for the positive set; then apply the
	// negative filter ourselves. This avoids recomputing the (often large)
	// positive hit list every time a pattern_regex_not statement runs.
	hits, err := positiveHits(root, pathPattern, []string{positive})
	if err != nil {
		return nil, err
	}
	if len(hits) == 0 {
		return nil, emptySearchError(root, pathPattern, []string{positive})
	}
	if len(negatives) == 0 {
		return hits, nil
	}

	negativeMatcher := compileContentMatchers(negatives)

	byFile := make(map[string][]Hit)
	for _, h := range hits {
		byFile[h.Path] = append(byFile[h.Path], h)
	}

	var keptHits []Hit
	for filePath, fileHits := range byFile {
		content, err := root.FileContent(filePath)
		if err != nil {
			return nil, err
		}
		negRanges := negativeMatcher(content)
		for _, h := range fileHits {
			if !overlapsNegative(h.Start, h.End, negRanges) {
				keptHits = append(keptHits, h)
			}
		}
	}
	return keptHits, nil
}

func overlapsNegative(start, end int, negatives []byteIndex) bool {
	for _, nr := range negatives {
		if start < nr.End && nr.Start < end {
			return true
		}
	}
	return false
}

func noNegativeMatchError(positive string) error {
	return utils.Errorf("no file contains data matching rule %v (after negative filter)", []string{positive})
}

// NewRoot builds a PatternRoot with files and registers the regexp matcher.
func NewRoot(files map[string]string) *sfvm.PatternRoot {
	root := sfvm.NewPatternRoot(files)
	root.SetFileFilterMatcher(MatchFileFilter)
	return root
}

// NewRootFromStore builds a root that reads one file at a time.
func NewRootFromStore(store SourceStore) *sfvm.PatternRoot {
	if store == nil {
		return NewRoot(nil)
	}
	root := sfvm.NewPatternRoot(nil)
	root.SetSource(storeSource{store: store})
	root.SetFileFilterMatcher(MatchFileFilter)
	return root
}

// storeSource adapts a SourceStore to the one sfvm.Source a root holds.
type storeSource struct {
	store SourceStore
}

func (s storeSource) Paths() []string {
	if s.store == nil {
		return nil
	}
	return s.store.Paths()
}

func (s storeSource) Read(path string) (string, error) {
	if s.store == nil {
		return "", utils.Error("nil source")
	}
	content, release, err := s.store.Read(path)
	if release != nil {
		defer release()
	}
	if err != nil {
		return "", err
	}
	return content, nil
}

func (s storeSource) SharedBody(path string) (*memedit.SafeString, bool) {
	shared, ok := s.store.(SharedBodySource)
	if !ok {
		return nil, false
	}
	return shared.SharedBody(path)
}

// NewRootFromFS lists fsys and reads file bodies on demand.
func NewRootFromFS(fsys fi.FileSystem) (*sfvm.PatternRoot, error) {
	store, err := OpenStreamingSource(fsys, nil, DefaultSourceInFlight)
	if err != nil {
		return nil, err
	}
	return NewRootFromStore(store), nil
}

// Hit is a raw match before wrapping as SimpleValue.
type Hit = sfvm.SourceHit

// MatchRegexp scans files whose path matches pathPattern with content regexes.
// defaultSourceHitBatchSize bounds the number of raw regex hits materialized as
// SFVM values for one execution. Source rules can match tens of thousands of
// locations in large repositories; materializing every hit at once builds
// millions of values/goroutines and exhausts memory before a customer sees any
// result. QuerySyntaxflow repeats the rule once per bounded window.
const DefaultSourceHitBatchSize = 512

func MatchRegexp(files map[string]string, pathPattern string, patterns []string) (sfvm.Values, error) {
	return matchRegexp(sfvm.NewPatternRoot(files), pathPattern, patterns)
}

func matchRegexp(root *sfvm.PatternRoot, pathPattern string, patterns []string) (sfvm.Values, error) {
	hits, err := positiveHits(root, pathPattern, patterns)
	if err != nil {
		return nil, err
	}
	if len(hits) == 0 {
		return nil, emptySearchError(root, pathPattern, patterns)
	}
	return sourceHitsToValues(root, hits)
}

func sourceHitsToValues(root *sfvm.PatternRoot, hits []Hit) (sfvm.Values, error) {
	offset, limit, _ := root.SourceHitBatch()
	if limit <= 0 {
		offset = 0
		limit = len(hits)
	}
	if offset >= len(hits) {
		return sfvm.NewEmptyValues(), nil
	}
	end := offset + limit
	if end > len(hits) {
		end = len(hits)
	}
	window := hits[offset:end]
	vals := make([]sfvm.ValueOperator, 0, len(window))
	for _, h := range window {
		sv := sfvm.NewSimpleValueWithEditor(
			h.Text,
			h.Path,
			h.Start,
			h.End,
			root.SourceHitEditor(h.Path),
		)
		if root != nil {
			sv.SetSource(root.Source())
		}
		vals = append(vals, sv)
	}
	return sfvm.NewValues(vals), nil
}

func sourceHitKey(pathPattern string, patterns []string) string {
	return sourceSearchKey(pathPattern, false, patterns)
}

// emptySearchError repeats the reason a completed search found nothing. It is
// used for a cached zero-hit entry so the second execution returns the same
// error as the first instead of a successful empty value set.
func emptySearchError(root *sfvm.PatternRoot, pathPattern string, patterns []string) error {
	if matchedAnyPath(root, pathPattern) {
		return utils.Errorf("no file contains data matching rule %v", patterns)
	}
	return utils.Errorf("no file matched by path %s", pathPattern)
}

func matchedAnyPath(root *sfvm.PatternRoot, pathPattern string) bool {
	if root == nil {
		return false
	}
	matchFile := compilePathMatcher(pathPattern)
	for _, filePath := range root.FilePaths() {
		if matchFile(filePath) {
			return true
		}
	}
	return false
}

// MatchRegexpHits returns raw hits (for tests / callers that skip ValueOperator).
func MatchRegexpHits(files map[string]string, pathPattern string, patterns []string) ([]Hit, error) {
	return scanRegexpHits(sfvm.NewPatternRoot(files), pathPattern, patterns)
}

func scanRegexpHits(root *sfvm.PatternRoot, pathPattern string, patterns []string) ([]Hit, error) {
	hits, matchedFile, err := scanRegexpHitsWithReason(root, pathPattern, patterns)
	if err != nil {
		return nil, err
	}
	if len(hits) == 0 {
		if matchedFile {
			return nil, utils.Errorf("no file contains data matching rule %v", patterns)
		}
		return nil, utils.Errorf("no file matched by path %s", pathPattern)
	}
	return hits, nil
}

// scanRegexpHitsWithReason separates a completed search from a failed one.
// matchedFile reports whether at least one path passed the filter, so a caller
// can cache the empty result and still repeat the original "no match" error.
func scanRegexpHitsWithReason(root *sfvm.PatternRoot, pathPattern string, patterns []string) ([]Hit, bool, error) {
	if pathPattern == "" {
		return nil, false, utils.Error("sfpattern: empty path pattern")
	}
	matchFile := compilePathMatcher(pathPattern)
	matchContent := compileContentMatchers(patterns)
	if matchContent == nil {
		return nil, false, utils.Error("sfpattern: no content patterns")
	}

	if root == nil {
		return nil, false, utils.Error("sfpattern: no source files")
	}
	paths := root.FilePaths()
	var hits []Hit
	matchedFile := false
	for _, filePath := range paths {
		if !matchFile(filePath) {
			continue
		}
		content, err := root.FileContent(filePath)
		if err != nil {
			return nil, false, err
		}
		matchedFile = true
		for _, idx := range matchContent(content) {
			if idx.Start < 0 || idx.End > len(content) || idx.End < idx.Start {
				continue
			}
			hits = append(hits, Hit{
				Path:  filePath,
				Text:  detachString(content[idx.Start:idx.End]),
				Start: idx.Start,
				End:   idx.End,
			})
		}
	}
	return hits, matchedFile, nil
}

type byteIndex struct{ Start, End int }

func compilePathMatcher(file string) func(string) bool {
	if file == "*" || file == "*.*" {
		// The blanket filter means "code and configuration", never a manifest:
		// dependency entries are not findings, and only an explicit filter such
		// as "*package.json" asks for one.
		return func(s string) bool { return !blanketFileExcluded(s) }
	}
	var matchers []func(string) bool
	matchers = append(matchers, func(s string) bool { return s == file })
	if strings.Contains(file, "*") {
		if g, err := glob.Compile(file); err == nil {
			matchers = append(matchers, func(s string) bool {
				base := path.Base(filepath.ToSlash(s))
				return g.Match(s) || g.Match(base) || g.Match(filepath.ToSlash(s))
			})
		}
	}
	if re, err := regexp.Compile(file); err == nil {
		matchers = append(matchers, func(s string) bool {
			return re.MatchString(s) || re.MatchString(path.Base(s))
		})
	}
	if g, err := glob.Compile(file); err == nil {
		matchers = append(matchers, func(s string) bool {
			return g.Match(s) || g.Match(path.Base(filepath.ToSlash(s)))
		})
	}
	return func(s string) bool {
		for _, f := range matchers {
			if f(s) {
				return true
			}
		}
		return false
	}
}

func compileContentMatchers(patterns []string) func(string) []byteIndex {
	var cleaned []string
	for _, s := range patterns {
		if strings.TrimSpace(s) != "" {
			cleaned = append(cleaned, s)
		}
	}
	if len(cleaned) == 0 {
		return nil
	}
	if len(cleaned) >= 2 {
		if fn, ok := tryMinirehsMatcher(cleaned); ok {
			return fn
		}
	}
	var matchers []func(string) []byteIndex
	for _, rule := range cleaned {
		rule := rule
		yak := regexp_utils.NewYakRegexpUtils(rule)
		matchers = append(matchers, func(data string) []byteIndex {
			indexs, err := yak.FindAllSubmatchIndex(data)
			if err != nil {
				log.Warnf("sfpattern regexp match error: %s", err)
				return nil
			}
			out := make([]byteIndex, 0, len(indexs))
			for _, index := range indexs {
				if len(index) >= 2 {
					out = append(out, byteIndex{Start: index[0], End: index[1]})
				}
			}
			return out
		})
	}
	return func(data string) []byteIndex {
		var all []byteIndex
		for _, m := range matchers {
			all = append(all, m(data)...)
		}
		return all
	}
}

func tryMinirehsMatcher(patterns []string) (func(string) []byteIndex, bool) {
	ps := make([]minirehs.Pattern, 0, len(patterns))
	for i, expr := range patterns {
		ps = append(ps, minirehs.Pattern{
			ID:    minirehs.PatternID(i),
			Expr:  expr,
			Flags: minirehs.FlagMultiline,
		})
	}
	db, err := minirehs.Compile(ps)
	if err != nil {
		log.Debugf("sfpattern: minirehs compile fallback: %v", err)
		return nil, false
	}
	return func(data string) []byteIndex {
		var out []byteIndex
		sc, err := db.NewScratch()
		if err != nil {
			return nil
		}
		defer sc.Close()
		_ = db.Scan([]byte(data), sc, func(m minirehs.Match) bool {
			if m.From >= 0 && m.To >= m.From {
				out = append(out, byteIndex{Start: m.From, End: m.To})
			}
			return true
		})
		return out
	}, true
}

// LoadFilesFromFS recursively reads text files into path→content.
// No extension filter — used by embedded verify FS and already-scoped callers.
func LoadFilesFromFS(fsys fi.FileSystem) (map[string]string, error) {
	if fsys == nil {
		return nil, utils.Error("nil filesystem")
	}
	out := make(map[string]string)
	err := filesys.Recursive(".", filesys.WithFileSystem(fsys), filesys.WithFileStat(func(name string, info fs.FileInfo) error {
		if info.IsDir() {
			return nil
		}
		if info.Size() > 8<<20 {
			return nil
		}
		raw, err := fsys.ReadFile(name)
		if err != nil {
			return nil
		}
		out[filepath.ToSlash(name)] = string(raw)
		return nil
	}))
	return out, err
}

// LoadOptions controls which files enter a source-mode scan.
type LoadOptions struct {
	// MaxFileBytes skips files larger than this (0 = 2MiB default).
	MaxFileBytes int64
	// SkipDirNames are directory base names to prune (node_modules, .git, …).
	SkipDirNames map[string]struct{}
	// ExtAllow is an optional allow-list of lowercase extensions (".java").
	// Empty means allow common source/config text extensions.
	ExtAllow map[string]struct{}
}

// DefaultLoadOptions skips heavy VCS/build trees and caps file size.
func DefaultLoadOptions() LoadOptions {
	skip := map[string]struct{}{}
	for _, d := range []string{
		".git", ".svn", ".hg", "node_modules", "vendor", "dist", "build",
		"target", ".idea", ".vscode", "__pycache__", ".tox", "coverage",
		"bower_components", ".gradle", ".mvn", "out", "obj",
	} {
		skip[d] = struct{}{}
	}
	ext := map[string]struct{}{}
	for _, e := range []string{
		".java", ".kt", ".kts", ".go", ".py", ".yak", ".js", ".jsx", ".mjs", ".cjs", ".ts", ".tsx", ".mts", ".cts", ".vue",
		".php", ".rb", ".rs", ".c", ".cc", ".cpp", ".h", ".hpp", ".cs",
		".xml", ".yml", ".yaml", ".json", ".properties", ".env", ".ini",
		".toml", ".conf", ".cfg", ".txt", ".md", ".gradle", ".sql",
		".sh", ".bash", ".zsh", ".pem", ".key", ".crt", ".jsp", ".asp",
		".aspx", ".html", ".htm", ".css", ".scss", ".tf", ".hcl",
		".scala", ".sol", ".ml", ".mli", ".clj", ".cljs", ".cljc",
		".ex", ".exs", ".cls", ".apex", ".trigger", ".lua",
	} {
		ext[e] = struct{}{}
	}
	return LoadOptions{MaxFileBytes: 2 << 20, SkipDirNames: skip, ExtAllow: ext}
}

// LoadFilesFromFSWithOptions is LoadFilesFromFS with skip/size filters.
func LoadFilesFromFSWithOptions(fsys fi.FileSystem, opt LoadOptions) (map[string]string, error) {
	if fsys == nil {
		return nil, utils.Error("nil filesystem")
	}
	if opt.MaxFileBytes <= 0 {
		opt.MaxFileBytes = 2 << 20
	}
	out := make(map[string]string)
	err := filesys.Recursive(".",
		filesys.WithFileSystem(fsys),
		filesys.WithDirStat(func(name string, info fs.FileInfo) error {
			base := path.Base(filepath.ToSlash(name))
			if _, skip := opt.SkipDirNames[base]; skip {
				return filesys.SkipDir
			}
			return nil
		}),
		filesys.WithFileStat(func(name string, info fs.FileInfo) error {
			if info.IsDir() {
				return nil
			}
			if info.Size() > opt.MaxFileBytes {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(name))
			if len(opt.ExtAllow) > 0 {
				if _, ok := opt.ExtAllow[ext]; !ok {
					// also allow extension-less env/config names
					base := strings.ToLower(path.Base(name))
					if !(strings.HasPrefix(base, ".") || strings.Contains(base, "env") ||
						strings.Contains(base, "dockerfile") || base == "makefile") {
						return nil
					}
				}
			}
			raw, err := fsys.ReadFile(name)
			if err != nil {
				return nil
			}
			out[filepath.ToSlash(name)] = string(raw)
			return nil
		}),
	)
	return out, err
}

// LoadFilesFromDir loads a local directory into path→content for source scans.
func LoadFilesFromDir(dir string) (map[string]string, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return nil, utils.Error("empty source dir")
	}
	return LoadFilesFromFSWithOptions(filesys.NewRelLocalFs(dir), DefaultLoadOptions())
}
