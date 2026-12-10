package yakit

import (
	"os"
	"path/filepath"
	"testing"

	_ "github.com/mattn/go-sqlite3"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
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

func TestAIWorkSpaceCreateRequiresNameAndAllowsEmptyDirectories(t *testing.T) {
	db := newAIWorkSpaceTestDB(t)

	require.Error(t, CreateAIWorkSpace(db, newAIWorkSpace("", t.TempDir())))
	require.NoError(t, CreateAIWorkSpace(db, newAIWorkSpace("missing-dir")))
	require.NoError(t, CreateAIWorkSpace(db, newAIWorkSpace("empty-dir", "", "  ")))
}

func TestAIWorkSpaceUpdateRequiresID(t *testing.T) {
	db := newAIWorkSpaceTestDB(t)

	require.Error(t, UpdateAIWorkSpace(db, newAIWorkSpace("no-id", t.TempDir())))
}

func TestAIWorkSpaceDefaultNameIsOrdinary(t *testing.T) {
	db := newAIWorkSpaceTestDB(t)
	workspace := newAIWorkSpace("default", t.TempDir())
	require.NoError(t, CreateAIWorkSpace(db, workspace))
	workspace.SetDirectories([]string{t.TempDir()})
	require.NoError(t, UpdateAIWorkSpace(db, workspace))
	count, err := DeleteAIWorkSpace(db, &ypb.AIWorkSpaceFilter{Id: []int64{int64(workspace.ID)}})
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
}

func TestAIWorkSpaceMissingBindingCleanupIsConditional(t *testing.T) {
	project, profile := newAIWorkSpaceTestDB(t), newAIWorkSpaceTestDB(t)
	require.NoError(t, project.AutoMigrate(&schema.AISession{}).Error)
	workspace := newAIWorkSpace("default", "/legacy")
	require.NoError(t, CreateAIWorkSpace(profile, workspace))
	session := &schema.AISession{SessionID: "ordinary-default", WorkSpaceID: int64(workspace.ID)}
	require.NoError(t, project.Create(session).Error)
	id, err := ClearMissingAIWorkSpaceBinding(project, profile, session.SessionID, session.WorkSpaceID)
	require.NoError(t, err)
	require.Equal(t, session.WorkSpaceID, id)
	// A stale cleanup must not overwrite a concurrent binding.
	id, err = ClearMissingAIWorkSpaceBinding(project, profile, session.SessionID, session.WorkSpaceID+100)
	require.NoError(t, err)
	require.Equal(t, session.WorkSpaceID, id)
	// Database errors cannot be mistaken for a missing workspace.
	broken := profile.New().Table("missing_workspace_table")
	_, err = ClearMissingAIWorkSpaceBinding(project, broken, session.SessionID, session.WorkSpaceID)
	require.Error(t, err)
	stored, err := GetAISessionMetaBySessionID(project, session.SessionID)
	require.NoError(t, err)
	require.Equal(t, session.WorkSpaceID, stored.WorkSpaceID)
	require.NoError(t, profile.Unscoped().Delete(workspace).Error)
	id, err = ClearMissingAIWorkSpaceBinding(project, profile, session.SessionID, session.WorkSpaceID)
	require.NoError(t, err)
	require.Zero(t, id)
	stored, err = GetAISessionMetaBySessionID(project, session.SessionID)
	require.NoError(t, err)
	require.Zero(t, stored.WorkSpaceID)
}

// Model hooks run inside GORM's statement transaction. Even if a listener
// consumes that hint early, the CRUD caller must wake it again after the write.
func TestAIWorkSpaceCRUDRechecksAfterWrite(t *testing.T) {
	db := newAIWorkSpaceTestDB(t)
	workspace := newAIWorkSpace("hook-order", "/before")
	require.NoError(t, CreateAIWorkSpace(db, workspace))
	changes, unsubscribe := schema.SubscribeAIWorkSpaceChanges()
	t.Cleanup(unsubscribe)
	hookConsumed := false
	db.Callback().Update().After("gorm:after_update").Register("test:consume_workspace_hint", func(scope *gorm.Scope) {
		select {
		case <-changes:
			hookConsumed = true
		default:
		}
	})
	workspace.SetDirectories([]string{"/after"})
	require.NoError(t, UpdateAIWorkSpace(db, workspace))
	require.True(t, hookConsumed)
	select {
	case <-changes:
		require.Equal(t, []string{"/after"}, queryAIWorkSpaceByID(t, db, workspace.ID).GetDirectories())
	default:
		t.Fatal("successful writes must leave a refresh hint even if the model-hook hint was consumed")
	}
	require.NoError(t, UpdateAIWorkSpace(db, workspace))
	select {
	case <-changes:
		t.Fatal("no-op updates must not wake readers")
	default:
	}
}
