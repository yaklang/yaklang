package ssaapi

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// A direct self-recursive call must not resolve the callee's members and side
// effects again at every call site. That expansion multiplied values by the
// number of recursive call sites: common/javascript/walk.go (45 type-switch
// cases, each calling Walk) needed more than 15 GiB and never finished.
func TestSelfRecursiveTypeSwitchStaysSmall(t *testing.T) {
	const cases = 12
	var src strings.Builder
	src.WriteString("package main\n\ntype Node interface{ node() }\n")
	for i := 0; i < cases; i++ {
		src.WriteString("type T" + string(rune('A'+i)) + " struct{ Kids []Node; V int }\n")
		src.WriteString("func (*T" + string(rune('A'+i)) + ") node() {}\n")
	}
	src.WriteString("\nfunc walk(n Node) {\n\tswitch n := n.(type) {\n")
	for i := 0; i < cases; i++ {
		name := "T" + string(rune('A'+i))
		src.WriteString("\tcase *" + name + ":\n\t\tif n != nil {\n\t\t\tfor _, k := range n.Kids {\n\t\t\t\twalk(k)\n\t\t\t}\n\t\t}\n")
	}
	src.WriteString("\t}\n}\n\nfunc main() { walk(&TA{}) }\n")

	programName := uuid.NewString()
	t.Cleanup(func() { ssadb.DeleteProgram(ssadb.GetDB(), programName) })
	fs := filesys.NewVirtualFs()
	fs.AddFile("/proj/main.go", src.String())
	_, err := ParseProjectWithFS(fs,
		WithLanguage(ssaconfig.GO),
		ssaconfig.WithCompileConcurrency(1),
		ssaconfig.WithSetProgramName(programName),
	)
	require.NoError(t, err)

	var codes int64
	ssadb.GetDB().Table("ir_codes").Where("program_name = ?", programName).Count(&codes)
	require.Greater(t, codes, int64(100), "the walk body must be built")
	require.Less(t, codes, int64(8000), "a self-recursive call must not multiply members per call site")
}
