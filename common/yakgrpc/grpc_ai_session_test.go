package yakgrpc

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestServer_QueryAISession_Pagination(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	srv := &Server{projectDatabase: db}

	marker := "query-session-page-" + uuid.NewString()
	sessionIDs := make([]string, 0, 5)
	for i := 1; i <= 5; i++ {
		sessionID := fmt.Sprintf("%s-%d", marker, i)
		sessionIDs = append(sessionIDs, sessionID)
		_, err = yakit.CreateOrUpdateAISessionMeta(db, sessionID, fmt.Sprintf("%s-title-%d", marker, i))
		require.NoError(t, err)
		_, err = yakit.CreateOrUpdateAISessionMetaStartParams(db, sessionID, &ypb.AIStartParams{
			AIService:         "svc",
			AIModelName:       fmt.Sprintf("model-%d", i),
			TimelineSessionID: sessionID,
		})
		require.NoError(t, err)
		require.NoError(t, db.Model(&schema.AISession{}).
			Where("session_id = ?", sessionID).
			UpdateColumn("last_used_at", time.Unix(int64(2000+i), 0)).Error)
		require.NoError(t, db.Model(&schema.AISession{}).
			Where("session_id = ?", sessionID).
			UpdateColumn("updated_at", time.Unix(int64(1000+i), 0)).Error)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	page1, err := srv.QueryAISession(ctx, &ypb.QueryAISessionRequest{
		Pagination: &ypb.Paging{
			Page:    1,
			Limit:   2,
			OrderBy: "updated_at",
			Order:   "desc",
		},
		Filter: &ypb.AISessionFilter{
			Keyword: marker,
		},
	})
	require.NoError(t, err)
	require.Equal(t, int64(5), page1.GetTotal())
	require.Len(t, page1.GetData(), 2)
	require.Equal(t, sessionIDs[4], page1.GetData()[0].GetSessionID())
	require.Equal(t, sessionIDs[3], page1.GetData()[1].GetSessionID())
	require.Equal(t, "model-5", page1.GetData()[0].GetStartParams().GetAIModelName())
	require.Equal(t, int64(2005), page1.GetData()[0].GetLastUsedAt())

	page2, err := srv.QueryAISession(ctx, &ypb.QueryAISessionRequest{
		Pagination: &ypb.Paging{
			Page:    2,
			Limit:   2,
			OrderBy: "updated_at",
			Order:   "desc",
		},
		Filter: &ypb.AISessionFilter{
			Keyword: marker,
		},
	})
	require.NoError(t, err)
	require.Equal(t, int64(5), page2.GetTotal())
	require.Len(t, page2.GetData(), 2)
	require.Equal(t, sessionIDs[2], page2.GetData()[0].GetSessionID())
	require.Equal(t, sessionIDs[1], page2.GetData()[1].GetSessionID())

	page3, err := srv.QueryAISession(ctx, &ypb.QueryAISessionRequest{
		Pagination: &ypb.Paging{
			Page:    3,
			Limit:   2,
			OrderBy: "updated_at",
			Order:   "desc",
		},
		Filter: &ypb.AISessionFilter{
			Keyword: marker,
		},
	})
	require.NoError(t, err)
	require.Equal(t, int64(5), page3.GetTotal())
	require.Len(t, page3.GetData(), 1)
	require.Equal(t, sessionIDs[0], page3.GetData()[0].GetSessionID())
}

// TestServer_QueryAISession_WorkSpaceBinding verifies the workspace is a
// first-class session field in the query response and is never serialized into
// the session's start params.
func TestServer_QueryAISession_WorkSpaceBinding(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	srv := &Server{projectDatabase: db}
	sessionID := "query-workspace-" + uuid.NewString()
	_, err = yakit.CreateOrUpdateAISessionMetaOnStart(db, sessionID, &ypb.AIStartParams{WorkSpaceId: 42}, time.Now())
	require.NoError(t, err)

	resp, err := srv.QueryAISession(context.Background(), &ypb.QueryAISessionRequest{
		Pagination: &ypb.Paging{Page: 1, Limit: 10},
		Filter:     &ypb.AISessionFilter{Keyword: sessionID, WorkSpaceId: []int64{42}},
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), resp.GetTotal())
	require.EqualValues(t, 42, resp.GetData()[0].GetWorkSpaceId())
	require.Zero(t, resp.GetData()[0].GetStartParams().GetWorkSpaceId(),
		"start params must not carry the workspace binding")
}

func TestServer_GetAISessionCurrentResources(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISessionTaskInput{}).Error)

	sessionID := "session-current-resources-" + uuid.NewString()
	fileResource := yakit.AISessionTaskResource{
		Type: "file", Key: "file_path", Value: "/tmp/workspace",
	}
	browserResource := yakit.AISessionTaskResource{
		Type: "browser", Key: "browser_device", Value: `{"deviceId":"device-a"}`,
	}
	require.NoError(t, yakit.SaveAISessionTaskInput(db, &yakit.SaveAISessionTaskInputParams{
		SessionID:     sessionID,
		TaskID:        "task-current-resources-1",
		TaskUUID:      uuid.NewString(),
		UserInputUUID: "input-current-resources-1",
		Resources:     []yakit.AISessionTaskResource{fileResource},
	}))
	require.NoError(t, yakit.SaveAISessionTaskInput(db, &yakit.SaveAISessionTaskInputParams{
		SessionID:     sessionID,
		TaskID:        "task-current-resources-2",
		TaskUUID:      uuid.NewString(),
		UserInputUUID: "input-current-resources-2",
		Resources:     []yakit.AISessionTaskResource{browserResource},
	}))

	server := &Server{projectDatabase: db}
	response, err := server.GetAISessionCurrentResources(context.Background(), &ypb.GetAISessionCurrentResourcesRequest{
		SessionID: sessionID,
	})
	require.NoError(t, err)
	require.Equal(t, sessionID, response.GetSessionID())
	require.Equal(t, "task-current-resources-2", response.GetTaskID())
	require.Equal(t, "input-current-resources-2", response.GetUserInputUUID())
	require.Len(t, response.GetTaskResources(), 1)
	require.Equal(t, "browser", response.GetTaskResources()[0].GetType())
	require.Empty(t, response.GetTaskResources()[0].GetScope())
	require.Empty(t, response.GetTaskResources()[0].GetSource())
	require.Len(t, response.GetSessionResources(), 2)
	require.Equal(t, "browser", response.GetSessionResources()[0].GetType())
	require.Equal(t, "file", response.GetSessionResources()[1].GetType())

	missing, err := server.GetAISessionCurrentResources(context.Background(), &ypb.GetAISessionCurrentResourcesRequest{
		SessionID: "missing-" + uuid.NewString(),
	})
	require.NoError(t, err)
	require.NotNil(t, missing)
	require.Empty(t, missing.GetTaskID())
	require.Empty(t, missing.GetTaskResources())
	require.Empty(t, missing.GetSessionResources())
}

func TestServer_QueryAISession_DefaultPagination(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	srv := &Server{projectDatabase: db}

	marker := "query-session-default-" + uuid.NewString()
	for i := 0; i < 3; i++ {
		_, err = yakit.CreateOrUpdateAISessionMeta(db, fmt.Sprintf("%s-%d", marker, i), marker)
		require.NoError(t, err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	resp, err := srv.QueryAISession(ctx, &ypb.QueryAISessionRequest{
		Filter: &ypb.AISessionFilter{
			Keyword: marker,
		},
	})
	require.NoError(t, err)
	require.Equal(t, int64(3), resp.GetTotal())
	require.Equal(t, int64(1), resp.GetPagination().GetPage())
	require.Equal(t, int64(30), resp.GetPagination().GetLimit())
	require.Equal(t, "updated_at", resp.GetPagination().GetOrderBy())
	require.Equal(t, "desc", resp.GetPagination().GetOrder())
}

func TestServer_QueryAISession_FilterBySource(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	srv := &Server{projectDatabase: db}

	marker := "src-filter-" + uuid.NewString()
	s1 := marker + "-1"
	s2 := marker + "-2"
	s3 := marker + "-3"

	_, err = yakit.CreateOrUpdateAISessionMeta(db, s1, marker+"-t1")
	require.NoError(t, err)
	_, err = yakit.CreateOrUpdateAISessionMeta(db, s2, marker+"-t2")
	require.NoError(t, err)
	_, err = yakit.CreateOrUpdateAISessionMeta(db, s3, marker+"-t3")
	require.NoError(t, err)
	require.NoError(t, db.Model(&schema.AISession{}).Where("session_id = ?", s1).UpdateColumn("source", "alpha").Error)
	require.NoError(t, db.Model(&schema.AISession{}).Where("session_id = ?", s2).UpdateColumn("source", "beta").Error)
	require.NoError(t, db.Model(&schema.AISession{}).Where("session_id = ?", s3).UpdateColumn("source", "alpha").Error)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	resp, err := srv.QueryAISession(ctx, &ypb.QueryAISessionRequest{
		Filter: &ypb.AISessionFilter{
			Keyword: marker,
			Source:  []string{"alpha"},
		},
	})
	require.NoError(t, err)
	require.Equal(t, int64(2), resp.GetTotal())
	ids := []string{resp.GetData()[0].GetSessionID(), resp.GetData()[1].GetSessionID()}
	require.Contains(t, ids, s1)
	require.Contains(t, ids, s3)
	for _, row := range resp.GetData() {
		require.Equal(t, "alpha", row.GetSource())
	}
}

// TestServer_QueryAISession_FilterByPlatform verifies that querying with
// Platform filters IM sessions by the platform stored inside im_source JSON,
// without mixing up feishu and dingtalk sessions (both have source="im").
func TestServer_QueryAISession_FilterByPlatform(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	srv := &Server{projectDatabase: db}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	marker := "plat-filter-" + uuid.NewString()
	feishuSession := marker + "-feishu"
	dingtalkSession := marker + "-dingtalk"

	for _, sid := range []string{feishuSession, dingtalkSession} {
		_, err = yakit.EnsureAISessionMeta(db, sid, "im")
		require.NoError(t, err)
	}
	// Write IM meta so im_source JSON carries the platform.
	_, err = srv.UpdateAISessionIMMeta(ctx, &ypb.UpdateAISessionIMMetaRequest{
		SessionID: feishuSession,
		Meta:      &ypb.IMSourceMeta{Platform: "feishu", ChatType: "private"},
	})
	require.NoError(t, err)
	_, err = srv.UpdateAISessionIMMeta(ctx, &ypb.UpdateAISessionIMMetaRequest{
		SessionID: dingtalkSession,
		Meta:      &ypb.IMSourceMeta{Platform: "dingtalk", ChatType: "group"},
	})
	require.NoError(t, err)

	// Query feishu only.
	resp, err := srv.QueryAISession(ctx, &ypb.QueryAISessionRequest{
		Filter: &ypb.AISessionFilter{Keyword: marker, Source: []string{"im"}, Platform: []string{"feishu"}},
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), resp.GetTotal())
	require.Equal(t, feishuSession, resp.GetData()[0].GetSessionID())

	// Query dingtalk only.
	resp, err = srv.QueryAISession(ctx, &ypb.QueryAISessionRequest{
		Filter: &ypb.AISessionFilter{Keyword: marker, Source: []string{"im"}, Platform: []string{"dingtalk"}},
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), resp.GetTotal())
	require.Equal(t, dingtalkSession, resp.GetData()[0].GetSessionID())
}

// TestServer_DeleteAISession_ByPlatform verifies that deleting by Platform
// only removes sessions of that platform, leaving the other IM platform intact.
// Uses the full project database (via consts) so the delete pipeline can reach
// all related tables (ai_agent_runtimes, rag, memory, ...).
func TestServer_DeleteAISession_ByPlatform(t *testing.T) {
	db := consts.GetGormProjectDatabase()
	srv := &Server{}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	marker := "plat-del-" + uuid.NewString()
	feishuSession := marker + "-feishu"
	dingtalkSession := marker + "-dingtalk"

	for _, sid := range []string{feishuSession, dingtalkSession} {
		_, err := yakit.EnsureAISessionMeta(db, sid, "im")
		require.NoError(t, err)
	}
	_, err := srv.UpdateAISessionIMMeta(ctx, &ypb.UpdateAISessionIMMetaRequest{
		SessionID: feishuSession,
		Meta:      &ypb.IMSourceMeta{Platform: "feishu", ChatType: "private"},
	})
	require.NoError(t, err)
	_, err = srv.UpdateAISessionIMMeta(ctx, &ypb.UpdateAISessionIMMetaRequest{
		SessionID: dingtalkSession,
		Meta:      &ypb.IMSourceMeta{Platform: "dingtalk", ChatType: "group"},
	})
	require.NoError(t, err)

	// Delete feishu only, scoped to the two test sessions (AND with SessionID)
	// so we never touch unrelated real IM sessions in the project database.
	_, err = srv.DeleteAISession(ctx, &ypb.DeleteAISessionRequest{
		Filter: &ypb.DeleteAISessionFilter{
			SessionID: []string{feishuSession, dingtalkSession},
			Source:    []string{"im"},
			Platform:  []string{"feishu"},
		},
	})
	require.NoError(t, err)

	// feishu gone, dingtalk remains (isolated by marker keyword).
	resp, err := srv.QueryAISession(ctx, &ypb.QueryAISessionRequest{
		Filter: &ypb.AISessionFilter{Keyword: marker, Source: []string{"im"}},
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), resp.GetTotal())
	require.Equal(t, dingtalkSession, resp.GetData()[0].GetSessionID())
}

func newAISessionDeleteTestDB(t *testing.T) *gorm.DB {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&schema.AISession{},
		&schema.AIAgentRuntime{},
		&schema.AiCheckpoint{},
		&schema.AiOutputEvent{},
		&schema.AiProcessAndAiEvent{},
		&schema.AISessionPlanAndExec{},
		&schema.AITrajectory{},
	).Error)
	return db
}

// TestServer_DeleteAISession_ByWorkSpace verifies deleting with WorkSpaceId
// removes only the sessions bound to that workspace. Sessions bound to another
// workspace (including a prefix collision such as 13) and sessions without a
// workspace survive.
func TestServer_DeleteAISession_ByWorkSpace(t *testing.T) {
	db := newAISessionDeleteTestDB(t)
	srv := &Server{projectDatabase: db}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	marker := "ws-del-" + uuid.NewString()
	ws1a := marker + "-ws1-a"
	ws1b := marker + "-ws1-b"
	ws2 := marker + "-ws2"
	ws13 := marker + "-ws13"
	notBound := marker + "-not-bound"

	for sid, ws := range map[string]int64{ws1a: 1, ws1b: 1, ws2: 2, ws13: 13} {
		_, err := yakit.CreateOrUpdateAISessionMetaOnStart(db, sid, &ypb.AIStartParams{WorkSpaceId: ws}, time.Now())
		require.NoError(t, err)
	}
	_, err := yakit.CreateOrUpdateAISessionMetaOnStart(db, notBound, &ypb.AIStartParams{}, time.Now())
	require.NoError(t, err)

	_, err = srv.DeleteAISession(ctx, &ypb.DeleteAISessionRequest{
		Filter: &ypb.DeleteAISessionFilter{WorkSpaceId: []int64{1}},
	})
	require.NoError(t, err)

	resp, err := srv.QueryAISession(ctx, &ypb.QueryAISessionRequest{
		Filter: &ypb.AISessionFilter{Keyword: marker},
	})
	require.NoError(t, err)
	require.Equal(t, int64(3), resp.GetTotal())
	var got []string
	for _, d := range resp.GetData() {
		got = append(got, d.GetSessionID())
	}
	require.ElementsMatch(t, []string{ws2, ws13, notBound}, got)
}

// TestServer_DeleteAISession_ByWorkSpace_AndSource verifies the workspace
// filter is AND-combined with the other delete filter conditions.
func TestServer_DeleteAISession_ByWorkSpace_AndSource(t *testing.T) {
	db := newAISessionDeleteTestDB(t)
	srv := &Server{projectDatabase: db}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	marker := "ws-and-del-" + uuid.NewString()
	ws1cli := marker + "-ws1-cli"
	ws1ide := marker + "-ws1-ide"
	ws2 := marker + "-ws2"

	for sid, ws := range map[string]int64{ws1cli: 1, ws1ide: 1, ws2: 2} {
		_, err := yakit.CreateOrUpdateAISessionMetaOnStart(db, sid, &ypb.AIStartParams{WorkSpaceId: ws}, time.Now())
		require.NoError(t, err)
	}
	require.NoError(t, db.Model(&schema.AISession{}).Where("session_id = ?", ws1cli).UpdateColumn("source", "cli").Error)
	require.NoError(t, db.Model(&schema.AISession{}).Where("session_id = ?", ws1ide).UpdateColumn("source", "ide").Error)

	_, err := srv.DeleteAISession(ctx, &ypb.DeleteAISessionRequest{
		Filter: &ypb.DeleteAISessionFilter{
			WorkSpaceId: []int64{1},
			Source:      []string{"cli"},
		},
	})
	require.NoError(t, err)

	resp, err := srv.QueryAISession(ctx, &ypb.QueryAISessionRequest{
		Filter: &ypb.AISessionFilter{Keyword: marker},
	})
	require.NoError(t, err)
	require.Equal(t, int64(2), resp.GetTotal())
	var got []string
	for _, d := range resp.GetData() {
		got = append(got, d.GetSessionID())
	}
	require.ElementsMatch(t, []string{ws1ide, ws2}, got)
}

// TestServer_DeleteAISession_ByWorkSpace_InvalidOnlyGuard verifies an
// all-invalid workspace filter still fails the "at least one filter condition
// is required" guard instead of silently becoming delete-everything.
func TestServer_DeleteAISession_ByWorkSpace_InvalidOnlyGuard(t *testing.T) {
	db := newAISessionDeleteTestDB(t)
	srv := &Server{projectDatabase: db}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	marker := "ws-guard-del-" + uuid.NewString()
	session := marker + "-s"
	_, err := yakit.CreateOrUpdateAISessionMetaOnStart(db, session, &ypb.AIStartParams{WorkSpaceId: 1}, time.Now())
	require.NoError(t, err)

	_, err = srv.DeleteAISession(ctx, &ypb.DeleteAISessionRequest{
		Filter: &ypb.DeleteAISessionFilter{WorkSpaceId: []int64{0, -1}},
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "at least one filter condition is required")

	resp, err := srv.QueryAISession(ctx, &ypb.QueryAISessionRequest{
		Filter: &ypb.AISessionFilter{Keyword: marker},
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), resp.GetTotal())
	require.Equal(t, session, resp.GetData()[0].GetSessionID())
}

// TestServer_DeleteAISession_ByWorkSpace_DeleteAll verifies DeleteAll still
// ignores the workspace filter and removes every session.
func TestServer_DeleteAISession_ByWorkSpace_DeleteAll(t *testing.T) {
	db := newAISessionDeleteTestDB(t)
	srv := &Server{projectDatabase: db}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	marker := "ws-all-del-" + uuid.NewString()
	ws1 := marker + "-ws1"
	ws2 := marker + "-ws2"
	for sid, ws := range map[string]int64{ws1: 1, ws2: 2} {
		_, err := yakit.CreateOrUpdateAISessionMetaOnStart(db, sid, &ypb.AIStartParams{WorkSpaceId: ws}, time.Now())
		require.NoError(t, err)
	}

	_, err := srv.DeleteAISession(ctx, &ypb.DeleteAISessionRequest{
		DeleteAll: true,
		Filter:    &ypb.DeleteAISessionFilter{WorkSpaceId: []int64{1}},
	})
	require.NoError(t, err)

	resp, err := srv.QueryAISession(ctx, &ypb.QueryAISessionRequest{
		Filter: &ypb.AISessionFilter{Keyword: marker},
	})
	require.NoError(t, err)
	require.Equal(t, int64(0), resp.GetTotal())
}

// UpdateAISessionIMMeta 写入后，QueryAISession 应能返回 IMSourceMeta，
// 且 im_source 列存储的是可往返的 protojson。
func TestServer_UpdateAISessionIMMeta(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	srv := &Server{projectDatabase: db}

	sessionID := "im-session-" + uuid.NewString()
	// 先建一个 source=im 的空行（模拟 agent 启动写入）
	_, err = yakit.EnsureAISessionMeta(db, sessionID, "im")
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// IM 引擎回写 IM 元数据
	meta := &ypb.IMSourceMeta{
		Platform:   "feishu",
		ChatType:   "private",
		ChatTitle:  "Feishu DM - 张三",
		SenderName: "张三",
		ThreadID:   "",
	}
	resp, err := srv.UpdateAISessionIMMeta(ctx, &ypb.UpdateAISessionIMMetaRequest{
		SessionID: sessionID,
		Meta:      meta,
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), resp.GetEffectRows())

	// QueryAISession 应返回 IMSourceMeta
	qResp, err := srv.QueryAISession(ctx, &ypb.QueryAISessionRequest{
		Filter: &ypb.AISessionFilter{SessionID: []string{sessionID}},
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), qResp.GetTotal())
	got := qResp.GetData()[0].GetIMSourceMeta()
	require.NotNil(t, got, "IMSourceMeta should be returned")
	require.Equal(t, "feishu", got.GetPlatform())
	require.Equal(t, "private", got.GetChatType())
	require.Equal(t, "Feishu DM - 张三", got.GetChatTitle())
	require.Equal(t, "张三", got.GetSenderName())

	// im_source 列持久化校验
	var row schema.AISession
	require.NoError(t, db.Where("session_id = ?", sessionID).First(&row).Error)
	require.NotEmpty(t, row.IMSource, "im_source column should be populated")
	parsed, err := yakit.UnmarshalAISessionIMSource(row.IMSource)
	require.NoError(t, err)
	require.Equal(t, "feishu", parsed.GetPlatform())

	// meta==nil 时清空列
	_, err = srv.UpdateAISessionIMMeta(ctx, &ypb.UpdateAISessionIMMetaRequest{
		SessionID: sessionID,
		Meta:      nil,
	})
	require.NoError(t, err)
	require.NoError(t, db.Where("session_id = ?", sessionID).First(&row).Error)
	require.Empty(t, row.IMSource, "im_source column should be cleared when meta is nil")
}

func TestServer_UpdateAISessionIMMeta_DoesNotInitializePrivateTitle(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	srv := &Server{projectDatabase: db}

	sessionID := "im-session-title-" + uuid.NewString()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	_, err = srv.UpdateAISessionIMMeta(ctx, &ypb.UpdateAISessionIMMetaRequest{
		SessionID: sessionID,
		Meta: &ypb.IMSourceMeta{
			Platform:   "feishu",
			ChatType:   "private",
			ChatTitle:  "私聊会话",
			SenderName: "xx",
		},
	})
	require.NoError(t, err)

	qResp, err := srv.QueryAISession(ctx, &ypb.QueryAISessionRequest{
		Filter: &ypb.AISessionFilter{SessionID: []string{sessionID}},
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), qResp.GetTotal())

	got := qResp.GetData()[0]
	require.Equal(t, "im", got.GetSource())
	require.Equal(t, "<未命名>", got.GetTitle())
	require.False(t, got.GetTitleInitialized())
	require.Equal(t, "feishu", got.GetIMSourceMeta().GetPlatform())
}

func TestServer_UpdateAISessionIMMeta_InitializesGroupTitle(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	srv := &Server{projectDatabase: db}

	sessionID := "im-session-group-title-" + uuid.NewString()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	_, err = srv.UpdateAISessionIMMeta(ctx, &ypb.UpdateAISessionIMMetaRequest{
		SessionID: sessionID,
		Meta: &ypb.IMSourceMeta{
			Platform:  "dingtalk",
			ChatType:  "group",
			ChatTitle: "安全测试群",
		},
	})
	require.NoError(t, err)

	qResp, err := srv.QueryAISession(ctx, &ypb.QueryAISessionRequest{
		Filter: &ypb.AISessionFilter{SessionID: []string{sessionID}},
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), qResp.GetTotal())

	got := qResp.GetData()[0]
	require.Equal(t, "im", got.GetSource())
	require.Equal(t, "安全测试群", got.GetTitle())
	require.True(t, got.GetTitleInitialized())
	require.Equal(t, "dingtalk", got.GetIMSourceMeta().GetPlatform())
}
