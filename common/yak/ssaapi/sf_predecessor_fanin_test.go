package ssaapi

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
)

func TestConstHighFaninPredecessors(t *testing.T) {
	prog := NewTmpProgram(t.Name())
	root := fastMatchTestValue(t, prog, 1)
	for i := int64(10); i < 1034; i++ {
		require.NoError(t, root.AppendPredecessor(fastMatchTestValue(t, prog, i)))
	}
	for i := int64(1033); i >= 10; i-- {
		// New wrappers for the same SSA instructions must deduplicate.
		require.NoError(t, root.AppendPredecessor(fastMatchTestValue(t, prog, i)))
	}
	require.Len(t, root.Predecessors, 1024)
	for i, pred := range root.Predecessors {
		require.Equal(t, int64(i+10), pred.Node.GetId())
	}
	last := root.Predecessors[1023].Node
	label := sfvm.WithAnalysisContext_Label("other")
	require.NoError(t, root.AppendPredecessor(last, label))
	require.NoError(t, root.AppendPredecessor(last, label))
	require.Len(t, root.Predecessors, 1025)
	for _, id := range []int64{4096, 4096 + 65536, 4096} {
		require.NoError(t, root.AppendPredecessor(fastMatchTestValue(t, prog, id)))
	}
	require.Len(t, root.Predecessors, 1027)
	root.Predecessors = nil
	require.NoError(t, root.AppendPredecessor(last))
	require.Len(t, root.Predecessors, 1)
}

func TestPredecessorIndexOverflowRetainsExactEdges(t *testing.T) {
	prog := NewTmpProgram(t.Name())
	root := fastMatchTestValue(t, prog, 1)
	first := &PredecessorValue{Node: fastMatchTestValue(t, prog, 2), Info: sfvm.AnalysisContext{Step: -1}}
	tail := fastMatchTestValue(t, prog, 3)
	root.Predecessors = make([]*PredecessorValue, predecessorIndexLimit+1)
	for i := range root.Predecessors {
		root.Predecessors[i] = first
	}
	root.Predecessors[predecessorIndexLimit] = &PredecessorValue{Node: tail, Info: first.Info}
	require.NoError(t, root.AppendPredecessor(tail))
	require.Len(t, root.Predecessors, predecessorIndexLimit+1)
	require.NoError(t, root.AppendPredecessor(tail, sfvm.WithAnalysisContext_Label("second path")))
	require.Len(t, root.Predecessors, predecessorIndexLimit+2)
}
