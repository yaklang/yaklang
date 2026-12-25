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
