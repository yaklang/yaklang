package ssaapi

import (
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// The same index syntax can select a return slot or an element in a
// returned object. Check both orientations and both positive and negative
// sources after a real reload, including the zero slot.
func TestReturnProjectionFlow(t *testing.T) {
	for _, tc := range []struct {
		name, function, read string
	}{
		{"slice", "func pair(a, b int) []int { return []int{a, b} }", "v := pair(%s)\n observe(v[%d])"},
		{"slots", "func pair(a, b int) (int, int) { return a, b }", "v0,v1 := pair(%s)\n _,_=v0,v1\n observe(v%d)"},
	} {
		for source, arguments := range []string{"origin(), 1", "1, origin()"} {
			for _, index := range []int{0, 1} {
				code := fmt.Sprintf(`package demo
func origin() int { return 42 }
func observe(v int) {}
%s
func demo(){
 %s
}
`, tc.function, fmt.Sprintf(tc.read, arguments, index))
				for _, mode := range []string{"memory", "reload"} {
					t.Run(fmt.Sprintf("%s/%d-to-%d/%s", tc.name, source, index, mode), func(t *testing.T) {
						checkReturnProjectionFlow(t, code, mode, source == index)
					})
				}
			}
		}
	}
}

func checkReturnProjectionFlow(t *testing.T, code, mode string, want bool) {
	t.Helper()
	fs := filesys.NewVirtualFs()
	fs.AddFile("demo.go", code)
	name := ""
	if mode == "reload" {
		name = uuid.NewString()
		defer func() { ssadb.DeleteProgram(ssadb.GetDB(), name) }()
	}
	ps, err := ParseProjectWithFS(fs, WithLanguage(ssaconfig.GO), WithMemory(mode == "memory"), WithProgramName(name), WithEnableCache(false))
	require.NoError(t, err)
	require.Len(t, ps, 1)
	p := ps[0]
	defer p.Close()
	if mode == "reload" {
		ProgramCache.Remove(name)
		defer ProgramCache.Remove(name)
		p, err = FromDatabase(name)
		require.NoError(t, err)
		require.True(t, p.IsFromDatabase())
		defer p.Close()
	}
	r, err := p.SyntaxFlowWithError(`origin() as $start
observe(* as $args) as $end
observe(* #{until: "* & $start"}-> as $back)
$start -{until: "* & $end"}-> as $forward`)
	require.NoError(t, err)
	require.Empty(t, r.GetErrors())
	for _, name := range []string{"start", "args", "end"} {
		require.Len(t, r.GetValues(name), 1, name)
	}
	for _, name := range []string{"back", "forward"} {
		require.Equal(t, want, len(r.GetValues(name)) > 0, name)
	}
}
