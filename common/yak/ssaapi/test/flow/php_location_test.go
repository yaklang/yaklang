package flow_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestPHPCallAfterNamespaceClassReference(t *testing.T) {
	flow.WithProgram(t, ssaconfig.PHP, func(t *testing.T, opts ...ssaconfig.Option) (*ssaapi.Program, error) {
		fs := filesys.NewVirtualFs()
		fs.AddFile("Cache.php", `<?php
namespace Example;
class Cache {
    public function read() { return 1; }
}`)
		fs.AddFile("Service.php", `<?php
namespace Example;
class Service {
    protected static $types = [Cache::class];
    public function load() {
        probeMark(101);
    }
}`)
		progs, err := ssaapi.ParseProjectWithFS(fs, opts...)
		require.NoError(t, err)
		require.Len(t, progs, 1)
		return progs[0], nil
	}, func(t *testing.T, prog *ssaapi.Program) {
		res, err := prog.SyntaxFlowWithError("probeMark(* as $args) as $calls")
		require.NoError(t, err)
		calls := res.GetValues("calls")
		require.Len(t, calls, 1)
		r := calls[0].GetRange()
		require.NotNil(t, r)
		require.Equal(t, "Service.php", r.GetEditor().GetFilename())
		require.Equal(t, 6, r.GetStart().GetLine())
		require.Contains(t, r.GetText(), "probeMark(101)")
	})
}
