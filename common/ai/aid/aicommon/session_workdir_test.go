package aicommon

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestSessionWorkDirUsesIsolatedDateBuckets(t *testing.T) {
	base := t.TempDir()
	t.Setenv("YAKIT_HOME", base)
	first, second := &Config{}, &Config{}
	firstDir, secondDir := first.GetOrCreateWorkDir(), second.GetOrCreateWorkDir()
	require.NotEqual(t, firstDir, secondDir)
	require.Equal(t, filepath.Join(base, "aispace", time.Now().Format("2006-01-02")), filepath.Dir(firstDir))
	require.Equal(t, filepath.Dir(firstDir), filepath.Dir(secondDir))
	require.DirExists(t, firstDir)
	require.DirExists(t, secondDir)
	require.Equal(t, firstDir, first.GetOrCreateWorkDir())
	// Restored flat paths remain valid; the date layout only applies to new dirs.
	restored := &Config{}
	oldDir := filepath.Join(base, "aispace", "old-flat-session")
	restored.SetWorkDir(oldDir)
	require.Equal(t, oldDir, restored.GetOrCreateWorkDir())
}

func TestSessionArtifactsWorkDirIsInherited(t *testing.T) {
	t.Setenv("YAKIT_HOME", t.TempDir())
	cfg := NewTestConfig(context.Background())
	artifacts := cfg.GetOrCreateWorkDir()
	child := NewTestConfig(context.Background(), ConvertConfigToOptions(cfg)...)
	require.Equal(t, artifacts, child.GetOrCreateWorkDir())
}
