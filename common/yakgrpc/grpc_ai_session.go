package yakgrpc

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/lowhttp/httptrace"
	"github.com/yaklang/yaklang/common/yakgrpc/aisessioncleanup"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func defaultAISessionPaging() *ypb.Paging {
	return &ypb.Paging{
		Page:    1,
		Limit:   30,
		OrderBy: "updated_at",
		Order:   "desc",
	}
}

func (s *Server) QueryAISession(ctx context.Context, req *ypb.QueryAISessionRequest) (*ypb.QueryAISessionResponse, error) {
	if req == nil {
		req = &ypb.QueryAISessionRequest{}
	}

	paging := req.GetPagination()
	if paging == nil {
		paging = defaultAISessionPaging()
	}

	pag, sessions, err := yakit.QueryAISessionMetaPaging(s.GetProjectDatabase(), req.GetFilter(), paging)
	if err != nil {
		return nil, err
	}

	respData := make([]*ypb.AISession, 0, len(sessions))
	for _, item := range sessions {
		if item == nil {
			continue
		}
		var lastUsedAt int64
		var runtimeIDs []string
		startParams, err := yakit.UnmarshalAISessionStartParams(item.StartParams)
		if err != nil {
			return nil, err
		}
		imMeta, err := yakit.UnmarshalAISessionIMSource(item.IMSource)
		if err != nil {
			log.Warnf("unmarshal im source meta for session %s failed: %v", item.SessionID, err)
		}
		if !item.LastUsedAt.IsZero() {
			lastUsedAt = item.LastUsedAt.Unix()
		}
		if strings.TrimSpace(item.RelatedRuntimeIDS) != "" {
			json.Unmarshal([]byte(item.RelatedRuntimeIDS), &runtimeIDs)
		}
		respData = append(respData, &ypb.AISession{
			Id:                int64(item.ID),
			SessionID:         item.SessionID,
			Title:             item.Title,
			TitleInitialized:  item.TitleInitialized,
			CreatedAt:         item.CreatedAt.Unix(),
			UpdatedAt:         item.UpdatedAt.Unix(),
			LastUsedAt:        lastUsedAt,
			RelatedRuntimeIDs: runtimeIDs,
			StartParams:       startParams,
			Source:            item.Source,
			IMSourceMeta:      imMeta,
			IsRunning:         s.isAISessionRunning(item.SessionID),
			WorkSpaceId:       item.WorkSpaceID,
		})
	}

	return &ypb.QueryAISessionResponse{
		Pagination: &ypb.Paging{
			Page:    int64(pag.Page),
			Limit:   int64(pag.Limit),
			OrderBy: paging.GetOrderBy(),
			Order:   paging.GetOrder(),
		},
		Total: int64(pag.TotalRecord),
		Data:  respData,
	}, nil
}

func convertAISessionTaskResourceInfos(resources []yakit.AISessionTaskResource) []*ypb.AISessionTaskResourceInfo {
	result := make([]*ypb.AISessionTaskResourceInfo, 0, len(resources))
	for _, resource := range resources {
		result = append(result, &ypb.AISessionTaskResourceInfo{
			Type:  resource.Type,
			Key:   resource.Key,
			Value: resource.Value,
		})
	}
	return result
}

func (s *Server) GetAISessionCurrentResources(ctx context.Context, req *ypb.GetAISessionCurrentResourcesRequest) (*ypb.GetAISessionCurrentResourcesResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if req == nil {
		return nil, utils.Error("request is nil")
	}
	sessionID := strings.TrimSpace(req.GetSessionID())
	if sessionID == "" {
		return nil, utils.Error("session_id is required")
	}
	current, err := yakit.GetAISessionCurrentResources(s.GetProjectDatabase(), sessionID)
	if err != nil {
		return nil, err
	}
	if current == nil {
		return &ypb.GetAISessionCurrentResourcesResponse{SessionID: sessionID}, nil
	}
	return &ypb.GetAISessionCurrentResourcesResponse{
		SessionID:        current.SessionID,
		TaskID:           current.TaskID,
		UserInputUUID:    current.UserInputUUID,
		TaskResources:    convertAISessionTaskResourceInfos(current.TaskResources),
		SessionResources: convertAISessionTaskResourceInfos(current.SessionResources),
	}, nil
}

func (s *Server) isAISessionRunning(sessionID string) bool {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return false
	}
	runtime := s.getReActSessionRuntime()
	return runtime != nil && runtime.IsSessionBusy(sessionID)
}

func (s *Server) UpdateAISessionTitle(ctx context.Context, req *ypb.UpdateAISessionTitleRequest) (*ypb.DbOperateMessage, error) {
	if req == nil {
		return nil, utils.Errorf("request is nil")
	}
	sessionID := strings.TrimSpace(req.GetSessionID())
	if sessionID == "" {
		return nil, utils.Errorf("session_id is required")
	}

	db := s.GetProjectDatabase()
	affected, err := yakit.UpdateAISessionMetaTitle(db, sessionID, req.GetTitle())
	if err != nil {
		return nil, err
	}
	if affected == 0 {
		if _, err := yakit.CreateOrUpdateAISessionMeta(db, sessionID, req.GetTitle()); err != nil {
			return nil, err
		}
		affected = 1
	}

	return &ypb.DbOperateMessage{
		TableName:    (&schema.AISession{}).TableName(),
		Operation:    "update",
		EffectRows:   affected,
		ExtraMessage: "session_id=" + sessionID,
	}, nil
}

// UpdateAISessionIMMeta 由 IM 引擎在建立 agent 会话成功后调用，回写结构化 IM 元数据
// （平台 / 会话类型 / 可读标题 / 发送者 / 话题），用于 Yakit 历史列表展示与按平台筛选。
// best-effort：写失败只返回错误，不影响 agent 主流程。
func (s *Server) UpdateAISessionIMMeta(ctx context.Context, req *ypb.UpdateAISessionIMMetaRequest) (*ypb.DbOperateMessage, error) {
	if req == nil {
		return nil, utils.Errorf("request is nil")
	}
	sessionID := strings.TrimSpace(req.GetSessionID())
	if sessionID == "" {
		return nil, utils.Errorf("session_id is required")
	}

	db := s.GetProjectDatabase()
	affected, err := yakit.UpdateAISessionIMMeta(db, sessionID, req.GetMeta())
	if err != nil {
		return nil, err
	}

	return &ypb.DbOperateMessage{
		TableName:    (&schema.AISession{}).TableName(),
		Operation:    "update",
		EffectRows:   affected,
		ExtraMessage: "session_id=" + sessionID,
	}, nil
}

func (s *Server) DeleteAISession(ctx context.Context, req *ypb.DeleteAISessionRequest) (*ypb.DbOperateMessage, error) {
	if req == nil {
		return nil, utils.Errorf("request is nil")
	}

	filter := req.GetFilter()
	if filter == nil {
		filter = &ypb.DeleteAISessionFilter{}
	}

	projectDB := s.GetProjectDatabase()

	if req.GetDeleteAll() {
		sessionIDs, err := yakit.QueryAISessionIDsForDelete(projectDB, filter, true)
		if err != nil {
			return nil, err
		}
		attachedScheduleUUIDs, err := yakit.QueryAllAttachedAIReActScheduleUUIDs(projectDB)
		if err != nil {
			return nil, err
		}
		quiescence, err := s.getReActSessionRuntime().QuiesceAll(ctx)
		if err != nil {
			return nil, err
		}
		defer quiescence.Release()
		for _, scheduleUUID := range attachedScheduleUUIDs {
			s.cancelAIReActScheduleExecution(scheduleUUID)
		}
		if _, err := yakit.DeleteAllAttachedAIReActSchedules(projectDB); err != nil {
			return nil, err
		}
		if err := httptrace.RemoveSessions(sessionIDs); err != nil {
			return nil, err
		}
		deletedWorkDirs, err := yakit.CleanupAISpaceWorkDirsForAllSessions(projectDB)
		if err != nil {
			return nil, err
		}

		memResult, err := aisessioncleanup.DeleteAllAIMemoryArtifacts(projectDB)
		if err != nil {
			return nil, err
		}

		var deletedSessions, deletedRuntimes, deletedEvents, deletedPlanExec int64
		codingCleanup, err := yakit.DeleteCodingSessions(ctx, s.GetProfileDatabase(), sessionIDs, func() error {
			tx := projectDB.Begin()
			if tx.Error != nil {
				return tx.Error
			}
			defer tx.Rollback()
			var deleteErr error
			deletedSessions, deletedRuntimes, deletedEvents, deletedPlanExec, deleteErr = yakit.DeleteAllAISessionData(tx)
			if deleteErr != nil {
				return deleteErr
			}
			return tx.Commit().Error
		})
		if err != nil {
			return nil, err
		}

		return &ypb.DbOperateMessage{
			TableName:  (&schema.AISession{}).TableName(),
			Operation:  "delete",
			EffectRows: deletedRuntimes + deletedEvents,
			ExtraMessage: fmt.Sprintf(
				"delete_all=true deleted_sessions=%d deleted_runtimes=%d deleted_events=%d deleted_plan_exec=%d deleted_workdirs=%d deleted_memory_entities=%d deleted_memory_collections=%d deleted_rag_collections=%d deleted_coding_sessions=%d deleted_coding_worktrees=%d retained_coding_worktrees=%d",
				deletedSessions,
				deletedRuntimes,
				deletedEvents,
				deletedPlanExec,
				deletedWorkDirs,
				memResult.DeletedMemoryEntities,
				memResult.DeletedMemoryCollections,
				memResult.DeletedRAGCollections,
				codingCleanup.DeletedSessions,
				codingCleanup.DeletedWorktrees,
				codingCleanup.RetainedWorktrees,
			),
		}, nil
	}

	targetSessionIDs, err := yakit.QueryAISessionIDsForDelete(projectDB, filter, req.GetDeleteAll())
	if err != nil {
		return nil, err
	}
	if len(targetSessionIDs) == 0 {
		return &ypb.DbOperateMessage{
			TableName:    (&schema.AISession{}).TableName(),
			Operation:    "delete",
			EffectRows:   0,
			ExtraMessage: "no session matched",
		}, nil
	}
	attachedScheduleUUIDs, err := yakit.QueryAttachedAIReActScheduleUUIDs(projectDB, targetSessionIDs)
	if err != nil {
		return nil, err
	}
	quiescence, err := s.getReActSessionRuntime().QuiesceSessions(ctx, targetSessionIDs)
	if err != nil {
		return nil, err
	}
	defer quiescence.Release()
	for _, scheduleUUID := range attachedScheduleUUIDs {
		s.cancelAIReActScheduleExecution(scheduleUUID)
	}
	if _, err := yakit.DeleteAttachedAIReActSchedules(projectDB, targetSessionIDs); err != nil {
		return nil, err
	}

	if err := httptrace.RemoveSessions(targetSessionIDs); err != nil {
		return nil, err
	}
	deletedWorkDirs, err := yakit.CleanupAISpaceWorkDirsForSessions(projectDB, targetSessionIDs)
	if err != nil {
		return nil, err
	}

	var deletedRuntimes int64
	var deletedEvents int64
	var deletedMemoryEntities, deletedMemoryCollections, deletedRAGCollections int64
	for _, sessionID := range targetSessionIDs {
		sessionID = strings.TrimSpace(sessionID)

		memResult, err := aisessioncleanup.DeleteSessionArtifacts(projectDB, sessionID)
		if err != nil {
			return nil, err
		}
		deletedMemoryEntities += memResult.DeletedMemoryEntities
		deletedMemoryCollections += memResult.DeletedMemoryCollections
		deletedRAGCollections += memResult.DeletedRAGCollections

	}
	codingCleanup, err := yakit.DeleteCodingSessions(ctx, s.GetProfileDatabase(), targetSessionIDs, func() error {
		tx := projectDB.Begin()
		if tx.Error != nil {
			return tx.Error
		}
		defer tx.Rollback()
		for _, sessionID := range targetSessionIDs {
			runtimeCount, eventCount, err := yakit.DeleteAISession(tx, strings.TrimSpace(sessionID))
			if err != nil {
				return err
			}
			deletedRuntimes += runtimeCount
			deletedEvents += eventCount
		}
		return tx.Commit().Error
	})
	if err != nil {
		return nil, err
	}

	return &ypb.DbOperateMessage{
		TableName:  (&schema.AISession{}).TableName(),
		Operation:  "delete",
		EffectRows: deletedRuntimes + deletedEvents,
		ExtraMessage: fmt.Sprintf(
			"deleted_sessions=%d deleted_runtimes=%d deleted_events=%d deleted_workdirs=%d deleted_memory_entities=%d deleted_memory_collections=%d deleted_rag_collections=%d deleted_coding_sessions=%d deleted_coding_worktrees=%d retained_coding_worktrees=%d",
			len(targetSessionIDs),
			deletedRuntimes,
			deletedEvents,
			deletedWorkDirs,
			deletedMemoryEntities,
			deletedMemoryCollections,
			deletedRAGCollections,
			codingCleanup.DeletedSessions,
			codingCleanup.DeletedWorktrees,
			codingCleanup.RetainedWorktrees,
		),
	}, nil
}
