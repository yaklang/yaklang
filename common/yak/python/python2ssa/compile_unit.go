package python2ssa

import (
	"regexp"
	"strings"

	"github.com/yaklang/minirehs"
	"github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// CompileCapabilities reports Python's scheduler policy: directory units build
// and pre-handle in parallel with a complete static import graph.
func (*SSABuilder) CompileCapabilities() ssa.CompileCapabilities {
	return ssa.CompileCapabilities{
		DependencyGraphComplete:  true,
		ConcurrentUnitBuild:      true,
		ConcurrentUnitPreHandler: true,
	}
}

type pyPlannerExtra struct {
	Imports []pyImportEdge
}

var pyCompileUnitPlanner = planscan.NewPlanner(planscan.PlannerConfig{
	Name:          "python",
	Language:      ssaconfig.PYTHON,
	Extensions:    []string{".py"},
	Profile:       planscan.ProfilePython,
	NeedFullCode:  true,
	PartitionMode: planscan.PartitionByDirectory,
	Rules: []planscan.RuleSpec{
		{ID: pyRuleFrom, Role: planscan.RoleCustom, Expr: `(?m)(?:^|;)[ \t]*from[ \t]+[^;\r\n#]+import\b`, DependencyOnly: true},
		{ID: pyRuleImport, Role: planscan.RoleCustom, Expr: `(?m)(?:^|;)[ \t]*import[ \t]+[^;\r\n#]+`, DependencyOnly: true},
		{ID: pyRuleDynamic, Role: planscan.RoleCustom, Expr: `(?:__import__|import_module)[ \t]*\([^)\r\n]+`, DependencyOnly: true},
	},
})

func pyExtractCustom(_ string, res planscan.ScanResult, facts *planscan.FileFacts) {
	edges := scanPyImportEdgesFromResult(res)
	facts.Extra = &pyPlannerExtra{Imports: edges}
}

func pyResolveExtra(fs filesys_interface.FileSystem, units []*ssa.CompileUnit, facts map[string]*planscan.FileFacts, _ planscan.PlanIndex) []ssa.UnitRef {
	pathToKey := pythonImportPathIndex(fs, units)
	var edges []ssa.UnitRef
	addEdge := func(from, to, raw string) {
		if to == "" || to == from {
			return
		}
		edges = append(edges, ssa.UnitRef{From: from, To: to, Kind: "import", Raw: raw})
	}
	for _, unit := range units {
		if unit == nil {
			continue
		}
		for _, file := range unit.Files {
			if !strings.EqualFold(fs.Ext(file), ".py") {
				continue
			}
			fact := facts[ssa.NormalizeUnitPath(fs, file)]
			if fact == nil {
				continue
			}
			extra, _ := fact.Extra.(*pyPlannerExtra)
			if extra == nil {
				continue
			}
			for _, imp := range extra.Imports {
				switch imp.kind {
				case pyImportRelative:
					if to := resolvePyRelativeImport(fs, pathToKey, file, imp.dots, imp.module); to != "" {
						addEdge(unit.Key, to, strings.TrimSpace(imp.dots+imp.module))
					}
				case pyImportDynamic:
					if to := resolvePyDynamicImport(fs, pathToKey, file, imp.module, imp.pkg); to != "" {
						addEdge(unit.Key, to, imp.module)
					}
				default:
					addEdge(unit.Key, ssa.ResolvePathImport(pathToKey, strings.ReplaceAll(imp.module, ".", "/")), imp.module)
				}
			}
		}
	}
	return edges
}

// PlanCompileUnits partitions files by directory. IncludeDependencies=false
// skips the import scan entirely; true scans each .py file once by regex.
func (*SSABuilder) PlanCompileUnits(fs filesys_interface.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	return pyCompileUnitPlanner.PlanWithHooks(fs, files, opts, planscan.PlanHooks{
		ExtractCustom: pyExtractCustom,
		ResolveExtra:  pyResolveExtra,
	})
}

func pythonUnitDependencies(fs filesys_interface.FileSystem, units []*ssa.CompileUnit) []ssa.UnitRef {
	session, err := planscan.OpenSession(pyPlanRules, pyPlanRules.Allowed(true))
	if err != nil {
		return nil
	}
	defer session.Close()
	return pythonUnitDependenciesWithSession(session, fs, units)
}

func pythonUnitDependenciesWithSession(session *planscan.Session, fs filesys_interface.FileSystem, units []*ssa.CompileUnit) []ssa.UnitRef {
	pathToKey := pythonImportPathIndex(fs, units)
	var edges []ssa.UnitRef
	addEdge := func(from, to, raw string) {
		if to == "" || to == from {
			return
		}
		edges = append(edges, ssa.UnitRef{From: from, To: to, Kind: "import", Raw: raw})
	}
	for _, unit := range units {
		for _, file := range unit.Files {
			if !strings.EqualFold(fs.Ext(file), ".py") {
				continue
			}
			src := ssa.ReadUnitSource(fs, file)
			imports := scanPyImportEdgesWithSession(session, []byte(src))
			for _, imp := range imports {
				switch imp.kind {
				case pyImportRelative:
					if to := resolvePyRelativeImport(fs, pathToKey, file, imp.dots, imp.module); to != "" {
						addEdge(unit.Key, to, strings.TrimSpace(imp.dots+imp.module))
					}
				case pyImportDynamic:
					if to := resolvePyDynamicImport(fs, pathToKey, file, imp.module, imp.pkg); to != "" {
						addEdge(unit.Key, to, imp.module)
					}
				default:
					// Absolute import: the dependency is on the module itself.
					addEdge(unit.Key, ssa.ResolvePathImport(pathToKey, strings.ReplaceAll(imp.module, ".", "/")), imp.module)
				}
			}
		}
	}
	return ssa.DedupeUnitRefs(edges)
}

// pyImportKind classifies a collected import edge.
type pyImportKind int

const (
	pyImportAbsolute pyImportKind = iota
	pyImportRelative
	pyImportDynamic
)

// pyImportEdge is one import collected from a source file.
//
//   - Absolute ("import a.b" / "from a.b import c"): module = "a.b".
//   - Relative ("from ..pkg import x"): dots = "..", module = "pkg".
//   - Dynamic (importlib.import_module(".b", package="p")):
//     module = ".b", pkg = "p"; a leading-dot module keeps the dots inside
//     module (resolvePyDynamicImport splits them).
type pyImportEdge struct {
	kind   pyImportKind
	dots   string
	module string
	pkg    string
}

var pyUnescapeReplacer = strings.NewReplacer(
	`\\`, `\`,
	`\"`, `"`,
	`\'`, `'`,
	`\n`, "\n",
	`\t`, "\t",
)

// unescapePyString applies the escapes that appear in module names in practice.
func unescapePyString(raw string) string {
	return pyUnescapeReplacer.Replace(raw)
}

// String renders the import kind for the dedupe key.
func (k pyImportKind) String() string {
	switch k {
	case pyImportRelative:
		return "relative"
	case pyImportDynamic:
		return "dynamic"
	default:
		return "absolute"
	}
}

func pythonImportPathIndex(fs filesys_interface.FileSystem, units []*ssa.CompileUnit) map[string]string {
	index := ssa.NewUniqueStringIndex()
	for _, unit := range units {
		if unit == nil {
			continue
		}
		unitPath := ssa.CleanUnitPath(fs, unit.Path)
		if unitPath != "" && unitPath != "." {
			index.Add(unitPath, unit.Key)
		}
		for _, file := range unit.Files {
			if !strings.EqualFold(fs.Ext(file), ".py") {
				continue
			}
			normalized := ssa.NormalizeUnitPath(fs, file)
			stem := strings.TrimSuffix(normalized, fs.Ext(normalized))
			if stem == "" {
				continue
			}
			index.Add(stem, unit.Key)
			if base := ssa.UnitBase(fs, stem); base != "" && base != "." && base != "__init__" {
				index.Add(base, unit.Key)
			}
		}
	}
	return index.Values()
}

// resolvePyRelativeImport resolves a relative import ("from <dots><module> import ...")
// to a unit key. dots is one or more "." characters: each dot ascends one
// directory level from the importing file's package; the first dot refers to
// the file's own package (its directory), two dots the parent, and so on.
// module is the optional dotted suffix after the dots.
func resolvePyRelativeImport(
	fs filesys_interface.FileSystem,
	pathToKey map[string]string,
	importerFile string,
	dots, module string,
) string {
	dotCount := strings.Count(dots, ".")
	if dotCount <= 0 {
		return ""
	}
	// The importing file's package directory is the base for the first dot.
	dir := ssa.UnitDir(fs, importerFile)
	for i := 1; i < dotCount; i++ {
		dir = ssa.CleanUnitPath(fs, dir+"/..")
	}
	base := dir
	if module != "" {
		base = ssa.CleanUnitPath(fs, fs.Join(dir, strings.ReplaceAll(module, ".", "/")))
	}
	// Candidate forms, most specific first: the module file itself, then its
	// package directory (from .pkg import x -> pkg/__init__.py).
	if key := ssa.ResolvePathImport(pathToKey, base); key != "" {
		return key
	}
	return ssa.ResolvePathImport(pathToKey, ssa.UnitDir(fs, base))
}

// resolvePyDynamicImport resolves a literal dynamic import. Absolute module
// names go through the plain path index. A leading dot (relative dynamic import,
// e.g. importlib.import_module(".b", package="pkg")) resolves against the
// package= argument when present, otherwise against the importer's directory.
func resolvePyDynamicImport(
	fs filesys_interface.FileSystem,
	pathToKey map[string]string,
	importerFile string,
	mod, pkg string,
) string {
	mod = strings.TrimSpace(mod)
	if mod == "" {
		return ""
	}
	if !strings.HasPrefix(mod, ".") {
		return ssa.ResolvePathImport(pathToKey, strings.ReplaceAll(mod, ".", "/"))
	}
	// Split the leading dots from the module suffix. A module of only dots
	// (import_module(".") / import_module("..")) has no suffix; IndexFunc
	// returns -1 for that input and slicing with it panics.
	cut := strings.IndexFunc(mod, func(r rune) bool { return r != '.' })
	dots, suffix := mod, ""
	if cut > 0 {
		dots, suffix = mod[:cut], mod[cut:]
	}
	base := ""
	if pkg != "" {
		// package= anchors the resolution: one dot = pkg, two = pkg's parent, ...
		base = strings.ReplaceAll(strings.Trim(pkg, "/"), ".", "/")
		up := strings.Count(dots, ".") - 1
		for i := 0; i < up; i++ {
			base = ssa.CleanUnitPath(fs, base+"/..")
		}
	} else {
		dir := ssa.UnitDir(fs, importerFile)
		up := strings.Count(dots, ".") - 1
		for i := 0; i < up; i++ {
			dir = ssa.CleanUnitPath(fs, dir+"/..")
		}
		base = dir
	}
	if suffix != "" {
		base = ssa.CleanUnitPath(fs, fs.Join(base, strings.ReplaceAll(suffix, ".", "/")))
	}
	if key := ssa.ResolvePathImport(pathToKey, base); key != "" {
		return key
	}
	return ssa.ResolvePathImport(pathToKey, ssa.UnitDir(fs, base))
}

// splitPyImportNames parses the tail of a plain `import` statement into the
// list of imported module names, dropping aliases and invalid names.
func splitPyImportNames(s string) []string {
	var names []string
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if fields := strings.Fields(part); len(fields) >= 2 && fields[1] == "as" {
			part = fields[0]
		} else if len(fields) == 1 {
			part = fields[0]
		}
		if part == "" || !pyValidModuleName(part) {
			continue
		}
		names = append(names, part)
	}
	return names
}

var (
	pyModuleNameRe        = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.]*$`)
	pyLiteralRe           = regexp.MustCompile(`^(?:"((?:\\.|[^"\\\r\n])*)"|'((?:\\.|[^'\\\r\n])*)')`)
	pyDynamicArgRe        = regexp.MustCompile(`^[^(]*\(\s*("(?:\\.|[^"\\\r\n])*"|'(?:\\.|[^'\\\r\n])*')`)
	pyDynamicPkgRe        = regexp.MustCompile(`\bpackage\s*=\s*("(?:\\.|[^"\\\r\n])*"|'(?:\\.|[^'\\\r\n])*')`)
	pyFromTargetRe        = regexp.MustCompile(`(?m)(?:^|;)\s*from\s+([^\s;]+)\s+import\b`)
	pyImportTailRe        = regexp.MustCompile(`(?m)(?:^|;)\s*import\s+([^;\r\n#]+)`)
	pyDynamicReceiverTail = regexp.MustCompile(`[A-Za-z0-9_\x80-\xff]$`)
	pyImportlibReceiver   = regexp.MustCompile(`(?:^|[^A-Za-z0-9_.\x80-\xff])importlib\s*\.\s*$`)
)

const (
	pyRuleFrom minirehs.PatternID = iota
	pyRuleImport
	pyRuleDynamic
)

var pyPlanRules = planscan.MustRuleSet("python",
	planscan.Rule{
		ID:   pyRuleFrom,
		Expr: `(?m)(?:^|;)[ \t]*from[ \t]+[^;\r\n#]+import\b`,
	},
	planscan.Rule{
		ID:   pyRuleImport,
		Expr: `(?m)(?:^|;)[ \t]*import[ \t]+[^;\r\n#]+`,
	},
	planscan.Rule{
		ID:   pyRuleDynamic,
		Expr: `(?:__import__|import_module)[ \t]*\([^)\r\n]+`,
	},
)

func pyValidModuleName(s string) bool {
	return pyModuleNameRe.MatchString(s)
}

func parsePyLiteralAt(s string, i int) (string, int, bool) {
	if i >= len(s) || strings.HasPrefix(s[i:], "\"\"\"") || strings.HasPrefix(s[i:], "'''") {
		return "", i, false
	}
	loc := pyLiteralRe.FindStringSubmatchIndex(s[i:])
	if loc == nil {
		return "", i, false
	}
	start, end := -1, -1
	for group := 1; group <= 2; group++ {
		if 2*group+1 < len(loc) && loc[2*group] >= 0 {
			start, end = loc[2*group], loc[2*group+1]
			break
		}
	}
	if start < 0 {
		return "", i, false
	}
	raw := s[i+start : i+end]
	return unescapePyString(raw), i + loc[1], true
}

func pyDynamicArgSnippet(frag string) (string, bool) {
	loc := pyDynamicArgRe.FindStringSubmatchIndex(frag)
	if loc == nil {
		return "", false
	}
	raw := frag[loc[2]:loc[3]]
	value, _, ok := parsePyLiteralAt(raw, 0)
	if !ok || value == "" {
		return "", false
	}
	rest := strings.TrimLeft(frag[loc[1]:], " \t")
	if rest != "" && rest[0] != ',' {
		return "", false
	}
	return value, true
}

func pyDynamicPkgSnippet(frag string) string {
	match := pyDynamicPkgRe.FindStringSubmatch(frag)
	if match == nil {
		return ""
	}
	value, _, ok := parsePyLiteralAt(match[1], 0)
	if !ok {
		return ""
	}
	return value
}

func pyDynamicReceiverOK(masked []byte, offset int) bool {
	if offset < 0 || offset > len(masked) {
		return false
	}
	prefix := strings.TrimRight(string(masked[:offset]), " \t\r\n")
	if prefix == "" {
		return true
	}
	if pyDynamicReceiverTail.MatchString(prefix) {
		return false
	}
	if !strings.HasSuffix(prefix, ".") {
		return true
	}
	return pyImportlibReceiver.MatchString(prefix)
}

func scanPyImportEdgesWithSession(session *planscan.Session, src []byte) []pyImportEdge {
	res, err := session.ScanSource(src, planscan.CommentFamilyHash, planscan.MaskConfig{})
	if err != nil {
		return nil
	}
	return scanPyImportEdgesFromResult(res)
}

func scanPyImportEdgesFromResult(res planscan.ScanResult) []pyImportEdge {
	var edges []pyImportEdge
	seen := make(map[string]bool)
	add := func(edge pyImportEdge) {
		key := edge.kind.String() + "\x00" + edge.dots + "\x00" + edge.module + "\x00" + edge.pkg
		if seen[key] {
			return
		}
		seen[key] = true
		edges = append(edges, edge)
	}
	for _, m := range res.Matches {
		frag := string(res.Masked[m.From:m.To])
		switch m.ID {
		case pyRuleFrom:
			match := pyFromTargetRe.FindStringSubmatch(frag)
			if match == nil {
				continue
			}
			target := strings.TrimSpace(match[1])
			if target == "" {
				continue
			}
			if strings.HasPrefix(target, ".") {
				dots := strings.TrimLeft(target, ".")
				add(pyImportEdge{
					kind:   pyImportRelative,
					dots:   target[:len(target)-len(dots)],
					module: dots,
				})
			} else if pyValidModuleName(target) {
				add(pyImportEdge{kind: pyImportAbsolute, module: target})
			}
		case pyRuleImport:
			match := pyImportTailRe.FindStringSubmatch(frag)
			if match == nil {
				continue
			}
			for _, mod := range splitPyImportNames(match[1]) {
				add(pyImportEdge{kind: pyImportAbsolute, module: mod})
			}
		case pyRuleDynamic:
			if !pyDynamicReceiverOK(res.Masked, m.From) {
				continue
			}
			mod, ok := pyDynamicArgSnippet(frag)
			if !ok || mod == "" {
				continue
			}
			pkg := pyDynamicPkgSnippet(frag)
			add(pyImportEdge{kind: pyImportDynamic, module: mod, pkg: pkg})
		}
	}
	return edges
}

func scanPyImportEdges(src string) []pyImportEdge {
	session, err := planscan.OpenSession(pyPlanRules, pyPlanRules.Allowed(true))
	if err != nil {
		return nil
	}
	defer session.Close()
	return scanPyImportEdgesWithSession(session, []byte(src))
}
