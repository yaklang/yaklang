package yakit

import (
	"os"
	"path/filepath"
	"testing"

	_ "github.com/mattn/go-sqlite3"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func newAIWorkSpaceTestDB(t *testing.T) *gorm.DB {
	t.Helper()

	db, err := gorm.Open("sqlite3", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, db.AutoMigrate(&schema.AIWorkSpace{}).Error)
	return db
}

func newAIWorkSpace(name string, directories ...string) *schema.AIWorkSpace {
	workspace := &schema.AIWorkSpace{Name: name}
	workspace.SetDirectories(directories)
	return workspace
}

func queryAIWorkSpaceByID(t *testing.T, db *gorm.DB, id uint) *schema.AIWorkSpace {
	t.Helper()

	_, data, err := QueryAIWorkSpace(db, &ypb.AIWorkSpaceFilter{
		Id: []int64{int64(id)},
	}, nil)
	require.NoError(t, err)
	require.Len(t, data, 1)
	return data[0]
}

func TestAIWorkSpaceCRUD(t *testing.T) {
	db := newAIWorkSpaceTestDB(t)
	dirA := t.TempDir()
	dirB := t.TempDir()

	workspace := newAIWorkSpace("  workspace-a  ", "  "+dirA+"  ", dirB, dirB)
	require.NoError(t, CreateAIWorkSpace(db, workspace))
	require.NotZero(t, workspace.ID)
	require.Equal(t, "workspace-a", workspace.Name)
	require.Equal(t, []string{filepath.Clean(dirA), filepath.Clean(dirB)}, workspace.GetDirectories())

	byID := queryAIWorkSpaceByID(t, db, workspace.ID)
	require.Equal(t, "workspace-a", byID.Name)
	require.Equal(t, []string{filepath.Clean(dirA), filepath.Clean(dirB)}, byID.GetDirectories())

	_, byName, err := QueryAIWorkSpace(db, &ypb.AIWorkSpaceFilter{
		Name: []string{"workspace-a"},
	}, nil)
	require.NoError(t, err)
	require.Len(t, byName, 1)
	require.Equal(t, workspace.ID, byName[0].ID)

	updatedDirs := []string{t.TempDir(), t.TempDir()}
	updated := newAIWorkSpace("workspace-b", updatedDirs...)
	updated.ID = workspace.ID
	require.NoError(t, UpdateAIWorkSpace(db, updated))

	byID = queryAIWorkSpaceByID(t, db, workspace.ID)
	require.Equal(t, "workspace-b", byID.Name)
	require.Equal(t, []string{filepath.Clean(updatedDirs[0]), filepath.Clean(updatedDirs[1])}, byID.GetDirectories())

	pag, data, err := QueryAIWorkSpace(db, &ypb.AIWorkSpaceFilter{
		Keyword: "workspace-b",
	}, nil)
	require.NoError(t, err)
	require.Equal(t, 1, pag.TotalRecord)
	require.Len(t, data, 1)
	require.Equal(t, "workspace-b", data[0].Name)
	require.Equal(t, []string{filepath.Clean(updatedDirs[0]), filepath.Clean(updatedDirs[1])}, data[0].GetDirectories())

	count, err := DeleteAIWorkSpace(db, &ypb.AIWorkSpaceFilter{Id: []int64{int64(workspace.ID)}})
	require.NoError(t, err)
	require.Equal(t, int64(1), count)

	_, data, err = QueryAIWorkSpace(db, &ypb.AIWorkSpaceFilter{Id: []int64{int64(workspace.ID)}}, nil)
	require.NoError(t, err)
	require.Empty(t, data)

	// The workspace stores directory references only. Deleting the row must
	// keep the user's files untouched.
	for _, dir := range updatedDirs {
		_, err = os.Stat(dir)
		require.NoError(t, err)
	}
}

func TestAIWorkSpaceNameMustBeUnique(t *testing.T) {
	db := newAIWorkSpaceTestDB(t)

	first := newAIWorkSpace("duplicate", t.TempDir())
	require.NoError(t, CreateAIWorkSpace(db, first))

	second := newAIWorkSpace("duplicate", t.TempDir())
	require.Error(t, CreateAIWorkSpace(db, second))

	other := newAIWorkSpace("other", t.TempDir())
	require.NoError(t, CreateAIWorkSpace(db, other))

	update := newAIWorkSpace("duplicate", t.TempDir())
	update.ID = other.ID
	require.Error(t, UpdateAIWorkSpace(db, update))
}

func TestAIWorkSpaceCreateRequiresNameAndDirectories(t *testing.T) {
	db := newAIWorkSpaceTestDB(t)

	require.Error(t, CreateAIWorkSpace(db, newAIWorkSpace("", t.TempDir())))
	require.Error(t, CreateAIWorkSpace(db, newAIWorkSpace("missing-dir")))
	require.Error(t, CreateAIWorkSpace(db, newAIWorkSpace("empty-dir", "", "  ")))
}

func TestAIWorkSpaceUpdateRequiresID(t *testing.T) {
	db := newAIWorkSpaceTestDB(t)

	require.Error(t, UpdateAIWorkSpace(db, newAIWorkSpace("no-id", t.TempDir())))
}

func TestEnsureDefaultAIWorkSpace(t *testing.T) {
	db := newAIWorkSpaceTestDB(t)

	first, err := EnsureDefaultAIWorkSpace(db)
	require.NoError(t, err)
	require.NotZero(t, first.ID)
	require.Equal(t, DefaultAIWorkSpaceName, first.Name)
	expectedDir := filepath.Join(consts.GetDefaultYakitBaseDir(), DefaultAIWorkSpaceDirName)
	require.Equal(t, []string{expectedDir}, first.GetDirectories())
	_, err = os.Stat(expectedDir)
	require.NoError(t, err)

	second, err := EnsureDefaultAIWorkSpace(db)
	require.NoError(t, err)
	require.Equal(t, first.ID, second.ID)
	var count int64
	require.NoError(t, db.Model(&schema.AIWorkSpace{}).Where("name = ?", DefaultAIWorkSpaceName).Count(&count).Error)
	require.EqualValues(t, 1, count)
}

func TestDeleteAIWorkSpaceRejectsDefault(t *testing.T) {
	db := newAIWorkSpaceTestDB(t)

	defaultWorkspace, err := EnsureDefaultAIWorkSpace(db)
	require.NoError(t, err)
	other := newAIWorkSpace("other-workspace", t.TempDir())
	require.NoError(t, CreateAIWorkSpace(db, other))

	// A filter that matches the default workspace must be rejected before any
	// row is removed, including mixed filters.
	_, err = QueryAIWorkSpaceIDsForDelete(db, &ypb.AIWorkSpaceFilter{Id: []int64{int64(defaultWorkspace.ID)}})
	require.Error(t, err)
	require.Contains(t, err.Error(), "default")

	_, err = DeleteAIWorkSpace(db, &ypb.AIWorkSpaceFilter{Name: []string{DefaultAIWorkSpaceName}})
	require.Error(t, err)

	_, err = DeleteAIWorkSpace(db, &ypb.AIWorkSpaceFilter{
		Id: []int64{int64(defaultWorkspace.ID), int64(other.ID)},
	})
	require.Error(t, err)
	_, data, err := QueryAIWorkSpace(db, &ypb.AIWorkSpaceFilter{Id: []int64{int64(other.ID)}}, nil)
	require.NoError(t, err)
	require.Len(t, data, 1, "a rejected mixed delete must not remove other workspaces")

	// Non-default workspaces still delete normally.
	count, err := DeleteAIWorkSpace(db, &ypb.AIWorkSpaceFilter{Id: []int64{int64(other.ID)}})
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
}
