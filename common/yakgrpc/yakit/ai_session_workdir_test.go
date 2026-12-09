package yakit

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
)

func TestAISessionImplicitWorkDirMigratesV1AndPersists(t *testing.T) {
	base := t.TempDir()
	t.Setenv("YAKIT_HOME", base)
	db := newAIWorkSpaceTestDB(t)
	// Existing v1 tables gain one nullable column; no replacement table or
	// migration of artifact files is needed.
	require.NoError(t, db.Exec("CREATE TABLE ai_sessions_v1 (id INTEGER PRIMARY KEY, session_id TEXT UNIQUE, work_space_id INTEGER)").Error)
	require.NoError(t, db.Exec("INSERT INTO ai_sessions_v1 (session_id, work_space_id) VALUES ('existing', 0)").Error)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)
	dir, err := EnsureAISessionImplicitWorkDir(db, "existing")
	require.NoError(t, err)
	require.Equal(t, filepath.Join(base, "memfit-work-space", time.Now().Format("2006-01-02")), filepath.Dir(dir))
	require.DirExists(t, dir)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "source.txt"), []byte("keep"), 0600))
	// Reconnect reuses the saved path even if the root configuration changes.
	t.Setenv("YAKIT_HOME", t.TempDir())
	resumed, err := EnsureAISessionImplicitWorkDir(db, "existing")
	require.NoError(t, err)
	require.Equal(t, dir, resumed)
	require.FileExists(t, filepath.Join(resumed, "source.txt"))
	meta, err := GetAISessionMetaBySessionID(db, "existing")
	require.NoError(t, err)
	require.Zero(t, meta.WorkSpaceID)
	require.Equal(t, dir, meta.ImplicitWorkDir)
	var count int64
	require.NoError(t, db.Model(&schema.AIWorkSpace{}).Count(&count).Error)
	require.Zero(t, count, "directory allocation must not resurrect default Workspace")
}

func TestAISessionImplicitWorkDirConcurrentStartsAndIsolation(t *testing.T) {
	base := t.TempDir()
	t.Setenv("YAKIT_HOME", base)
	db := newAIWorkSpaceTestDB(t)
	db.DB().SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)
	const n = 8
	paths, errors := make([]string, n), make([]error, n)
	var wg sync.WaitGroup
	for i := range paths {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			paths[i], errors[i] = EnsureAISessionImplicitWorkDir(db, "same-session")
		}(i)
	}
	wg.Wait()
	for i := range paths {
		require.NoError(t, errors[i])
		require.Equal(t, paths[0], paths[i])
	}
	entries, err := os.ReadDir(filepath.Dir(paths[0]))
	require.NoError(t, err)
	require.Len(t, entries, 1, "losing initializers must not create unused directories")
	other, err := EnsureAISessionImplicitWorkDir(db, "other-session")
	require.NoError(t, err)
	require.NotEqual(t, paths[0], other)
	require.DirExists(t, other)
}

func TestAISessionImplicitWorkDirFailureDoesNotUseArtifacts(t *testing.T) {
	base := t.TempDir()
	t.Setenv("YAKIT_HOME", base)
	db := newAIWorkSpaceTestDB(t)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)
	_, err := EnsureAISessionMeta(db, "failed-write")
	require.NoError(t, err)
	db.Callback().Update().Before("gorm:update").Register("test:fail_implicit_dir", func(scope *gorm.Scope) {
		scope.Err(fmt.Errorf("metadata unavailable"))
	})
	_, err = EnsureAISessionImplicitWorkDir(db, "failed-write")
	require.ErrorContains(t, err, "metadata unavailable")
	require.NoDirExists(t, filepath.Join(base, "memfit-work-space"))
	db.Callback().Update().Remove("test:fail_implicit_dir")

	blocked := filepath.Join(base, "file-instead-of-dir")
	require.NoError(t, os.WriteFile(blocked, []byte("keep"), 0600))
	require.NoError(t, db.Model(&schema.AISession{}).Where("session_id = ?", "failed-write").UpdateColumn("implicit_work_dir", blocked).Error)
	_, err = EnsureAISessionImplicitWorkDir(db, "failed-write")
	require.ErrorContains(t, err, "create session working directory")
	meta, err := GetAISessionMetaBySessionID(db, "failed-write")
	require.NoError(t, err)
	require.Equal(t, blocked, meta.ImplicitWorkDir)
	require.NoDirExists(t, filepath.Join(base, "aispace"))
	content, err := os.ReadFile(blocked)
	require.NoError(t, err)
	require.Equal(t, "keep", string(content))
}
