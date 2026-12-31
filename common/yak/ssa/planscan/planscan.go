package planscan

import (
	"bytes"
	"fmt"
	"regexp"
	"sort"
	"sync"

	"github.com/yaklang/minirehs"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
)

type RuleSet struct {
	name       string
	profile    SyntaxProfile
	opts       SyntaxOptions
	full, part func() (minirehs.Database, error)
}

var (
	registryMu sync.RWMutex
	registry   = map[string]*RuleSet{}
)

func RuleSets() []*RuleSet {
	registryMu.RLock()
	defer registryMu.RUnlock()
	out := make([]*RuleSet, 0, len(registry))
	for _, rs := range registry {
		out = append(out, rs)
	}
	return out
}

func compileDB(name string, patterns []minirehs.Pattern) (minirehs.Database, error) {
	if len(patterns) == 0 {
		return nil, nil
	}
	db, err := minirehs.Compile(patterns, minirehs.WithBackend(minirehs.BackendEngine), minirehs.WithMinLiteralLen(1))
	if err == nil && db.Info().NumAlwaysOn != 0 {
		return nil, fmt.Errorf("planscan: rule set %s has %d always-on rules", name, db.Info().NumAlwaysOn)
	}
	return db, err
}

func newRuleSet(name string, p SyntaxProfile, o SyntaxOptions, rules []RuleSpec) *RuleSet {
	var all, part []minirehs.Pattern
	seen := map[minirehs.PatternID]bool{}
	for _, r := range rules {
		if r.ID < 0 || int(r.ID) >= len(rules) || seen[r.ID] {
			panic(fmt.Sprintf("planscan: invalid rule ID %d in rule set %s", r.ID, name))
		}
		seen[r.ID] = true
		pat := minirehs.Pattern{ID: r.ID, Expr: r.Expr, Flags: r.Flags}
		all = append(all, pat)
		if !r.DependencyOnly {
			part = append(part, pat)
		}
	}
	rs := &RuleSet{name: name, profile: p, opts: o}
	rs.full = sync.OnceValues(func() (minirehs.Database, error) { return compileDB(name, all) })
	rs.part = sync.OnceValues(func() (minirehs.Database, error) { return compileDB(name, part) })
	if name != "" {
		registryMu.Lock()
		registry[name] = rs
		registryMu.Unlock()
	}
	return rs
}

func (rs *RuleSet) Name() string { return rs.name }

func (rs *RuleSet) Info() (minirehs.DatabaseInfo, error) {
	db, err := rs.full()
	if err != nil || db == nil {
		return minirehs.DatabaseInfo{}, err
	}
	return db.Info(), nil
}

type ScanResult struct {
	Masked, Code []byte
	Matches      []minirehs.Match
}

type scanState struct {
	db      minirehs.Database
	scratch minirehs.Scratch
	rt      *profileRuntime
	matches []minirehs.Match
}

func newScanState(rs *RuleSet, full bool) *scanState {
	resolve := rs.part
	if full {
		resolve = rs.full
	}
	db, _ := resolve()
	rt := runtimeFor(rs.profile, rs.opts)
	if db == nil {
		return &scanState{rt: rt}
	}
	scratch, _ := db.NewScratch()
	return &scanState{db: db, scratch: scratch, rt: rt}
}

func (s *scanState) close() {
	if s != nil && s.scratch != nil {
		_ = s.scratch.Close()
	}
}

func sortMatches(m []minirehs.Match) {
	sort.Slice(m, func(i, j int) bool {
		a, b := m[i], m[j]
		return a.From < b.From || a.From == b.From && (a.To < b.To || a.To == b.To && a.ID < b.ID)
	})
}

func (s *scanState) scan(data []byte) []minirehs.Match {
	s.matches = s.matches[:0]
	_ = s.db.Scan(data, s.scratch, func(x minirehs.Match) bool {
		s.matches = append(s.matches, x)
		return true
	})
	sortMatches(s.matches)
	return s.matches
}

func (s *scanState) scanSourceFromRaw(src []byte, raw []minirehs.Match, fullCode bool) ScanResult {
	if len(raw) == 0 {
		return ScanResult{Masked: src, Code: src, Matches: raw}
	}
	limit := len(src)
	if !fullCode {
		limit = 0
		for _, m := range raw {
			limit = max(limit, m.To)
		}
		if limit = min(limit, len(src)); limit < len(src) {
			if idx := bytes.IndexByte(src[limit:], '\n'); idx >= 0 {
				limit += idx + 1
			} else {
				limit = len(src)
			}
		}
	}
	prefix := src[:limit]
	if !fullCode && !hasOpener(prefix, s.rt.openers) {
		if res, retry := s.fastPath(src, raw, limit); !retry {
			return res
		}
	}
	masked, code, comments := maskData(prefix, s.rt)
	if limit < len(src) && hasUnclosedOpener(prefix, code, s.rt.openers) {
		limit, prefix = len(src), src
		masked, code, comments = maskData(prefix, s.rt)
	}
	matched := raw
	if comments {
		matched = s.scan(masked)
	}
	out := matched[:0]
	for _, m := range matched {
		if startsInCode(prefix, code, m.From, m.To) {
			out = append(out, m)
		}
	}
	if comments && len(out) > 0 {
		out = append([]minirehs.Match(nil), out...)
	}
	return ScanResult{Masked: masked, Code: code, Matches: out}
}

func lineSpecial(line []byte, rt *profileRuntime) bool {
	return bytes.ContainsAny(line, "\"'`#/-!%@$<[*") || rt.fortran && len(line) > 0 && (line[0] == 'c' || line[0] == 'C')
}

func (s *scanState) fastPath(src []byte, raw []minirehs.Match, limit int) (ScanResult, bool) {
	for _, m := range raw {
		if m.From < 0 || m.To > limit || m.From >= m.To {
			continue
		}
		if bytes.IndexByte(src[m.From:m.To], '\n') >= 0 {
			return ScanResult{}, true
		}
	}
	out := make([]minirehs.Match, 0, len(raw))
	lastStart := -1
	var lastCode []byte
	lastHasComment := false
	for _, m := range raw {
		if m.From < 0 || m.To > limit || m.From >= m.To {
			continue
		}
		ls, le := lineBounds(src, m.From)
		line := src[ls:min(le, limit)]
		if !lineSpecial(line, s.rt) {
			out = append(out, m)
			continue
		}
		if lastStart != ls {
			_, lastCode, lastHasComment = maskData(line, s.rt)
			lastStart = ls
		}
		if startsInCode(line, lastCode, m.From-ls, m.To-ls) {
			if lastHasComment {
				return ScanResult{}, true
			}
			out = append(out, m)
		}
	}
	return ScanResult{Masked: src[:limit], Code: src[:limit], Matches: out}, false
}

const BatchMaxFiles, BatchMaxBytes = 64, 4 << 20

func (s *scanState) scanBatch(fs fi.FileSystem, files []string, readFn func(fi.FileSystem, string) ([]byte, error), stop *regexp.Regexp, fullCode bool, onFile func(string, ScanResult)) {
	if s.db == nil {
		return
	}
	var names []string
	var records [][]byte
	total := 0
	flush := func() {
		perFile := make([][]minirehs.Match, len(records))
		_ = s.db.ScanBatch(records, s.scratch, func(record int, m minirehs.Match) bool {
			perFile[record] = append(perFile[record], m)
			return true
		})
		for i, data := range records {
			sortMatches(perFile[i])
			onFile(names[i], s.scanSourceFromRaw(data, perFile[i], fullCode))
		}
		names, records, total = nil, nil, 0
	}
	for _, file := range files {
		if len(names) >= BatchMaxFiles {
			flush()
		}
		data, _ := readFn(fs, file)
		if stop != nil && !fullCode {
			data = data[:headerScanLimit(data, stop)]
		}
		if len(names) > 0 && total+len(data) > BatchMaxBytes {
			flush()
		}
		names, records, total = append(names, file), append(records, data), total+len(data)
	}
	flush()
}
