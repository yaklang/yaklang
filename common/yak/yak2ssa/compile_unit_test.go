package yak2ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestYakPlanCompileUnitsIncludesAndComments(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("app/main.yak", `// include "../lib/comment.yak"
/* include "../lib/block.yak" */
include `+"`../lib/backtick.yak`"+`
`)
	vf.AddFile("lib/backtick.yak", "fn = () => 1\n")
	vf.AddFile("lib/comment.yak", "x = 1\n")
	vf.AddFile("lib/block.yak", "y = 1\n")
	files := []string{"app/main.yak", "lib/backtick.yak", "lib/comment.yak", "lib/block.yak"}
	_, edges := new(SSABuilder).PlanCompileUnits(vf, files, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Contains(t, edges, ssa.UnitRef{From: "dir:app", To: "dir:lib", Kind: "include", Raw: "../lib/backtick.yak"})
	require.Len(t, edges, 1)
}

func TestYakPlanCompileUnitsDynamicInclude(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("app/main.yak", "include targetPath\n")
	_, edges := new(SSABuilder).PlanCompileUnits(vf, []string{"app/main.yak"}, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Contains(t, edges, ssa.UnitRef{From: "dir:app", Kind: ssa.UnitRefKindDynamicAll, Raw: "app/main.yak"})
}

func TestYakPlanCompileUnitsIndentedInclude(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("app/main.yak", "  include \"../lib/a.yak\"\n")
	vf.AddFile("lib/a.yak", "fn = () => 1\n")
	_, edges := new(SSABuilder).PlanCompileUnits(vf, []string{"app/main.yak", "lib/a.yak"}, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Contains(t, edges, ssa.UnitRef{From: "dir:app", To: "dir:lib", Kind: "include", Raw: "../lib/a.yak"})
	require.Len(t, edges, 1)

	dyn := filesys.NewVirtualFs()
	dyn.AddFile("app/main.yak", "  include target\n")
	_, edges = new(SSABuilder).PlanCompileUnits(dyn, []string{"app/main.yak"}, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Contains(t, edges, ssa.UnitRef{From: "dir:app", Kind: ssa.UnitRefKindDynamicAll, Raw: "app/main.yak"})
}
