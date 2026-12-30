package erlang2ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestErlangPlanCompileUnitsModuleIncludeImportAndBehaviour(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("src/app.erl", "-module(app).\n-include(\"../include/defs.hrl\").\n-behaviour(worker).\n-import(util, [run/1]).\nf() -> $%, 'ok%tag'.\n")
	vf.AddFile("src/worker.erl", "-module(worker).\n")
	vf.AddFile("src/util.erl", "-module(util).\n")
	vf.AddFile("include/defs.hrl", "-define(X, 1).\n")
	units, edges := (&SSABuilder{}).PlanCompileUnits(vf, []string{"src/app.erl", "src/worker.erl", "src/util.erl", "include/defs.hrl"}, ssa.UnitPlanOptions{IncludeDependencies: true})
	var keys []string
	for _, u := range units {
		keys = append(keys, u.Key)
	}
	require.ElementsMatch(t, []string{"erlang:src/app.erl", "erlang:src/worker.erl", "erlang:src/util.erl", "erlang:include/defs.hrl"}, keys)
	require.Contains(t, edges, ssa.UnitRef{From: "erlang:src/app.erl", To: "erlang:include/defs.hrl", Kind: "include", Raw: "../include/defs.hrl"})
	require.Contains(t, edges, ssa.UnitRef{From: "erlang:src/app.erl", To: "erlang:src/worker.erl", Kind: "import", Raw: "worker"})
	require.Contains(t, edges, ssa.UnitRef{From: "erlang:src/app.erl", To: "erlang:src/util.erl", Kind: "import", Raw: "util"})
	require.False(t, (&SSABuilder{}).CompileCapabilities().DependencyGraphComplete)
}

func TestErlangPlanCompileUnitsFalsePositives(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("src/fp.erl", "-module(fp).\n% -include(\"../include/defs.hrl\").\nf() -> \"-import(util, [run/1]).\".\n")
	_, edges := (&SSABuilder{}).PlanCompileUnits(vf, []string{"src/fp.erl"}, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Empty(t, edges)
}
