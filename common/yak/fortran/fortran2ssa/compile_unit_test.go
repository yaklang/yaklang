package fortran2ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestFortranPlanCompileUnitsCaseInsensitiveUseIncludeAndModuleProcedure(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("src/main.f90", "PROGRAM Main\n  USE, NON_INTRINSIC :: Math_Mod\n  INCLUDE \"consts.inc\"\nEND PROGRAM\n")
	vf.AddFile("src/math.f90", "MODULE math_mod\n  USE base_mod\n  INTERFACE f\n    MODULE PROCEDURE helper_proc\n  END INTERFACE\nEND MODULE\n")
	vf.AddFile("src/base.f90", "module BASE_MOD\nend module\n")
	vf.AddFile("src/consts.inc", "integer, parameter :: K = 1\n")
	vf.AddFile("src/dead.f90", "module unused_mod\nend module\n")
	files := []string{"src/main.f90", "src/math.f90", "src/base.f90", "src/consts.inc", "src/dead.f90"}
	units, edges := (&SSABuilder{}).PlanCompileUnits(vf, files, ssa.UnitPlanOptions{IncludeDependencies: true})
	var keys []string
	for _, u := range units {
		keys = append(keys, u.Key)
	}
	require.ElementsMatch(t, []string{"fortran:src/main.f90", "fortran:src/math.f90", "fortran:src/base.f90", "fortran:src/consts.inc", "fortran:src/dead.f90"}, keys)
	require.Contains(t, edges, ssa.UnitRef{From: "fortran:src/main.f90", To: "fortran:src/math.f90", Kind: "use", Raw: "math_mod"})
	require.Contains(t, edges, ssa.UnitRef{From: "fortran:src/main.f90", To: "fortran:src/consts.inc", Kind: "include", Raw: "consts.inc"})
	require.Contains(t, edges, ssa.UnitRef{From: "fortran:src/math.f90", To: "fortran:src/base.f90", Kind: "use", Raw: "base_mod"})
	for _, edge := range edges {
		require.NotEqual(t, "fortran:src/dead.f90", edge.To)
	}
}

func TestFortranPlanCompileUnitsFixedCommentsAndStrings(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("src/fp.f", "C     use base_mod\n*     include \"consts.inc\"\n! use math_mod\n      s = 'don''t use base_mod'\n")
	_, edges := (&SSABuilder{}).PlanCompileUnits(vf, []string{"src/fp.f"}, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Empty(t, edges)
}
