package yakit

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
)

func newProjectIndexTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	require.NoError(t, db.AutoMigrate(&schema.Project{}).Error)
	return db
}

func insertProjectRow(t *testing.T, db *gorm.DB, name string, typ any, deletedAt any) error {
	t.Helper()
	now := time.Now()
	return db.Exec(`
INSERT INTO projects (created_at, updated_at, deleted_at, project_name, folder_id, child_folder_id, type)
VALUES (?, ?, ?, ?, 0, 0, ?)`, now, now, deletedAt, name, typ).Error
}

func hasProjectNameUniqueIndex(t *testing.T, db *gorm.DB) bool {
	t.Helper()
	var count int
	require.NoError(t, db.Raw(
		"SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = ?",
		"uix_projects_name_folder_type",
	).Row().Scan(&count))
	return count > 0
}

func TestEnsureProjectNameUniqueIndex_TypeNullAndProjectAreDuplicates(t *testing.T) {
	db := newProjectIndexTestDB(t)
	name := "legacy-type-" + utils.RandStringBytes(6)

	// 历史记录的 type IS NULL 与 type='project' 必须被视为同一个类型。
	require.NoError(t, insertProjectRow(t, db, name, nil, nil))
	require.NoError(t, insertProjectRow(t, db, name, TypeProject, nil))

	ensureProjectNameUniqueIndex(db)
	require.False(t, hasProjectNameUniqueIndex(t, db), "duplicates should block index creation")

	// 去掉其中一条后索引可以安全创建，并继续把 NULL 归一化为 project。
	require.NoError(t, db.Exec("DELETE FROM projects WHERE type IS NOT NULL").Error)
	ensureProjectNameUniqueIndex(db)
	require.True(t, hasProjectNameUniqueIndex(t, db))

	err := insertProjectRow(t, db, name, TypeProject, nil)
	require.Error(t, err)
	require.Contains(t, strings.ToLower(err.Error()), "unique constraint")
	err = insertProjectRow(t, db, name, "", nil)
	require.Error(t, err, "empty type should also normalize to project")

	// 不同 type 仍然可以在同一目录下使用相同名称。
	require.NoError(t, insertProjectRow(t, db, name, TypeSSAProject, nil))
}

func TestEnsureProjectNameUniqueIndex_SoftDeletedRowsDoNotBlock(t *testing.T) {
	db := newProjectIndexTestDB(t)
	name := "soft-deleted-" + utils.RandStringBytes(6)

	require.NoError(t, insertProjectRow(t, db, name, TypeProject, time.Now().Add(-time.Hour)))
	require.NoError(t, insertProjectRow(t, db, name, TypeProject, time.Now()))

	ensureProjectNameUniqueIndex(db)
	require.True(t, hasProjectNameUniqueIndex(t, db), "soft-deleted duplicates must not block index creation")

	// 软删除历史不占用名称，可以重新创建同名项目；但活跃重名仍会被拒绝。
	require.NoError(t, insertProjectRow(t, db, name, TypeProject, nil))
	require.Error(t, insertProjectRow(t, db, name, TypeProject, nil))
}

func TestEnsureProjectNameUniqueIndex_ExistingDuplicatesSkipSafely(t *testing.T) {
	db := newProjectIndexTestDB(t)
	name := "existing-duplicate-" + utils.RandStringBytes(6)

	require.NoError(t, insertProjectRow(t, db, name, TypeProject, nil))
	require.NoError(t, insertProjectRow(t, db, name, TypeProject, nil))

	require.NotPanics(t, func() { ensureProjectNameUniqueIndex(db) })
	require.False(t, hasProjectNameUniqueIndex(t, db), "historical duplicates must not be deleted or forced into an index")
}

func TestCopySQLiteDatabase_MissingSourceDoesNotCreateFile(t *testing.T) {
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "missing-source.db")
	dstPath := filepath.Join(dir, "snapshot.db")

	err := copySQLiteDatabase(context.Background(), srcPath, dstPath)
	require.Error(t, err)
	require.False(t, utils.FileExists(srcPath), "mode=rw must not create an empty source database")
	require.False(t, utils.FileExists(dstPath), "failed snapshot must not leave an empty destination database")
}
