package bash2ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestBashPlanCompileUnitsSourceForms(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("main.sh", `# source ./other/comment.sh
echo "source ./other/string.sh"
source ./lib/util.sh
source /etc/profile
`)
	vf.AddFile("lib/util.sh", `. "$(dirname "$0")/core.sh"
. "${BASH_SOURCE[0]%/*}/util2.sh"
`)
	vf.AddFile("lib/core.sh", "f() { echo 1; }\n")
	vf.AddFile("lib/util2.sh", "g() { echo 2; }\n")
	vf.AddFile("other/comment.sh", "echo no\n")
	vf.AddFile("other/string.sh", "echo no\n")
	files := []string{"main.sh", "lib/util.sh", "lib/core.sh", "lib/util2.sh", "other/comment.sh", "other/string.sh"}
	_, edges := new(SSABuilder).PlanCompileUnits(vf, files, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Contains(t, edges, ssa.UnitRef{From: "bash:main.sh", To: "bash:lib/util.sh", Kind: "source", Raw: "./lib/util.sh"})
	require.Contains(t, edges, ssa.UnitRef{From: "bash:lib/util.sh", To: "bash:lib/core.sh", Kind: "source", Raw: "core.sh"})
	require.Contains(t, edges, ssa.UnitRef{From: "bash:lib/util.sh", To: "bash:lib/util2.sh", Kind: "source", Raw: "util2.sh"})
	for _, edge := range edges {
		require.NotContains(t, []string{"bash:other/comment.sh", "bash:other/string.sh"}, edge.To)
	}
}

func TestBashPlanCompileUnitsDynamicSource(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("main.sh", "source \"$TARGET\"\n")
	vf.AddFile("other.sh", "echo ok\n")
	_, edges := new(SSABuilder).PlanCompileUnits(vf, []string{"main.sh", "other.sh"}, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Contains(t, edges, ssa.UnitRef{From: "bash:main.sh", Kind: ssa.UnitRefKindDynamicAll, Raw: "main.sh"})
}

func TestBashPlanCompileUnitsIndentedAndFloatLiteral(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("main.sh", "  source ./lib/a.sh\nx=1.5\n  . ./lib/b.sh\n")
	vf.AddFile("lib/a.sh", "echo a\n")
	vf.AddFile("lib/b.sh", "echo b\n")
	_, edges := new(SSABuilder).PlanCompileUnits(vf, []string{"main.sh", "lib/a.sh", "lib/b.sh"}, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Contains(t, edges, ssa.UnitRef{From: "bash:main.sh", To: "bash:lib/a.sh", Kind: "source", Raw: "./lib/a.sh"})
	require.Contains(t, edges, ssa.UnitRef{From: "bash:main.sh", To: "bash:lib/b.sh", Kind: "source", Raw: "./lib/b.sh"})
	for _, edge := range edges {
		require.NotEqual(t, ssa.UnitRefKindDynamicAll, edge.Kind)
	}
}

func TestBashPlanCompileUnitsDirPrefixSubdirAndParent(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("scripts/run.sh", `. "$(dirname "$0")/lib/core.sh"`+"\n")
	vf.AddFile("scripts/lib/core.sh", "echo sub\n")
	vf.AddFile("lib/core.sh", "echo root\n")
	vf.AddFile("scripts/sub/run.sh", `. "${BASH_SOURCE[0]%/*}/../common/util.sh"`+"\n")
	vf.AddFile("scripts/common/util.sh", "echo common\n")
	files := []string{"scripts/run.sh", "scripts/lib/core.sh", "lib/core.sh", "scripts/sub/run.sh", "scripts/common/util.sh"}
	_, edges := new(SSABuilder).PlanCompileUnits(vf, files, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Contains(t, edges, ssa.UnitRef{From: "bash:scripts/run.sh", To: "bash:scripts/lib/core.sh", Kind: "source", Raw: "lib/core.sh"})
	require.Contains(t, edges, ssa.UnitRef{From: "bash:scripts/sub/run.sh", To: "bash:scripts/common/util.sh", Kind: "source", Raw: "../common/util.sh"})
	for _, edge := range edges {
		if edge.From == "bash:scripts/run.sh" {
			require.NotEqual(t, "bash:lib/core.sh", edge.To)
		}
	}
}
