package yakit

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
)

func TestCreateAISessionWorkSpaceFailedBindCleansUp(t *testing.T) {
	profile := newAIWorkSpaceTestDB(t)
	project := newAIWorkSpaceTestDB(t)
	require.NoError(t, project.AutoMigrate(&schema.AISession{}).Error)
	session := &schema.AISession{SessionID: "failed-bind"}
	require.NoError(t, project.Create(session).Error)
	project.Callback().Update().Before("gorm:update").Register("test:fail_workspace_bind", func(scope *gorm.Scope) {
		scope.Err(fmt.Errorf("binding unavailable"))
	})
	workspace := newAIWorkSpace("failed", t.TempDir())
	require.ErrorContains(t, CreateAISessionWorkSpace(project, profile, session.SessionID, 0, workspace), "binding unavailable")
	var count int64
	require.NoError(t, profile.Model(&schema.AIWorkSpace{}).Unscoped().Count(&count).Error)
	require.Zero(t, count, "no orphaned workspace after a failed bind")
	stored, err := GetAISessionMetaBySessionID(project, session.SessionID)
	require.NoError(t, err)
	require.Zero(t, stored.WorkSpaceID)
}

func TestCreateAISessionWorkSpaceRejectsConcurrentBindingChange(t *testing.T) {
	profile := newAIWorkSpaceTestDB(t)
	project := newAIWorkSpaceTestDB(t)
	require.NoError(t, project.AutoMigrate(&schema.AISession{}).Error)
	session := &schema.AISession{SessionID: "concurrent-bind"}
	require.NoError(t, project.Create(session).Error)
	// Change the project row after the initial read, before the CAS binding.
	profile.Callback().Create().After("gorm:create").Register("test:competing_workspace_bind", func(scope *gorm.Scope) {
		require.NoError(t, BindAISessionWorkSpace(project, session.SessionID, 42))
	})
	workspace := newAIWorkSpace("losing-create", t.TempDir())
	require.ErrorContains(t, CreateAISessionWorkSpace(project, profile, session.SessionID, 0, workspace), "binding changed")
	stored, err := GetAISessionMetaBySessionID(project, session.SessionID)
	require.NoError(t, err)
	require.EqualValues(t, 42, stored.WorkSpaceID)
	var count int64
	require.NoError(t, profile.Model(&schema.AIWorkSpace{}).Unscoped().Count(&count).Error)
	require.Zero(t, count)
}

func TestMoveAISessionWorkSpaceChangesOnlyExpectedBinding(t *testing.T) {
	profile, project := newAIWorkSpaceTestDB(t), newAIWorkSpaceTestDB(t)
	require.NoError(t, project.AutoMigrate(&schema.AISession{}).Error)
	a, b := newAIWorkSpace("WorkspaceA", t.TempDir()), newAIWorkSpace("WorkspaceB", t.TempDir(), t.TempDir())
	require.NoError(t, CreateAIWorkSpace(profile, a))
	require.NoError(t, CreateAIWorkSpace(profile, b))
	idA, idB := int64(a.ID), int64(b.ID)
	for _, session := range []*schema.AISession{
		{SessionID: "SessionA", Title: "keep"},
		{SessionID: "SessionB", WorkSpaceID: idB},
		{SessionID: "other", WorkSpaceID: idA},
	} {
		require.NoError(t, project.Create(session).Error)
	}
	require.NoError(t, project.Model(&schema.AISession{}).Where("session_id = ?", "SessionA").UpdateColumn("work_space_id", nil).Error)
	changes, cancel := schema.SubscribeAIWorkSpaceChanges()
	defer cancel()
	checkChange := func(want bool) {
		t.Helper()
		select {
		case <-changes:
			require.True(t, want, "unexpected workspace notification")
		default:
			require.False(t, want, "missing workspace notification")
		}
	}
	joined, err := MoveAISessionWorkSpace(project, profile, "SessionA", 0, 0, " WorkspaceA ")
	require.NoError(t, err)
	require.Equal(t, a.ID, joined.ID)
	checkChange(true)
	for _, target := range []AIWorkSpaceChoice{{}, {Name: "Workspace"}, {ID: idB, Name: a.Name}, {ID: 999}} {
		_, err := MoveAISessionWorkSpace(project, profile, "SessionA", idA, target.ID, target.Name)
		require.ErrorIs(t, err, ErrAIWorkSpaceTargetNotFound)
	}
	_, err = MoveAISessionWorkSpace(project, profile, "SessionA", 0, idB, "")
	require.ErrorContains(t, err, "binding changed")
	_, err = MoveAISessionWorkSpace(project, profile, "deleted", 0, idB, "")
	require.Error(t, err)
	checkChange(false)
	moved, err := MoveAISessionWorkSpace(project, profile, "SessionA", idA, idB, "")
	require.NoError(t, err)
	require.Equal(t, b.GetDirectories(), moved.GetDirectories())
	checkChange(true)
	_, err = MoveAISessionWorkSpace(project, profile, "SessionA", idB, idB, b.Name)
	require.NoError(t, err)
	checkChange(false)
	require.NoError(t, BindAISessionWorkSpace(project, "SessionA", idA))
	for sessionID, want := range map[string]int64{"SessionA": idB, "SessionB": idB, "other": idA} {
		meta, err := GetAISessionMetaBySessionID(project, sessionID)
		require.NoError(t, err)
		require.Equal(t, want, meta.WorkSpaceID)
		if sessionID == "SessionA" {
			require.Equal(t, "keep", meta.Title)
		}
	}
	for _, original := range []*schema.AIWorkSpace{a, b} {
		stored, err := GetAIWorkSpaceByID(profile, int64(original.ID))
		require.NoError(t, err)
		require.Equal(t, original.Name, stored.Name)
		require.Equal(t, original.GetDirectories(), stored.GetDirectories())
	}
}
