package php2ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func phpUnitDependencies(t *testing.T, vf *filesys.VirtualFS, files []string) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	t.Helper()
	partitioner := CreateBuilder().(ssa.UnitPartitioner)
	units := partitioner.PartitionCompileUnits(vf, files)
	return units, partitioner.CompileUnitDependencies(vf, units)
}

func TestPHPLiteralRequireAddsEdge(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("app/index.php", `<?php require __DIR__ . "/lib/util.php";`)
	vf.AddFile("app/lib/util.php", `<?php function util() {}`)
	vf.AddFile("app/other/other.php", `<?php function other() {}`)
	files := []string{"app/index.php", "app/lib/util.php", "app/other/other.php"}

	_, edges := phpUnitDependencies(t, vf, files)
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

	_, edges := phpUnitDependencies(t, vf, files)
	require.Contains(t, edges, ssa.UnitRef{From: "dir:app", Kind: ssa.UnitRefKindDynamicAll, Raw: "app/index.php"})
}

func TestPHPLiteralIncludeIsNotDynamic(t *testing.T) {
	for _, src := range []string{
		`<?php include "a.php";`,
		`<?php include_once('a.php');`,
		`<?php require __DIR__ . "/a.php";`,
		`<?php require_once "a.php";`,
	} {
		require.False(t, hasDynamicPHPInclude(src), "literal include miscounted as dynamic: %s", src)
	}
	require.True(t, hasDynamicPHPInclude(`<?php include $path;`))
	require.True(t, hasDynamicPHPInclude(`<?php require __DIR__ . $suffix;`))
	require.False(t, hasDynamicPHPInclude(`<?php $include_path = 1;`))
}
