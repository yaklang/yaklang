package csharp2ssa_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestCollectionExpressionSpreadPreservesElementOrder(t *testing.T) {
	code := `class Program {
		static void Main() {
			string[] source = ["middle-a", "middle-b"];
			string[] combined = ["start", ..source, "end"];
			println(combined[0]);
			println(combined[1]);
			println(combined[2]);
			println(combined[3]);
		}
	}`
	prog, err := ssaapi.Parse(code, ssaapi.WithLanguage(ssaconfig.CSHARP))
	require.NoError(t, err)

	calls := prog.Ref("println").GetUsers()
	require.Len(t, calls, 4)
	for index, want := range []string{"start", "middle-a", "middle-b", "end"} {
		require.Equal(t, want, calls[index].GetOperand(1).GetConstValue(), "collection element %d", index)
	}
}

func TestCollectionExpressionUnknownSpreadKeepsOnlyExactPrefix(t *testing.T) {
	tests := []struct {
		name string
		code string
	}{
		{
			name: "dynamic length",
			code: `class Program {
				static void Inspect(string[] source) {
					string[] combined = ["prefix", ..source, "suffix"];
					println(combined[0]);
				}
			}`,
		},
		{
			name: "implicit slots",
			code: `class Program {
				static void Inspect() {
					string[] source = new string[2];
					string[] combined = ["prefix", ..source, "suffix"];
					println(combined[0]);
				}
			}`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			prog, err := ssaapi.Parse(test.code, ssaapi.WithLanguage(ssaconfig.CSHARP))
			require.NoError(t, err)

			calls := prog.Ref("println").GetUsers()
			require.Len(t, calls, 1)
			require.Equal(t, "prefix", calls[0].GetOperand(1).GetConstValue())

			combined := prog.Ref("combined")
			require.Len(t, combined, 1)
			var value ssa.Instruction = combined[0].GetSSAInst()
			for {
				cast, ok := ssa.ToTypeCast(value)
				if !ok {
					break
				}
				operand, ok := cast.GetValueById(cast.Value)
				require.True(t, ok)
				value = operand
			}
			collection, ok := ssa.ToMake(value)
			require.True(t, ok)
			require.Zero(t, collection.Len, "unknown spread must not claim a fixed result length")

			pairs := ssa.GetLastWinsMemberPairs(collection)
			require.Len(t, pairs, 1, "only the prefix has a deterministic index")
			index, ok := ssa.ToConstInst(pairs[0].Key)
			require.True(t, ok)
			require.EqualValues(t, 0, index.GetRawValue())

			masks := collection.GetMask()
			require.Len(t, masks, 2, "spread and suffix flows must remain attached")
			hasSuffix := false
			for _, mask := range masks {
				if constant, ok := ssa.ToConstInst(mask); ok && constant.GetRawValue() == "suffix" {
					hasSuffix = true
				}
			}
			require.True(t, hasSuffix)
		})
	}
}
