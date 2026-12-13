package ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOrTypeKeepsSiblingsAfterDuplicate(t *testing.T) {
	text, number := CreateStringType(), CreateNumberType()
	outer := NewOrType(text, NewOrType(text, number)).(*OrType)
	require.Equal(t, Types{text, number}, outer.GetTypes())
}

func TestOrTypeSharedAndCyclicBranches(t *testing.T) {
	text, number := CreateStringType(), CreateNumberType()
	root := NewOrType(text, number).(*OrType)
	node := root
	for i := 0; i < 64; i++ {
		node = NewOrType(node, node).(*OrType)
	}
	root.types = append(root.types, node)
	require.Equal(t, Types{text, number}, node.GetTypes())
}

func BenchmarkOrTypeSharedBranches(b *testing.B) {
	node := NewOrType(CreateStringType(), CreateNumberType()).(*OrType)
	for i := 0; i < 16; i++ {
		node = NewOrType(node, node).(*OrType)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		node.GetTypes()
	}
}
