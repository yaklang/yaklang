package sfvm

import (
	"testing"

	"github.com/stretchr/testify/require"
)

type programInstructionTestValue struct {
	*bitVectorValue
	program string
}

func (v *programInstructionTestValue) GetId() int64           { return 16 }
func (v *programInstructionTestValue) GetProgramName() string { return v.program }

func TestValueOperationsDistinguishPrograms(t *testing.T) {
	first := &programInstructionTestValue{bitVectorValue: newBitVectorValue("call"), program: "first"}
	firstAgain := &programInstructionTestValue{bitVectorValue: newBitVectorValue("call"), program: "first"}
	second := &programInstructionTestValue{bitVectorValue: newBitVectorValue("call"), program: "second"}

	both := ValuesOf(first, second)
	require.Equal(t, both, MergeValues(ValuesOf(first, firstAgain, second)))
	require.Equal(t, ValuesOf(second), RemoveValues(both, ValuesOf(firstAgain)))
	require.Equal(t, ValuesOf(first), IntersectValues(both, ValuesOf(firstAgain)))
	require.Equal(t, both, mergeValuesByID(ValuesOf(first), ValuesOf(second), false))
	require.Equal(t, ValuesOf(first), mergeValuesByID(both, ValuesOf(firstAgain), true))

	frame := newSfFrameEx(nil, "", nil, nil, NewConfig())
	frame.Flush()
	frame.GetSymbolTable().Set("selection", ValuesOf(firstAgain))
	frame.stack.Push(both)
	handled, err := frame.execSyntaxFlowOp(&SFI{OpCode: OpIntersectionRef, UnaryStr: "selection"})
	require.NoError(t, err)
	require.True(t, handled)
	require.Equal(t, ValuesOf(first), frame.stack.Pop())

	assignLocalAnchorBitVector(ValuesOf(first, firstAgain, second), 0)
	require.True(t, first.GetAnchorBitVector().Has(0))
	require.True(t, first.GetAnchorBitVector().Has(1))
	require.False(t, first.GetAnchorBitVector().Has(2))
	require.False(t, second.GetAnchorBitVector().Has(0))
	require.True(t, second.GetAnchorBitVector().Has(2))
}

func TestPushConstOps_ShouldIgnoreEmptySourceWithoutPanic(t *testing.T) {
	tests := []struct {
		name  string
		setup func(*SFI)
	}{
		{
			name: "push string",
			setup: func(i *SFI) {
				i.OpCode = OpPushString
				i.UnaryStr = "false"
			},
		},
		{
			name: "push bool",
			setup: func(i *SFI) {
				i.OpCode = OpPushBool
				i.UnaryBool = false
			},
		},
		{
			name: "push number",
			setup: func(i *SFI) {
				i.OpCode = OpPushNumber
				i.UnaryInt = 1
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			frame := newSfFrameEx(nil, "", nil, nil, NewConfig())
			frame.config = NewConfig()
			frame.Flush()
			frame.stack.Push(NewEmptyValues())

			i := &SFI{}
			tt.setup(i)

			require.NotPanics(t, func() {
				ok, err := frame.execSyntaxFlowOp(i)
				require.True(t, ok)
				require.NoError(t, err)
			})
			require.Equal(t, 2, frame.stack.Len())
			require.True(t, frame.stack.Peek().IsEmpty())
		})
	}
}
