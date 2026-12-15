package ssa

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestCommonReturnValue(t *testing.T) {
	_, b := newTestBuilder(t)
	f := b.Function
	f.ExitBlock = b.CurrentBlock.GetId()
	require.Empty(t, f.ReturnValue())
	require.Nil(t, f.CommonReturnValue())
	a, c := b.EmitConstInst(3), b.EmitConstInst(4)
	require.Empty(t, f.ReturnValue())
	b.EmitReturn([]Value{a})
	require.Same(t, a, f.ReturnValue()[0])
	require.Same(t, a, f.CommonReturnValue())
	b.CurrentBlock = f.NewBasicBlock("another")
	b.EmitReturn([]Value{a})
	require.Same(t, a, f.CommonReturnValue())
	b.CurrentBlock = f.NewBasicBlock("alternative")
	b.EmitReturn([]Value{c})
	require.Nil(t, f.CommonReturnValue())
}
