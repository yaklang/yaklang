package ssa

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLexicalEffectRetainsWriteScope(t *testing.T) {
	for _, depth := range []int{0, 1, 3} {
		t.Run(fmt.Sprint(depth), func(t *testing.T) {
			p, caller := newTestBuilder(t)
			origin := p.NewFunction("write")
			b := origin.GetOrCreateBuilder()
			v := b.EmitBinOp(OpAdd, b.EmitUndefined("seed"), b.EmitConstInst(1))
			slot := NewVariable(1, "state", false, nil).(*Variable)
			b.AddSideEffect(slot, v)
			block := v.GetBlock()
			scope := block.ScopeTable
			b.Finish()
			effects := origin.Type.SideEffects
			require.Len(t, effects, 1)
			for i := 0; i < depth; i++ {
				relay := p.NewFunction(fmt.Sprintf("relay%d", i))
				inner := relay.GetOrCreateBuilder()
				relay.SideEffects = append(relay.SideEffects, effects[0])
				inner.Finish()
				effects = relay.Type.SideEffects
				require.Len(t, effects, 1)
			}
			effect := effects[0]
			require.Equal(t, v.GetId(), effect.Modify)
			// A local at the write site shadows this name. A declaration in a
			// different function can receive the write even after block eviction.
			local := scope.CreateVariable("state", true)
			scope.AssignVariable(local, v)
			require.NotNil(t, GetFristLocalVariableFromScopeAndParent(scope, "state"))
			caller.AssignVariable(caller.CreateLocalVariable("state"), caller.EmitConstInst(8))
			for _, s := range []ScopeIF{scope, nil, NewScope(origin, "")} {
				block.ScopeTable = s
				require.True(t, effect.canApplyLexicalEffect(caller.CurrentBlock.ScopeTable, v))
				require.False(t, effect.canApplyLexicalEffect(scope, v))
				require.False(t, effect.canApplyLexicalEffect(scope.CreateSubScope(), v))
			}
			block.ScopeTable = scope
		})
	}
}
