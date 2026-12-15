package ssaapi

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestDataflowSharedPathBudget(t *testing.T) {
	for _, dir := range []AnalysisType{TopDefAnalysis, BottomUseAnalysis} {
		t.Run(string(dir), func(t *testing.T) {
			p := NewTmpProgram(t.Name())
			newNode := func(id int64) node {
				inst := ssa.NewUndefined("value")
				inst.SetId(id)
				v, err := p.NewValue(inst)
				require.NoError(t, err)
				return node{node: v}
			}
			a := NewAnalyzeContext()
			a.direct = dir
			const depth = 1200
			for i := 1; i <= depth; i++ {
				a.path = append(a.path, newNode(int64(i)))
			}
			last := &a.path[depth-1]
			last.leaf = true
			a.SavePath(Values{a.path[0].node})
			require.Zero(t, a.savedPathEdges)
			a.SavePath(Values{last.node})
			require.EqualValues(t, depth-1, a.savedPathEdges)
			for i := 1; i < depth; i++ {
				from, to := a.path[i-1].node, a.path[i].node
				if dir == BottomUseAnalysis {
					from, to = to, from
				}
				require.True(t, from.hasDependOn(to))
				require.True(t, to.hasEffectOn(from))
			}
			// Replacing the leaf shares the live prefix while consuming one new edge.
			*last = newNode(depth + 1)
			last.leaf = true
			a.SavePath(Values{last.node})
			require.EqualValues(t, depth, a.savedPathEdges)
			*last = newNode(depth + 2)
			last.leaf = true
			a.savedPathEdges = maxSavedPathEdges
			a.SavePath(Values{last.node})
			require.False(t, last.linked)
			require.EqualValues(t, maxSavedPathEdges, a.savedPathEdges)
		})
	}
}

// Straight-line projections preserve the complete displayed path and
// still charge the rule for every distinct intermediate instruction.
func TestDataflowProjectedPath(t *testing.T) {
	for _, dir := range []AnalysisType{TopDefAnalysis, BottomUseAnalysis} {
		t.Run(string(dir), func(t *testing.T) {
			start, entry, mid, end := visitFixture(t)
			budget := sfvm.NewRuleWorkBudget(2, nil)
			a := NewAnalyzeContext(WithExclusiveWorkBudget(budget))
			a.direct = dir
			a.path = []node{{node: start}, {node: entry, leaf: true}}
			key, ok := sfvm.InstructionKeyOf(mid)
			require.True(t, ok)
			a.config.symbolTargets = map[sfvm.InstructionKey]struct{}{key: {}}
			require.False(t, a.linkTransfer(end, mid))
			require.Zero(t, budget.Visited())
			require.False(t, a.path[1].resumed)
			delete(a.config.symbolTargets, key)
			require.True(t, a.linkTransfer(end, mid))
			require.EqualValues(t, 1, budget.Visited())
			require.True(t, a.path[1].resumed)
			path := Values{start, entry, mid, end}
			for i := 1; i < len(path); i++ {
				from, to := path[i-1], path[i]
				if dir == BottomUseAnalysis {
					from, to = to, from
				}
				require.True(t, from.hasDependOn(to))
				require.True(t, to.hasEffectOn(from))
			}
			require.False(t, entry.hasDependOn(end) || entry.hasEffectOn(end))
		})
	}
	a, b, c, d := visitFixture(t)
	var reason DataflowInterruption
	ctx := NewAnalyzeContext(WithExclusiveWorkBudget(sfvm.NewRuleWorkBudget(1, nil)), WithDataflowInterruption(func(r DataflowInterruption) { reason = r }))
	ctx.direct = TopDefAnalysis
	ctx.path = []node{{node: a, leaf: true}}
	require.False(t, ctx.linkTransfer(d, b, c))
	require.Equal(t, DataflowWorkLimit, reason)
	require.True(t, ctx.reachedDepthLimited)
}
