package ssaapi_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestLiteralPhiDataflow(t *testing.T) {
	for _, tc := range []struct {
		language ssaconfig.Language
		code     string
	}{
		{ssaconfig.JAVA, `class Example {
    void run(boolean unknown) {
        String user = source();
        String value = "a";
        if (user != null) value = "b";
        safeSink(value);
        if (unknown) value = user; else value = "b";
        mixedSink(value);
        if (user != null) value = user; else value = "b";
        guardedSink(value);
        value = user;
        if (unknown) value = "b";
        initialSink(value);
    }
}`},
		{ssaconfig.PYTHON, `def run(unknown):
    user = source()
    value = "a"
    if user:
        value = "b"
    safeSink(value)
    if unknown:
        value = user
    else:
        value = "b"
    mixedSink(value)
    if user:
        value = user
    else:
        value = "b"
    guardedSink(value)
    value = user
    if unknown:
        value = "b"
    initialSink(value)
`},
	} {
		t.Run(string(tc.language), func(t *testing.T) {
			prog, err := ssaapi.Parse(tc.code, ssaapi.WithLanguage(tc.language), ssaapi.WithMemory())
			require.NoError(t, err)
			result, err := prog.SyntaxFlowWithError(`
source() as $source
safeSink(*?{opcode: phi} as $phi)
$phi #-> as $safeDefs
$phi #{until: "* & $source"}-> as $unsafe
mixedSink(* #{until: "* & $source"}-> as $mixed)
guardedSink(* #{until: "* & $source"}-> as $guarded)
initialSink(* #{until: "* & $source"}-> as $initial)
`)
			require.NoError(t, err)
			require.Len(t, result.GetValues("phi"), 1)
			var literals []any
			for _, value := range result.GetValues("safeDefs") {
				literals = append(literals, value.GetConstValue())
			}
			require.ElementsMatch(t, []any{"a", "b"}, literals)
			require.Empty(t, result.GetValues("unsafe"))
			for _, sink := range []string{"mixed", "guarded", "initial"} {
				require.Len(t, result.GetValues(sink), 1, sink)
			}
		})
	}
}
