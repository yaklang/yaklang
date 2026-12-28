package python2ssa

import (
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

// PlanCompileUnits partitions files by directory. IncludeDependencies=false
// skips the import scan entirely; true scans each .py file once by regex.
func (*SSABuilder) PlanCompileUnits(fs filesys_interface.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	units := ssa.DefaultPartitionCompileUnits(ssaconfig.PYTHON, fs, files)
	if !opts.IncludeDependencies {
		return units, nil
	}
	session, err := planscan.OpenSession(pyPlanRules, pyPlanRules.Allowed(true))
	if err != nil {
		return units, nil
	}
	defer session.Close()
	return units, pythonUnitDependenciesWithSession(session, fs, units)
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

// unescapePyString applies the escapes that appear in module names in practice.
func unescapePyString(raw string) string {
	out := strings.Builder{}
	out.Grow(len(raw))
	for i := 0; i < len(raw); i++ {
		if raw[i] == '\\' && i+1 < len(raw) {
			switch raw[i+1] {
			case '\\':
				out.WriteByte('\\')
			case '"':
				out.WriteByte('"')
			case '\'':
				out.WriteByte('\'')
			case 'n':
				out.WriteByte('\n')
			case 't':
				out.WriteByte('\t')
			default:
				// Unknown escape: keep both characters verbatim.
				out.WriteByte(raw[i])
				out.WriteByte(raw[i+1])
			}
			i++
			continue
		}
		out.WriteByte(raw[i])
	}
	return out.String()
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

// splitPyImportNames parses the tail of a plain `import` statement
// ("a, b, c" or "a as b, c as d", possibly with a trailing comment) into the
// list of imported module names, dropping aliases and anything that is not a
// valid dotted module name (e.g. stray parens from `import (a, b)`).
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

func pyValidModuleName(s string) bool {
	if s == "" {
		return false
	}
	first := s[0]
	if !(first == '_' || first >= 'a' && first <= 'z' || first >= 'A' && first <= 'Z') {
		return false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if c == '_' || c == '.' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			continue
		}
		return false
	}
	return true
}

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

func parsePyLiteralAt(s string, i int) (string, int, bool) {
	if i >= len(s) || (s[i] != '\'' && s[i] != '"') {
		return "", i, false
	}
	if strings.HasPrefix(s[i:], string([]byte{s[i], s[i], s[i]})) {
		return "", i, false
	}
	quote := s[i]
	i++
	start := i
	for i < len(s) {
		if s[i] == '\\' {
			i += 2
			continue
		}
		if s[i] == quote {
			return unescapePyString(s[start:i]), i + 1, true
		}
		if s[i] == '\n' {
			return "", start, false
		}
		i++
	}
	return "", start, false
}

func pyDynamicArgSnippet(frag string) (string, bool) {
	open := strings.IndexByte(frag, '(')
	if open < 0 {
		return "", false
	}
	rest := strings.TrimLeft(frag[open+1:], " \t")
	first, end, ok := parsePyLiteralAt(rest, 0)
	if !ok || first == "" {
		return "", false
	}
	rest = strings.TrimLeft(rest[end:], " \t")
	if rest != "" && rest[0] != ',' {
		return "", false
	}
	return first, true
}

func pyDynamicPkgSnippet(frag string) string {
	open := strings.IndexByte(frag, '(')
	if open < 0 {
		return ""
	}
	rest := frag[open+1:]
	for i := 0; i < len(rest); {
		if strings.HasPrefix(rest[i:], "package") {
			beforeOK := i == 0 || !(rest[i-1] == '_' || rest[i-1] >= 'a' && rest[i-1] <= 'z' || rest[i-1] >= 'A' && rest[i-1] <= 'Z' || rest[i-1] >= '0' && rest[i-1] <= '9')
			after := i + len("package")
			afterOK := after >= len(rest) || !(rest[after] == '_' || rest[after] >= 'a' && rest[after] <= 'z' || rest[after] >= 'A' && rest[after] <= 'Z' || rest[after] >= '0' && rest[after] <= '9')
			if beforeOK && afterOK {
				j := after
				for j < len(rest) && (rest[j] == ' ' || rest[j] == '\t') {
					j++
				}
				if j < len(rest) && rest[j] == '=' {
					j++
					for j < len(rest) && (rest[j] == ' ' || rest[j] == '\t') {
						j++
					}
					if pkg, _, ok := parsePyLiteralAt(rest, j); ok {
						return pkg
					}
				}
			}
		}
		i++
	}
	return ""
}

func pyDynamicReceiverOK(masked []byte, offset int) bool {
	if offset < 0 || offset > len(masked) {
		return false
	}
	i := offset - 1
	for i >= 0 && (masked[i] == ' ' || masked[i] == '\t' || masked[i] == '\r' || masked[i] == '\n') {
		i--
	}
	if i < 0 {
		return true
	}
	c := masked[i]
	if c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c >= 0x80 {
		// Part of a larger identifier, not a standalone callee.
		return false
	}
	if c != '.' {
		return true
	}
	j := i - 1
	for j >= 0 && (masked[j] == ' ' || masked[j] == '\t' || masked[j] == '\r' || masked[j] == '\n') {
		j--
	}
	if j < 0 || !(masked[j] == '_' || masked[j] >= 'a' && masked[j] <= 'z' || masked[j] >= 'A' && masked[j] <= 'Z') {
		return false
	}
	end := j + 1
	for j >= 0 && (masked[j] == '_' || masked[j] >= 'a' && masked[j] <= 'z' || masked[j] >= 'A' && masked[j] <= 'Z' || masked[j] >= '0' && masked[j] <= '9') {
		j--
	}
	receiver := string(masked[j+1 : end])
	if receiver != "importlib" {
		return false
	}
	k := j
	for k >= 0 && (masked[k] == ' ' || masked[k] == '\t' || masked[k] == '\r' || masked[k] == '\n') {
		k--
	}
	return k < 0 || masked[k] != '.'
}

func scanPyImportEdgesWithSession(session *planscan.Session, src []byte) []pyImportEdge {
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
	masked, matches, err := session.ScanSource(src, planscan.CommentFamilyHash, planscan.MaskConfig{})
	if err != nil {
		return edges
	}
	for _, m := range matches {
		frag := string(planscan.MaskedSlice(masked, m))
		switch m.ID {
		case pyRuleFrom:
			frag = strings.TrimLeft(frag, " \t;")
			if !strings.HasPrefix(frag, "from") {
				continue
			}
			keyword := strings.LastIndex(frag, "import")
			if keyword < 0 {
				continue
			}
			target := strings.TrimSpace(strings.TrimSpace(strings.TrimPrefix(frag[:keyword], "from")))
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
			frag = strings.TrimLeft(frag, " \t;")
			if !strings.HasPrefix(frag, "import") {
				continue
			}
			tail := strings.TrimSpace(strings.TrimPrefix(frag, "import"))
			for _, mod := range splitPyImportNames(tail) {
				add(pyImportEdge{kind: pyImportAbsolute, module: mod})
			}
		case pyRuleDynamic:
			if !pyDynamicReceiverOK(masked, m.From) {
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
