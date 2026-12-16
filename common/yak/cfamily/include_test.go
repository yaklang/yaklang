package cfamily_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/cfamily/preprocess"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func compileIncludes(t *testing.T, lang ssaconfig.Language, files map[string]string) *ssaapi.Program {
	t.Helper()
	fs := filesys.NewVirtualFs()
	for name, src := range files {
		fs.AddFile(name, src)
	}
	ps, err := ssaapi.ParseProjectWithFS(fs, ssaapi.WithLanguage(lang), ssaapi.WithMemory(true),
		ssaapi.WithEnableCache(false), ssaapi.WithIgnoreSyntaxError(false))
	require.NoError(t, err)
	require.Len(t, ps, 1)
	t.Cleanup(func() { ps[0].Close() })
	return ps[0]
}

func checkIncludes(t *testing.T, p *ssaapi.Program, want map[string]int) {
	t.Helper()
	for query, count := range want {
		r, err := p.SyntaxFlowWithError(query)
		require.NoError(t, err, query)
		require.NotNil(t, r)
		require.Empty(t, r.GetErrors(), query)
		require.Equal(t, p.Program.CompileIncomplete(), r.IsIncomplete(), query)
		require.Len(t, r.GetValues("v"), count, query)
	}
}

func TestCRepeatedIncludeDispatch(t *testing.T) {
	for _, once := range []bool{false, true} {
		body, calls := "ROW(alpha)\nROW(beta)\n", 1
		if once {
			body, calls = "#pragma once\n"+body, 0
		}
		p := compileIncludes(t, ssaconfig.C, map[string]string{
			"rows.h": body,
			"main.c": `#define ROW(k) int visit_##k(int n) { return n + 1; }
#include "rows.h"
#undef ROW
int dispatch(int n) {
    int result = 0;
#define ROW(k) result += visit_##k(n);
#include "rows.h"
#undef ROW
    return result;
}
int read_number(void) { return 1; }
void report(int n) {}
int main(void) { report(dispatch(read_number())); return 0; }`,
		})
		require.False(t, p.Program.CompileIncomplete())
		checkIncludes(t, p, map[string]int{
			"visit_alpha?{opcode: function} as $v":                          1,
			"visit_beta?{opcode: function} as $v":                           1,
			"visit_alpha(* as $v)":                                          calls,
			"visit_beta(* as $v)":                                           calls,
			"visit_gamma(* as $v)":                                          0,
			`read_number() as $src; report(* #{until: "* & $src"}-> as $v)`: calls,
		})
	}
}

func TestCppRepeatedIncludeNamespace(t *testing.T) {
	p := compileIncludes(t, ssaconfig.CPP, map[string]string{
		"body.inl": "namespace IMPL { int encode(int n) { return n * 2; } }",
		"main.cpp": `#define IMPL first
#include "body.inl"
#undef IMPL
#define IMPL second
#include "body.inl"
int seed() { return 2; }
void report(int n) {}
int main() { report(second::encode(seed())); return 0; }`,
	})
	require.False(t, p.Program.CompileIncomplete())
	checkIncludes(t, p, map[string]int{
		`*?{opcode: function}?{have: "first::encode"} as $v`:     1,
		`*?{opcode: function}?{have: "second::encode"} as $v`:    1,
		`*?{opcode: function}?{have: "IMPL::encode"} as $v`:      0,
		`seed() as $src; report(* #{until: "* & $src"}-> as $v)`: 1,
	})
}

func TestIncludeFanoutMarksIncomplete(t *testing.T) {
	p := compileIncludes(t, ssaconfig.C, map[string]string{
		"leaf.h": "/* no code */",
		"many.h": strings.Repeat("#include \"leaf.h\"\n", 64),
		"bad.c":  strings.Repeat("#include \"many.h\"\n", 64) + "int partial(void) {return 0;}",
		"good.c": "int healthy(void) {return 1;}",
	})
	d := p.Program.CompileDiagnostics()
	require.True(t, d.Incomplete())
	require.Equal(t, 1, d.FileErrors)
	require.Len(t, d.Examples, 1)
	require.Contains(t, d.Examples[0].Message, preprocess.ErrIncludeBudget.Error())
	checkIncludes(t, p, map[string]int{
		"healthy?{opcode: function} as $v": 1,
		"partial?{opcode: function} as $v": 0,
	})
}
