package perl2ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestPerlPlanCompileUnitsStaticUseRequireAndDoBlock(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("app/main.pl", "use strict;\nuse warnings;\nuse My::Service;\nrequire \"../util/helper.pl\";\ndo { my $x = 1; };\n")
	vf.AddFile("lib/My/Service.pm", "package My::Service;\nuse parent 'My::Core';\n1;\n")
	vf.AddFile("lib/My/Core.pm", "package My::Core;\n1;\n")
	vf.AddFile("util/helper.pl", "sub h { 1 }\n")
	vf.AddFile("dead/unused.pl", "1;\n")
	files := []string{"app/main.pl", "lib/My/Service.pm", "lib/My/Core.pm", "util/helper.pl", "dead/unused.pl"}
	units, edges := new(SSABuilder).PlanCompileUnits(vf, files, ssa.UnitPlanOptions{IncludeDependencies: true})
	var keys []string
	for _, u := range units {
		keys = append(keys, u.Key)
	}
	require.ElementsMatch(t, []string{"dir:app", "dir:lib/My", "dir:util", "dir:dead"}, keys)
	require.Contains(t, edges, ssa.UnitRef{From: "dir:app", To: "dir:lib/My", Kind: "use", Raw: "My::Service"})
	require.Contains(t, edges, ssa.UnitRef{From: "dir:app", To: "dir:util", Kind: "require", Raw: "../util/helper.pl"})
	for _, edge := range edges {
		require.NotEqual(t, ssa.UnitRefKindDynamicAll, edge.Kind)
		require.NotEqual(t, "dir:dead", edge.To)
	}
}

func TestPerlPlanCompileUnitsDynamicAndFalsePositives(t *testing.T) {
	dyn := filesys.NewVirtualFs()
	dyn.AddFile("app/dyn.pl", "require $mod;\n")
	_, edges := new(SSABuilder).PlanCompileUnits(dyn, []string{"app/dyn.pl"}, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Contains(t, edges, ssa.UnitRef{From: "dir:app", Kind: ssa.UnitRefKindDynamicAll, Raw: "app/dyn.pl"})

	fp := filesys.NewVirtualFs()
	fp.AddFile("app/fp.pl", "# use My::Core;\nmy $s = \"require '../util/helper.pl';\";\ndo { my $y = 2; };\n")
	_, edges = new(SSABuilder).PlanCompileUnits(fp, []string{"app/fp.pl"}, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Empty(t, edges)
}
