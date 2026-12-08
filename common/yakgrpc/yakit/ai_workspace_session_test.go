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
