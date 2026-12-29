package planscan

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"sync"
	"unsafe"

	"github.com/yaklang/minirehs"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
)

type Rule struct {
	ID             minirehs.PatternID
	Expr           string
	Flags          minirehs.Flag
	DependencyOnly bool
	// LineOnly marks an expression anchored to a single line. LinePrefix is
	// its required text after optional leading spaces/tabs; it lets the
	// scanner prefilter candidate lines before handing them to minirehs.
	LineOnly   bool
	LinePrefix string
}
type lineRuleSpec struct {
	id    minirehs.PatternID
	expr  string
	flags minirehs.Flag
}

type lineRuleRuntime struct {
	id minirehs.PatternID
	re *regexp.Regexp
}

type RuleSet struct {
	name                 string
	profile              SyntaxProfile
	patterns             []minirehs.Pattern
	partPatterns         []minirehs.Pattern
	bulkPatterns         []minirehs.Pattern
	linePatterns         []minirehs.Pattern
	bulkPartPatterns     []minirehs.Pattern
	linePartPatterns     []minirehs.Pattern
	lineSpecsAll         []lineRuleSpec
	lineSpecsPart        []lineRuleSpec
	linePrefixAll        [][]byte
	linePrefixPart       [][]byte
	allowed, partOnly    []bool
	fullCompile          func() (minirehs.Database, error)
	partCompile          func() (minirehs.Database, error)
	fullBulkCompile      func() (minirehs.Database, error)
	partBulkCompile      func() (minirehs.Database, error)
	fullLineRulesCompile func() ([]lineRuleRuntime, error)
	partLineRulesCompile func() ([]lineRuleRuntime, error)
}

func lineExprWithFlags(spec lineRuleSpec) string {
	var flags []byte
	if spec.flags&minirehs.FlagCaseless != 0 {
		flags = append(flags, 'i')
	}
	if spec.flags&minirehs.FlagDotAll != 0 {
		flags = append(flags, 's')
	}
	if spec.flags&minirehs.FlagMultiline != 0 {
		flags = append(flags, 'm')
	}
	if len(flags) == 0 {
		return spec.expr
	}
	return "(?" + string(flags) + ")" + spec.expr
}

func compileLineRuleSpecs(name string, specs []lineRuleSpec) func() ([]lineRuleRuntime, error) {
	return sync.OnceValues(func() ([]lineRuleRuntime, error) {
		if len(specs) == 0 {
			return nil, nil
		}
		out := make([]lineRuleRuntime, 0, len(specs))
		for _, spec := range specs {
			re, err := regexp.Compile(lineExprWithFlags(spec))
			if err != nil {
				return nil, fmt.Errorf("planscan: rule set %s line rule %d: %w", name, spec.id, err)
			}
			out = append(out, lineRuleRuntime{id: spec.id, re: re})
		}
		return out, nil
	})
}

func compileRulePatterns(name, label string, patterns []minirehs.Pattern) func() (minirehs.Database, error) {
	return sync.OnceValues(func() (minirehs.Database, error) {
		if len(patterns) == 0 {
			return nil, nil
		}
		db, err := minirehs.Compile(patterns, minirehs.WithBackend(minirehs.BackendEngine))
		if err == nil && db.Info().NumAlwaysOn != 0 {
			err = fmt.Errorf("planscan: rule set %s%s has %d always-on rules", name, label, db.Info().NumAlwaysOn)
		}
		return db, err
	})
}

func addLinePrefix(prefixes *[][]byte, prefix string) {
	if prefix == "" {
		return
	}
	b := []byte(prefix)
	for _, old := range *prefixes {
		if bytes.Equal(old, b) {
			return
		}
	}
	*prefixes = append(*prefixes, b)
}

var (
	registryMu sync.RWMutex
	registry   []*RuleSet
)

func RuleSets() []*RuleSet {
	registryMu.RLock()
	defer registryMu.RUnlock()
	return append([]*RuleSet(nil), registry...)
}

func NewRuleSet(name string, rules ...Rule) *RuleSet {
	return newRuleSetWithProfile(name, ProfileForRuleSet(name), true, rules...)
}

func newRuleSetWithProfile(name string, profile SyntaxProfile, register bool, rules ...Rule) *RuleSet {
	rs := &RuleSet{
		name:     name,
		profile:  profile,
		allowed:  make([]bool, len(rules)),
		partOnly: make([]bool, len(rules)),
	}
	seen := make([]bool, len(rules))
	for _, r := range rules {
		id := int(r.ID)
		if id < 0 || id >= len(rules) {
			panic(fmt.Sprintf("planscan: rule %q has out-of-range ID %d for %d rules", name, r.ID, len(rules)))
		}
		if seen[id] {
			panic(fmt.Sprintf("planscan: rule set %q has duplicate ID %d", name, r.ID))
		}
		seen[id] = true
		pat := minirehs.Pattern{ID: r.ID, Expr: r.Expr, Flags: r.Flags}
		rs.patterns = append(rs.patterns, pat)
		rs.allowed[id], rs.partOnly[id] = true, !r.DependencyOnly
		if r.LineOnly && r.LinePrefix != "" {
			rs.linePatterns = append(rs.linePatterns, pat)
			rs.lineSpecsAll = append(rs.lineSpecsAll, lineRuleSpec{id: r.ID, expr: r.Expr, flags: r.Flags})
			addLinePrefix(&rs.linePrefixAll, r.LinePrefix)
			if !r.DependencyOnly {
				rs.linePartPatterns = append(rs.linePartPatterns, pat)
				rs.lineSpecsPart = append(rs.lineSpecsPart, lineRuleSpec{id: r.ID, expr: r.Expr, flags: r.Flags})
				addLinePrefix(&rs.linePrefixPart, r.LinePrefix)
			}
		} else {
			rs.bulkPatterns = append(rs.bulkPatterns, pat)
			if !r.DependencyOnly {
				rs.bulkPartPatterns = append(rs.bulkPartPatterns, pat)
			}
		}
		if !r.DependencyOnly {
			rs.partPatterns = append(rs.partPatterns, pat)
		}
	}
	rs.fullCompile = compileRulePatterns(name, "", rs.patterns)
	rs.partCompile = compileRulePatterns(name, " part-only", rs.partPatterns)
	rs.fullBulkCompile = compileRulePatterns(name, " bulk", rs.bulkPatterns)
	rs.partBulkCompile = compileRulePatterns(name, " part-only bulk", rs.bulkPartPatterns)
	rs.fullLineRulesCompile = compileLineRuleSpecs(name, rs.lineSpecsAll)
	rs.partLineRulesCompile = compileLineRuleSpecs(name, rs.lineSpecsPart)
	if register {
		registryMu.Lock()
		registry = append(registry, rs)
		registryMu.Unlock()
	}
	return rs
}
func MustRuleSet(name string, rules ...Rule) *RuleSet { return NewRuleSet(name, rules...) }
func (rs *RuleSet) Allowed(includeDependencies bool) []bool {
	return [2][]bool{rs.partOnly, rs.allowed}[boolIndex[includeDependencies]]
}
func (rs *RuleSet) Name() string                        { return rs.name }
func (rs *RuleSet) Compile() (minirehs.Database, error) { return rs.fullCompile() }
func (rs *RuleSet) compilePartOnly() (minirehs.Database, error) {
	return rs.partCompile()
}
func (rs *RuleSet) Info() (minirehs.DatabaseInfo, error) {
	db, err := rs.Compile()
	if err != nil {
		return minirehs.DatabaseInfo{}, err
	}
	return db.Info(), nil
}

type ScanResult struct {
	Masked, Code []byte
	Matches      []minirehs.Match
}

type ScanSourceOptions struct {
	Profile      SyntaxProfile
	Family       CommentFamily
	Config       MaskConfig
	NeedFullCode bool
	HeaderStopRe *regexp.Regexp
}

// ScanOptions is an alias kept for callers that use the shorter name.
type ScanOptions = ScanSourceOptions

type scanMode uint8

const (
	scanFull scanMode = iota
	scanPartOnly
	scanCustom
)

type Session struct {
	db                 minirehs.Database
	scratch            minirehs.Scratch
	lineRules          []lineRuleRuntime
	linePrefixes       [][]byte
	lineBuf            []byte
	lineJoinedStarts   []int
	lineOrigStarts     []int
	rs                 *RuleSet
	profile            SyntaxProfile
	allowed            []bool
	mode               scanMode
	matches            []minirehs.Match
	maskedBuf, codeBuf []byte
}

func sameAllowed(a, b []bool) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func OpenSession(rs *RuleSet, allowed []bool) (*Session, error) {
	full, err := rs.Compile()
	if err != nil {
		return nil, err
	}
	s := &Session{rs: rs, profile: rs.profile, allowed: allowed, mode: scanFull}
	if allowed != nil && !sameAllowed(allowed, rs.allowed) {
		if sameAllowed(allowed, rs.partOnly) {
			s.mode = scanPartOnly
		} else {
			s.mode = scanCustom
		}
	}
	switch s.mode {
	case scanFull:
		if len(rs.lineSpecsAll) > 0 {
			s.linePrefixes = rs.linePrefixAll
			if len(rs.bulkPatterns) > 0 {
				s.db, err = rs.fullBulkCompile()
				if err != nil {
					return nil, err
				}
			}
			s.lineRules, err = rs.fullLineRulesCompile()
			if err != nil {
				return nil, err
			}
		} else {
			s.db = full
		}
	case scanPartOnly:
		if len(rs.lineSpecsPart) > 0 {
			s.linePrefixes = rs.linePrefixPart
			if len(rs.bulkPartPatterns) > 0 {
				s.db, err = rs.partBulkCompile()
				if err != nil {
					return nil, err
				}
			}
			s.lineRules, err = rs.partLineRulesCompile()
			if err != nil {
				return nil, err
			}
		} else {
			s.db, err = rs.compilePartOnly()
			if err != nil {
				return nil, err
			}
		}
	case scanCustom:
		s.db = full
	}
	if s.db != nil {
		s.scratch, err = s.db.NewScratch()
		if err != nil {
			return nil, err
		}
	}
	return s, nil
}
func (s *Session) closeScratches() error {
	var first error
	if s.scratch != nil {
		if err := s.scratch.Close(); err != nil && first == nil {
			first = err
		}
		s.scratch = nil
	}
	return first
}
func (s *Session) Close() error {
	if s == nil {
		return nil
	}
	return s.closeScratches()
}

func sortMatches(matches []minirehs.Match) {
	sort.Slice(matches, func(i, j int) bool {
		a, b := matches[i], matches[j]
		return a.From < b.From || a.From == b.From && (a.To < b.To || a.To == b.To && a.ID < b.ID)
	})
}

func (s *Session) scanLineRulesInto(data []byte, dst []minirehs.Match) ([]minirehs.Match, error) {
	if len(s.lineRules) == 0 {
		return dst, nil
	}
	s.lineBuf = s.lineBuf[:0]
	s.lineJoinedStarts = s.lineJoinedStarts[:0]
	s.lineOrigStarts = s.lineOrigStarts[:0]
	for pos := 0; pos < len(data); {
		end := bytes.IndexByte(data[pos:], '\n')
		next := len(data)
		if end >= 0 {
			next = pos + end + 1
		}
		line := data[pos:next]
		i := 0
		for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
			i++
		}
		candidate := false
		for _, prefix := range s.linePrefixes {
			if bytes.HasPrefix(line[i:], prefix) {
				candidate = true
				break
			}
		}
		if candidate {
			s.lineJoinedStarts = append(s.lineJoinedStarts, len(s.lineBuf))
			s.lineOrigStarts = append(s.lineOrigStarts, pos)
			s.lineBuf = append(s.lineBuf, line...)
		}
		pos = next
	}
	if len(s.lineJoinedStarts) == 0 {
		return dst, nil
	}
	joinedStarts := s.lineJoinedStarts
	origStarts := s.lineOrigStarts
	basePtr := unsafe.Pointer(unsafe.SliceData(s.lineBuf))
	for _, rule := range s.lineRules {
		rule.re.ReplaceAllFunc(s.lineBuf, func(m []byte) []byte {
			if len(m) == 0 {
				return m
			}
			off := int(uintptr(unsafe.Pointer(unsafe.SliceData(m))) - uintptr(basePtr))
			idx := sort.Search(len(joinedStarts), func(i int) bool { return joinedStarts[i] > off }) - 1
			if idx < 0 {
				idx = 0
			}
			orig := origStarts[idx] + off - joinedStarts[idx]
			dst = append(dst, minirehs.Match{ID: rule.id, From: orig, To: orig + len(m)})
			return m
		})
	}
	return dst, nil
}

func (s *Session) Scan(data []byte) ([]minirehs.Match, error) {
	if s == nil || s.db == nil && len(s.lineRules) == 0 {
		return nil, nil
	}
	s.matches = s.matches[:0]
	if s.db != nil {
		if s.mode == scanCustom {
			minirehs.RestrictScratch(s.scratch, s.allowed)
		} else {
			minirehs.RestrictScratch(s.scratch, nil)
		}
		if err := s.db.Scan(data, s.scratch, func(m minirehs.Match) bool {
			s.matches = append(s.matches, m)
			return true
		}); err != nil {
			return nil, err
		}
	}
	var err error
	s.matches, err = s.scanLineRulesInto(data, s.matches)
	if err != nil {
		return nil, err
	}
	if len(s.matches) > 1 {
		sortMatches(s.matches)
	}
	return s.matches, nil
}

func firstNonSpace(src []byte, from, to int) int {
	if from < 0 {
		from = 0
	}
	if to > len(src) {
		to = len(src)
	}
	for i := from; i < to; i++ {
		switch src[i] {
		case ' ', '\t', '\r', '\n', '\v', '\f':
			continue
		default:
			return i
		}
	}
	return -1
}

func filterMatchesByCode(matches []minirehs.Match, src, code []byte) []minirehs.Match {
	out := matches[:0]
	for _, m := range matches {
		if m.From < 0 || m.To > len(code) || m.From >= m.To {
			continue
		}
		pos := firstNonSpace(src, m.From, m.To)
		if pos >= 0 && pos < len(code) && code[pos] != ' ' {
			out = append(out, m)
		}
	}
	return out
}

func lineBounds(src []byte, pos int) (int, int) {
	if pos < 0 {
		pos = 0
	}
	if pos > len(src) {
		pos = len(src)
	}
	start := bytes.LastIndexByte(src[:pos], '\n') + 1
	if end := bytes.IndexByte(src[pos:], '\n'); end >= 0 {
		return start, pos + end + 1
	}
	return start, len(src)
}

func lineEndAt(src []byte, pos int) int {
	_, end := lineBounds(src, pos)
	return end
}

func hasMultilineOpener(data []byte, rt *profileRuntime) bool {
	for _, op := range rt.openers {
		if bytes.Contains(data, op) {
			return true
		}
	}
	return false
}

// hasUnclosedOpenerInCode reports whether a multiline opener remains
// unmasked in code, which happens when a truncated prefix cuts through a raw
// string or block comment. Callers then fall back to masking the full source.
func hasUnclosedOpenerInCode(data, code []byte, rt *profileRuntime) bool {
	if len(rt.openers) == 0 {
		return false
	}
	for _, op := range rt.openers {
		for from := 0; from < len(data); {
			idx := bytes.Index(data[from:], op)
			if idx < 0 {
				break
			}
			pos := from + idx
			end := pos + len(op)
			if end > len(code) {
				end = len(code)
			}
			for i := pos; i < end; i++ {
				if code[i] != ' ' {
					return true
				}
			}
			from = pos + 1
		}
	}
	return false
}

func headerScanLimit(src []byte, re *regexp.Regexp) int {
	if re == nil {
		return len(src)
	}
	loc := re.FindIndex(src)
	if loc == nil || loc[0] <= 0 {
		return len(src)
	}
	if bytes.Contains(src[:loc[0]], []byte("/*")) {
		return len(src)
	}
	return loc[0]
}

func (s *Session) runtimeFor(profile SyntaxProfile, family CommentFamily, cfg MaskConfig) *profileRuntime {
	if profile == ProfileGeneric {
		profile = s.profile
	}
	if profile != ProfileGeneric {
		return runtimeForProfile(profile)
	}
	return runtimeForLegacy(family, cfg)
}

func (s *Session) ScanSource(src []byte, family CommentFamily, cfg MaskConfig) (ScanResult, error) {
	rt := s.runtimeFor(ProfileGeneric, family, cfg)
	return s.scanSource(src, rt, family, cfg, ScanSourceOptions{})
}

func (s *Session) ScanSourceProfile(src []byte, profile SyntaxProfile) (ScanResult, error) {
	return s.scanSource(src, runtimeForProfile(profile), s.defaultFamily(profile), MaskConfig{}, ScanSourceOptions{Profile: profile})
}

func (s *Session) ScanSourceWithOptions(src []byte, opts ScanSourceOptions) (ScanResult, error) {
	rt := s.runtimeFor(opts.Profile, opts.Family, opts.Config)
	if opts.HeaderStopRe == nil && opts.NeedFullCode {
		// full code still uses the selected profile
	}
	return s.scanSource(src, rt, opts.Family, opts.Config, opts)
}

func (s *Session) defaultFamily(profile SyntaxProfile) CommentFamily {
	switch profile {
	case ProfilePython, ProfileBash, ProfileLua:
		return CommentFamilyHash
	default:
		return CommentFamilyC
	}
}

func (s *Session) scanSource(src []byte, rt *profileRuntime, family CommentFamily, cfg MaskConfig, opts ScanSourceOptions) (ScanResult, error) {
	scanLimit := len(src)
	if opts.HeaderStopRe != nil && !opts.NeedFullCode {
		scanLimit = headerScanLimit(src, opts.HeaderStopRe)
	}
	raw, err := s.Scan(src[:scanLimit])
	if err != nil {
		return ScanResult{}, err
	}
	res, err := s.scanSourceFromRaw(src, raw, rt, opts.NeedFullCode, scanLimit)
	if err == nil && len(res.Matches) > 0 {
		owned := make([]minirehs.Match, len(res.Matches))
		copy(owned, res.Matches)
		res.Matches = owned
	}
	return res, err
}

func (s *Session) scanSourceFromRaw(src []byte, raw []minirehs.Match, rt *profileRuntime, needFull bool, scanLimit int) (ScanResult, error) {
	if len(raw) == 0 {
		return ScanResult{Masked: src, Code: src, Matches: raw}, nil
	}
	maxTo := 0
	for _, m := range raw {
		if m.To > maxTo {
			maxTo = m.To
		}
	}
	limit := len(src)
	if !needFull {
		limit = lineEndAt(src, maxTo)
		if scanLimit < len(src) && limit > scanLimit {
			limit = scanLimit
		}
	}
	if limit > len(src) {
		limit = len(src)
	}
	prefix := src[:limit]
	if !needFull && !hasMultilineOpener(prefix, rt) {
		res, retry, err := s.fastPath(src, raw, rt, limit)
		if err != nil {
			return ScanResult{}, err
		}
		if !retry {
			return res, nil
		}
	}
	masked, code, comments := maskData(src[:limit], rt)
	if limit < len(src) && hasUnclosedOpenerInCode(src[:limit], code, rt) {
		limit = len(src)
		masked, code, comments = maskData(src[:limit], rt)
	}
	matched := raw
	if comments {
		rescanned, err := s.Scan(masked)
		if err != nil {
			return ScanResult{}, err
		}
		matched = rescanned
	}
	matched = filterMatchesByCode(matched, src[:limit], code)
	if len(matched) > 0 {
		owned := make([]minirehs.Match, len(matched))
		copy(owned, matched)
		matched = owned
	}
	return ScanResult{Masked: masked, Code: code, Matches: matched}, nil
}

// fastPath validates each hit on its own line without copying the file or
// rescanning masked data. It returns retry=true when a kept hit overlaps a
// comment/string and the full prefix mask is needed.
func (s *Session) fastPath(src []byte, raw []minirehs.Match, rt *profileRuntime, limit int) (ScanResult, bool, error) {
	out := raw[:0]
	lastStart := -1
	var lastLineMasked, lastLineCode []byte
	var lastComments, lastStrings []int
	for _, m := range raw {
		if m.From < 0 || m.To > limit || m.From >= m.To {
			continue
		}
		if bytes.IndexByte(src[m.From:m.To], '\n') >= 0 {
			return ScanResult{}, true, nil
		}
		ls, le := lineBounds(src, m.From)
		if le > limit {
			le = limit
		}
		if m.To > le {
			return ScanResult{}, true, nil
		}
		line := src[ls:le]
		hasTrigger := false
		for i := 0; i < len(line); i++ {
			if rt.trigger[line[i]] {
				hasTrigger = true
				break
			}
		}
		if !hasTrigger {
			out = append(out, m)
			continue
		}
		if lastStart != ls {
			lastLineMasked, lastLineCode, lastComments, lastStrings, _, _ = maskLine(line, rt)
			lastStart = ls
			_ = lastLineMasked
		}
		pos := firstNonSpace(src, m.From, m.To)
		if pos < 0 {
			continue
		}
		rel := pos - ls
		if rel < 0 || rel >= len(lastLineCode) || lastLineCode[rel] == ' ' {
			continue
		}
		fromRel, toRel := m.From-ls, m.To-ls
		if rangesIntersect(lastComments, fromRel, toRel) || rangesIntersect(lastStrings, fromRel, toRel) {
			return ScanResult{}, true, nil
		}
		out = append(out, m)
	}
	return ScanResult{Masked: src, Code: src, Matches: out}, false, nil
}

const (
	BatchMaxFiles = 64
	BatchMaxBytes = 4 << 20
	batchSmall    = 32 << 10
)

type ScanBatchOptions struct {
	Profile      SyntaxProfile
	Family       CommentFamily
	Config       MaskConfig
	NeedFullCode bool
	HeaderStopRe *regexp.Regexp
}

// ScanBatchFiles scans files in bounded batches (at most 64 files or 4 MiB per
// window). Each file is read once; callbacks run in input order.
func (s *Session) ScanBatchFiles(
	fs fi.FileSystem,
	files []string,
	readFn func(fi.FileSystem, string) ([]byte, error),
	onFile func(string, ScanResult) error,
) error {
	return s.ScanBatchFilesWithOptions(fs, files, readFn, ScanBatchOptions{}, onFile)
}

func (s *Session) ScanBatchFilesWithOptions(
	fs fi.FileSystem,
	files []string,
	readFn func(fi.FileSystem, string) ([]byte, error),
	opts ScanBatchOptions,
	onFile func(string, ScanResult) error,
) error {
	if s == nil {
		return errors.New("planscan: nil session")
	}
	if s.db == nil && len(s.lineRules) == 0 {
		return nil
	}
	if readFn == nil {
		readFn = func(fs fi.FileSystem, file string) ([]byte, error) {
			if fs == nil {
				return nil, errors.New("planscan: nil filesystem")
			}
			return fs.ReadFile(file)
		}
	}
	rt := s.runtimeFor(opts.Profile, opts.Family, opts.Config)
	var names []string
	var records [][]byte
	total := 0
	flush := func() error {
		if len(names) == 0 {
			return nil
		}
		batchNames, batchRecords := names, records
		names, records, total = nil, nil, 0
		outcome := make([]ScanResult, len(batchRecords))
		if s.mode == scanCustom || s.db == nil && len(s.lineRules) == 0 {
			for i, data := range batchRecords {
				raw, err := s.Scan(data)
				if err != nil {
					return err
				}
				res, err := s.scanSourceFromRaw(data, raw, rt, opts.NeedFullCode, len(data))
				if err != nil {
					return err
				}
				outcome[i] = res
			}
		} else {
			perFile := make([][]minirehs.Match, len(batchRecords))
			if s.db != nil {
				if len(batchRecords) == 1 || sumBytes(batchRecords) < batchSmall {
					for i, data := range batchRecords {
						if err := s.db.Scan(data, s.scratch, func(m minirehs.Match) bool {
							perFile[i] = append(perFile[i], m)
							return true
						}); err != nil {
							return err
						}
					}
				} else if err := s.db.ScanBatch(batchRecords, s.scratch, func(record int, m minirehs.Match) bool {
					perFile[record] = append(perFile[record], m)
					return true
				}); err != nil {
					return err
				}
			}
			if len(s.lineRules) > 0 {
				for i, data := range batchRecords {
					var err error
					perFile[i], err = s.scanLineRulesInto(data, perFile[i])
					if err != nil {
						return err
					}
				}
			}
			for i, data := range batchRecords {
				raw := perFile[i]
				if len(raw) > 1 {
					sortMatches(raw)
				}
				res, err := s.scanSourceFromRaw(data, raw, rt, opts.NeedFullCode, len(data))
				if err != nil {
					return err
				}
				outcome[i] = res
			}
		}
		if onFile != nil {
			for i, name := range batchNames {
				if err := onFile(name, outcome[i]); err != nil {
					return err
				}
			}
		}
		return nil
	}
	for _, file := range files {
		if len(names) >= BatchMaxFiles {
			if err := flush(); err != nil {
				return err
			}
		}
		data, err := readFn(fs, file)
		if err != nil {
			return fmt.Errorf("planscan: read %s: %w", file, err)
		}
		if opts.HeaderStopRe != nil && !opts.NeedFullCode {
			data = data[:headerScanLimit(data, opts.HeaderStopRe)]
		}
		if len(names) > 0 && total+len(data) > BatchMaxBytes {
			if err := flush(); err != nil {
				return err
			}
		}
		names = append(names, file)
		records = append(records, data)
		total += len(data)
	}
	return flush()
}

func sumBytes(records [][]byte) int {
	n := 0
	for _, r := range records {
		n += len(r)
	}
	return n
}
