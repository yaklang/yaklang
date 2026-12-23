package flow_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestPHPSharedNamespaceAcrossDirectories(t *testing.T) {
	const files = 12
	const methods = 8
	flow.WithProgram(t, ssaconfig.PHP, func(t *testing.T, opts ...ssaconfig.Option) (*ssaapi.Program, error) {
		fs := filesys.NewVirtualFs()
		for i := 0; i < files; i++ {
			var src strings.Builder
			fmt.Fprintf(&src, "<?php\nnamespace Shared;\nclass C%d {\n", i)
			src.WriteString(strings.Repeat("\n", i))
			for j := 0; j < methods; j++ {
				fmt.Fprintf(&src, "    public function run%d() { probeMark(%d); }\n", j, i*methods+j)
			}
			src.WriteString("}\n")
			fs.AddFile(fmt.Sprintf("dir%d/C%d.php", i, i), src.String())
		}
		progs, err := ssaapi.ParseProjectWithFS(fs, append(opts, ssaconfig.WithCompileConcurrency(6))...)
		require.NoError(t, err)
		require.Len(t, progs, 1)
		return progs[0], nil
	}, func(t *testing.T, prog *ssaapi.Program) {
		res, err := prog.SyntaxFlowWithError("probeMark(* as $args) as $calls")
		require.NoError(t, err)
		var actual, expected []string
		for _, call := range res.GetValues("calls") {
			r := call.GetRange()
			require.NotNil(t, r)
			actual = append(actual, fmt.Sprintf("%s:%d:%s", r.GetEditor().GetFilename(), r.GetStart().GetLine(), r.GetText()))
		}
		for i := 0; i < files; i++ {
			for j := 0; j < methods; j++ {
				expected = append(expected, fmt.Sprintf("C%d.php:%d:probeMark(%d)", i, 4+i+j, i*methods+j))
			}
		}
		require.ElementsMatch(t, expected, actual)
	})
}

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
