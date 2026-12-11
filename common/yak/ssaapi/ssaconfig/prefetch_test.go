package ssaconfig

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestPrefetchTuningDefaults(t *testing.T) {
	for _, name := range []string{
		"YAK_SSA_DECOMPILE_SLOW", "YAK_SSA_DECOMPILE_FILE_TIMEOUT",
		"YAK_SSA_PREFETCH_PATROL", "YAK_SSA_PREPARE_TIMEOUT", "YAK_SSA_ARCHIVE_WINDOW",
	} {
		t.Setenv(name, "")
	}
	tuning := PrefetchTuningFromEnv()
	require.Equal(t, 5*time.Second, tuning.SlowRead)
	require.Equal(t, 30*time.Second, tuning.FileTimeout)
	require.Equal(t, 30*time.Second, tuning.PatrolPeriod)
	require.Zero(t, tuning.PrepareTimeout)
	require.Equal(t, 16, tuning.ArchiveWindow)
}

func TestPrefetchTuningEnvOverride(t *testing.T) {
	t.Setenv("YAK_SSA_DECOMPILE_SLOW", "10ms")
	t.Setenv("YAK_SSA_DECOMPILE_FILE_TIMEOUT", "15ms")
	t.Setenv("YAK_SSA_PREFETCH_PATROL", "20ms")
	t.Setenv("YAK_SSA_PREPARE_TIMEOUT", "60ms")
	t.Setenv("YAK_SSA_ARCHIVE_WINDOW", "4")

	tuning := PrefetchTuningFromEnv()
	require.Equal(t, 10*time.Millisecond, tuning.SlowRead)
	require.Equal(t, 15*time.Millisecond, tuning.FileTimeout)
	require.Equal(t, 20*time.Millisecond, tuning.PatrolPeriod)
	require.Equal(t, 60*time.Millisecond, tuning.PrepareTimeout)
	require.Equal(t, 4, tuning.ArchiveWindow)
	require.Len(t, tuning.Options(), 4)
}

func TestPrefetchTuningInvalidEnvKeepsDefault(t *testing.T) {
	t.Setenv("YAK_SSA_DECOMPILE_SLOW", "bad")
	t.Setenv("YAK_SSA_PREPARE_TIMEOUT", "-1s")
	t.Setenv("YAK_SSA_ARCHIVE_WINDOW", "0")

	tuning := PrefetchTuningFromEnv()
	require.Equal(t, 5*time.Second, tuning.SlowRead)
	require.Zero(t, tuning.PrepareTimeout)
	require.Equal(t, 16, tuning.ArchiveWindow)
}
