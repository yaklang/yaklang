package ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

func TestParameterMemberIdentityRoundTrip(t *testing.T) {
	for _, v := range []parameterMemberInner{
		{ObjectName: "src", MemberCallKind: ParameterMemberCall, MemberCallObjectIndex: 1, MemberCallKey: 21, depth: 1},
		{ObjectName: "ref", MemberCallKind: FreeValueMemberCall, MemberCallObjectName: "ref", MemberCallKey: 22, depth: 1},
		{MemberCallKind: MoreParameterMember, MemberCallObjectName: "#9.inner", MemberCallObjectIndex: 2, MemberCallKey: 23, depth: 3},
	} {
		t.Run(v.ObjectName+v.MemberCallObjectName, func(t *testing.T) {
			row := &ssadb.IrCode{}
			before := &ParameterMember{FormalParameterIndex: 3, parameterMemberInner: &v}
			row.SetExtraInfo(marshalExtraInformation(before))
			got := &ParameterMember{parameterMemberInner: &parameterMemberInner{}}
			unmarshalExtraInformation(nil, got, row)
			require.Equal(t, before.FormalParameterIndex, got.FormalParameterIndex)
			require.Equal(t, before.parameterMemberInner, got.parameterMemberInner)
		})
	}
	t.Run("old row", func(t *testing.T) {
		row := &ssadb.IrCode{}
		row.SetExtraInfo(map[string]any{"formalParamMember_index": 4, "member_call_index": 2, "member_call_key": 14, "member_call_kind": ParameterMemberCall})
		got := &ParameterMember{parameterMemberInner: &parameterMemberInner{}}
		unmarshalExtraInformation(nil, got, row)
		require.Equal(t, 4, got.FormalParameterIndex)
		require.Equal(t, int64(14), got.MemberCallKey)
		require.Equal(t, ParameterMemberCall, got.MemberCallKind)
	})
}

func TestNestedFunctionMetadataRoundTrip(t *testing.T) {
	for _, parent := range []int64{0, 13, 98765} {
		row := &ssadb.IrCode{}
		effect := &FunctionSideEffect{Name: "record", parameterMemberInner: &parameterMemberInner{
			MemberCallKind: MoreParameterMember, MemberCallKey: 3, MemberCallObjectName: "record.data", depth: 2,
		}}
		fn := &Function{parent: parent, SideEffects: []*FunctionSideEffect{effect}}
		row.SetExtraInfo(marshalExtraInformation(fn))
		got := &Function{}
		unmarshalExtraInformation(nil, got, row)
		require.Equal(t, parent, got.parent)
		require.Len(t, got.SideEffects, 1)
		require.Equal(t, effect.parameterMemberInner, got.SideEffects[0].parameterMemberInner)
	}
}

func TestFreeValueVersionsRoundTrip(t *testing.T) {
	for _, versions := range [][]int64{{9}, {18, 5}, {13, 9, 42, 2}} {
		fn := &Function{FreeValues: make(map[*Variable]int64)}
		add := func(name string, id int64) {
			fn.FreeValues[NewVariable(int(id), name, false, nil).(*Variable)] = id
		}
		add("separate", 7)
		first := versions[0]
		for _, id := range versions {
			add("counter", id)
			if id < first {
				first = id
			}
		}
		row := &ssadb.IrCode{}
		row.SetExtraInfo(marshalExtraInformation(fn))
		extra := row.GetExtraInfo()
		_, more := extra["free_value_versions"]
		require.Equal(t, len(versions) > 1, more)
		require.Equal(t, float64(first), extra["free_values"].(map[string]any)["counter"])
		restored := &Function{}
		unmarshalExtraInformation(nil, restored, row)
		byName := make(map[string][]int64)
		for key, id := range restored.FreeValues {
			byName[key.GetName()] = append(byName[key.GetName()], id)
		}
		require.ElementsMatch(t, versions, byName["counter"])
		require.Equal(t, []int64{7}, byName["separate"])
		again := &ssadb.IrCode{}
		again.SetExtraInfo(marshalExtraInformation(restored))
		require.Equal(t, row.ExtraInformation, again.ExtraInformation)
	}
}

func TestPlaceholderIndexRoundTrip(t *testing.T) {
	for _, raw := range []any{0, 1, int8(-2), int64(1<<54 + 3), int64(-1 << 63), ^uint64(0), 1.0, 0.25, "1", false} {
		original := NewConst(raw, true)
		row := &ssadb.IrCode{ConstType: string(original.ConstType)}
		row.SetExtraInfo(marshalExtraInformation(original))
		got := &ConstInst{}
		unmarshalExtraInformation(nil, got, row)
		require.Equal(t, ConstTypePlaceholder, got.ConstType)
		require.Equal(t, original.IsInteger(), got.IsInteger(), "%T %v", raw, raw)
		if original.IsInteger() {
			diff, ok := got.CompareInt(original.Const)
			require.True(t, ok)
			require.Zero(t, diff)
		} else {
			require.Equal(t, raw, got.GetRawValue())
		}
	}
	// A legacy or unrecognized type tag cannot prove integer identity.
	for _, extra := range []map[string]any{
		{"const_value": "1"}, {"const_value": "1", "const_integer": "bad"},
	} {
		row := &ssadb.IrCode{ConstType: string(ConstTypePlaceholder)}
		row.SetExtraInfo(extra)
		restored := &ConstInst{}
		unmarshalExtraInformation(nil, restored, row)
		require.Equal(t, "1", restored.GetRawValue())
	}
}
