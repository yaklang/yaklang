package csharp2ssa_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestInterpolatedParameterKeepsNumericType(t *testing.T) {
	for _, literal := range []string{`$"{count}"`, `$@"{count}"`} {
		code := `class Counter {
			static void Inspect(int count) {
				var text = ` + literal + `;
				println(text);
				println(count);
			}
		}`
		prog, err := ssaapi.Parse(code, ssaapi.WithLanguage(ssaconfig.CSHARP))
		require.NoError(t, err)
		calls := prog.Ref("println").GetUsers()
		require.Len(t, calls, 2)
		formatted, source := calls[0].GetOperand(1), calls[1].GetOperand(1)
		require.Equal(t, ssa.NumberTypeKind, source.GetTypeKind())
		require.Equal(t, ssa.StringTypeKind, formatted.GetTypeKind())
		require.Equal(t, source.GetId(), formatted.GetOperand(0).GetId())
	}
}

func TestQueryProjectionFormatsRangeVariable(t *testing.T) {
	code := `class Renderer {
		static void Run(string[] values) {
			var projected = from item in values select string.Format("({0})", item);
			println(projected);
		}
	}`
	prog, err := ssaapi.Parse(code, ssaapi.WithLanguage(ssaconfig.CSHARP))
	require.NoError(t, err)
	res, err := prog.SyntaxFlowWithError(`*.Format() as $formatted`)
	require.NoError(t, err)
	formatted := res.GetValues("formatted")
	require.Len(t, formatted, 1)
	require.Equal(t, ssa.StringTypeKind, formatted[0].GetTypeKind())
	args := formatted[0].GetCallArgs()
	require.Len(t, args, 2)
	require.Equal(t, "({0})", args[0].GetConstValue())
	require.Equal(t, "Parameter-item", args[1].String())
}

func TestPropertyIndexerBranchFlow(t *testing.T) {
	code := `class Box {
		public string Value { get { return readValue(); } set { saveValue(value); } }
		static void Inspect(dynamic request) {
			var box = new Box();
			if (false) { box.Value = discarded(request.Form["discard"]); }
			var input = request.Form["keep"];
			box.Value = input;
			println(box.Value);
		}
	}`
	prog, err := ssaapi.Parse(code, ssaapi.WithLanguage(ssaconfig.CSHARP))
	require.NoError(t, err)
	result, err := prog.SyntaxFlowWithError(`saveValue(* #-> as $stored); println(* #-> as $read)`)
	require.NoError(t, err)
	require.Contains(t, result.GetValues("read").String(), "readValue")
	require.Contains(t, result.GetValues("stored").String(), "Parameter-request")
	input := prog.Ref("input")
	require.Len(t, input, 1)
	var memberKeys []any
	for _, pair := range input[0].GetObjectKeyPairs() {
		memberKeys = append(memberKeys, pair[1].GetConstValue())
	}
	require.Contains(t, memberKeys, "keep")
	require.Empty(t, prog.Ref("discarded").GetUsers())
}
