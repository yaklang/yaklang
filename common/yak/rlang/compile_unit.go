package rlang

import (
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func (*SSABuilder) CompileCapabilities() ssa.CompileCapabilities {
	return ssa.CompileCapabilities{DependencyGraphComplete: true}
}

var rCompileUnitPlanner = planscan.NewPlanner(planscan.PlannerConfig{
	Name:            "r",
	Language:        ssaconfig.R,
	Extensions:      []string{".r"},
	Profile:         planscan.ProfileHash,
	PartitionMode:   planscan.PartitionByFile,
	UnitKeyPrefix:   "r:",
	DeclaredLibrary: true,
	ResolveMode:     planscan.ResolveByRelativeFile,
	ResolveExts:     []string{".R", ".r"},
	Rules: []planscan.RuleSpec{
		{ID: 0, Role: planscan.RoleImport, EdgeKind: "source", DependencyOnly: true,
			Expr:    `(?:^|[^A-Za-z0-9_.$@])(?:sys\.)?source[ \t]*\([ \t]*(?:file[ \t]*=[ \t]*)?(?:"[^"\r\n]+"|'[^'\r\n]+')`,
			Extract: planscan.ExtractQuoted},
		{ID: 1, Role: planscan.RoleDynamicFallback, DependencyOnly: true,
			Expr: `(?:^|[^A-Za-z0-9_.$@])(?:sys\.)?source[ \t]*\(`},
	},
})

func (*SSABuilder) PlanCompileUnits(fs fi.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	return rCompileUnitPlanner.Plan(fs, files, opts)
}
