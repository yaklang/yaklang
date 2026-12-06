package tests

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestSpreadSnapshotAndNullishEvaluation(t *testing.T) {
	code := `const held = 11;
const original = { a: 1, held, rows: [5, 6] };
original.a = 2;
const snapshot = { a: 0, ...original };
original.a = 3;
const { a: copied, held: retained, rows: [, second] } = snapshot;
const { a: replaced } = { ...original, a: 4 };
let calls = 0;
const keep = 0 ?? (calls = 9);
const choose = null ?? 7;
const absent = null;
const optional = absent?.[calls = 99] ?? 13;
const chained = absent?.f(calls = 42)[calls = 43] ?? 19;
const missing = undefined ?? 17;
if (false) { calls = 88; }
const sideEffects = calls;`
	prog, err := ssaapi.Parse(code, ssaapi.WithLanguage(ssaconfig.TS))
	require.NoError(t, err)
	for name, want := range map[string]string{
		"copied": "2", "retained": "11", "second": "6", "replaced": "4",
		"keep": "0", "choose": "7", "optional": "13", "missing": "17", "sideEffects": "0", "chained": "19",
	} {
		values := prog.Ref(name)
		require.Len(t, values, 1, name)
		require.Equal(t, want, values[0].String(), name)
	}
}

func TestThenChainKeepsCallbackResult(t *testing.T) {
	prog, err := ssaapi.Parse(`async function produce(): Promise<string> { return "seed"; }
produce().then(val => val).then(next => observe(next));`, ssaapi.WithLanguage(ssaconfig.TS))
	require.NoError(t, err)
	res, err := prog.SyntaxFlowWithError(`observe(* #-> as $origin)`)
	require.NoError(t, err)
	require.Contains(t, res.GetValues("origin").String(), "seed")
}

func TestSpreadOfParameterPreservesInputAndExplicitOverride(t *testing.T) {
	prog, err := ssaapi.Parse(`function handler(req) {
		const copy = { ...req.body, fixed: "public" };
		observe(copy, copy.fixed);
	}`, ssaapi.WithLanguage(ssaconfig.TS))
	require.NoError(t, err)
	calls := prog.Ref("observe").GetUsers()
	require.Len(t, calls, 1)
	args := calls[0].GetCallArgs()
	require.Len(t, args, 2)
	sources := args[0].GetMask()
	require.Len(t, sources, 1)
	require.Equal(t, "body", sources[0].GetKey().GetConstValue())
	require.Equal(t, "public", args[1].GetConstValue())
}

func TestAwaitNonPromiseKeepsParameter(t *testing.T) {
	prog, err := ssaapi.Parse(`async function run(input: string) {
		const copy = await input;
		use(copy);
	}`, ssaapi.WithLanguage(ssaconfig.TS))
	require.NoError(t, err)
	input, copy := prog.Ref("input"), prog.Ref("copy")
	require.Len(t, input, 1)
	require.Len(t, copy, 1)
	require.Equal(t, input[0].GetId(), copy[0].GetId())
}

func TestMiddlewareDestructuredInputInTemplate(t *testing.T) {
	code := "register((req, res, next) => { const {id} = req.body; const render = () => `user:${id}`; res.send(render()); next(); });"
	prog, err := ssaapi.Parse(code, ssaapi.WithLanguage(ssaconfig.TS))
	require.NoError(t, err)
	id := prog.Ref("id")
	require.Contains(t, id.String(), ".id")
	res, err := prog.SyntaxFlowWithError(`*.send(* #-> as $origin)`)
	require.NoError(t, err)
	origins := res.GetValues("origin").String()
	require.Contains(t, origins, "user:")
	require.Contains(t, origins, "req")
}
