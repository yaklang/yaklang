package c2ssa

import (
	"github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/cfamily/cunit"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// CompileCapabilities reports a complete static include graph for C units.
func (*SSABuilder) CompileCapabilities() ssa.CompileCapabilities {
	return ssa.CompileCapabilities{DependencyGraphComplete: true}
}

// PlanCompileUnits groups files by directory and, when dependencies are
// requested, scans #include directives without invoking the C preprocessor
// unless an include operand is a macro.
func (*SSABuilder) PlanCompileUnits(fs filesys_interface.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	units := ssa.DefaultPartitionCompileUnits(ssaconfig.C, fs, files)
	if !opts.IncludeDependencies {
		return units, nil
	}
	return units, cunit.IncludeEdges(fs, units, []string{".c", ".h"}, cunit.IncludeExtCandidates)
}
