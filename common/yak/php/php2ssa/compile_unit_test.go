package php2ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func requirePHPUnitPlan(t *testing.T, vf *filesys.VirtualFS, files []string) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	t.Helper()
	return CreateBuilder().PlanCompileUnits(vf, files, ssa.UnitPlanOptions{IncludeDependencies: true})
}

func TestPHPLiteralRequireAddsEdge(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("app/index.php", `<?php require __DIR__ . "/lib/util.php";`)
	vf.AddFile("app/lib/util.php", `<?php function util() {}`)
	vf.AddFile("app/other/other.php", `<?php function other() {}`)
	files := []string{"app/index.php", "app/lib/util.php", "app/other/other.php"}

	_, edges := requirePHPUnitPlan(t, vf, files)
	require.Len(t, edges, 1)
	require.Contains(t, edges, ssa.UnitRef{From: "dir:app", To: "dir:app/lib", Kind: "require", Raw: "/lib/util.php"})
	for _, edge := range edges {
		require.NotEqual(t, ssa.UnitRefKindDynamicAll, edge.Kind)
	}
}

func TestPHPDynamicIncludeKeepsProjectWhole(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("app/index.php", `<?php include $page;`)
	vf.AddFile("app/lib/util.php", `<?php function util() {}`)
	vf.AddFile("app/other/other.php", `<?php function other() {}`)
	files := []string{"app/index.php", "app/lib/util.php", "app/other/other.php"}

	_, edges := requirePHPUnitPlan(t, vf, files)
	require.Contains(t, edges, ssa.UnitRef{From: "dir:app", Kind: ssa.UnitRefKindDynamicAll, Raw: "app/index.php"})
}

func TestPHPLiteralIncludeIsNotDynamic(t *testing.T) {
	dynamic := func(src string) bool {
		vf := filesys.NewVirtualFs()
		vf.AddFile("a/index.php", src)
		vf.AddFile("a/target.php", "<?php function target() {}")
		_, edges := requirePHPUnitPlan(t, vf, []string{"a/index.php", "a/target.php"})
		for _, edge := range edges {
			if edge.Kind == ssa.UnitRefKindDynamicAll {
				return true
			}
		}
		return false
	}
	for _, src := range []string{
		`<?php include "a.php";`,
		`<?php include_once('a.php');`,
		`<?php require __DIR__ . "/a.php";`,
		"<?php\n  require __DIR__ . '/a.php';\n",
		`<?php require_once "a.php";`,
	} {
		require.False(t, dynamic(src), "literal include miscounted as dynamic: %s", src)
	}
	require.True(t, dynamic(`<?php include $path;`))
	require.True(t, dynamic(`<?php require __DIR__ . $suffix;`))
	require.False(t, dynamic(`<?php $include_path = 1;`))
}

func TestPHPDirRequirePrefersImporterDirectory(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("app/index.php", `<?php require __DIR__ . "/lib/util.php";`)
	vf.AddFile("app/lib/util.php", `<?php function util() {}`)
	vf.AddFile("lib/util.php", `<?php function shadow() {}`)
	files := []string{"app/index.php", "app/lib/util.php", "lib/util.php"}
	_, edges := requirePHPUnitPlan(t, vf, files)
	require.Len(t, edges, 1)
	require.Contains(t, edges, ssa.UnitRef{From: "dir:app", To: "dir:app/lib", Kind: "require", Raw: "/lib/util.php"})
}
