package ts2ssa

import (
	"strings"

	"github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

var jsModuleExtensions = []string{".ts", ".tsx", ".js", ".jsx", ".mts", ".cts", ".mjs", ".cjs", ".json"}

// CompileCapabilities reports the JS/TS scheduler policy: directory units
// pre-handle and build in parallel with a complete static import graph.
func (*SSABuilder) CompileCapabilities() ssa.CompileCapabilities {
	return ssa.CompileCapabilities{
		DependencyGraphComplete:  true,
		ConcurrentUnitBuild:      true,
		ConcurrentUnitPreHandler: true,
	}
}

var jsCompileUnitPlanner = planscan.NewPlanner(planscan.PlannerConfig{
	Name:       "typescript",
	Language:   ssaconfig.TS,
	Extensions: []string{".js", ".ts", ".tsx", ".jsx"},
	Profile:    planscan.ProfileC,
	Syntax:     planscan.SyntaxOptions{Backtick: true},
	Rules: []planscan.RuleSpec{
		{
			ID: 0, Role: planscan.RoleImport, EdgeKind: "import", DependencyOnly: true,
			Expr:    `(?m)^[ \t]*(?:import(?:\s+type)?(?:\s+[^'";]+?\s+from)?|export(?:\s+type)?\s+[^'";]+?\s+from)\s*['"][^'"]+['"]`,
			Extract: planscan.ExtractQuoted,
			Normalize: func(s string) string {
				if strings.HasPrefix(s, ".") {
					return s
				}
				return ""
			},
		},
		{
			ID: 1, Role: planscan.RoleImport, EdgeKind: "import", DependencyOnly: true,
			Expr:    `\brequire\s*\(\s*['"][^'"]+['"]\s*\)`,
			Extract: planscan.ExtractQuoted,
			Normalize: func(s string) string {
				if strings.HasPrefix(s, ".") {
					return s
				}
				return ""
			},
		},
		{
			ID: 2, Role: planscan.RoleImport, EdgeKind: "import", DependencyOnly: true,
			Expr:    `\bimport\s*\(\s*['"][^'"]+['"]\s*\)`,
			Extract: planscan.ExtractQuoted,
			Normalize: func(s string) string {
				if strings.HasPrefix(s, ".") {
					return s
				}
				return ""
			},
		},
	},
	PartitionMode: planscan.PartitionByDirectory,
	ResolveMode:   planscan.ResolveByRelativeFile,
	ResolveExts:   jsModuleExtensions,
})

// PlanCompileUnits partitions files by directory. Relative import edges are
// scanned only when dependencies are requested.
func (*SSABuilder) PlanCompileUnits(fs filesys_interface.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	return jsCompileUnitPlanner.Plan(fs, files, opts)
}
