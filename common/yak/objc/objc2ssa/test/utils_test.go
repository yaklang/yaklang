package test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/objc/objc2ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	ssatest "github.com/yaklang/yaklang/common/yak/ssaapi/test/ssatest"
)

func init() {
	ssatest.SetLanguage(ssaconfig.OBJC, objc2ssa.CreateBuilder)
}

func compileObjCProject(t *testing.T, files map[string]string) []*ssaapi.Program {
	t.Helper()
	vf := filesys.NewVirtualFs()
	for name, code := range files {
		vf.AddFile(name, code)
	}
	progs, err := ssaapi.ParseProjectWithFS(
		vf,
		ssaapi.WithLanguage(ssaconfig.OBJC),
		ssaapi.WithMemory(),
	)
	require.NoError(t, err)
	require.NotEmpty(t, progs)
	return progs
}
