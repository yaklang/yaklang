package ssaapi

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"go.uber.org/atomic"
)

// Like a lazy database instruction, identity is available without decoding the
// instruction body. Count Self calls to separate those two operations.
type identityOnlyValue struct {
	ssa.Value
	selfCalls int
}

func (v *identityOnlyValue) Self() ssa.Instruction {
	v.selfCalls++
	return v.Value
}

func TestValueIdentityDoesNotMaterializeInstruction(t *testing.T) {
	inner := ssa.NewConst("identity")
	inner.SetId(42)
	tracked := &identityOnlyValue{Value: inner}
	prog := &Program{id: atomic.NewInt64(0)}
	value, err := prog.NewValue(tracked)
	require.NoError(t, err)
	require.False(t, value.IsNil())
	require.False(t, value.IsNil(true))
	require.EqualValues(t, 42, value.GetId())
	require.EqualValues(t, 1, value.GetUID())
	require.Equal(t, "1", value.GetUUID())
	require.Zero(t, tracked.selfCalls, "identity and validity checks must not decode a body")

	// Semantic operations still obtain the concrete SSA instruction.
	require.Same(t, inner, value.GetSSAInst())
	require.Equal(t, 1, tracked.selfCalls)
}

func TestEmptyValueIdentityRemainsEmpty(t *testing.T) {
	for _, value := range []*Value{nil, {}} {
		require.True(t, value.IsNil())
		require.True(t, value.IsNil(true))
		require.EqualValues(t, -1, value.GetId())
		require.Zero(t, value.GetUID())
		require.Empty(t, value.GetUUID())
		require.Nil(t, value.GetSSAInst())
	}
}
