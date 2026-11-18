package ssaapi

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestStructQueryReusesTargetUnitFilter(t *testing.T) {
	p := &Program{}
	unit := &ssa.CompileUnit{
		Key:   "unit-a",
		Files: []string{"/src/a.py", "/src/b.py"},
	}

	target := NewStructQueryTarget(p, unit, nil)
	first := &queryConfig{program: p, value: sfvm.ValuesOf(target)}
	second := &queryConfig{program: p, value: sfvm.ValuesOf(target)}
	QueryWithStruct(unit)(first)
	QueryWithStruct(unit)(second)
	require.Same(t, target.bound, first.structBound)
	require.Same(t, first.structBound, second.structBound)
	_, ok := first.structBound.files["/src/a.py"]
	require.True(t, ok)

	other := NewStructQueryTarget(p, &ssa.CompileUnit{
		Key:   "unit-b",
		Files: []string{"/src/c.py"},
	}, nil)
	require.NotSame(t, first.structBound, other.bound)
	_, ok = other.bound.files["/src/c.py"]
	require.True(t, ok)
}
