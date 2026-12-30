package rlang

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestRPlanCompileUnitsSourceNamedArgAndDollarFalsePositive(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("app/main.R", "  source(\"../lib/util.R\")\nsource(file = \"../lib/extra.R\")\nobj$source(x)\n")
	vf.AddFile("lib/util.R", "sys.source(\"core.R\")\n")
	vf.AddFile("lib/core.R", "f <- function() 1\n")
	vf.AddFile("lib/extra.R", "g <- function() 2\n")
	vf.AddFile("dead/unused.R", "z <- 3\n")
	files := []string{"app/main.R", "lib/util.R", "lib/core.R", "lib/extra.R", "dead/unused.R"}
	units, edges := (&SSABuilder{}).PlanCompileUnits(vf, files, ssa.UnitPlanOptions{IncludeDependencies: true})
	var keys []string
	for _, u := range units {
		keys = append(keys, u.Key)
	}
	require.ElementsMatch(t, []string{"r:app/main.R", "r:lib/util.R", "r:lib/core.R", "r:lib/extra.R", "r:dead/unused.R"}, keys)
	require.Contains(t, edges, ssa.UnitRef{From: "r:app/main.R", To: "r:lib/util.R", Kind: "source", Raw: "../lib/util.R"})
	require.Contains(t, edges, ssa.UnitRef{From: "r:app/main.R", To: "r:lib/extra.R", Kind: "source", Raw: "../lib/extra.R"})
	require.Contains(t, edges, ssa.UnitRef{From: "r:lib/util.R", To: "r:lib/core.R", Kind: "source", Raw: "core.R"})
	for _, edge := range edges {
		require.NotEqual(t, ssa.UnitRefKindDynamicAll, edge.Kind)
		require.NotEqual(t, "r:dead/unused.R", edge.To)
	}
}

func TestRPlanCompileUnitsDynamicAndFalsePositives(t *testing.T) {
	dyn := filesys.NewVirtualFs()
	dyn.AddFile("app/dyn.R", "source(path_var)\n")
	_, edges := (&SSABuilder{}).PlanCompileUnits(dyn, []string{"app/dyn.R"}, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Contains(t, edges, ssa.UnitRef{From: "r:app/dyn.R", Kind: ssa.UnitRefKindDynamicAll, Raw: "app/dyn.R"})

	fp := filesys.NewVirtualFs()
	fp.AddFile("app/fp.R", "# source(\"../lib/util.R\")\ns <- \"source('../lib/util.R')\"\n")
	_, edges = (&SSABuilder{}).PlanCompileUnits(fp, []string{"app/fp.R"}, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Empty(t, edges)
}
