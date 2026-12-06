package ssaapi_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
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
$phi #-> as $definitions
$phi #{until: "*?{opcode: const}"}-> as $safeDefs
$phi #{until: "* & $source"}-> as $unsafe
mixedSink(* #{until: "* & $source"}-> as $mixed)
guardedSink(* #{until: "* & $source"}-> as $guarded)
initialSink(* #{until: "* & $source"}-> as $initial)
`)
			require.NoError(t, err)
			require.Len(t, result.GetValues("phi"), 1)
			var hasControlInput bool
			for _, value := range result.GetValues("definitions") {
				if value.GetConstValue() == nil && !value.IsPhi() {
					hasControlInput = true
				}
			}
			require.True(t, hasControlInput)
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

func TestJavaCallPhiUsesConstantArgument(t *testing.T) {
	const code = `class Example {
    static String select(int mode, String input) {
        String result;
        if (mode > 0) result = input;
        else result = "fixed";
        return result;
    }
    static String selectBoolean(boolean enabled, String input) {
        String result = input;
        if (!enabled) result = "fixed";
        return result;
    }
    void run(int unknown, Formatter formatter) {
        String input = source();
        liveSink(select(1, input));
        safeSink(select(-1, input));
        unknownSink(select(unknown, input));
        booleanSink(selectBoolean(false, input));
        dispatchSink(formatter.format(input));
        safeDispatchSink(formatter.format("fixed"));
    }
}
interface Formatter {
    String format(String input);
}
class IdentityFormatter implements Formatter {
    public String format(String input) { return input; }
}`
	for _, tc := range []struct {
		name   string
		memory bool
	}{{"memory", true}, {"reload", false}} {
		t.Run(tc.name, func(t *testing.T) {
			name := uuid.NewString()
			prog, err := ssaapi.Parse(code, ssaapi.WithLanguage(ssaconfig.JAVA), ssaapi.WithProgramName(name), ssaconfig.WithCompileMemoryCompile(tc.memory))
			require.NoError(t, err)
			if !tc.memory {
				t.Cleanup(func() { ssadb.DeleteProgram(ssadb.GetDB(), name) })
				prog, err = ssaapi.FromDatabase(name)
				require.NoError(t, err)
			}
			result, err := prog.SyntaxFlowWithError(`
source() as $source
liveSink(* #{until: "* & $source"}-> as $live)
safeSink(* #{until: "* & $source"}-> as $safe)
unknownSink(* #{until: "* & $source"}-> as $unknown)
booleanSink(* #{until: "* & $source"}-> as $boolean)
dispatchSink(* #{until: "* & $source"}-> as $dispatch)
safeDispatchSink(* #{until: "* & $source"}-> as $safeDispatch)
`)
			require.NoError(t, err)
			require.Len(t, result.GetValues("live"), 1)
			require.Len(t, result.GetValues("unknown"), 1)
			require.Empty(t, result.GetValues("safe"))
			require.Empty(t, result.GetValues("boolean"))
			require.Len(t, result.GetValues("dispatch"), 1)
			require.Empty(t, result.GetValues("safeDispatch"))
		})
	}
}

func TestJavaCallPhiKeepsBoxedReferenceBranches(t *testing.T) {
	const code = `class Example {
    static String boxed(Object left, Object right, String input) {
        String result;
        if (left == right) result = "fixed";
        else result = input;
        return result;
    }
    static String primitive(int left, long right, String input) {
        String result;
        if (left == right) result = "fixed";
        else result = input;
        return result;
    }
    void run() {
        String input = source();
        boxedSink(boxed(1, 1L, input));
        primitiveSink(primitive(1, 1L, input));
    }
}`
	prog, err := ssaapi.Parse(code, ssaapi.WithLanguage(ssaconfig.JAVA), ssaapi.WithMemory())
	require.NoError(t, err)
	result, err := prog.SyntaxFlowWithError(`
source() as $source
boxedSink(* #{until: "* & $source"}-> as $boxed)
primitiveSink(* #{until: "* & $source"}-> as $primitive)
`)
	require.NoError(t, err)
	require.Len(t, result.GetValues("boxed"), 1)
	require.Empty(t, result.GetValues("primitive"))
}
