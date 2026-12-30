package ruby2ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestRubyPlanCompileUnitsRequireRelativeAndMethodLoad(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("app/main.rb", "  require_relative \"../lib/service\"\nYAML.load(str)\ndef load(x); x; end\n")
	vf.AddFile("lib/service.rb", "require \"core/helper\"\n")
	vf.AddFile("lib/core/helper.rb", "module Helper; end\n")
	vf.AddFile("extra/dead.rb", "puts 1\n")
	files := []string{"app/main.rb", "lib/service.rb", "lib/core/helper.rb", "extra/dead.rb"}
	units, edges := new(SSABuilder).PlanCompileUnits(vf, files, ssa.UnitPlanOptions{IncludeDependencies: true})
	var keys []string
	for _, u := range units {
		keys = append(keys, u.Key)
	}
	require.ElementsMatch(t, []string{"ruby:app/main.rb", "ruby:lib/service.rb", "ruby:lib/core/helper.rb", "ruby:extra/dead.rb"}, keys)
	require.Contains(t, edges, ssa.UnitRef{From: "ruby:app/main.rb", To: "ruby:lib/service.rb", Kind: "require_relative", Raw: "../lib/service"})
	require.Contains(t, edges, ssa.UnitRef{From: "ruby:lib/service.rb", To: "ruby:lib/core/helper.rb", Kind: "require", Raw: "core/helper"})
	for _, edge := range edges {
		require.NotEqual(t, ssa.UnitRefKindDynamicAll, edge.Kind)
		require.NotEqual(t, "ruby:extra/dead.rb", edge.To)
	}
}

func TestRubyPlanCompileUnitsDynamicAndFalsePositives(t *testing.T) {
	dyn := filesys.NewVirtualFs()
	dyn.AddFile("app/dyn.rb", "require target_name\n")
	_, edges := new(SSABuilder).PlanCompileUnits(dyn, []string{"app/dyn.rb"}, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Contains(t, edges, ssa.UnitRef{From: "ruby:app/dyn.rb", Kind: ssa.UnitRefKindDynamicAll, Raw: "app/dyn.rb"})

	fp := filesys.NewVirtualFs()
	fp.AddFile("app/fp.rb", "# require_relative \"../lib/service\"\ns = 'require \"core/helper\"'\n")
	_, edges = new(SSABuilder).PlanCompileUnits(fp, []string{"app/fp.rb"}, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Empty(t, edges)
}
