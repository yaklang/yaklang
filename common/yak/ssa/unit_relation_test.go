package ssa

import (
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestUnitSharedVariableSnapshots(t *testing.T) {
	value := NewValue()
	var vars []*Variable
	for idx, key := range []string{"a", "b", "a"} {
		v := NewVariable(idx+1, key, false, nil).(*Variable)
		vars = append(vars, v)
		if idx < 2 {
			value.AddVariable(v)
		}
	}
	before := value.getVariablesMap()
	value.AddVariable(vars[2])
	require.Equal(t, []string{"a", "b"}, before.keys)
	require.Same(t, vars[0], before.vars[0])
	require.Equal(t, []string{"b", "a"}, value.getVariablesMap().keys)
	require.Same(t, vars[2], value.GetLastVariable())
	value.AddVariable(vars[1])
	require.Same(t, vars[2], value.GetLastVariable(), "re-publishing the same binding is idempotent")
	other := NewVariable(4, "b", false, nil).(*Variable)
	value.AddVariable(other)
	require.Same(t, other, value.GetLastVariable())

	ft := NewFunctionType("", nil, nil, false)
	rec := NewStructType()
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			key := fmt.Sprintf("v%d", i)
			own := NewVariable(100+i, key, false, nil).(*Variable)
			for j := 0; j < 80; j++ {
				value.AddVariable(own)
				value.AddVariable(vars[j%3])
				value.attachMask(int64(i + 1))
				_ = value.GetLastVariable()
				_ = value.GetAllVariables()
				_ = value.getMaskMap().Values()
				ft.SetIsMethod(true, rec)
				_ = ft.HasReceiver()
			}
		}(i)
	}
	wg.Wait()
	require.Len(t, value.GetAllVariables(), 18)
	require.Len(t, value.getMaskMap().Values(), 16)
	require.True(t, ft.HasReceiver())
	require.Same(t, rec, ft.boundReceiver())
}

func TestUnitDeclaredStructFields(t *testing.T) {
	for _, tc := range []struct {
		name  string
		lang  ssaconfig.Language
		fixed bool
	}{
		{"go", ssaconfig.GO, true},
		{"go-dynamic", ssaconfig.GO, false},
		{"lua", ssaconfig.LUA, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, decl := newTestBuilder(t)
			p.Language = tc.lang
			p.SetConcurrentUnitBuild(true)
			typ := NewStructType()
			if !tc.fixed {
				typ = NewObjectType()
			}
			key := decl.EmitConstInstPlaceholder("Count")
			declared := CreateNumberType()
			typ.AddField(key, declared)
			for _, name := range []string{"alpha", "beta"} {
				b := p.NewLibrary(name, nil).GetAndCreateFunctionBuilder("", string(MainFunctionName))
				obj := emitObject(b, "item")
				obj.SetType(typ)
				k := b.EmitConstInstPlaceholder("Count")
				actual := b.EmitUndefined("from_input")
				variable := b.CreateMemberCallVariable(obj, k)
				b.AssignVariable(variable, actual)
				got, ok := GetLatestMemberByKey(obj, k)
				require.True(t, ok)
				require.Equal(t, actual.GetId(), got.GetId())
				if tc.fixed {
					require.Same(t, key, typ.Keys[0])
					require.Same(t, declared, typ.GetField(k))
				} else {
					require.Same(t, k, typ.Keys[0])
				}
			}
		})
	}
}
