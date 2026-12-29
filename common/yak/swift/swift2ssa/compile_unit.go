package swift2ssa

import (
	"regexp"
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

var swiftImportParseRe = regexp.MustCompile(`\bimport\s+(?:(?:typealias|struct|class|enum|protocol|let|var|func|actor)\s+)?([A-Za-z_][A-Za-z0-9_.]*)`)

func scanSwiftImportsWithSession(session *planscan.Session, src []byte) []string {
	res, err := session.ScanSource(src, planscan.CommentFamilyC, planscan.MaskConfig{NestedBlockComments: true, SwiftRawStrings: true})
	if err != nil {
		return nil
	}
	var modules []string
	for _, m := range res.Matches {
		if m.ID != swiftRuleImport {
			continue
		}
		snippet := string(res.Masked[m.From:m.To])
		if match := swiftImportParseRe.FindStringSubmatch(snippet); match != nil {
			if module := strings.TrimRight(match[1], "."); module != "" {
				modules = append(modules, module)
			}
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

var swiftCompileUnitPlanner = planscan.NewPlanner(planscan.PlannerConfig{
	Name:       "swift",
	Language:   ssaconfig.SWIFT,
	Extensions: []string{".swift"},
	Profile:    planscan.ProfileSwift,
	Rules: []planscan.RuleSpec{{
		ID: swiftRuleImport, Role: planscan.RoleImport, EdgeKind: "import",
		Expr: `(?m)^[ \t]*(?:@[A-Za-z_][A-Za-z0-9_]*(?:\([^)\r\n]*\))?[ \t]+)*` +
			`(?:(?:public|internal|package|fileprivate|private)[ \t]+)?` +
			`import\b[ \t]+(?:(?:typealias|struct|class|enum|protocol|let|var|func|actor)[ \t]+)?` +
			`[A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_][A-Za-z0-9_]*)*`,
		ExtractRe:      swiftImportParseRe,
		Normalize:      func(s string) string { return strings.TrimSpace(strings.TrimRight(s, ".")) },
		DependencyOnly: true,
	}},
	PartitionMode: planscan.PartitionByDirectory,
	ResolveMode:   planscan.ResolveByModulePath,
})

// PlanCompileUnits partitions by directory and scans Swift import declarations
// for dependency edges when requested. The dependency graph remains incomplete
// for entry reachability because SPM target layout is not modeled.
func (*SSABuilder) PlanCompileUnits(fs fi.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	return swiftCompileUnitPlanner.Plan(fs, files, opts)
}
