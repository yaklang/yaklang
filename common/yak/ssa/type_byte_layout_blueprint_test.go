package ssa

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

type layoutMember struct {
	Value
	typ    Type
	onType func()
}

func newLayoutMember(typ Type) *layoutMember {
	return &layoutMember{Value: NewConst(0), typ: typ}
}

func (v *layoutMember) GetType() Type {
	if v.onType != nil {
		fn := v.onType
		v.onType = nil
		fn()
	}
	return v.typ
}

func TestBlueprintByteWidthSnapshot(t *testing.T) {
	bp := NewBlueprint("snapshot")
	m := bp.NormalMember
	flag := newLayoutMember(CreateBooleanType())
	text := newLayoutMember(CreateStringType())
	m.Set("", []Value{text})
	m.Set("empty", nil)
	m.Set("unknown", []Value{text, nil})
	m.Set("changed", []Value{text, flag})
	probe := newLayoutMember(CreateStringType())
	probe.onType = func() {
		// Resolving a member must be able to publish a new history.
		require.True(t, m.mu.TryLock(), "member type resolved under the map lock")
		m.mu.Unlock()
		m.Set("changed", []Value{text})
		m.Set("added", []Value{flag})
	}
	m.Set("reentrant", []Value{probe})

	require.EqualValues(t, 8+1+16, ComputeTypeByteWidth(bp))
	require.EqualValues(t, 8+16+16+1, ComputeTypeByteWidth(bp))
	layout := ComputeTypeByteLayout(bp)
	require.Len(t, layout.Fields, 4)
	require.Equal(t, layout.ByteSize, ComputeTypeByteWidth(bp))
}

func TestBlueprintByteWidthNested(t *testing.T) {
	leaf := NewBlueprint("leaf")
	for i := 0; i < 65; i++ {
		leaf.NormalMember.Set(fmt.Sprint(i), []Value{newLayoutMember(CreateBooleanType())})
	}
	parent := NewBlueprint("parent")
	parent.NormalMember.Set("inner", []Value{newLayoutMember(leaf)})
	require.EqualValues(t, 65, ComputeTypeByteWidth(parent))
	require.EqualValues(t, 65, ComputeTypeByteLayout(parent).ByteSize)

	parent.NormalMember.Set("inner", []Value{newLayoutMember(parent)})
	require.EqualValues(t, 8, ComputeTypeByteWidth(parent), "recursive types retain the depth fallback")
}

func BenchmarkBlueprintByteWidth(b *testing.B) {
	for _, n := range []int{4, 16, 32, 64} {
		b.Run(fmt.Sprintf("members_%d", n), func(b *testing.B) {
			bp := NewBlueprint("bench")
			for i := 0; i < n; i++ {
				bp.NormalMember.Set(fmt.Sprint(i), []Value{newLayoutMember(CreateBooleanType())})
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if got := ComputeTypeByteWidth(bp); got != int64(n) {
					b.Fatalf("width = %d, want %d", got, n)
				}
			}
		})
	}
}
