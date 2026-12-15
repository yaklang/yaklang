package ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDeferredRecordTerminator(t *testing.T) {
	for _, closeBlock := range []string{"return", "jump", "if", "open"} {
		t.Run(closeBlock, func(t *testing.T) {
			p := newDeferredBuildTestProgram(t, "deferred-record-"+closeBlock)
			b := p.GetAndCreateFunctionBuilder("", string(MainFunctionName))
			block := b.CurrentBlock
			initial := len(block.Insts)
			var end Instruction
			switch closeBlock {
			case "return":
				end = b.EmitReturn(nil)
			case "jump":
				end = b.EmitJump(b.Function.NewBasicBlock("next"))
			case "if":
				end = b.EmitIf()
			}
			field := b.EmitConstInst("child")
			recv := b.EmitMakeBuildWithType(NewObjectType(), nil, nil)
			child := b.EmitMakeBuildWithType(NewObjectType(), nil, nil)
			want := []int64{field.GetId(), recv.GetId(), child.GetId()}
			if end != nil {
				want = append(want, end.GetId())
			}
			require.Equal(t, want, block.Insts[initial:])
			require.Same(t, block, child.GetBlock())
		})
	}
}

func TestUnresolvedMethodConsumer(t *testing.T) {
	for _, tc := range []struct {
		name               string
		parallel, declared bool
	}{
		{"separate", true, false}, {"declared", true, true}, {"shared", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := newDeferredBuildTestProgram(t, "method-consumer-"+tc.name)
			app.SetConcurrentUnitBuild(tc.parallel)
			build := func(name string) *FunctionBuilder {
				unit := app.NewLibrary(name, []string{name})
				return unit.GetAndCreateFunctionBuilder("", string(MainFunctionName))
			}
			src, first, second := build("src"), build("left"), build("right")
			obj := src.EmitMakeBuildWithType(NewObjectType(), nil, nil)
			owner := first
			if tc.declared {
				owner = src
			}
			key := owner.EmitConstInst("Check")
			method := owner.EmitUndefined("candidate")
			method.SetType(NewFunctionType("Check", nil, CreateNumberType(), false))
			setMemberCallRelationship(obj, key, method)
			require.Equal(t, method.GetId(), first.getFieldValue(obj, first.EmitConstInst("Check"), true).GetId())
			value := second.getFieldValue(obj, second.EmitConstInst("Check"), true)
			require.NotNil(t, value)
			if tc.parallel && !tc.declared {
				require.NotEqual(t, method.GetId(), value.GetId())
				require.Same(t, second.GetProgram(), value.GetFunc().GetProgram())
			} else {
				require.Equal(t, method.GetId(), value.GetId())
			}
		})
	}
}

func TestObjectReservation(t *testing.T) {
	for _, hint := range []int{-1, 0, 3, 4096, 1 << 28} {
		obj := newObjectType(hint)
		require.Empty(t, obj.Keys)
		require.Empty(t, obj.FieldTypes)
		require.Empty(t, obj.keyTypes)
		require.Equal(t, min(max(hint, 0), 4096), cap(obj.Keys))
		require.Equal(t, cap(obj.Keys), cap(obj.keyTypes))
		require.Equal(t, cap(obj.Keys), cap(obj.FieldTypes))
	}
}
