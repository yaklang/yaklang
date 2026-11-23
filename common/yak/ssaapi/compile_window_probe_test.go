package ssaapi

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestCompileWindowProbeWritesCurveAndProfiles pins the probe contract: one
// line per tick, one phase line per mark, exactly one GC observation, and a
// heap profile on disk. A broken probe would silently hide the only window
// that has no batch sample.
func TestCompileWindowProbeWritesCurveAndProfiles(t *testing.T) {
	t.Setenv("YAK_SSA_WINDOW_PROBE", "1")
	t.Setenv("YAK_SSA_WINDOW_PROBE_TICK", "20ms")
	t.Setenv("YAK_SSA_WINDOW_PROBE_PROFILE", "40ms")
	t.Setenv("YAK_SSA_WINDOW_PROBE_GC_AFTER", "60ms")

	dir := t.TempDir()
	probe := startCompileWindowProbe("test-batch", dir, nil)
	require.NotNil(t, probe)

	time.Sleep(150 * time.Millisecond)
	probe.Mark("mid-window")
	time.Sleep(100 * time.Millisecond)
	probe.Finish("pre_flush")
	probe.Stop() // idempotent

	raw, err := os.ReadFile(filepath.Join(dir, "window-probe", "window.log"))
	require.NoError(t, err)
	text := string(raw)
	for _, want := range []string{"phase=probe-start", "phase=tick", "phase=mid-window", "phase=gc-start", "phase=gc-end", "phase=pre_flush", "heap-profile"} {
		require.Contains(t, text, want, "window.log must record %q:\n%s", want, text)
	}
	require.Equal(t, 1, strings.Count(text, "phase=gc-start"), "the window must observe exactly one GC")

	profiles, err := filepath.Glob(filepath.Join(dir, "window-probe", "*.prof"))
	require.NoError(t, err)
	require.NotEmpty(t, profiles, "at least one heap profile must be written under --debug")
}

// TestCompileWindowProbeDisabledIsNoop keeps the probe off every acceptance
// run unless it is requested: a 2 s ticker and a 30 s heap shot change the
// thing being measured.
func TestCompileWindowProbeDisabledIsNoop(t *testing.T) {
	t.Setenv("YAK_SSA_WINDOW_PROBE", "")
	dir := t.TempDir()
	probe := startCompileWindowProbe("test", dir, nil)
	require.Nil(t, probe)
	probe.Mark("ignored")
	probe.Finish("ignored")
	probe.Stop()
	_, err := os.Stat(filepath.Join(dir, "window-probe"))
	require.True(t, os.IsNotExist(err))
}
