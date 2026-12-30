package c2ssa

import (
	"github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/cfamily/cunit"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// CompileCapabilities reports a complete static include graph for C units.
func (*SSABuilder) CompileCapabilities() ssa.CompileCapabilities {
	return ssa.CompileCapabilities{DependencyGraphComplete: true}
}

var compileUnitPlanner = planscan.NewPlanner(cunit.PlannerConfig(ssaconfig.C, []string{".c", ".h"}, cunit.IncludeExtCandidates))

// PlanCompileUnits groups files by directory and, when dependencies are
// requested, follows literal #include directives in raw source.
func (*SSABuilder) PlanCompileUnits(fs filesys_interface.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	return compileUnitPlanner.PlanWithHooks(fs, files, opts, cunit.PlannerHooks(false))
}
