package swift2ssa

import (
	"regexp"
	"strings"

	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

var swiftImportParseRe = regexp.MustCompile(`\bimport\s+(?:(?:typealias|struct|class|enum|protocol|let|var|func|actor)\s+)?([A-Za-z_][A-Za-z0-9_.]*)`)

var swiftCompileUnitPlanner = planscan.NewPlanner(planscan.PlannerConfig{
	Name:       "swift",
	Language:   ssaconfig.SWIFT,
	Extensions: []string{".swift"},
	Profile:    planscan.ProfileC,
	Syntax:     planscan.SyntaxOptions{Nested: true, SwiftRaw: true},
	Rules: []planscan.RuleSpec{{
		ID: 0, Role: planscan.RoleImport, EdgeKind: "import", DependencyOnly: true,
		Expr: `(?m)^[ \t]*(?:@[A-Za-z_][A-Za-z0-9_]*(?:\([^)\r\n]*\))?[ \t]+)*` +
			`(?:(?:public|internal|package|fileprivate|private)[ \t]+)?` +
			`import\b[ \t]+(?:(?:typealias|struct|class|enum|protocol|let|var|func|actor)[ \t]+)?` +
			`[A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_][A-Za-z0-9_]*)*`,
		ExtractRe: swiftImportParseRe,
		Normalize: func(s string) string { return strings.TrimSpace(strings.TrimRight(s, ".")) },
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
