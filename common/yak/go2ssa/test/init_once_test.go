package test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/ssatest"
)

// buildGoProgram compiles a single Go package and fails the test on any
// compile diagnostic of kind ssa.Error.
func buildGoProgram(t *testing.T, files map[string]string, check func(t *testing.T, prog *ssaapi.Program)) {
	t.Helper()

	fs := filesys.NewVirtualFs()
	fs.AddFile("go.mod", "module example.com/initglobals\n\ngo 1.22\n")
	for name, body := range files {
		fs.AddFile(name, body)
	}
	ssatest.CheckWithFS(fs, t, func(programs ssaapi.Programs) error {
		require.Len(t, programs, 1)
		prog := programs[0]
		for _, diagnostic := range prog.GetErrors() {
			assert.NotEqual(t, ssa.Error, diagnostic.Kind, diagnostic.Message)
		}
		check(t, prog)
		return nil
	}, ssaapi.WithLanguage(ssaconfig.GO))
}

// init() bodies used to be compiled twice: once synchronously from the
// pre-handler and once from the normal declaration build.  The second build
// registered a second function for every anonymous function inside the init
// body, so a closure declared in init() appeared twice with the same source
// range.  Build the init body once, after the whole pre-handler pass, and each
// closure appears exactly once.
func TestGoInitFunctionIsBuiltOncePerFile(t *testing.T) {
	buildGoProgram(t, map[string]string{
		"a.go": `package main

var first = 1

func init() {
	apply := func() { first = 10 }
	apply()
}
`,
		"b.go": `package main

var second = 2

func init() {
	apply := func() { second = 20 }
	apply()
}

func main() { println(first + second) }
`,
	}, func(t *testing.T, prog *ssaapi.Program) {
		apply := prog.Ref("apply")
		require.Len(t, apply, 2, "each init body builds its closure once")

		seen := make(map[string]struct{}, len(apply))
		for _, closure := range apply {
			r := closure.GetRange()
			require.NotNil(t, r)
			key := r.String()
			require.NotContains(t, seen, key, "duplicate closure body %s", key)
			seen[key] = struct{}{}
		}
	})
}
