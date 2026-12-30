package planscan

import (
	"bytes"
	"cmp"
	"fmt"
	"github.com/yaklang/minirehs"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
)

type SyntaxProfile uint8

const ProfileC, ProfileHash, ProfileLua, ProfileErlang, ProfileFortran SyntaxProfile = 0, 1, 2, 3, 4

type SyntaxOptions struct {
	Triple, Verbatim, Backtick, CppRaw, RustRaw, SwiftRaw bool
	Nested, HashComment, HashBoundary, Heredoc            bool
}
type profileOption struct {
	on     bool
	re     string
	op     []string
	prefix bool
}
type profileRuntime struct {
	allRe       *regexp.Regexp
	fastRe      *regexp.Regexp
	openers     [][]byte
	kind        uint8
	hashComment bool
	fortran     bool
	nestedBlock bool
}

var profileCache sync.Map

const reBlock, reNested, reLine, reHash, reBashHash, reTripleDq, reTripleSq, reDq, reSq, reChar, reBacktick, reCRaw, reCSharpVerb, reRustRaw, reSwiftRaw, reBashHere, reLuaComment, reLuaString, reFortranStr = `\/\*.*?\*\/`, `\/\*(?:[^*/]|\/(?:[^*]|\z)|\*+[^*/])*(?:\/\*(?:[^*/]|\/(?:[^*]|\z)|\*+[^*/])*\*+\/)?(?:[^*/]|\/(?:[^*]|\z)|\*+[^*/])*\*+\/`, `//[^\n]*`, `#[^\n]*`, `(?:^|[ \t\r\n;&|()])#[^\n]*`, `"""[\s\S]*?"""`, `'''[\s\S]*?'''`, `"(?:\\.|[^"\\\n])*"`, `'(?:\\.|[^'\\\n])*'`, `'(?:\\.|[^'\\\n])'`, "`[^`]*`", `R"\([\s\S]*?\)"`, `(?:@\$|\$@|@)"(?:[^"]|"")*"`, `(?:br|r)(?:###"[\s\S]*?"###|##"[\s\S]*?"##|#"[\s\S]*?"#|"[\s\S]*?")`, `(?:###"""[\s\S]*?"""###|##"""[\s\S]*?"""##|#"""[\s\S]*?"""#|"""[\s\S]*?"""|###"[\s\S]*?"###|##"[\s\S]*?"##|#"[\s\S]*?"#|"(?:\\.|[^"\\\n])*")`, `<<-?[ \t]*['"]?[A-Za-z_][A-Za-z0-9_]*['"]?[^\n]*\n[\s\S]*?^[ \t]*[A-Za-z_][A-Za-z0-9_]*[ \t\r]*$`, `--\[==\[[\s\S]*?\]==\]|--\[=\[[\s\S]*?\]=\]|--\[\[[\s\S]*?\]\]|--[^\n]*`, `\[==\[[\s\S]*?\]==\]|\[=\[[\s\S]*?\]=\]|\[\[[\s\S]*?\]\]|"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*'`, `'(?:''|[^'\n])*'|"(?:""|[^"\n])*"`

func runtimeFor(p SyntaxProfile, o SyntaxOptions) *profileRuntime {
	key := struct {
		p SyntaxProfile
		o SyntaxOptions
	}{p, o}
	if v, ok := profileCache.Load(key); ok {
		return v.(*profileRuntime)
	}
	rt := &profileRuntime{}
	var comment, str string
	add := func(xs ...string) {
		for _, x := range xs {
			rt.openers = append(rt.openers, []byte(x))
		}
	}
	switch p {
	case ProfileHash:
		rt.kind, comment, str = 1, reHash, reDq+"|"+reSq
		comment = map[bool]string{true: reBashHere + "|" + map[bool]string{true: reBashHash, false: comment}[o.HashBoundary], false: map[bool]string{true: reBashHash, false: comment}[o.HashBoundary]}[o.Heredoc]
		tripleStr := map[bool]string{true: reTripleDq + "|" + reTripleSq + "|" + str, false: str}[o.Triple]
		str = map[bool]string{true: tripleStr + "|" + reBacktick, false: tripleStr}[o.Backtick]
		add(append(append(map[bool][]string{true: {"<<"}, false: nil}[o.Heredoc], map[bool][]string{true: {`"""`, `'''`}, false: nil}[o.Triple]...), map[bool][]string{true: {"`"}, false: nil}[o.Backtick]...)...)
	case ProfileLua:
		rt.kind, comment, str = 2, reLuaComment, reLuaString
		add("[[", "[=[", "[==[")
	case ProfileErlang:
		rt.kind, comment, str = 1, `%[^\n]*`, reDq+"|"+reSq+`|\$[^\n]`
	case ProfileFortran:
		rt.kind, rt.fortran, comment, str = 1, true, `![^\n]*|(?:^|\n)[cC*][^\n]*`, reFortranStr
	default:
		comment, str = reBlock+"|"+reLine, reDq
		if o.RustRaw {
			str += "|" + reChar
		} else {
			str += "|" + reSq
		}
		if o.Nested {
			comment = reNested + "|" + reLine
		}
		if o.HashComment {
			comment, rt.hashComment = comment+"|"+reHash, true
		}
		for _, x := range []profileOption{{o.Triple, reTripleDq, []string{`"""`}, true}, {o.Verbatim, reCSharpVerb, []string{`@"`, `@$`, `$@`}, true}, {o.CppRaw, reCRaw, []string{`R"`}, true}, {o.RustRaw, reRustRaw, []string{`r"`, `r#`, `br"`, `br#`}, true}, {o.SwiftRaw, reSwiftRaw, []string{`#"""`, `#"`}, true}, {o.Backtick, reBacktick, []string{"`"}, false}} {
			if x.on {
				str = map[bool]string{true: x.re + "|" + str, false: str + "|" + x.re}[x.prefix]
				add(x.op...)
			}
		}
		add("/*")
		rt.fastRe = regexp.MustCompile("(?ms)(?:\\/\\*|//[^\n]*" + map[bool]string{true: "|#[^\n]*", false: ""}[rt.hashComment] + ")|(?:" + str + ")")
		rt.nestedBlock = o.Nested
	}
	rt.allRe = regexp.MustCompile("(?ms)(?:" + comment + ")|(?:" + str + ")")
	actual, _ := profileCache.LoadOrStore(key, rt)
	return actual.(*profileRuntime)
}
func (rt *profileRuntime) isComment(b []byte) bool {
	if len(b) == 0 {
		return false
	}
	return rt.kind == 2 && b[0] == '-' || rt.kind == 1 && b[0] != '\'' && b[0] != '"' && b[0] != '`' && b[0] != '$' || rt.kind == 0 && (b[0] == '/' || rt.hashComment && b[0] == '#')
}

var QualifiedRefRe = ssa.QualifiedRefRe

func Mask(src []byte, profile SyntaxProfile, opts SyntaxOptions) []byte {
	_, code, _ := maskData(src, runtimeFor(profile, opts))
	return code
}
func ExtractQuoted(s string) []string                      { return ssa.ExtractQuoted(s) }
func ExtractGroup(re *regexp.Regexp) func(string) []string { return ssa.ExtractGroup(re) }
func ExtractQualifiedRefs(code []byte) []string            { return ssa.ExtractQualifiedRefs(code) }
func blankRange(buf []byte, from, to int) {
	for i := max(0, from); i < min(to, len(buf)); i++ {
		if buf[i] != '\n' && buf[i] != '\r' {
			buf[i] = ' '
		}
	}
}
func blockCommentEnd(data []byte, pos int, nested bool) int {
	depth := 1
	for pos < len(data) {
		close := bytes.Index(data[pos:], []byte("*/"))
		if close < 0 {
			return -1
		}
		if !nested {
			return pos + close + 2
		}
		if open := bytes.Index(data[pos:], []byte("/*")); open >= 0 && open < close {
			depth++
			pos += open + 2
			continue
		}
		depth--
		pos += close + 2
		if depth == 0 {
			return pos
		}
	}
	return -1
}
func maskDataFast(data []byte, rt *profileRuntime) (masked, code []byte, hasComment bool) {
	var hasString bool
	for pos := 0; pos < len(data); {
		loc := rt.fastRe.FindIndex(data[pos:])
		if loc == nil {
			break
		}
		from, to := pos+loc[0], pos+loc[1]
		if data[from] == '/' && data[to-1] == '*' && to-from == 2 {
			to = blockCommentEnd(data, from+2, rt.nestedBlock)
			if to < 0 {
				pos = from + 2
				continue
			}
		}
		if masked == nil {
			masked, code = append([]byte(nil), data...), append([]byte(nil), data...)
		}
		blankRange(code, from, to)
		if rt.isComment(data[from:to]) {
			blankRange(masked, from, to)
			hasComment = true
		} else {
			hasString = true
		}
		pos = to
	}
	if !hasComment {
		masked = data
	}
	if !hasString || masked == nil {
		code = masked
	}
	return masked, code, hasComment
}
func maskData(data []byte, rt *profileRuntime) (masked, code []byte, hasComment bool) {
	if rt.fastRe != nil {
		return maskDataFast(data, rt)
	}
	if rt.allRe == nil || !rt.allRe.Match(data) {
		return data, data, false
	}
	masked, code = append([]byte(nil), data...), append([]byte(nil), data...)
	for _, loc := range rt.allRe.FindAllIndex(data, -1) {
		blankRange(code, loc[0], loc[1])
		if rt.isComment(data[loc[0]:loc[1]]) {
			blankRange(masked, loc[0], loc[1])
			hasComment = true
		}
	}
	if !hasComment {
		masked = data
	}
	return
}
func maskLineCode(line []byte, rt *profileRuntime) []byte {
	_, code, _ := maskData(line, rt)
	return code
}

type RuleRole uint8

const RolePackage, RoleImport, RoleDynamicFallback, RoleDynamicAll, RoleCustom RuleRole = 0, 1, 2, 3, 4

type RuleSpec struct {
	ID             minirehs.PatternID
	Role           RuleRole
	EdgeKind       string
	Expr           string
	Flags          minirehs.Flag
	ExtractRe      *regexp.Regexp
	Extract        func(string) []string
	Normalize      func(string) string
	DependencyOnly bool
}
type ImportRef struct{ Kind, Raw string }
type FileFacts struct {
	File            string
	CurrentPackages []string
	Imports         []ImportRef
	DynamicAll      bool
	Extra           any
}
type PartitionMode uint8

const PartitionByDirectory, PartitionByPackage, PartitionByFile PartitionMode = 0, 1, 2

type ResolveMode uint8

const ResolveNone, ResolveByPackagePrefix, ResolveByRelativeFile, ResolveByModulePath ResolveMode = 0, 1, 2, 3

type PlannerConfig struct {
	Name, ResourcePrefix, UnitKeyPrefix string
	Language                            ssaconfig.Language
	Extensions, DepOnlyExtensions       []string
	Profile                             SyntaxProfile
	Syntax                              SyntaxOptions
	Rules                               []RuleSpec
	PartitionMode                       PartitionMode
	MaxFilesPerUnit                     int
	DeclaredLibrary, HeaderStopPartOnly bool
	QualifiedRefs                       bool
	HeaderStopRe                        *regexp.Regexp
	ResolveMode                         ResolveMode
	ResolveExts                         []string
}
type PlanHooks struct {
	Preprocess    func([]byte) []byte
	ReadFile      func(fi.FileSystem, string) ([]byte, error)
	ExtractCustom func(string, ScanResult, *FileFacts)
	PostPartition func(fi.FileSystem, []*ssa.CompileUnit, map[string]*FileFacts) []*ssa.CompileUnit
	ResolveExtra  func(fi.FileSystem, []*ssa.CompileUnit, map[string]*FileFacts, PlanIndex) []ssa.UnitRef
}
type PlanIndex = ssa.PlannerPlanIndex
type Planner struct {
	cfg       PlannerConfig
	rs        *RuleSet
	specs     map[minirehs.PatternID]RuleSpec
	exts      map[string]bool
	depExts   map[string]bool
	hasNonDep bool
}

func NewPlanner(cfg PlannerConfig) *Planner {
	p := &Planner{cfg: cfg, specs: map[minirehs.PatternID]RuleSpec{}, exts: map[string]bool{}, depExts: map[string]bool{}}
	for _, e := range cfg.Extensions {
		p.exts[strings.ToLower(e)] = true
	}
	for _, e := range cfg.DepOnlyExtensions {
		p.depExts[strings.ToLower(e)] = true
	}
	for _, r := range cfg.Rules {
		p.specs[r.ID] = r
		p.hasNonDep = p.hasNonDep || !r.DependencyOnly
	}
	if len(cfg.Rules) > 0 {
		p.rs = newRuleSet(cfg.Name, cfg.Profile, cfg.Syntax, cfg.Rules)
	}
	return p
}
func (p *Planner) source(fs fi.FileSystem, file string, deps bool) bool {
	ext := strings.ToLower(fs.Ext(file))
	return p.exts[ext] || deps && p.depExts[ext] || len(p.exts) == 0 && (!p.depExts[ext] || deps)
}
func (p *Planner) Plan(fs fi.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	return p.PlanWithHooks(fs, files, opts, PlanHooks{})
}
func (p *Planner) PlanWithHooks(fs fi.FileSystem, files []string, opts ssa.UnitPlanOptions, h PlanHooks) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	if p == nil {
		return nil, nil
	}
	work := append([]string(nil), files...)
	sort.Strings(work)
	facts := make(map[string]*FileFacts, len(work))
	var sources []string
	packages := map[string][]string{}
	for _, f := range work {
		norm := ssa.NormalizeUnitPath(fs, f)
		facts[norm] = &FileFacts{File: f}
		if p.source(fs, f, opts.IncludeDependencies) {
			sources = append(sources, f)
		}
	}
	need := opts.IncludeDependencies || p.cfg.PartitionMode == PartitionByPackage || p.hasNonDep
	if need && p.rs != nil && len(sources) > 0 {
		st := newScanState(p.rs, opts.IncludeDependencies)
		stop := p.cfg.HeaderStopRe
		if stop != nil && p.cfg.HeaderStopPartOnly && opts.IncludeDependencies {
			stop = nil
		}
		read := func(fs fi.FileSystem, file string) ([]byte, error) {
			var raw []byte
			var err error
			if h.ReadFile != nil {
				raw, err = h.ReadFile(fs, file)
			} else if raw, err = fs.ReadFile(file); err != nil {
				raw, err = fs.ReadFile(ssa.NormalizeUnitPath(fs, file))
			}
			if err == nil && h.Preprocess != nil {
				raw = h.Preprocess(raw)
			}
			return raw, err
		}
		full := p.cfg.QualifiedRefs && opts.IncludeDependencies
		st.scanBatch(fs, sources, read, stop, full, func(file string, res ScanResult) {
			norm := ssa.NormalizeUnitPath(fs, file)
			facts[norm] = p.extractFacts(file, res, opts, h)
		})
		st.close()
	}
	for norm, f := range facts {
		if len(f.CurrentPackages) > 0 {
			packages[norm] = f.CurrentPackages
		}
	}
	units := ssa.PartitionPlannerUnits(fs, work, packages, ssa.PlannerPartitionOptions{
		Language: p.cfg.Language, Extensions: p.cfg.Extensions, DepOnlyExtensions: p.cfg.DepOnlyExtensions,
		ResourcePrefix: p.cfg.ResourcePrefix, UnitKeyPrefix: p.cfg.UnitKeyPrefix,
		Mode: int(p.cfg.PartitionMode), MaxFiles: p.cfg.MaxFilesPerUnit, DeclaredLibrary: p.cfg.DeclaredLibrary,
	})
	if h.PostPartition != nil {
		units = h.PostPartition(fs, units, facts)
	}
	if !opts.IncludeDependencies {
		return units, nil
	}
	idx := ssa.BuildPlannerIndex(fs, units, packages)
	return units, ssa.DedupeUnitRefs(p.resolveEdges(fs, units, facts, idx, h))
}
func (p *Planner) extractFacts(file string, res ScanResult, opts ssa.UnitPlanOptions, h PlanHooks) *FileFacts {
	f := &FileFacts{File: file}
	var imports, fallbacks []minirehs.Match
	for _, m := range res.Matches {
		sp, ok := p.specs[m.ID]
		if !ok || m.From < 0 || m.To > len(res.Masked) || m.From >= m.To {
			continue
		}
		snip := string(res.Masked[m.From:m.To])
		switch sp.Role {
		case RolePackage:
			for _, v := range extractValues(sp, snip) {
				if v != "" && !slices.Contains(f.CurrentPackages, v) {
					f.CurrentPackages = append(f.CurrentPackages, v)
				}
			}
		case RoleImport:
			imports = append(imports, m)
			kind := cmp.Or(sp.EdgeKind, "import")
			for _, v := range extractValues(sp, snip) {
				f.Imports = append(f.Imports, ImportRef{Kind: kind, Raw: v})
			}
		case RoleDynamicFallback:
			fallbacks = append(fallbacks, m)
		case RoleDynamicAll:
			f.DynamicAll = true
		}
	}
	for _, fb := range fallbacks {
		contained := false
		for _, im := range imports {
			if im.From <= fb.From && fb.To <= im.To {
				contained = true
				break
			}
		}
		if !contained {
			f.DynamicAll = true
		}
	}
	if p.cfg.QualifiedRefs && opts.IncludeDependencies && len(res.Code) > 0 {
		code := string(res.Code)
		for _, loc := range ssa.QualifiedRefRe.FindAllStringIndex(code, -1) {
			skip := false
			for _, m := range res.Matches {
				if sp, ok := p.specs[m.ID]; ok && (sp.Role == RolePackage || sp.Role == RoleImport) && loc[0] >= m.From && loc[0] < m.To {
					skip = true
					break
				}
			}
			raw := strings.ReplaceAll(code[loc[0]:loc[1]], "`", "")
			if !skip && raw != "" {
				f.Imports = append(f.Imports, ImportRef{Kind: "qualified", Raw: raw})
			}
		}
	}
	if h.ExtractCustom != nil {
		h.ExtractCustom(file, res, f)
	}
	return f
}
func extractValues(sp RuleSpec, snip string) (out []string) {
	add := func(v string) {
		if sp.Normalize != nil {
			v = sp.Normalize(v)
		}
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	if sp.Extract != nil {
		for _, v := range sp.Extract(snip) {
			add(v)
		}
		return
	}
	ms := [][]string{{snip}}
	if sp.ExtractRe != nil {
		ms = sp.ExtractRe.FindAllStringSubmatch(snip, -1)
	}
	for _, m := range ms {
		v := ""
		for _, g := range m[1:] {
			if g != "" {
				v = g
				break
			}
		}
		if v == "" && len(m) == 1 {
			v = m[0]
		}
		add(v)
	}
	return
}
func (p *Planner) resolveEdges(fs fi.FileSystem, units []*ssa.CompileUnit, facts map[string]*FileFacts, idx PlanIndex, h PlanHooks) (edges []ssa.UnitRef) {
	for _, u := range units {
		for _, file := range u.Files {
			fact := facts[ssa.NormalizeUnitPath(fs, file)]
			if fact == nil {
				continue
			}
			if fact.DynamicAll {
				edges = append(edges, ssa.UnitRef{From: u.Key, Kind: ssa.UnitRefKindDynamicAll, Raw: file})
			}
			if !p.source(fs, file, true) {
				continue
			}
			for _, imp := range fact.Imports {
				var targets []string
				switch p.cfg.ResolveMode {
				case ResolveByPackagePrefix:
					targets = append(targets, ssa.ResolvePlannerPackage(idx.PackageToKey, imp.Raw))
				case ResolveByRelativeFile:
					targets = append(targets, ssa.ResolvePlannerFile(fs, idx.PathToKey, idx.FileToKey, file, imp.Raw, p.cfg.ResolveExts))
				case ResolveByModulePath:
					targets = ssa.ResolvePlannerModulePath(fs, units, idx.PathToKey, imp.Raw)
				}
				for _, to := range targets {
					if to != "" && to != u.Key {
						edges = append(edges, ssa.UnitRef{From: u.Key, To: to, Kind: imp.Kind, Raw: imp.Raw})
					}
				}
			}
		}
	}
	if h.ResolveExtra != nil {
		edges = append(edges, h.ResolveExtra(fs, units, facts, idx)...)
	}
	return
}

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
	resolve := map[bool]func() (minirehs.Database, error){false: rs.part, true: rs.full}[full]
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
	_ = s.db.Scan(data, s.scratch, func(x minirehs.Match) bool { s.matches = append(s.matches, x); return true })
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
	if !fullCode && !ssa.HasOpener(prefix, s.rt.openers) {
		if res, retry := s.fastPath(src, raw, limit); !retry {
			return res
		}
	}
	masked, code, comments := maskData(prefix, s.rt)
	if limit < len(src) && ssa.HasUnclosedOpener(prefix, code, s.rt.openers) {
		limit, prefix = len(src), src
		masked, code, comments = maskData(prefix, s.rt)
	}
	matched := raw
	if comments {
		matched = s.scan(masked)
	}
	out := matched[:0]
	for _, m := range matched {
		if ssa.StartsInCode(prefix, code, m.From, m.To) {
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
	out := raw[:0]
	lastStart := -1
	var lastCode []byte
	for _, m := range raw {
		if m.From < 0 || m.To > limit || m.From >= m.To {
			continue
		}
		if bytes.IndexByte(src[m.From:m.To], '\n') >= 0 {
			return ScanResult{}, true
		}
		ls, le := ssa.LineBounds(src, m.From)
		line := src[ls:min(le, limit)]
		if !lineSpecial(line, s.rt) {
			out = append(out, m)
			continue
		}
		if lastStart != ls {
			lastStart, lastCode = ls, maskLineCode(line, s.rt)
		}
		if ssa.StartsInCode(line, lastCode, m.From-ls, m.To-ls) {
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
		_ = s.db.ScanBatch(records, s.scratch, func(record int, m minirehs.Match) bool { perFile[record] = append(perFile[record], m); return true })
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
			data = data[:ssa.HeaderScanLimit(data, stop)]
		}
		if len(names) > 0 && total+len(data) > BatchMaxBytes {
			flush()
		}
		names, records, total = append(names, file), append(records, data), total+len(data)
	}
	flush()
}
