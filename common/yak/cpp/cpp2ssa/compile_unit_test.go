package cpp2ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestCppPlanCompileUnitsHeaderOnly(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("a/a.hpp", "#include \"../b/b.hpp\"\n")
	vf.AddFile("b/b.hpp", "int b();\n")
	fs := []string{"a/a.hpp", "b/b.hpp"}
	units, edges := new(SSABuilder).PlanCompileUnits(vf, fs, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Len(t, units, 2)
	require.Contains(t, edges, ssa.UnitRef{From: "dir:a", To: "dir:b", Kind: "include", Raw: "../b/b.hpp"})
	_, astEdges := new(SSABuilder).PlanCompileUnits(vf, fs, ssa.UnitPlanOptions{})
	require.Empty(t, astEdges)
}

func TestCppPlanCompileUnitsMacroIncludeFallback(t *testing.T) {
	inner := filesys.NewVirtualFs()
	require.NoError(t, inner.WriteFile("a/main.cpp", []byte("#define HDR \"../b/b.hpp\"\n#include HDR\n"), 0o644))
	require.NoError(t, inner.WriteFile("b/b.hpp", []byte("int b();\n"), 0o644))
	hooked := filesys.NewHookFS(inner)
	hookCalls := 0
	hooked.AddReadHook(&filesys.ReadHook{
		Matcher: filesys.SuffixMatcher(".cpp"),
		AfterRead: func(ctx *filesys.ReadHookContext, data []byte) ([]byte, error) {
			hookCalls++
			return []byte("#include \"../b/b.hpp\"\n"), nil
		},
	})
	_, edges := new(SSABuilder).PlanCompileUnits(hooked, []string{"a/main.cpp", "b/b.hpp"}, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Equal(t, 1, hookCalls)
	require.Contains(t, edges, ssa.UnitRef{From: "dir:a", To: "dir:b", Kind: "include", Raw: "../b/b.hpp"})
}
