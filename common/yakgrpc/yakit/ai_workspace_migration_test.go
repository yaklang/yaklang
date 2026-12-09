package yakit

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils/configtest"
)

func TestAIWorkSpaceDefaultMigrationPreservesSessionsAndFiles(t *testing.T) {
	profile := newAIWorkSpaceTestDB(t)
	require.NoError(t, profile.AutoMigrate(&schema.GeneralStorage{}).Error)
	legacy := newAIWorkSpace("default", t.TempDir())
	require.NoError(t, CreateAIWorkSpace(profile, legacy))
	other := newAIWorkSpace("project", t.TempDir())
	require.NoError(t, CreateAIWorkSpace(profile, other))
	file := filepath.Join(legacy.GetPrimaryDirectory(), "keep.txt")
	require.NoError(t, os.WriteFile(file, []byte("keep"), 0600))

	// Profile migration may run before any project is opened. The recorded ID
	// must also detach sessions in projects opened after the workspace is gone.
	changes, unsubscribe := schema.SubscribeAIWorkSpaceChanges()
	t.Cleanup(unsubscribe)
	require.NoError(t, MigrateAIWorkSpaceDefaults(profile, nil))
	select {
	case <-changes:
	default:
		t.Fatal("retiring default must notify after the profile transaction commits")
	}
	require.Equal(t, strconv.Itoa(int(legacy.ID)), GetKey(profile, aiWorkSpaceDefaultMigrationKey))
	_, err := GetAIWorkSpaceByID(profile, int64(legacy.ID))
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	for i := 0; i < 2; i++ {
		project := newAIWorkSpaceTestDB(t)
		require.NoError(t, project.AutoMigrate(&schema.AISession{}, &schema.AiOutputEvent{}).Error)
		for _, session := range []*schema.AISession{
			{SessionID: "legacy", Title: "keep title", WorkSpaceID: int64(legacy.ID)},
			{SessionID: "other", WorkSpaceID: int64(other.ID)},
			{SessionID: "unbound"},
		} {
			require.NoError(t, project.Create(session).Error)
		}
		event := &schema.AiOutputEvent{SessionId: "legacy"}
		require.NoError(t, project.Create(event).Error)
		require.NoError(t, MigrateAIWorkSpaceDefaults(profile, project))
		require.NoError(t, MigrateAIWorkSpaceDefaults(profile, project))
		legacySession, err := GetAISessionMetaBySessionID(project, "legacy")
		require.NoError(t, err)
		require.Zero(t, legacySession.WorkSpaceID)
		require.Equal(t, "keep title", legacySession.Title)
		otherSession, err := GetAISessionMetaBySessionID(project, "other")
		require.NoError(t, err)
		require.EqualValues(t, other.ID, otherSession.WorkSpaceID)
		var count int64
		require.NoError(t, project.Model(&schema.AISession{}).Count(&count).Error)
		require.EqualValues(t, 3, count)
		require.NoError(t, project.Model(&schema.AiOutputEvent{}).Where("session_id = ?", "legacy").Count(&count).Error)
		require.EqualValues(t, 1, count)
	}
	content, err := os.ReadFile(file)
	require.NoError(t, err)
	require.Equal(t, "keep", string(content))

	// The retired name is no longer special, and IDs must not be reused.
	ordinary := newAIWorkSpace("default", t.TempDir())
	require.NoError(t, CreateAIWorkSpace(profile, ordinary))
	require.Greater(t, ordinary.ID, legacy.ID)
	require.NoError(t, MigrateAIWorkSpaceDefaults(profile, nil))
	_, err = GetAIWorkSpaceByID(profile, int64(ordinary.ID))
	require.NoError(t, err)
}

func TestAIWorkSpaceDefaultMigrationFreshDatabase(t *testing.T) {
	profile := newAIWorkSpaceTestDB(t)
	require.NoError(t, profile.AutoMigrate(&schema.GeneralStorage{}).Error)
	require.NoError(t, MigrateAIWorkSpaceDefaults(profile, nil))
	require.Equal(t, "0", GetKey(profile, aiWorkSpaceDefaultMigrationKey))
	require.NoError(t, configtest.Check(profile, nil), "fresh workspace migration must keep configuration fixtures pristine")
	ordinary := newAIWorkSpace("default", t.TempDir())
	require.NoError(t, CreateAIWorkSpace(profile, ordinary))
	require.NoError(t, MigrateAIWorkSpaceDefaults(profile, nil))
	_, err := GetAIWorkSpaceByID(profile, int64(ordinary.ID))
	require.NoError(t, err)
}

func TestAIWorkSpaceDefaultMigrationRetriesProjectFailure(t *testing.T) {
	profile := newAIWorkSpaceTestDB(t)
	require.NoError(t, profile.AutoMigrate(&schema.GeneralStorage{}).Error)
	legacy := newAIWorkSpace("default", t.TempDir())
	require.NoError(t, CreateAIWorkSpace(profile, legacy))
	project := newAIWorkSpaceTestDB(t)
	require.NoError(t, project.AutoMigrate(&schema.AISession{}).Error)
	require.NoError(t, project.Create(&schema.AISession{SessionID: "retry", WorkSpaceID: int64(legacy.ID)}).Error)
	project.Callback().Update().Before("gorm:update").Register("test:fail_migration", func(scope *gorm.Scope) {
		scope.Err(fmt.Errorf("project unavailable"))
	})
	require.ErrorContains(t, MigrateAIWorkSpaceDefaults(profile, project), "project unavailable")
	project.Callback().Update().Remove("test:fail_migration")
	require.NoError(t, MigrateAIWorkSpaceDefaults(profile, project))
	session, err := GetAISessionMetaBySessionID(project, "retry")
	require.NoError(t, err)
	require.Zero(t, session.WorkSpaceID)
	// Even deleting the last workspace cannot make its ID available again.
	ordinary := newAIWorkSpace("default", t.TempDir())
	require.NoError(t, CreateAIWorkSpace(profile, ordinary))
	require.Greater(t, ordinary.ID, legacy.ID)
}

func TestAIWorkSpaceDefaultMigrationRollsBackProfileFailure(t *testing.T) {
	profile := newAIWorkSpaceTestDB(t)
	require.NoError(t, profile.AutoMigrate(&schema.GeneralStorage{}).Error)
	legacy := newAIWorkSpace("default", t.TempDir())
	require.NoError(t, CreateAIWorkSpace(profile, legacy))
	profile.Callback().Delete().Before("gorm:delete").Register("test:fail_retire", func(scope *gorm.Scope) {
		scope.Err(fmt.Errorf("delete unavailable"))
	})
	changes, unsubscribe := schema.SubscribeAIWorkSpaceChanges()
	t.Cleanup(unsubscribe)
	require.ErrorContains(t, MigrateAIWorkSpaceDefaults(profile, nil), "delete unavailable")
	select {
	case <-changes:
		t.Fatal("failed migration must not publish a workspace deletion")
	default:
	}
	_, err := GetKeyModel(profile, aiWorkSpaceDefaultMigrationKey)
	require.True(t, gorm.IsRecordNotFoundError(err), "a failed profile transaction must not mark migration complete")
	_, err = GetAIWorkSpaceByID(profile, int64(legacy.ID))
	require.NoError(t, err)
	profile.Callback().Delete().Remove("test:fail_retire")
	require.NoError(t, MigrateAIWorkSpaceDefaults(profile, nil))
	_, err = GetAIWorkSpaceByID(profile, int64(legacy.ID))
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
}
