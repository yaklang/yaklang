package go2ssa

import (
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/yaklang/minirehs"
	"github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"golang.org/x/mod/modfile"
)

// CompileCapabilities reports the Go scheduler policy: package bodies build in
// parallel, pre-handlers stay serial because package declarations touch shared
// application globals, and method lookup defers foreign body drains.
func (*SSABuilder) CompileCapabilities() ssa.CompileCapabilities {
	return ssa.CompileCapabilities{
		DependencyGraphComplete:  true,
		ConcurrentUnitBuild:      true,
		DeferMethodBuildOnLookup: true,
	}
}

const (
	goRulePackage minirehs.PatternID = iota
	goRuleImportSingle
	goRuleImportBlock
)

var goPlanRules = planscan.MustRuleSet("go",
	planscan.Rule{
		ID:   goRulePackage,
		Expr: `(?m)^[ \t]*package[ \t]+[A-Za-z_][A-Za-z0-9_]*`,
	},
	planscan.Rule{
		ID:             goRuleImportSingle,
		Expr:           `(?m)^[ \t]*import[ \t]+(?:(?:\.|_|[A-Za-z_][A-Za-z0-9_]*)[ \t]+)?(?:"[^"\r\n]+"|` + "`[^`]+`" + `)`,
		DependencyOnly: true,
	},
	planscan.Rule{
		ID:             goRuleImportBlock,
		Expr:           `(?ms)^[ \t]*import[ \t]*\([^)]*\)`,
		DependencyOnly: true,
	},
)

type goFileHeader struct {
	name    string
	imports []string
}

var (
	goPackageParseRe = regexp.MustCompile(`^\s*package\s+([A-Za-z_][A-Za-z0-9_]*)`)
	goImportPathRe   = regexp.MustCompile("\"((?:\\\\.|[^\"\\\\\\r\\n])*)\"|`([^`]*)`")
)

func parseGoPackageName(frag string) string {
	match := goPackageParseRe.FindStringSubmatch(frag)
	if match == nil || match[1] == "_" {
		return ""
	}
	return match[1]
}

func parseGoImportPaths(frag string) []string {
	var paths []string
	for _, match := range goImportPathRe.FindAllStringSubmatch(frag, -1) {
		if match[1] != "" {
			if decoded, err := strconv.Unquote("\"" + match[1] + "\""); err == nil && decoded != "" {
				paths = append(paths, decoded)
			}
			continue
		}
		if match[2] != "" {
			paths = append(paths, match[2])
		}
	}
	return paths
}

func scanGoHeaderWithSession(session *planscan.Session, src []byte) goFileHeader {
	h := goFileHeader{}
	res, err := session.ScanSource(src, planscan.CommentFamilyC, planscan.MaskConfig{})
	if err != nil {
		return h
	}
	for _, m := range res.Matches {
		frag := string(res.Masked[m.From:m.To])
		switch m.ID {
		case goRulePackage:
			if h.name == "" {
				h.name = parseGoPackageName(frag)
			}
		case goRuleImportSingle, goRuleImportBlock:
			h.imports = append(h.imports, parseGoImportPaths(frag)...)
		}
	}
	return h
}

func scanGoHeader(src string, includeImports bool) goFileHeader {
	allowed := goPlanRules.Allowed(includeImports)
	session, err := planscan.OpenSession(goPlanRules, allowed)
	if err != nil {
		return goFileHeader{}
	}
	defer session.Close()
	return scanGoHeaderWithSession(session, []byte(src))
}

func goNamesFromHeaders(files []string, headers map[string]goFileHeader) []string {
	seen := map[string]struct{}{}
	var names []string
	for _, file := range files {
		if !strings.EqualFold(fileExt(file), ".go") {
			continue
		}
		name := headers[file].name
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		names = append(names, name)
	}
	sort.SliceStable(names, func(i, j int) bool {
		iTest := strings.HasSuffix(names[i], "_test")
		jTest := strings.HasSuffix(names[j], "_test")
		if iTest != jTest {
			return !iTest
		}
		return names[i] < names[j]
	})
	return names
}

func fileExt(p string) string {
	if i := strings.LastIndexByte(p, '.'); i >= 0 {
		return p[i:]
	}
	return ""
}

func decodeGoImportLiteral(raw string) string {
	if len(raw) >= 2 && raw[0] == '"' {
		if decoded, err := strconv.Unquote(raw); err == nil {
			return decoded
		}
		return raw[1 : len(raw)-1]
	}
	if len(raw) >= 2 && raw[0] == '`' && raw[len(raw)-1] == '`' {
		return raw[1 : len(raw)-1]
	}
	return raw
}

var (
	goImportLiteralRe    = regexp.MustCompile("(\"(?:\\\\.|[^\"\\\\\\r\\n])*\"|`[^`]*`)")
	goHeaderStopRe       = regexp.MustCompile(`(?m)^(?:func|type|var|const)\b`)
	goCompileUnitPlanner = planscan.NewPlanner(planscan.PlannerConfig{
		Name:       "go",
		Language:   ssaconfig.GO,
		Extensions: []string{".go"},
		Profile:    planscan.ProfileGo,
		Rules: []planscan.RuleSpec{
			{
				ID: goRulePackage, Role: planscan.RolePackage,
				Expr:      `(?m)^[ \t]*package[ \t]+[A-Za-z_][A-Za-z0-9_]*`,
				ExtractRe: goPackageParseRe,
				Normalize: func(name string) string {
					if name == "_" {
						return ""
					}
					return strings.TrimSpace(name)
				},
				LineOnly: true, LinePrefix: "package",
			},
			{
				ID: goRuleImportSingle, Role: planscan.RoleImport, EdgeKind: "import",
				Expr:      `(?m)^[ \t]*import[ \t]+(?:(?:\.|_|[A-Za-z_][A-Za-z0-9_]*)[ \t]+)?(?:"[^"\r\n]+"|` + "`[^`]+`" + `)`,
				ExtractRe: goImportLiteralRe, Normalize: decodeGoImportLiteral,
				DependencyOnly: true,
			},
			{
				ID: goRuleImportBlock, Role: planscan.RoleImport, EdgeKind: "import",
				Expr:      `(?ms)^[ \t]*import[ \t]*\([^)]*\)`,
				ExtractRe: goImportLiteralRe, ExtractAll: true, Normalize: decodeGoImportLiteral,
				DependencyOnly: true,
			},
		},
		PartitionMode: planscan.PartitionByDirectory,
		HeaderStopRe:  goHeaderStopRe,
		PostPartition: goPostPartition,
	})
)

func goNamesFromFacts(fs filesys_interface.FileSystem, files []string, facts map[string]*planscan.FileFacts) []string {
	seen := map[string]struct{}{}
	var names []string
	sorted := append([]string(nil), files...)
	sort.Strings(sorted)
	for _, file := range sorted {
		if !strings.EqualFold(fs.Ext(file), ".go") {
			continue
		}
		fact := facts[ssa.NormalizeUnitPath(fs, file)]
		if fact == nil || len(fact.CurrentPackages) == 0 {
			continue
		}
		name := fact.CurrentPackages[0]
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		names = append(names, name)
	}
	sort.SliceStable(names, func(i, j int) bool {
		iTest := strings.HasSuffix(names[i], "_test")
		jTest := strings.HasSuffix(names[j], "_test")
		if iTest != jTest {
			return !iTest
		}
		return names[i] < names[j]
	})
	return names
}

func goPostPartition(fs filesys_interface.FileSystem, units []*ssa.CompileUnit, facts map[string]*planscan.FileFacts) []*ssa.CompileUnit {
	fileKey := make(map[string]string)
	var allFiles []string
	for _, unit := range units {
		if unit == nil {
			continue
		}
		for _, file := range unit.Files {
			fileKey[file] = unit.Key
			allFiles = append(allFiles, file)
		}
	}
	sort.Strings(allFiles)
	byKey := make(map[string]*ssa.CompileUnit)
	order := make([]*ssa.CompileUnit, 0, len(units))
	add := func(key, unitPath, file string) {
		unit := byKey[key]
		if unit == nil {
			unit = &ssa.CompileUnit{Key: key, Path: unitPath, Language: ssaconfig.GO}
			byKey[key] = unit
			order = append(order, unit)
		}
		unit.Files = append(unit.Files, file)
		if info, err := fs.Stat(file); err == nil && info != nil {
			unit.Bytes += info.Size()
		}
	}
	for _, file := range allFiles {
		dir := ssa.UnitDir(fs, file)
		if strings.EqualFold(fs.Base(file), "go.mod") {
			add("resource:go.mod", dir, file)
			continue
		}
		key := fileKey[file]
		if key == "" {
			key = "dir:" + ssa.NormalizeUnitPath(fs, dir)
		}
		add(key, dir, file)
	}
	for _, unit := range order {
		if !strings.HasPrefix(unit.Key, "dir:") {
			continue
		}
		unit.DeclaredLibrary = true
		names := goNamesFromFacts(fs, unit.Files, facts)
		if len(names) == 1 {
			unit.LibraryName = names[0]
		} else if len(names) > 1 {
			unit.LibraryNames = names
		}
	}
	return order
}

func (s *SSABuilder) goResolveExtra(fs filesys_interface.FileSystem, units []*ssa.CompileUnit, facts map[string]*planscan.FileFacts, _ planscan.PlanIndex) []ssa.UnitRef {
	imports := make(map[string][]string)
	for _, unit := range units {
		if unit == nil {
			continue
		}
		for _, file := range unit.Files {
			if !strings.EqualFold(fs.Ext(file), ".go") {
				continue
			}
			paths := make([]string, 0)
			if fact := facts[ssa.NormalizeUnitPath(fs, file)]; fact != nil {
				for _, imp := range fact.Imports {
					if imp.Raw != "" {
						paths = append(paths, imp.Raw)
					}
				}
			}
			imports[file] = paths
		}
	}
	return s.compileUnitDependencies(fs, units, imports)
}

// PlanCompileUnits groups Go files by import path. IncludeDependencies=false
// reads only package clauses and skips go.mod contents. IncludeDependencies=true
// reads each file's import header once and resolves the dependency graph.
func (s *SSABuilder) PlanCompileUnits(fs filesys_interface.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	return goCompileUnitPlanner.PlanWithHooks(fs, files, opts, planscan.PlanHooks{ResolveExtra: s.goResolveExtra})
}

func partitionGoUnits(fs filesys_interface.FileSystem, files []string, imports map[string][]string) []*ssa.CompileUnit {
	sort.Strings(files)
	units := make(map[string]*ssa.CompileUnit)
	order := make([]*ssa.CompileUnit, 0)
	add := func(key, unitPath, file string) {
		if key == "" {
			key = "unit:" + ssa.NormalizeUnitPath(fs, unitPath)
		}
		unit := units[key]
		if unit == nil {
			unit = &ssa.CompileUnit{Key: key, Path: unitPath, Language: ssaconfig.GO}
			units[key] = unit
			order = append(order, unit)
		}
		unit.Files = append(unit.Files, file)
		if info, err := fs.Stat(file); err == nil && info != nil {
			unit.Bytes += info.Size()
		}
	}
	for _, file := range files {
		unitPath := ssa.UnitDir(fs, file)
		key := "dir:" + ssa.NormalizeUnitPath(fs, unitPath)
		if strings.EqualFold(fs.Base(file), "go.mod") {
			key = "resource:go.mod"
			unitPath = ssa.UnitDir(fs, file)
		}
		add(key, unitPath, file)
	}
	for _, unit := range order {
		sort.Strings(unit.Files)
		if strings.HasPrefix(unit.Key, "dir:") {
			unit.DeclaredLibrary = true
			names := readGoUnitHeaders(fs, unit.Files, imports)
			if len(names) == 1 {
				unit.LibraryName = names[0]
			} else if len(names) > 1 {
				unit.LibraryNames = names
			}
		}
	}
	return order
}

func goUnitPackageName(fs filesys_interface.FileSystem, files []string) string {
	names := goUnitPackageNames(fs, files)
	if len(names) == 1 {
		return names[0]
	}
	return ""
}

// goUnitPackageNames returns every distinct non-empty package clause in the
// directory. Non-test names sort before "*_test" so the implementation library
// is built before the external test package that imports it.
func goUnitPackageNames(fs filesys_interface.FileSystem, files []string) []string {
	return readGoUnitHeaders(fs, files, nil)
}

func readGoUnitHeaders(fs filesys_interface.FileSystem, files []string, imports map[string][]string) []string {
	headers := make(map[string]goFileHeader)
	session, err := planscan.OpenSession(goPlanRules, goPlanRules.Allowed(imports != nil))
	if err == nil {
		for _, file := range files {
			if !strings.EqualFold(fs.Ext(file), ".go") {
				continue
			}
			headers[file] = scanGoHeaderWithSession(session, []byte(ssa.ReadUnitSource(fs, file)))
		}
		session.Close()
	}
	for _, file := range files {
		if imports != nil && strings.EqualFold(fs.Ext(file), ".go") {
			if header, ok := headers[file]; ok {
				imports[file] = append([]string(nil), header.imports...)
			} else {
				imports[file] = nil
			}
		}
	}
	return goNamesFromHeaders(files, headers)
}

func readGoHeader(fs filesys_interface.FileSystem, file string, imports bool) (string, []string) {
	header := scanGoHeader(ssa.ReadUnitSource(fs, file), imports)
	return header.name, header.imports
}

func (s *SSABuilder) compileUnitDependencies(fs filesys_interface.FileSystem, units []*ssa.CompileUnit, imports map[string][]string) []ssa.UnitRef {
	lookup, exact := s.goImportPathIndex(fs, units)
	s.indexPackages(units)
	// A module's last path component (e.g. v2) need not be its package
	// name. Import aliases affect spelling at the use site, never ownership.
	names := make(map[string]string, len(units))
	for _, u := range units {
		if u == nil {
			continue
		}
		if u.LibraryName != "" {
			names[u.Key] = u.LibraryName
		} else if len(u.LibraryNames) > 0 {
			names[u.Key] = u.LibraryNames[0]
		}
	}
	s.importedNames = make(map[string]string, len(exact))
	for path, key := range exact {
		if name := names[key]; name != "" {
			s.importedNames[path] = sourcePackageName(name)
		}
	}
	var edges []ssa.UnitRef
	for _, unit := range units {
		if unit == nil {
			continue
		}
		for _, file := range unit.Files {
			if !strings.EqualFold(fs.Ext(file), ".go") {
				continue
			}
			paths, ok := imports[file]
			if !ok {
				_, paths = readGoHeader(fs, file, true)
			}
			for _, raw := range paths {
				if to := lookup(unit.Path, raw); to != "" && to != unit.Key {
					if name := names[to]; sourcePackageName(name) != name {
						s.unitPackages[unit.Key].addImport(raw, name)
					}
					edges = append(edges, ssa.UnitRef{From: unit.Key, To: to, Kind: "import", Raw: raw})
				}
			}
		}
	}
	return ssa.DedupeUnitRefs(edges)
}

func (s *SSABuilder) goImportPathIndex(fs filesys_interface.FileSystem, units []*ssa.CompileUnit) (func(string, string) string, map[string]string) {
	roots := make(map[string]string)
	names := make(map[string]bool)
	for _, u := range units {
		if u == nil {
			continue
		}
		for _, file := range u.Files {
			if ssa.UnitBase(fs, file) != "go.mod" {
				continue
			}
			dir := ssa.CleanUnitPath(fs, ssa.UnitDir(fs, file))
			src := ssa.ReadUnitSource(fs, file)
			if ver := parseGoModVersion(src); ver != "" {
				s.recordGoModVersion(dir, ver)
			}
			name := modfile.ModulePath([]byte(src))
			roots[dir] = name
			if name != "" {
				names[name] = true
			}
		}
	}
	byModule, loose := ssa.NewUniqueStringIndex(), ssa.NewUniqueStringIndex()
	vendored := make(map[string]map[string]string)
	var rootName, rootKey string
	packages := ssa.NewUniqueStringIndex()
	for _, u := range units {
		if u == nil || strings.HasPrefix(u.Key, "resource:") {
			continue
		}
		dir := ssa.CleanUnitPath(fs, u.Path)
		// A vendored import omits the path through "vendor". Keep this
		// mapping local to its parent. It cannot participate in the global
		// suffix index, even when it is the only package with this name.
		full := "/" + dir
		if i := strings.LastIndex(full, "/vendor/"); i >= 0 {
			scope := strings.TrimPrefix(full[:i], "/")
			if scope == "" {
				scope = "."
			}
			name := full[i+len("/vendor/"):]
			if vendored[name] == nil {
				vendored[name] = make(map[string]string)
			}
			vendored[name][scope] = u.Key
			continue
		}
		// A checkout can start at a package directory without a module file.
		// The root then has no path suffix. Match its unique package clause as
		// a last resort for scheduling only, just as an unresolved selector
		// can bind the local library by its declared name.
		name := u.LibraryName
		if name == "" && len(u.LibraryNames) > 0 {
			name = u.LibraryNames[0]
		}
		if name != "" {
			name = sourcePackageName(name)
			packages.Add(name, u.Key)
			if _, declared := roots[dir]; dir == "." && !declared && name != "main" {
				rootName, rootKey = name, u.Key
			}
		}
		loose.Add(dir, u.Key)
		loose.Add(ssa.UnitBase(fs, dir), u.Key)
		// Only the closest go.mod owns this directory, even at the root.
		for parent := dir; ; parent = path.Dir(parent) {
			if name, found := roots[parent]; found {
				if name != "" {
					rel, _ := ssa.RelativeUnitPath(parent, dir)
					byModule.Add(path.Join(name, rel), u.Key)
					loose.Add(rel, u.Key)
				}
				break
			}
			if parent == "." || parent == "/" || parent == "" {
				break
			}
		}
	}
	if rootName != "" && packages.Values()[rootName] == rootKey {
		loose.Add(rootName, rootKey)
	}
	modules, aliases := byModule.Values(), loose.Values()
	return func(from, raw string) string {
		if key := modules[raw]; key != "" {
			return key
		}
		// Inside a declared module a missing path must not fall through to
		// a nested module or another package with the same last component.
		for prefix := raw; prefix != ""; {
			if names[prefix] {
				return ""
			}
			i := strings.LastIndexByte(prefix, '/')
			if i < 0 {
				break
			}
			prefix = prefix[:i]
		}
		// In a source tree without module metadata, search the importer's
		// ancestors first. A basename can be shared by unrelated packages.
		if candidates := vendored[raw]; len(candidates) > 0 {
			for dir := ssa.CleanUnitPath(fs, from); ; dir = path.Dir(dir) {
				if key := candidates[dir]; key != "" {
					return key
				}
				if dir == "." || dir == "/" {
					break
				}
			}
		}
		// Source roots without matching module metadata may use aliases.
		for raw != "" {
			if key := aliases[raw]; key != "" {
				return key
			}
			_, raw, _ = strings.Cut(raw, "/")
		}
		return ""
	}, modules
}

// Package clauses name identifiers in source. Two directories can declare
// the same identifier. A project library also needs its directory identity
// for import binding, lazy body ownership and package storage.
type unitPackages struct {
	declared map[string]string
	imports  map[string]string
}

func sourcePackageName(name string) string {
	id, _, _ := strings.Cut(name, "@")
	return id
}

// Preserve the public name when it already identifies one library.
// The separator cannot occur in a Go identifier. Strip it first so that
// planning a second time on the same unit objects is idempotent.
func (s *SSABuilder) indexPackages(units []*ssa.CompileUnit) {
	counts := make(map[string]int)
	for _, u := range units {
		if u == nil {
			continue
		}
		if u.LibraryName != "" {
			counts[sourcePackageName(u.LibraryName)]++
		}
		for _, n := range u.LibraryNames {
			counts[sourcePackageName(n)]++
		}
	}
	s.unitPackages = make(map[string]*unitPackages)
	for _, u := range units {
		if u == nil {
			continue
		}
		naming := &unitPackages{}
		qualify := func(original string) string {
			name := sourcePackageName(original)
			if name == "" || counts[name] <= 1 {
				return name
			}
			if naming.declared == nil {
				naming.declared = make(map[string]string)
			}
			id := name + "@" + u.Key
			naming.declared[name] = id
			return id
		}
		u.LibraryName = qualify(u.LibraryName)
		for i, name := range u.LibraryNames {
			u.LibraryNames[i] = qualify(name)
		}
		s.unitPackages[u.Key] = naming
	}
}

func (n *unitPackages) addImport(path, name string) {
	if n == nil || name == "" {
		return
	}
	if n.imports == nil {
		n.imports = make(map[string]string)
	}
	n.imports[path] = name
}

func (b *astbuilder) importLibrary(path string) string {
	if b.packages != nil {
		if id := b.packages.imports[path]; id != "" {
			return id
		}
	}
	return b.importedNames[path]
}
