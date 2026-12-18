package syntaxflow_scan

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestScanMemoryLimitTargetUsesCgroupBudgetAndOverride(t *testing.T) {
	t.Setenv("YAK_SSA_SCAN_GOMEMLIMIT_MB", "")
	const total = int64(24) << 30
	require.Equal(t, int64(24<<30)/5*4, scanMemoryLimitTarget(total))
	require.Zero(t, scanMemoryLimitTarget(0))

	t.Setenv("YAK_SSA_SCAN_GOMEMLIMIT_MB", "8192")
	require.Equal(t, int64(8)<<30, scanMemoryLimitTarget(total))
	t.Setenv("YAK_SSA_SCAN_GOMEMLIMIT_MB", "invalid")
	require.Equal(t, int64(24<<30)/5*4, scanMemoryLimitTarget(total))
}

func TestScanMemoryLimitControllerAppliesAndRestores(t *testing.T) {
	ctrl := &scanMemoryLimitController{}
	const total = int64(24) << 30
	limit := int64(math.MaxInt64)
	var calls []int64
	get := func() int64 { return limit }
	set := func(v int64) int64 {
		old := limit
		calls = append(calls, v)
		limit = v
		return old
	}

	release := ctrl.acquire(total, get, set, nil)
	want := scanMemoryLimitTarget(total)
	require.Equal(t, want, limit)
	require.Equal(t, []int64{want}, calls)

	release()
	require.Equal(t, int64(math.MaxInt64), limit)
	require.Equal(t, []int64{want, math.MaxInt64}, calls)

	// Releasing twice must not restore or change anything again.
	release2 := ctrl.acquire(total, get, set, nil)
	require.Equal(t, want, limit)
	release2()
	require.Equal(t, int64(math.MaxInt64), limit)
	n := len(calls)
	release2()
	require.Len(t, calls, n)
}

func TestScanMemoryLimitControllerRespectsTighterExplicitLimit(t *testing.T) {
	ctrl := &scanMemoryLimitController{}
	const total = int64(24) << 30
	limit := int64(10) << 30
	sets := 0
	set := func(v int64) int64 {
		old := limit
		sets++
		limit = v
		return old
	}

	release := ctrl.acquire(total, func() int64 { return limit }, set, nil)
	require.Equal(t, int64(10)<<30, limit, "a tighter explicit GOMEMLIMIT must not be relaxed")
	require.Zero(t, sets)
	release()
	require.Equal(t, int64(10)<<30, limit)
	require.Zero(t, sets)
}

func TestScanMemoryLimitControllerSharesAcrossConcurrentScans(t *testing.T) {
	ctrl := &scanMemoryLimitController{}
	limit := int64(math.MaxInt64)
	var calls []int64
	get := func() int64 { return limit }
	set := func(v int64) int64 {
		old := limit
		calls = append(calls, v)
		limit = v
		return old
	}

	releaseA := ctrl.acquire(24<<30, get, set, nil)
	aWanted := limit
	require.Equal(t, scanMemoryLimitTarget(24<<30), aWanted)

	// A smaller concurrent scan tightens the shared process limit.
	releaseB := ctrl.acquire(16<<30, get, set, nil)
	bWanted := scanMemoryLimitTarget(16 << 30)
	require.Less(t, bWanted, aWanted)
	require.Equal(t, bWanted, limit)

	// Releasing the first scan must not restore the original while B runs.
	releaseA()
	require.Equal(t, bWanted, limit)

	// Releasing the last scan restores the original value.
	releaseB()
	require.Equal(t, int64(math.MaxInt64), limit)
	require.Equal(t, []int64{aWanted, bWanted, math.MaxInt64}, calls)
}
