package ssaapi_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestJavaClassFlagKeepsAlternativeCalls(t *testing.T) {
	prog, err := ssaapi.Parse(`class Dispatch {
		private static final boolean ENABLED = true;
		Object select(String input) {
			if (ENABLED) return primary(input);
			return fallback(input);
		}
		void local(String input) {
			boolean enabled = true;
			if (enabled) primary(input);
			else dead(input);
		}
	}`, ssaapi.WithLanguage(ssaconfig.JAVA))
	require.NoError(t, err)
	result, err := prog.SyntaxFlowWithError(`
primary() as $primary
fallback() as $fallback
dead() as $dead
`)
	require.NoError(t, err)
	require.Len(t, result.GetValues("primary"), 2)
	require.Len(t, result.GetValues("fallback"), 1)
	require.Empty(t, result.GetValues("dead"))
}

func TestConstantControlFlowModeParity(t *testing.T) {
	for _, tc := range []struct {
		language ssaconfig.Language
		source   string
	}{
		{ssaconfig.JAVA, `class Demo {
	void test(boolean unknown) {
		String input = source();
		int n = 86;
		String result = input;
		if ((7 * 42) - n > 200) result = "safe";
		else dead(input);
		safeSink(result);
		if (false) dead(input);
		else if (unknown) keep(input);
		else if (true) keep("reachable");
		else dead(input);
		safeSink(10 / 4 == 2 && !(11 % 4 != 3) ? "safe" : dead(input));
		safeSink(2147483647 + 1 < 0 ? "wrapped" : dead(input));
		char key = "ABC".charAt(1);
		switch (key) {
		case 'A': result = input; dead(input); break;
		case 'B': result = "safe"; break;
		case 'C': result = input; dead(input); break;
		default: dead(input);
		}
		safeSink(result);
		java.util.Map<String, String> map = new java.util.HashMap<String, String>();
		map.put("key", input);
		map.put("key", "overwritten");
		safeSink(map.get("key"));
		java.util.List<String> list = new java.util.ArrayList<String>();
		list.add("first");
		list.add(input);
		list.add("last");
		list.remove(0);
		safeSink(list.get(1));
		if (unknown) result = input;
		liveSink(result);
	}
}`},
		{ssaconfig.PYTHON, `def test(unknown):
    data = source()
    n = 86
    result = data
    if (7 * 42) - n > 200:
        result = "safe"
    else:
        dead(data)
    safeSink(result)
    if False:
        dead(data)
    elif unknown:
        keep(data)
    elif True:
        keep("reachable")
    else:
        dead(data)
    safeSink("safe" if 5 / 2 == 2.5 and -5 // 2 == -3 and -5 % 2 == 1 else dead(data))
    safeSink("safe" if ("0" or dead(data)) and not "" else dead(data))
    items = {"key": data, "other": data}
    items["key"] = "safe"
    safeSink(items["key"])
    liveSink(items["other"])
`},
	} {
		t.Run(string(tc.language), func(t *testing.T) {
			var expected map[string][]string
			for _, memory := range []bool{true, false} {
				name := uuid.NewString()
				prog, err := ssaapi.Parse(tc.source, ssaapi.WithLanguage(tc.language), ssaapi.WithProgramName(name),
					ssaconfig.WithCompileMemoryCompile(memory))
				require.NoError(t, err)
				if !memory {
					t.Cleanup(func() { ssadb.DeleteProgram(ssadb.GetDB(), name) })
					prog, err = ssaapi.FromDatabase(name)
					require.NoError(t, err)
				}
				result, err := prog.SyntaxFlowWithError(`
test<getFormalParams> as $params
source() as $source
dead() as $dead
keep() as $keep
safeSink(* #{until: "* & $source"}-> as $unsafe)
liveSink(* #{until: "* & $source"}-> as $live)
safeSink(* as $safeArgs)
`)
				require.NoError(t, err)
				require.NotEmpty(t, result.GetValues("params"))
				require.Empty(t, result.GetValues("dead"))
				require.Len(t, result.GetValues("keep"), 2)
				require.Empty(t, result.GetValues("unsafe"))
				require.Len(t, result.GetValues("live"), 1)
				require.NotEmpty(t, result.GetValues("safeArgs"))
				got := make(map[string][]string)
				for _, symbol := range []string{"params", "source", "keep", "live", "safeArgs"} {
					for _, value := range result.GetValues(symbol) {
						got[symbol] = append(got[symbol], value.String())
					}
				}
				if memory {
					expected = got
				} else {
					for symbol, values := range expected {
						require.ElementsMatch(t, values, got[symbol], symbol)
					}
				}
			}
		})
	}
}

func TestMemoryRiskCallbackSkipsAuditGraph(t *testing.T) {
	prog, err := ssaapi.Parse(`println("hit")`, ssaapi.WithProgramName(uuid.NewString()), ssaconfig.WithCompileMemoryCompile(true))
	require.NoError(t, err)
	var riskCount, auditCount int
	result, err := prog.SyntaxFlowWithError("println(* as $hit)\nalert $hit",
		ssaapi.QueryWithMemory(), ssaapi.QueryWithOnRisk(func(_ *schema.SSARisk, audits ...func(*gorm.DB) error) {
			riskCount++
			auditCount += len(audits)
		}))
	require.NoError(t, err)
	require.Equal(t, 1, result.RiskCount())
	require.Equal(t, 1, riskCount)
	require.Zero(t, auditCount)
}

func TestWrapperFieldFlow(t *testing.T) {
	for _, tc := range []struct {
		language ssaconfig.Language
		source   string
	}{
		{ssaconfig.JAVA, `class Request {
	String read() { return source(); }
}
class Wrapper {
	Request request;
	Wrapper(Request request) { this.request = request; }
	String read() { return request.read(); }
	String safe() { return "fixed"; }
}
class Main {
	void test() {
		Wrapper w = new Wrapper(new Request());
		liveSink(w.read());
		safeSink(w.safe());
	}
}`},
		{ssaconfig.PYTHON, `class Request:
    def read(self):
        return source()
class Wrapper:
    request: Request
    def __init__(self, request: Request):
        self.request = request
    def read(self):
        return self.request.read()
    def safe(self):
        return "fixed"
def test():
    w = Wrapper(Request())
    liveSink(w.read())
    safeSink(w.safe())
`},
		{ssaconfig.GO, `package main
type Parameters struct { Input string }
type Route struct { Handler func(Parameters) string }
func invoke(route Route, p Parameters) string { return route.Handler(p) }
func read(p Parameters) string { return p.Input }
func safe(p Parameters) string { return "fixed" }
func test() {
    p := Parameters{Input: source()}
    liveSink(invoke(Route{Handler: read}, p))
    safeSink(invoke(Route{Handler: safe}, p))
}
`},
	} {
		t.Run(string(tc.language), func(t *testing.T) {
			prog, err := ssaapi.Parse(tc.source, ssaapi.WithLanguage(tc.language))
			require.NoError(t, err)
			result, err := prog.SyntaxFlowWithError(`
source() as $source
liveSink(* #{until: "* & $source"}-> as $live)
safeSink(* #{until: "* & $source"}-> as $unsafe)
`)
			require.NoError(t, err)
			require.Len(t, result.GetValues("source"), 1)
			require.Len(t, result.GetValues("live"), 1)
			require.Empty(t, result.GetValues("unsafe"))
		})
	}
}
