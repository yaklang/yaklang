package ssaapi

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	sf "github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// buildDiamondDependGraph builds a layered diamond in the DependOn direction
// starting at center. Each stage has two nodes and every node of the previous
// frontier depends on both of them, so the graph has only O(stages) nodes and
// edges but 2^stages simple depend-on paths from center. It returns the center
// and the two leaves of the last stage.
func buildDiamondDependGraph(t *testing.T, name string, stages int) (center, leftLeaf, rightLeaf *Value) {
	t.Helper()
	prog := NewTmpProgram(name)
	nextID := int64(1)
	newNode := func() *Value {
		inst := ssa.NewUndefined("node")
		inst.SetId(nextID)
		nextID++
		v, err := prog.NewValue(inst)
		require.NoError(t, err)
		return v
	}
	center = newNode()
	frontier := Values{center}
	for i := 0; i < stages; i++ {
		left, right := newNode(), newNode()
		for _, from := range frontier {
			from.AppendDependOn(left)
			from.AppendDependOn(right)
		}
		frontier = Values{left, right}
		leftLeaf, rightLeaf = left, right
	}
	return center, leftLeaf, rightLeaf
}

// TestDataflowIncludeReachabilitySkipsUnreachableDiamond guards the
// completeness-preserving reachability precheck. The include target is not in
// the diamond component, so no simple path from center can ever contain it;
// dataFlowFilter must skip the exponential walk even when no work budget or
// timeout is configured.
func TestDataflowIncludeReachabilitySkipsUnreachableDiamond(t *testing.T) {
	center, _, _ := buildDiamondDependGraph(t, t.Name(), 30) // 2^30 simple paths
	config := sf.NewConfig()
	result := sf.NewSFResult(nil, config)
	// The symbol is bound to a value in the same program but unreachable from center.
	result.SymbolTable.Set("source", ToSFVMValues(Values{fastMatchTestValue(t, center.ParentProgram, 1<<40)}))

	done := make(chan Values, 1)
	go func() {
		done <- dataFlowFilter(
			context.Background(),
			Values{center},
			result, config, nil, nil, nil,
			withFilterCondition(sf.RecursiveConfig_Include, "* & $source"),
		)
	}()
	select {
	case got := <-done:
		require.Empty(t, got)
	case <-time.After(5 * time.Second):
		t.Fatal("dataFlowFilter did not skip unreachable include target; path enumeration still exhaustive")
	}
}

// TestDataflowIncludeReachabilityKeepsReachableMatch ensures the reachability
// precheck never rejects a source that actually has an accepted path through
// a DependOn leaf, even when an unreachable include would be on the same check.
func TestDataflowIncludeReachabilityKeepsReachableMatch(t *testing.T) {
	center, leftLeaf, _ := buildDiamondDependGraph(t, t.Name(), 30)

	config := sf.NewConfig()
	result := sf.NewSFResult(nil, config)
	result.SymbolTable.Set("source", ToSFVMValues(Values{leftLeaf}))

	got := dataFlowFilter(
		context.Background(),
		Values{center},
		result, config, nil, nil, nil,
		withFilterCondition(sf.RecursiveConfig_Include, "* & $source"),
	)
	require.Len(t, got, 1)
	require.Same(t, center, got[0])

	// A mid-path include target must also be accepted: reachability only
	// proves possibility, the original walk remains authoritative for matching.
	mid := center.GetDependOn()[0]
	require.NotNil(t, mid)
	result2 := sf.NewSFResult(nil, config)
	result2.SymbolTable.Set("source", ToSFVMValues(Values{mid}))
	got = dataFlowFilter(
		context.Background(),
		Values{center},
		result2, config, nil, nil, nil,
		withFilterCondition(sf.RecursiveConfig_Include, "* & $source"),
	)
	require.Len(t, got, 1)
	require.Same(t, center, got[0])
}

// TestDataflowIncludeReachabilityKeepsEffectOnMatch covers include targets
// reachable only in the EffectOn direction.
func TestDataflowIncludeReachabilityKeepsEffectOnMatch(t *testing.T) {
	prog := NewTmpProgram(t.Name())
	nextID := int64(1)
	newNode := func() *Value {
		inst := ssa.NewUndefined("node")
		inst.SetId(nextID)
		nextID++
		v, err := prog.NewValue(inst)
		require.NoError(t, err)
		return v
	}
	center := newNode()
	user := newNode()
	user.AppendDependOn(center) // center.EffectOn contains user

	config := sf.NewConfig()
	result := sf.NewSFResult(nil, config)
	result.SymbolTable.Set("source", ToSFVMValues(Values{user}))

	got := dataFlowFilter(
		context.Background(),
		Values{center},
		result, config, nil, nil, nil,
		withFilterCondition(sf.RecursiveConfig_Include, "* & $source"),
	)
	require.Len(t, got, 1)
	require.Same(t, center, got[0])
}

// TestDataflowIncludeReachabilityRequiresAllIncludes verifies that every fast
// include condition must be reachable before the path walk can possibly match.
func TestDataflowIncludeReachabilityRequiresAllIncludes(t *testing.T) {
	center, leftLeaf, _ := buildDiamondDependGraph(t, t.Name(), 2)
	config := sf.NewConfig()
	result := sf.NewSFResult(nil, config)
	result.SymbolTable.Set("source", ToSFVMValues(Values{leftLeaf}))
	result.SymbolTable.Set("missing", ToSFVMValues(Values{fastMatchTestValue(t, center.ParentProgram, 1<<40)}))

	got := dataFlowFilter(
		context.Background(),
		Values{center},
		result, config, nil, nil, nil,
		withFilterCondition(sf.RecursiveConfig_Include, "* & $source"),
		withFilterCondition(sf.RecursiveConfig_Include, "* & $missing"),
	)
	require.Empty(t, got)
}
