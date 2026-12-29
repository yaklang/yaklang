package planscan

import (
	"errors"
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/yaklang/minirehs"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// RuleRole declares what a Planner rule extracts from a hit.
type RuleRole uint8

const (
	RolePackage RuleRole = iota
	RoleImport
	RoleDynamicAll
	RoleCustom
)

// RuleSpec is a declarative planner rule. minirehs locates hits; ExtractRe
// extracts values from the masked hit snippet.
type RuleSpec struct {
	ID             minirehs.PatternID
	Role           RuleRole
	EdgeKind       string
	Expr           string
	Flags          minirehs.Flag
	ExtractRe      *regexp.Regexp
	ExtractAll     bool
	Normalize      func(string) string
	DependencyOnly bool
	LineOnly       bool
	LinePrefix     string
}

type ImportRef struct {
	Kind     string
	Raw      string
	ScopePkg string
}

type FileFacts struct {
	File            string
	CurrentPackages []string
	Imports         []ImportRef
	DynamicAll      bool
	Extra           any
}

type PartitionMode uint8

const (
	PartitionByDirectory PartitionMode = iota
	PartitionByPackage
	PartitionByFile
)

type ResolveMode uint8

const (
	ResolveNone ResolveMode = iota
	ResolveByPackagePrefix
	ResolveByRelativeFile
	ResolveByModulePath
)

type PlannerConfig struct {
	Name                 string
	Language             ssaconfig.Language
	Extensions           []string
	DependencyExtensions []string
	ResourcePrefix       string
	Profile              SyntaxProfile
	Rules                []RuleSpec
	PartitionMode        PartitionMode
	UnitKeyPrefix        string
	MaxFilesPerUnit      int
	DeclaredLibrary      bool
	QualifiedRefs        bool
	EnclosingPackage     bool
	HeaderStopRe         *regexp.Regexp
	HeaderStopPartOnly   bool
	ResolveMode          ResolveMode
	ResolveExts          []string

	NeedFullCode         bool
	NeedFullCodeWhenDeps bool
	PackageExtensions    []string

	Preprocess    func(src []byte) []byte
	ReadFile      func(fs fi.FileSystem, file string) ([]byte, error)
	ExtractCustom func(file string, res ScanResult, facts *FileFacts)
	PostPartition func(fs fi.FileSystem, units []*ssa.CompileUnit, facts map[string]*FileFacts) []*ssa.CompileUnit
	ResolveExtra  func(fs fi.FileSystem, units []*ssa.CompileUnit, facts map[string]*FileFacts, idx PlanIndex) []ssa.UnitRef
}

type PlanHooks struct {
	Preprocess    func(src []byte) []byte
	ReadFile      func(fs fi.FileSystem, file string) ([]byte, error)
	ExtractCustom func(file string, res ScanResult, facts *FileFacts)
	PostPartition func(fs fi.FileSystem, units []*ssa.CompileUnit, facts map[string]*FileFacts) []*ssa.CompileUnit
	ResolveExtra  func(fs fi.FileSystem, units []*ssa.CompileUnit, facts map[string]*FileFacts, idx PlanIndex) []ssa.UnitRef
}

type PlanIndex struct {
	UnitsByKey   map[string]*ssa.CompileUnit
	PackageToKey map[string]string
	FileToKey    map[string]string
	FileKeys     map[string][]string
	PathToKey    map[string]string
}

type Planner struct {
	cfg       PlannerConfig
	rs        *RuleSet
	rulesByID map[minirehs.PatternID]RuleSpec
	exts      map[string]bool
	depExts   map[string]bool
	pkgExts   map[string]bool
}

func registeredRuleSetName(name string) bool {
	if name == "" {
		return false
	}
	registryMu.RLock()
	defer registryMu.RUnlock()
	for _, rs := range registry {
		if rs.name == name {
			return true
		}
	}
	return false
}

func NewPlanner(cfg PlannerConfig) *Planner {
	if cfg.Profile == ProfileGeneric {
		cfg.Profile = ProfileForRuleSet(cfg.Name)
	}
	p := &Planner{cfg: cfg, rulesByID: make(map[minirehs.PatternID]RuleSpec, len(cfg.Rules)), exts: normalizeExtSet(cfg.Extensions), depExts: normalizeExtSet(cfg.DependencyExtensions), pkgExts: normalizeExtSet(cfg.PackageExtensions)}
	if len(cfg.Rules) > 0 {
		rules := make([]Rule, 0, len(cfg.Rules))
		for _, spec := range cfg.Rules {
			p.rulesByID[spec.ID] = spec
			rules = append(rules, Rule{
				ID:             spec.ID,
				Expr:           spec.Expr,
				Flags:          spec.Flags,
				DependencyOnly: spec.DependencyOnly,
				LineOnly:       spec.LineOnly,
				LinePrefix:     spec.LinePrefix,
			})
		}
		register := cfg.Name != "" && !registeredRuleSetName(cfg.Name)
		p.rs = newRuleSetWithProfile(cfg.Name, cfg.Profile, register, rules...)
	}
	return p
}

func (p *Planner) RuleSet() *RuleSet {
	if p == nil {
		return nil
	}
	return p.rs
}

func normalizeExtSet(exts []string) map[string]bool {
	if len(exts) == 0 {
		return nil
	}
	out := make(map[string]bool, len(exts))
	for _, ext := range exts {
		ext = strings.ToLower(strings.TrimSpace(ext))
		if ext == "" {
			continue
		}
		if !strings.HasPrefix(ext, ".") {
			ext = "." + ext
		}
		out[ext] = true
	}
	return out
}

func (p *Planner) isSource(fs fi.FileSystem, file string) bool {
	return p.isSourceFor(fs, file, false)
}

func (p *Planner) isSourceFor(fs fi.FileSystem, file string, includeDependencies bool) bool {
	if len(p.exts) == 0 {
		return true
	}
	ext := strings.ToLower(fs.Ext(file))
	if p.exts[ext] {
		return true
	}
	return includeDependencies && p.depExts != nil && p.depExts[ext]
}

func (p *Planner) usesPackage(file string) bool {
	if len(p.pkgExts) == 0 {
		return true
	}
	return p.pkgExts[strings.ToLower(fileExt(file))]
}

func fileExt(file string) string {
	base := file
	if idx := strings.LastIndexAny(base, "/\\"); idx >= 0 {
		base = base[idx+1:]
	}
	if idx := strings.LastIndexByte(base, '.'); idx >= 0 {
		return base[idx:]
	}
	return ""
}

func mergeHooks(cfg PlannerConfig, hooks PlanHooks) PlanHooks {
	out := PlanHooks{
		Preprocess:    cfg.Preprocess,
		ReadFile:      cfg.ReadFile,
		ExtractCustom: cfg.ExtractCustom,
		PostPartition: cfg.PostPartition,
		ResolveExtra:  cfg.ResolveExtra,
	}
	if hooks.Preprocess != nil {
		out.Preprocess = hooks.Preprocess
	}
	if hooks.ReadFile != nil {
		out.ReadFile = hooks.ReadFile
	}
	if hooks.ExtractCustom != nil {
		out.ExtractCustom = hooks.ExtractCustom
	}
	if hooks.PostPartition != nil {
		out.PostPartition = hooks.PostPartition
	}
	if hooks.ResolveExtra != nil {
		out.ResolveExtra = hooks.ResolveExtra
	}
	return out
}

func (p *Planner) Plan(fs fi.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	return p.PlanWithHooks(fs, files, opts, PlanHooks{})
}

func (p *Planner) PlanWithHooks(fs fi.FileSystem, files []string, opts ssa.UnitPlanOptions, hooks PlanHooks) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	if p == nil {
		return nil, nil
	}
	hooks = mergeHooks(p.cfg, hooks)
	workFiles := append([]string(nil), files...)
	sort.Strings(workFiles)
	facts := make(map[string]*FileFacts, len(workFiles))
	for _, file := range workFiles {
		facts[ssa.NormalizeUnitPath(fs, file)] = &FileFacts{File: file}
	}
	sourceFiles := make([]string, 0, len(workFiles))
	for _, file := range workFiles {
		if p.isSourceFor(fs, file, opts.IncludeDependencies) {
			sourceFiles = append(sourceFiles, file)
		}
	}

	needScan := opts.IncludeDependencies || p.cfg.PartitionMode == PartitionByPackage
	if !needScan {
		for _, spec := range p.cfg.Rules {
			if !spec.DependencyOnly {
				needScan = true
				break
			}
		}
	}
	if needScan && p.rs != nil && len(sourceFiles) > 0 {
		session, err := OpenSession(p.rs, p.rs.Allowed(opts.IncludeDependencies))
		if err == nil {
			readFn := func(fs fi.FileSystem, file string) ([]byte, error) {
				raw, readErr := readPlannerFile(fs, file, hooks.ReadFile)
				if readErr != nil {
					return nil, nil
				}
				if hooks.Preprocess != nil {
					raw = hooks.Preprocess(raw)
				}
				return raw, nil
			}
			batchOpts := ScanBatchOptions{
				Profile:      p.cfg.Profile,
				NeedFullCode: p.cfg.NeedFullCode || opts.IncludeDependencies && (p.cfg.NeedFullCodeWhenDeps || p.cfg.QualifiedRefs),
				HeaderStopRe: p.headerStop(opts),
			}
			_ = session.ScanBatchFilesWithOptions(fs, sourceFiles, readFn, batchOpts, func(file string, res ScanResult) error {
				key := ssa.NormalizeUnitPath(fs, file)
				f := p.extractFacts(file, res, opts, hooks)
				facts[key] = f
				return nil
			})
			_ = session.Close()
		}
	}

	units := p.partition(fs, workFiles, facts, hooks)
	idx := buildPlanIndex(fs, units, facts)
	if !opts.IncludeDependencies {
		return units, nil
	}
	edges := p.resolveEdges(fs, units, facts, idx, hooks)
	return units, ssa.DedupeUnitRefs(edges)
}

func (p *Planner) headerStop(opts ssa.UnitPlanOptions) *regexp.Regexp {
	if p.cfg.HeaderStopRe == nil {
		return nil
	}
	if p.cfg.HeaderStopPartOnly && opts.IncludeDependencies {
		return nil
	}
	return p.cfg.HeaderStopRe
}

func readPlannerFile(fs fi.FileSystem, file string, readFn func(fi.FileSystem, string) ([]byte, error)) ([]byte, error) {
	if readFn != nil {
		return readFn(fs, file)
	}
	if fs == nil {
		return nil, errors.New("planscan: nil filesystem")
	}
	data, err := fs.ReadFile(file)
	if err != nil {
		if norm := ssa.NormalizeUnitPath(fs, file); norm != file {
			data, err = fs.ReadFile(norm)
		}
	}
	return data, err
}

func (p *Planner) extractFacts(file string, res ScanResult, opts ssa.UnitPlanOptions, hooks PlanHooks) *FileFacts {
	f := &FileFacts{File: file}
	for _, m := range res.Matches {
		spec, ok := p.rulesByID[m.ID]
		if !ok {
			continue
		}
		if m.From < 0 || m.To > len(res.Masked) || m.From >= m.To {
			continue
		}
		snippet := string(res.Masked[m.From:m.To])
		switch spec.Role {
		case RolePackage:
			for _, value := range extractSpecValues(spec, snippet) {
				if value != "" && !containsString(f.CurrentPackages, value) {
					f.CurrentPackages = append(f.CurrentPackages, value)
				}
			}
		case RoleImport:
			kind := spec.EdgeKind
			if kind == "" {
				kind = "import"
			}
			for _, value := range extractSpecValues(spec, snippet) {
				if value != "" {
					f.Imports = append(f.Imports, ImportRef{Kind: kind, Raw: value})
				}
			}
		case RoleDynamicAll:
			f.DynamicAll = true
		}
	}
	if p.cfg.QualifiedRefs && opts.IncludeDependencies && len(res.Code) > 0 {
		code := string(res.Code)
		declSpans := make(map[int]int, len(res.Matches))
		for _, m := range res.Matches {
			if spec, ok := p.rulesByID[m.ID]; ok && (spec.Role == RolePackage || spec.Role == RoleImport) {
				declSpans[m.From] = m.To
			}
		}
		for _, loc := range QualifiedRefRe.FindAllStringSubmatchIndex(code, -1) {
			inDecl := false
			for from, to := range declSpans {
				if loc[0] >= from && loc[0] < to {
					inDecl = true
					break
				}
			}
			if inDecl {
				continue
			}
			raw := strings.ReplaceAll(code[loc[0]:loc[1]], "`", "")
			if raw != "" {
				f.Imports = append(f.Imports, ImportRef{Kind: "qualified", Raw: raw})
			}
		}
	}
	if hooks.ExtractCustom != nil {
		hooks.ExtractCustom(file, res, f)
	}
	return f
}

func containsString(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

func extractSpecValues(spec RuleSpec, snippet string) []string {
	normalize := spec.Normalize
	if normalize == nil {
		normalize = strings.TrimSpace
	}
	var out []string
	add := func(raw string) {
		if value := normalize(raw); value != "" {
			out = append(out, value)
		}
	}
	if spec.ExtractRe == nil {
		add(snippet)
		return out
	}
	pick := func(match []string) {
		if len(match) == 0 {
			return
		}
		value := ""
		for i := 1; i < len(match); i++ {
			if match[i] != "" {
				value = match[i]
				break
			}
		}
		if value == "" && len(match) == 1 {
			value = match[0]
		}
		if value != "" {
			add(value)
		}
	}
	if spec.ExtractAll {
		for _, match := range spec.ExtractRe.FindAllStringSubmatch(snippet, -1) {
			pick(match)
		}
	} else if match := spec.ExtractRe.FindStringSubmatch(snippet); match != nil {
		pick(match)
	}
	return out
}

func (p *Planner) partition(fs fi.FileSystem, files []string, facts map[string]*FileFacts, hooks PlanHooks) []*ssa.CompileUnit {
	units := make(map[string]*ssa.CompileUnit)
	order := make([]*ssa.CompileUnit, 0)
	add := func(key, unitPath, file string, declared bool) {
		if key == "" {
			key = "unit:" + ssa.NormalizeUnitPath(fs, unitPath)
		}
		unit := units[key]
		if unit == nil {
			unit = &ssa.CompileUnit{Key: key, Path: unitPath, Language: p.cfg.Language, DeclaredLibrary: declared}
			units[key] = unit
			order = append(order, unit)
		}
		if p.cfg.MaxFilesPerUnit > 0 && len(unit.Files) >= p.cfg.MaxFilesPerUnit && (strings.HasPrefix(key, "dir:") || strings.HasPrefix(key, "unit:")) {
			for shard := 2; ; shard++ {
				shardKey := key + "/__shard" + itoa(shard)
				next := units[shardKey]
				if next == nil {
					next = &ssa.CompileUnit{Key: shardKey, Path: unitPath, Language: p.cfg.Language, DeclaredLibrary: declared}
					units[shardKey] = next
					order = append(order, next)
				}
				unit = next
				if len(unit.Files) < p.cfg.MaxFilesPerUnit {
					break
				}
			}
		}
		unit.Files = append(unit.Files, file)
		if info, err := fs.Stat(file); err == nil && info != nil {
			unit.Bytes += info.Size()
		}
	}
	for _, file := range files {
		dir := ssa.UnitDir(fs, file)
		key := "dir:" + ssa.NormalizeUnitPath(fs, dir)
		unitPath := dir
		declared := p.cfg.DeclaredLibrary
		source := p.isSource(fs, file)
		if !source && p.cfg.ResourcePrefix != "" {
			key = p.cfg.ResourcePrefix + ssa.NormalizeUnitPath(fs, dir)
			unitPath = dir
		} else {
			switch p.cfg.PartitionMode {
			case PartitionByPackage:
				fact := facts[ssa.NormalizeUnitPath(fs, file)]
				if pkg := primaryPackage(fact, file, p.usesPackage(file)); pkg != "" {
					key = p.cfg.UnitKeyPrefix + pkg
					unitPath = ssa.PackagePath(pkg)
				}
			case PartitionByFile:
				key = p.cfg.UnitKeyPrefix + ssa.NormalizeUnitPath(fs, file)
				unitPath = dir
			}
		}
		add(key, unitPath, file, declared)
	}
	for _, unit := range order {
		sort.Strings(unit.Files)
	}
	if hooks.PostPartition != nil {
		order = hooks.PostPartition(fs, order, facts)
	}
	return order
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

func primaryPackage(fact *FileFacts, file string, allowPackage bool) string {
	if fact == nil || !allowPackage || len(fact.CurrentPackages) == 0 {
		return ""
	}
	return fact.CurrentPackages[0]
}

func buildPlanIndex(fs fi.FileSystem, units []*ssa.CompileUnit, facts map[string]*FileFacts) PlanIndex {
	idx := PlanIndex{
		UnitsByKey:   make(map[string]*ssa.CompileUnit, len(units)),
		PackageToKey: make(map[string]string),
		FileToKey:    make(map[string]string),
		FileKeys:     make(map[string][]string),
		PathToKey:    ssa.UnitPathIndex(units),
	}
	pkgIndex := ssa.NewUniqueStringIndex()
	for _, unit := range units {
		if unit == nil {
			continue
		}
		idx.UnitsByKey[unit.Key] = unit
		for _, file := range unit.Files {
			norm := ssa.NormalizeUnitPath(fs, file)
			if _, ok := idx.FileToKey[norm]; !ok {
				idx.FileToKey[norm] = unit.Key
			}
			idx.FileKeys[norm] = append(idx.FileKeys[norm], unit.Key)
			if fact := facts[norm]; fact != nil {
				for _, pkg := range fact.CurrentPackages {
					pkgIndex.Add(pkg, unit.Key)
				}
			}
		}
	}
	idx.PackageToKey = pkgIndex.Values()
	return idx
}

func (p *Planner) resolveEdges(fs fi.FileSystem, units []*ssa.CompileUnit, facts map[string]*FileFacts, idx PlanIndex, hooks PlanHooks) []ssa.UnitRef {
	var edges []ssa.UnitRef
	for _, unit := range units {
		if unit == nil {
			continue
		}
		for _, file := range unit.Files {
			fact := facts[ssa.NormalizeUnitPath(fs, file)]
			if fact == nil {
				continue
			}
			if fact.DynamicAll {
				edges = append(edges, ssa.UnitRef{From: unit.Key, Kind: ssa.UnitRefKindDynamicAll, Raw: file})
			}
			if !p.isSourceFor(fs, file, true) {
				continue
			}
			for _, imp := range fact.Imports {
				kind := imp.Kind
				if kind == "" {
					kind = "import"
				}
				switch p.cfg.ResolveMode {
				case ResolveByPackagePrefix:
					if to := resolvePackagePrefix(idx.PackageToKey, imp.Raw, imp.ScopePkg); to != "" && to != unit.Key {
						edges = append(edges, ssa.UnitRef{From: unit.Key, To: to, Kind: kind, Raw: imp.Raw})
					}
				case ResolveByRelativeFile:
					if to := resolveRelativePlannerFile(fs, idx, file, imp.Raw, p.cfg.ResolveExts); to != "" && to != unit.Key {
						edges = append(edges, ssa.UnitRef{From: unit.Key, To: to, Kind: kind, Raw: imp.Raw})
					}
				case ResolveByModulePath:
					for _, to := range resolveModulePath(fs, units, idx, imp.Raw) {
						if to != "" && to != unit.Key {
							edges = append(edges, ssa.UnitRef{From: unit.Key, To: to, Kind: kind, Raw: imp.Raw})
						}
					}
				}
			}
		}
	}
	if p.cfg.EnclosingPackage {
		for _, unit := range units {
			if unit == nil || !strings.HasPrefix(unit.Key, p.cfg.UnitKeyPrefix) {
				continue
			}
			pkg := strings.TrimPrefix(unit.Key, p.cfg.UnitKeyPrefix)
			if slash := strings.Index(pkg, "/__shard"); slash >= 0 {
				pkg = pkg[:slash]
			}
			parts := strings.Split(pkg, ".")
			for end := len(parts) - 1; end >= 1; end-- {
				parent := strings.Join(parts[:end], ".")
				if to := idx.PackageToKey[parent]; to != "" && to != unit.Key {
					edges = append(edges, ssa.UnitRef{From: unit.Key, To: to, Kind: "enclosing-package", Raw: parent})
				}
			}
		}
	}
	if hooks.ResolveExtra != nil {
		edges = append(edges, hooks.ResolveExtra(fs, units, facts, idx)...)
	}
	return edges
}

func resolvePackagePrefix(packageToKey map[string]string, raw, scope string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	raw = strings.TrimSuffix(raw, ".*")
	candidates := []string{raw}
	if scope != "" && !strings.HasPrefix(raw, scope+".") && raw != scope {
		candidates = append(candidates, scope+"."+raw)
	}
	for _, candidate := range candidates {
		for q := candidate; q != ""; {
			if key := packageToKey[q]; key != "" {
				return key
			}
			dot := strings.LastIndexByte(q, '.')
			if dot < 0 {
				break
			}
			q = q[:dot]
		}
	}
	return ""
}

func resolveRelativePlannerFile(fs fi.FileSystem, idx PlanIndex, importer, raw string, exts []string) string {
	raw = strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, ".") {
		if key := ssa.ResolveRelativeImportUnit(fs, idx.PathToKey, idx.FileToKey, importer, raw, exts); key != "" {
			return key
		}
	}
	importerDir := ssa.UnitDir(fs, importer)
	candidates := []string{raw, strings.TrimPrefix(raw, "/"), path.Join(importerDir, strings.TrimPrefix(raw, "/"))}
	for _, base := range candidates {
		base = ssa.CleanUnitPath(fs, base)
		lookups := []string{base}
		if fileExt(base) == "" {
			for _, ext := range exts {
				if !strings.HasPrefix(ext, ".") {
					ext = "." + ext
				}
				lookups = append(lookups, base+ext)
				lookups = append(lookups, path.Join(base, "index"+ext))
			}
		}
		for _, candidate := range lookups {
			norm := ssa.NormalizeUnitPath(fs, candidate)
			if key := idx.FileToKey[norm]; key != "" {
				return key
			}
			if key := idx.PathToKey[strings.Trim(norm, "/")]; key != "" {
				return key
			}
		}
		if key := idx.PathToKey[strings.Trim(base, "/")]; key != "" {
			return key
		}
		if dir := ssa.CleanUnitPath(fs, ssa.UnitDir(fs, base)); dir != "" && dir != "." {
			if key := idx.PathToKey[dir]; key != "" {
				return key
			}
		}
	}
	return ""
}

func resolveModulePath(fs fi.FileSystem, units []*ssa.CompileUnit, idx PlanIndex, raw string) []string {
	raw = strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	if raw == "" {
		return nil
	}
	var out []string
	add := func(key string) {
		if key != "" && !containsString(out, key) {
			out = append(out, key)
		}
	}
	modulePath := strings.ReplaceAll(raw, ".", "/")
	candidates := []string{modulePath}
	if idxSlash := strings.IndexByte(modulePath, '/'); idxSlash > 0 {
		candidates = append(candidates, modulePath[:idxSlash])
	}
	for _, candidate := range candidates {
		candidate = strings.Trim(ssa.CleanUnitPath(fs, candidate), "/")
		if candidate == "" {
			continue
		}
		if key := idx.PathToKey[candidate]; key != "" {
			add(key)
		}
		for _, unit := range units {
			if unit == nil || unit.Path == "" {
				continue
			}
			unitPath := strings.Trim(ssa.CleanUnitPath(fs, strings.ReplaceAll(unit.Path, "\\", "/")), "/")
			if unitPath == candidate || strings.HasSuffix(unitPath, "/"+candidate) {
				add(unit.Key)
			}
		}
	}
	return out
}
