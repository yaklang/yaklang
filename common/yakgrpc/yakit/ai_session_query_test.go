package yakit

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestAISessionUnboundWorkspaceFilters(t *testing.T) {
	db := newAIWorkSpaceTestDB(t)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)
	for _, session := range []*schema.AISession{
		{SessionID: "zero", Source: "cli"},
		{SessionID: "null", Source: "ide"},
		{SessionID: "bound", Source: "cli", WorkSpaceID: 7},
	} {
		require.NoError(t, db.Create(session).Error)
	}
	require.NoError(t, db.Model(&schema.AISession{}).Where("session_id = ?", "null").UpdateColumn("work_space_id", nil).Error)
	query := func(filter *ypb.AISessionFilter) []string {
		var ids []string
		require.NoError(t, FilterAISessionMeta(db, filter).Pluck("session_id", &ids).Error)
		return ids
	}
	require.ElementsMatch(t, []string{"zero", "null", "bound"}, query(nil))
	require.ElementsMatch(t, []string{"zero", "null"}, query(&ypb.AISessionFilter{OnlyUnboundWorkspace: true}))
	require.Equal(t, []string{"zero"}, query(&ypb.AISessionFilter{OnlyUnboundWorkspace: true, Source: []string{"cli"}}))
	require.Empty(t, query(&ypb.AISessionFilter{OnlyUnboundWorkspace: true, WorkSpaceId: []int64{7}}))
	ids, err := QueryAISessionIDsForDelete(db, &ypb.DeleteAISessionFilter{OnlyUnboundWorkspace: true}, false)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"zero", "null"}, ids)
	ids, err = QueryAISessionIDsForDelete(db, &ypb.DeleteAISessionFilter{OnlyUnboundWorkspace: true, SessionID: []string{"null", "bound"}}, false)
	require.NoError(t, err)
	require.Equal(t, []string{"null"}, ids)
	ids, err = QueryAISessionIDsForDelete(db, &ypb.DeleteAISessionFilter{OnlyUnboundWorkspace: true, WorkSpaceId: []int64{7}}, false)
	require.NoError(t, err)
	require.Empty(t, ids)
	_, err = QueryAISessionIDsForDelete(db, &ypb.DeleteAISessionFilter{WorkSpaceId: []int64{0, -1}}, false)
	require.ErrorContains(t, err, "at least one filter condition is required")
}

// TestApplyAISessionPlatformFilter verifies the platform filter narrows IM
// sessions by the platform stored inside the im_source JSON column, and is
// a no-op when no platforms are provided.
func TestApplyAISessionPlatformFilter(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	feishu := "pf-feishu-" + uuid.NewString()
	dingtalk := "pf-dingtalk-" + uuid.NewString()
	for _, sid := range []string{feishu, dingtalk} {
		_, err = EnsureAISessionMeta(db, sid, "im")
		require.NoError(t, err)
	}
	require.NoError(t, db.Model(&schema.AISession{}).Where("session_id = ?", feishu).
		UpdateColumn("im_source", `{"platform":"feishu","chatType":"private"}`).Error)
	require.NoError(t, db.Model(&schema.AISession{}).Where("session_id = ?", dingtalk).
		UpdateColumn("im_source", `{"platform":"dingtalk","chatType":"group"}`).Error)

	query := func(platforms []string) []string {
		var ids []string
		q := applyAISessionPlatformFilter(db.Model(&schema.AISession{}).Where("source = ?", "im"), platforms)
		require.NoError(t, q.Pluck("session_id", &ids).Error)
		return ids
	}

	// No platform filter: returns both (no-op).
	ids := query(nil)
	require.ElementsMatch(t, []string{feishu, dingtalk}, ids)

	// feishu only.
	ids = query([]string{"feishu"})
	require.Equal(t, []string{feishu}, ids)

	// dingtalk only.
	ids = query([]string{"dingtalk"})
	require.Equal(t, []string{dingtalk}, ids)

	// case-insensitive + dedup.
	ids = query([]string{"Feishu", "feishu"})
	require.Equal(t, []string{feishu}, ids)

	// multiple platforms OR.
	ids = query([]string{"feishu", "dingtalk"})
	require.ElementsMatch(t, []string{feishu, dingtalk}, ids)
}

// TestFilterAISessionMeta_Platform exercises the public FilterAISessionMeta
// entry point combining source + platform.
func TestFilterAISessionMeta_Platform(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	feishu := "fm-feishu-" + uuid.NewString()
	dingtalk := "fm-dingtalk-" + uuid.NewString()
	for _, sid := range []string{feishu, dingtalk} {
		_, err = EnsureAISessionMeta(db, sid, "im")
		require.NoError(t, err)
	}
	require.NoError(t, db.Model(&schema.AISession{}).Where("session_id = ?", feishu).
		UpdateColumn("im_source", `{"platform":"feishu"}`).Error)
	require.NoError(t, db.Model(&schema.AISession{}).Where("session_id = ?", dingtalk).
		UpdateColumn("im_source", `{"platform":"dingtalk"}`).Error)

	var ids []string
	q := FilterAISessionMeta(db, &ypb.AISessionFilter{Source: []string{"im"}, Platform: []string{"feishu"}})
	require.NoError(t, q.Pluck("session_id", &ids).Error)
	require.Equal(t, []string{feishu}, ids)
}

// TestQueryAISessionIDsForDelete_Platform verifies deletion lookup narrows by
// platform so only the matching IM sessions are targeted.
func TestQueryAISessionIDsForDelete_Platform(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	feishu := "pd-feishu-" + uuid.NewString()
	dingtalk := "pd-dingtalk-" + uuid.NewString()
	for _, sid := range []string{feishu, dingtalk} {
		_, err = EnsureAISessionMeta(db, sid, "im")
		require.NoError(t, err)
	}
	require.NoError(t, db.Model(&schema.AISession{}).Where("session_id = ?", feishu).
		UpdateColumn("im_source", `{"platform":"feishu"}`).Error)
	require.NoError(t, db.Model(&schema.AISession{}).Where("session_id = ?", dingtalk).
		UpdateColumn("im_source", `{"platform":"dingtalk"}`).Error)

	ids, err := QueryAISessionIDsForDelete(db, &ypb.DeleteAISessionFilter{
		Source:   []string{"im"},
		Platform: []string{"feishu"},
	}, false)
	require.NoError(t, err)
	require.Equal(t, []string{feishu}, ids)

	// Platform-only filter (no source) is accepted as a valid condition.
	ids, err = QueryAISessionIDsForDelete(db, &ypb.DeleteAISessionFilter{
		Platform: []string{"dingtalk"},
	}, false)
	require.NoError(t, err)
	require.Equal(t, []string{dingtalk}, ids)
}

// TestApplyAISessionWorkSpaceFilter verifies the workspace filter matches the
// durable ai_sessions_v1.work_space_id column, so ids are compared exactly
// (3 never matches 13 / 30 / 31) and sessions without a workspace never match.
func TestApplyAISessionWorkSpaceFilter(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	ws1 := "ws-filter-1-" + uuid.NewString()
	ws2 := "ws-filter-2-" + uuid.NewString()
	ws13 := "ws-filter-13-" + uuid.NewString()
	notBound := "ws-filter-not-bound-" + uuid.NewString()

	for sid, ws := range map[string]int64{ws1: 1, ws2: 2, ws13: 13} {
		_, err = CreateOrUpdateAISessionMetaOnStart(db, sid, &ypb.AIStartParams{WorkSpaceId: ws}, time.Now())
		require.NoError(t, err)
	}
	_, err = CreateOrUpdateAISessionMetaOnStart(db, notBound, &ypb.AIStartParams{}, time.Now())
	require.NoError(t, err)

	query := func(ids []int64) []string {
		var got []string
		q := applyAISessionWorkSpaceFilter(db.Model(&schema.AISession{}), ids)
		require.NoError(t, q.Pluck("session_id", &got).Error)
		return got
	}

	require.ElementsMatch(t, []string{ws1}, query([]int64{1}))
	require.ElementsMatch(t, []string{ws1, ws2}, query([]int64{1, 2, 1}))
	require.ElementsMatch(t, []string{ws13}, query([]int64{13}))
	require.Empty(t, query([]int64{3}))
}

// TestQueryAISessionIDsForDelete_WorkSpace verifies deletion lookup by
// workspace, the AND combination with another condition, and the guard that an
// all-invalid workspace filter cannot silently select every session.
func TestQueryAISessionIDsForDelete_WorkSpace(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	ws1cli := "wsq-1-cli-" + uuid.NewString()
	ws1ide := "wsq-1-ide-" + uuid.NewString()
	ws2 := "wsq-2-" + uuid.NewString()
	ws13 := "wsq-13-" + uuid.NewString()
	notBound := "wsq-not-bound-" + uuid.NewString()

	for sid, ws := range map[string]int64{ws1cli: 1, ws1ide: 1, ws2: 2, ws13: 13} {
		_, err = CreateOrUpdateAISessionMetaOnStart(db, sid, &ypb.AIStartParams{WorkSpaceId: ws}, time.Now())
		require.NoError(t, err)
	}
	_, err = CreateOrUpdateAISessionMetaOnStart(db, notBound, &ypb.AIStartParams{}, time.Now())
	require.NoError(t, err)
	require.NoError(t, db.Model(&schema.AISession{}).Where("session_id = ?", ws1cli).UpdateColumn("source", "cli").Error)
	require.NoError(t, db.Model(&schema.AISession{}).Where("session_id = ?", ws1ide).UpdateColumn("source", "ide").Error)

	ids, err := QueryAISessionIDsForDelete(db, &ypb.DeleteAISessionFilter{
		WorkSpaceId: []int64{1},
	}, false)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{ws1cli, ws1ide}, ids)

	// Workspace AND Source: only the ws1 session with source=cli matches.
	ids, err = QueryAISessionIDsForDelete(db, &ypb.DeleteAISessionFilter{
		WorkSpaceId: []int64{1},
		Source:      []string{"cli"},
	}, false)
	require.NoError(t, err)
	require.Equal(t, []string{ws1cli}, ids)

	// Invalid-only workspace ids must not become delete-everything.
	_, err = QueryAISessionIDsForDelete(db, &ypb.DeleteAISessionFilter{
		WorkSpaceId: []int64{0, -1},
	}, false)
	require.Error(t, err)
	require.Contains(t, err.Error(), "at least one filter condition is required")
}

// TestFilterAISessionMetaByWorkSpace verifies the session list can be filtered
// by the durable workspace column, AND-combined with the other filter fields.
func TestFilterAISessionMetaByWorkSpace(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	ws1cli := "wsf-1-cli-" + uuid.NewString()
	ws1ide := "wsf-1-ide-" + uuid.NewString()
	ws2 := "wsf-2-" + uuid.NewString()
	notBound := "wsf-not-bound-" + uuid.NewString()

	for sid, ws := range map[string]int64{ws1cli: 1, ws1ide: 1, ws2: 2} {
		_, err = CreateOrUpdateAISessionMetaOnStart(db, sid, &ypb.AIStartParams{WorkSpaceId: ws}, time.Now())
		require.NoError(t, err)
	}
	_, err = CreateOrUpdateAISessionMetaOnStart(db, notBound, &ypb.AIStartParams{}, time.Now())
	require.NoError(t, err)
	require.NoError(t, db.Model(&schema.AISession{}).Where("session_id = ?", ws1cli).UpdateColumn("source", "cli").Error)
	require.NoError(t, db.Model(&schema.AISession{}).Where("session_id = ?", ws1ide).UpdateColumn("source", "ide").Error)

	query := func(filter *ypb.AISessionFilter) []string {
		var ids []string
		q := FilterAISessionMeta(db, filter)
		require.NoError(t, q.Pluck("session_id", &ids).Error)
		return ids
	}

	require.ElementsMatch(t, []string{ws1cli, ws1ide}, query(&ypb.AISessionFilter{WorkSpaceId: []int64{1}}))
	require.ElementsMatch(t, []string{ws1cli}, query(&ypb.AISessionFilter{WorkSpaceId: []int64{1}, Source: []string{"cli"}}))
	// Invalid-only workspace ids are ignored, matching the delete-filter guard.
	require.ElementsMatch(t, []string{ws1cli, ws1ide, ws2, notBound}, query(&ypb.AISessionFilter{WorkSpaceId: []int64{0, -1}}))
}
