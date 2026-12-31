package planscan

import (
	"cmp"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/yaklang/minirehs"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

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

type PlanIndex struct {
	PackageToKey, FileToKey, PathToKey map[string]string
}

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
	units := partitionUnits(fs, work, packages, partitionUnitOptions{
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
	idx := buildPlanIndex(fs, units, packages)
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
		for _, loc := range QualifiedRefRe.FindAllStringIndex(code, -1) {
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
					targets = append(targets, resolvePackage(idx.PackageToKey, imp.Raw))
				case ResolveByRelativeFile:
					targets = append(targets, resolveRelativeFile(fs, idx.PathToKey, idx.FileToKey, file, imp.Raw, p.cfg.ResolveExts))
				case ResolveByModulePath:
					targets = resolveModulePath(fs, units, idx.PathToKey, imp.Raw)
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

type partitionUnitOptions struct {
	Language          ssaconfig.Language
	Extensions        []string
	DepOnlyExtensions []string
	ResourcePrefix    string
	UnitKeyPrefix     string
	Mode              int
	MaxFiles          int
	DeclaredLibrary   bool
}

func extSet(xs []string) map[string]bool {
	m := make(map[string]bool, len(xs))
	for _, x := range xs {
		m[strings.ToLower(x)] = true
	}
	return m
}

func partitionUnits(fs fi.FileSystem, files []string, packagesByFile map[string][]string, o partitionUnitOptions) []*ssa.CompileUnit {
	sources, depOnly := extSet(o.Extensions), extSet(o.DepOnlyExtensions)
	isSource := func(f string) bool {
		ext := strings.ToLower(fs.Ext(f))
		if depOnly[ext] {
			return false
		}
		return len(sources) == 0 || sources[ext]
	}
	units := map[string]*ssa.CompileUnit{}
	var order []*ssa.CompileUnit
	add := func(key, unitPath, file string) {
		u := units[key]
		if u == nil {
			u = &ssa.CompileUnit{Key: key, Path: unitPath, Language: o.Language, DeclaredLibrary: o.DeclaredLibrary}
			units[key] = u
			order = append(order, u)
		}
		if o.MaxFiles > 0 && len(u.Files) >= o.MaxFiles && (strings.HasPrefix(key, "dir:") || strings.HasPrefix(key, "unit:")) {
			for shard := 2; ; shard++ {
				sk := key + "/__shard" + strconv.Itoa(shard)
				if units[sk] == nil {
					units[sk] = &ssa.CompileUnit{Key: sk, Path: unitPath, Language: o.Language, DeclaredLibrary: o.DeclaredLibrary}
					order = append(order, units[sk])
				}
				if u = units[sk]; len(u.Files) < o.MaxFiles {
					break
				}
			}
		}
		u.Files = append(u.Files, file)
		if info, err := fs.Stat(file); err == nil && info != nil {
			u.Bytes += info.Size()
		}
	}
	for _, file := range files {
		dir := ssa.UnitDir(fs, file)
		norm := ssa.NormalizeUnitPath(fs, file)
		key, unitPath := "dir:"+ssa.NormalizeUnitPath(fs, dir), dir
		if !isSource(file) && o.ResourcePrefix != "" && !depOnly[strings.ToLower(fs.Ext(file))] {
			key = o.ResourcePrefix + ssa.NormalizeUnitPath(fs, dir)
		} else if !depOnly[strings.ToLower(fs.Ext(file))] {
			switch o.Mode {
			case 1:
				if pkgs := packagesByFile[norm]; len(pkgs) > 0 && pkgs[0] != "" {
					key, unitPath = o.UnitKeyPrefix+pkgs[0], ssa.PackagePath(pkgs[0])
				}
			case 2:
				key = o.UnitKeyPrefix + norm
			}
		}
		add(key, unitPath, file)
	}
	for _, u := range order {
		sort.Strings(u.Files)
	}
	return order
}

func resolvePackage(packageToKey map[string]string, raw string) string {
	raw = strings.TrimSuffix(strings.TrimSpace(raw), ".*")
	for raw != "" {
		if key := packageToKey[raw]; key != "" {
			return key
		}
		dot := strings.LastIndexByte(raw, '.')
		if dot < 0 {
			break
		}
		raw = raw[:dot]
	}
	return ""
}

func resolveRelativeFile(fs fi.FileSystem, pathToKey, fileToKey map[string]string, importer, raw string, exts []string) string {
	raw = strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, ".") {
		if key := ssa.ResolveRelativeImportUnit(fs, pathToKey, fileToKey, importer, raw, exts); key != "" {
			return key
		}
	}
	dir := ssa.UnitDir(fs, importer)
	bases := []string{raw, strings.TrimPrefix(raw, "/")}
	if dir != "" && dir != "." {
		bases = append([]string{path.Join(dir, strings.TrimPrefix(raw, "/"))}, bases...)
	}
	seen := map[string]bool{}
	for _, base := range bases {
		base = ssa.CleanUnitPath(fs, base)
		if seen[base] {
			continue
		}
		seen[base] = true
		lookups := []string{base}
		if fs.Ext(base) == "" {
			for _, ext := range exts {
				if !strings.HasPrefix(ext, ".") {
					ext = "." + ext
				}
				lookups = append(lookups, base+ext, path.Join(base, "index"+ext))
			}
		}
		for _, c := range lookups {
			norm := ssa.NormalizeUnitPath(fs, c)
			if key := fileToKey[norm]; key != "" {
				return key
			}
			if key := pathToKey[strings.Trim(norm, "/")]; key != "" {
				return key
			}
		}
		if key := pathToKey[strings.Trim(base, "/")]; key != "" {
			return key
		}
		if d := ssa.CleanUnitPath(fs, ssa.UnitDir(fs, base)); d != "" && d != "." {
			if key := pathToKey[d]; key != "" {
				return key
			}
		}
	}
	return ""
}

func resolveModulePath(fs fi.FileSystem, units []*ssa.CompileUnit, pathToKey map[string]string, raw string) []string {
	raw = strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	if raw == "" {
		return nil
	}
	var out []string
	add := func(key string) {
		if key != "" && !containsStringUtil(out, key) {
			out = append(out, key)
		}
	}
	mp := strings.ReplaceAll(raw, ".", "/")
	candidates := []string{mp}
	if i := strings.IndexByte(mp, '/'); i > 0 {
		candidates = append(candidates, mp[:i])
	}
	for _, c := range candidates {
		c = strings.Trim(ssa.CleanUnitPath(fs, c), "/")
		if c == "" {
			continue
		}
		if key := pathToKey[c]; key != "" {
			add(key)
		}
		for _, u := range units {
			if u == nil || u.Path == "" {
				continue
			}
			up := strings.Trim(ssa.CleanUnitPath(fs, strings.ReplaceAll(u.Path, "\\", "/")), "/")
			if up == c || strings.HasSuffix(up, "/"+c) {
				add(u.Key)
			}
		}
	}
	return out
}

func containsStringUtil(xs []string, v string) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}

func buildPlanIndex(fs fi.FileSystem, units []*ssa.CompileUnit, packages map[string][]string) PlanIndex {
	idx := PlanIndex{PackageToKey: map[string]string{}, FileToKey: map[string]string{}, PathToKey: ssa.UnitPathIndex(units)}
	pkgs := ssa.NewUniqueStringIndex()
	for _, u := range units {
		for _, f := range u.Files {
			norm := ssa.NormalizeUnitPath(fs, f)
			if _, ok := idx.FileToKey[norm]; !ok {
				idx.FileToKey[norm] = u.Key
			}
			for _, pkg := range packages[norm] {
				pkgs.Add(pkg, u.Key)
			}
		}
	}
	idx.PackageToKey = pkgs.Values()
	return idx
}
