package yak2ssa

import (
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// CompileCapabilities keeps the conservative policy: Yak include operands can
// be runtime strings, so entry pruning stays disabled.
func (*SSABuilder) CompileCapabilities() ssa.CompileCapabilities {
	return ssa.CompileCapabilities{}
}

var yakCompileUnitPlanner = planscan.NewPlanner(planscan.PlannerConfig{
	Name:     "yak",
	Language: ssaconfig.Yak,
	Syntax:   planscan.SyntaxOptions{Backtick: true},
	Rules: []planscan.RuleSpec{
		{
			ID: 0, Role: planscan.RoleImport, EdgeKind: "include", DependencyOnly: true,
			Expr:    "\\binclude[ \\t]+(?:\"(?:\\\\.|[^\"\\\\\\r\\n])*\"|`[^`]*`)",
			Extract: planscan.ExtractQuoted,
		},
		{
			ID: 1, Role: planscan.RoleDynamicFallback, DependencyOnly: true,
			Expr: `\binclude\b`,
		},
	},
	PartitionMode: planscan.PartitionByDirectory,
	ResolveMode:   planscan.ResolveByRelativeFile,
	ResolveExts:   []string{".yak", ".yaklang"},
})

// PlanCompileUnits keeps directory units and scans literal include edges when
// dependencies are requested. Dynamic operands emit UnitRefKindDynamicAll.
func (*SSABuilder) PlanCompileUnits(fs fi.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	return yakCompileUnitPlanner.Plan(fs, files, opts)
}
