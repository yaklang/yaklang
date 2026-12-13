package ssaapi

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func visitFixture(t testing.TB) (a, b, c, d *Value) {
	t.Helper()
	p := NewTmpProgram(t.Name())
	makeValue := func(id, function int64) *Value {
		inst := ssa.NewUndefined("visit")
		inst.SetId(id)
		if function != 0 {
			f := &ssa.Function{}
			f.SetId(function)
			inst.SetFunc(f)
		}
		v, err := p.NewValue(inst)
		require.NoError(t, err)
		return v
	}
	return makeValue(1, 10), makeValue(2, 10), makeValue(3, 20), makeValue(4, 0)
}

func TestCrossProcessDistinguishesSitesAndRestoresVisits(t *testing.T) {
	a, b, c, d := visitFixture(t)
	m := newAnalysisManager()
	context := NewAnalyzeContext()
	for _, tc := range []struct {
		from, to *Value
		want     bool
	}{{a, b, false}, {a, c, true}, {a, d, true}, {d, d, false}, {nil, d, false}, {a, nil, false}} {
		require.Equal(t, tc.want, context.needCrossProcess(tc.from, tc.to))
	}
	ok, leave := m.valueShould(a)
	require.True(t, ok)
	ok, _ = m.valueShould(a)
	require.False(t, ok)
	stop, returnToA := m.tryCrossProcess(c)
	require.False(t, stop)
	stop, _ = m.tryCrossProcess(c)
	require.True(t, stop, "an identical active call edge breaks recursion")
	m.pushNode(b)
	stop, returnToB := m.tryCrossProcess(c)
	require.False(t, stop, "another site in the same caller is distinct")
	returnToB()
	m.popNode()
	ok, leaveInner := m.valueShould(a)
	require.True(t, ok, "visited values are scoped to a frame")
	leaveInner()
	returnToA()
	ok, _ = m.valueShould(a)
	require.False(t, ok)
	leave()
	ok, leave = m.valueShould(a)
	require.True(t, ok)
	leave()
	ok, leavePair := m.objectShould(a, b, c)
	require.True(t, ok)
	ok, _ = m.objectShould(a, b, c)
	require.False(t, ok)
	ok, leaveOther := m.objectShould(a, c, b)
	require.True(t, ok)
	leaveOther()
	leavePair()
	ok, leavePair = m.objectShould(a, b, c)
	require.True(t, ok)
	leavePair()
}

func BenchmarkProcessVisits(b *testing.B) {
	a, same, other, _ := visitFixture(b)
	for _, tc := range []struct {
		name   string
		target *Value
	}{{"same", same}, {"other", other}} {
		b.Run(tc.name, func(b *testing.B) {
			m := newAnalysisManager()
			m.pushNode(a)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				stop, restore := m.tryCrossProcess(tc.target)
				if stop {
					b.Fatal("unexpected recursion")
				}
				allowed, leave := m.valueShould(tc.target)
				if !allowed {
					b.Fatal("unexpected duplicate")
				}
				leave()
				restore()
			}
		})
	}
}
