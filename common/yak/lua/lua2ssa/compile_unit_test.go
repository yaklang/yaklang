package lua2ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestLuaPlanCompileUnitsDynamicEdgesAndReset(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("main.lua", "local x = require(name)\nlocal a = dofile(\"lib/a.lua\")\nloadfile(\"lib/b.lua\")\n")
	vf.AddFile("lib/a.lua", "return {}\n")
	vf.AddFile("lib/b.lua", "return {}\n")
	builder := CreateBuilder().(*SSABuilder)
	_, edges := builder.PlanCompileUnits(vf, []string{"main.lua", "lib/a.lua", "lib/b.lua"}, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Contains(t, edges, ssa.UnitRef{From: "lua:main.lua", Kind: ssa.UnitRefKindDynamicAll, Raw: "main.lua"})
	require.Contains(t, edges, ssa.UnitRef{From: "lua:main.lua", To: "lua:lib/a.lua", Kind: "dofile", Raw: "lib/a.lua"})
	require.Contains(t, edges, ssa.UnitRef{From: "lua:main.lua", To: "lua:lib/b.lua", Kind: "loadfile", Raw: "lib/b.lua"})
	require.Nil(t, builder.modules, "dynamic-only scan must not bind a runtime module index")
	vf.AddFile("sub/rel.lua", "dofile(\"../lib/a.lua\")\n")
	_, edges = builder.PlanCompileUnits(vf, []string{"sub/rel.lua", "lib/a.lua"}, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Contains(t, edges, ssa.UnitRef{From: "lua:sub/rel.lua", To: "lua:lib/a.lua", Kind: "dofile", Raw: "../lib/a.lua"})
}

func TestLuaPlanCompileUnitsSkipsCommentsAndStrings(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("main.lua", "-- require(\"lib/fake\")\nlocal s = [[require('lib/fake2')]]\nlocal t = \"require('lib/fake3')\"\n")
	vf.AddFile("lib/fake.lua", "return {}\n")
	_, edges := new(SSABuilder).PlanCompileUnits(vf, []string{"main.lua", "lib/fake.lua"}, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Empty(t, edges)
}

func TestLuaPlanCompileUnitsPackagePathDynamic(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("main.lua", "package.path = package.path .. \";./?/init.lua\"\nrequire(\"lib.a\")\n")
	vf.AddFile("lib/a.lua", "return {}\n")
	_, edges := new(SSABuilder).PlanCompileUnits(vf, []string{"main.lua", "lib/a.lua"}, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Contains(t, edges, ssa.UnitRef{From: "lua:main.lua", To: "lua:lib/a.lua", Kind: "require", Raw: "lib.a"})
	require.Contains(t, edges, ssa.UnitRef{From: "lua:main.lua", Kind: ssa.UnitRefKindDynamicAll, Raw: "main.lua"})
}

func TestLuaPlanCompileUnitsDeclarationAndSearcherMutation(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("main.lua", "local function require(x) return x end\nlocal x = package.searchers[1]\nrequire(\"lib.a\")\n")
	vf.AddFile("lib/a.lua", "return {}\n")
	_, edges := new(SSABuilder).PlanCompileUnits(vf, []string{"main.lua", "lib/a.lua"}, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Contains(t, edges, ssa.UnitRef{From: "lua:main.lua", To: "lua:lib/a.lua", Kind: "require", Raw: "lib.a"})
	require.NotContains(t, edges, ssa.UnitRef{From: "lua:main.lua", Kind: ssa.UnitRefKindDynamicAll, Raw: "main.lua"})

	vf.AddFile("tamper.lua", "package.searchers[1] = custom\nrequire(\"lib.a\")\n")
	_, edges = new(SSABuilder).PlanCompileUnits(vf, []string{"tamper.lua", "lib/a.lua"}, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Contains(t, edges, ssa.UnitRef{From: "lua:tamper.lua", Kind: ssa.UnitRefKindDynamicAll, Raw: "tamper.lua"})
}

func TestLuaPlanCompileUnitsCallReceiversAndFunctionDeclaration(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("main.lua", "obj.require(x)\nobj:dofile(x)\nfunction require(x) return x end\n")
	vf.AddFile("lib/a.lua", "return {}\n")
	_, edges := new(SSABuilder).PlanCompileUnits(vf, []string{"main.lua", "lib/a.lua"}, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Empty(t, edges)
}
