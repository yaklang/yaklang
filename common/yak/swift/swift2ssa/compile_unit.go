package swift2ssa

import (
	"sort"
	"strings"

	"github.com/yaklang/minirehs"
	"github.com/yaklang/yaklang/common/utils/filesys"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

const swiftRuleImport minirehs.PatternID = 0

var swiftPlanRules = planscan.MustRuleSet("swift",
	planscan.Rule{
		ID: swiftRuleImport,
		Expr: `(?m)^[ \t]*(?:@[A-Za-z_][A-Za-z0-9_]*(?:\([^)\r\n]*\))?[ \t]+)*` +
			`(?:(?:public|internal|package|fileprivate|private)[ \t]+)?` +
			`import\b[ \t]+(?:(?:typealias|struct|class|enum|protocol|let|var|func|actor)[ \t]+)?` +
			`[A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_][A-Za-z0-9_]*)*`,
		DependencyOnly: true,
	},
)

func swiftPlanImport(module string) string {
	s := strings.TrimSpace(module)
	if s == "" {
		return ""
	}
	// Drop leading attributes and access modifiers before the import keyword.
	s = stripSwiftImportPrefix(s)
	if s == "" {
		return ""
	}
	s = strings.TrimLeft(s, " \t\r\n")
	kindEnd := 0
	for kindEnd < len(s) && (s[kindEnd] >= 'a' && s[kindEnd] <= 'z') {
		kindEnd++
	}
	if kindEnd > 0 && kindEnd < len(s) && (s[kindEnd] == ' ' || s[kindEnd] == '\t') {
		kind := s[:kindEnd]
		switch kind {
		case "typealias", "struct", "class", "enum", "protocol", "let", "var", "func", "actor":
			s = strings.TrimLeft(s[kindEnd:], " \t\r\n")
		}
	}
	end := 0
	for end < len(s) {
		c := s[end]
		if c == '.' || isSwiftImportIdentStart(c) || c >= '0' && c <= '9' {
			end++
			continue
		}
		break
	}
	if end == 0 || !isSwiftImportIdentStart(s[0]) {
		return ""
	}
	return strings.TrimRight(s[:end], ".")
}

func stripSwiftImportPrefix(s string) string {
	// The regex emits a snippet beginning with optional attributes/modifiers.
	// Find the standalone import keyword outside attribute parentheses.
	depth := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '"' {
			i++
			for i < len(s) {
				if s[i] == '\\' {
					i += 2
					continue
				}
				if s[i] == '"' {
					break
				}
				i++
			}
			continue
		}
		if c == '(' {
			depth++
			continue
		}
		if c == ')' {
			if depth > 0 {
				depth--
			}
			continue
		}
		if depth != 0 || i+len("import") > len(s) || s[i:i+len("import")] != "import" {
			continue
		}
		if i > 0 && isSwiftImportIdentByte(s[i-1]) {
			continue
		}
		if i+len("import") < len(s) && isSwiftImportIdentByte(s[i+len("import")]) {
			continue
		}
		return s[i+len("import"):]
	}
	return ""
}

func isSwiftImportIdentStart(c byte) bool {
	return c == '_' || c == '$' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func isSwiftImportIdentByte(c byte) bool {
	return isSwiftImportIdentStart(c) || c >= '0' && c <= '9'
}

func scanSwiftImportsWithSession(session *planscan.Session, src []byte) []string {
	masked, matches, err := session.ScanSource(src, planscan.CommentFamilyC, planscan.MaskConfig{NestedBlockComments: true, SwiftRawStrings: true})
	if err != nil {
		return nil
	}
	var modules []string
	for _, m := range matches {
		if m.ID != swiftRuleImport {
			continue
		}
		snippet := string(planscan.MaskedSlice(masked, m))
		if module := swiftPlanImport(snippet); module != "" {
			modules = append(modules, module)
		}
	}
	return modules
}

// resolveSwiftModule maps an imported module path to project units whose path
// matches the module or a leading module path component.
func resolveSwiftModule(fs fi.FileSystem, units []*ssa.CompileUnit, module string) []string {
	module = strings.TrimSpace(module)
	if module == "" {
		return nil
	}
	modulePath := strings.ReplaceAll(module, ".", "/")
	candidates := []string{modulePath}
	if idx := strings.IndexByte(modulePath, '/'); idx > 0 {
		candidates = append(candidates, modulePath[:idx])
	}
	match := map[string]struct{}{}
	for _, unit := range units {
		if unit == nil || unit.Path == "" {
			continue
		}
		unitPath := ssa.CleanUnitPath(fs, strings.ReplaceAll(unit.Path, "\\", "/"))
		for _, candidate := range candidates {
			candidate = ssa.CleanUnitPath(fs, candidate)
			if candidate == "" {
				continue
			}
			if unitPath == candidate || strings.HasSuffix(unitPath, "/"+candidate) {
				match[unit.Key] = struct{}{}
				break
			}
		}
	}
	keys := make([]string, 0, len(match))
	for key := range match {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func swiftUnitDependencies(fs fi.FileSystem, units []*ssa.CompileUnit) []ssa.UnitRef {
	session, err := planscan.OpenSession(swiftPlanRules, swiftPlanRules.Allowed(true))
	if err != nil {
		return nil
	}
	defer session.Close()
	var edges []ssa.UnitRef
	for _, unit := range units {
		if unit == nil {
			continue
		}
		for _, file := range unit.Files {
			if !strings.EqualFold(fs.Ext(file), ".swift") {
				continue
			}
			data, err := filesys.ReadFileRaw(fs, file)
			if err != nil {
				if normalized := ssa.NormalizeUnitPath(fs, file); normalized != file {
					data, err = filesys.ReadFileRaw(fs, normalized)
				}
			}
			if err != nil {
				continue
			}
			for _, module := range scanSwiftImportsWithSession(session, data) {
				for _, to := range resolveSwiftModule(fs, units, module) {
					if to != "" && to != unit.Key {
						edges = append(edges, ssa.UnitRef{From: unit.Key, To: to, Kind: "import", Raw: module})
					}
				}
			}
		}
	}
	return ssa.DedupeUnitRefs(edges)
}

// PlanCompileUnits partitions by directory and scans Swift import declarations
// for dependency edges when requested. The dependency graph remains incomplete
// for entry reachability because SPM target layout is not modeled.
func (*SSABuilder) PlanCompileUnits(fs fi.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	units := ssa.DefaultPartitionCompileUnits(ssaconfig.SWIFT, fs, files)
	if !opts.IncludeDependencies {
		return units, nil
	}
	return units, swiftUnitDependencies(fs, units)
}
