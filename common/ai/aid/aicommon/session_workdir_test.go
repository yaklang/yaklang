package aicommon

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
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

func TestSessionImplicitWorkDirIsSeparateAndInherited(t *testing.T) {
	t.Setenv("YAKIT_HOME", t.TempDir())
	db := newAIWorkSpaceMonitorTestDB(t)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)
	cfg := NewTestConfig(context.Background(), WithPersistentSessionId("implicit-directory"),
		WithAIWorkSpaceSessionDB(func() *gorm.DB { return db }))
	require.Empty(t, cfg.GetImplicitWorkDir(), "the getter is read-only")
	require.NoError(t, cfg.EnsureImplicitWorkDir())
	dir := cfg.GetImplicitWorkDir()
	artifacts := cfg.GetOrCreateWorkDir()
	require.NotEqual(t, dir, artifacts)
	require.DirExists(t, dir)
	child := NewTestConfig(context.Background(), ConvertConfigToOptions(cfg)...)
	require.Equal(t, dir, child.GetImplicitWorkDir())
	require.Equal(t, artifacts, child.GetOrCreateWorkDir())
	require.NoError(t, child.EnsureImplicitWorkDir())
	require.Equal(t, dir, child.GetImplicitWorkDir())
}
