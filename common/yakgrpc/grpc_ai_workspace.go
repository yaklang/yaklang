package yakgrpc

import (
	"context"
	"strings"

	"github.com/samber/lo"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

const aiWorkSpaceTableName = "ai_workspaces_v1"

func (s *Server) MoveAISessionWorkSpace(ctx context.Context, req *ypb.MoveAISessionWorkSpaceRequest) (*ypb.AIWorkSpace, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	sessionID, expected := strings.TrimSpace(req.GetSessionID()), req.GetExpectedWorkSpaceId()
	if sessionID == "" || expected < 0 {
		return nil, utils.Error("invalid session or workspace binding")
	}
	project, profile := s.GetProjectDatabase(), s.GetProfileDatabase()
	// A Coding session keeps its original directories and worktree owner.
	// Moving just the project DB row would silently redirect the sidebar.
	if profile.HasTable(&schema.AICodingSession{}) {
		if _, err := yakit.GetAICodingSession(profile, sessionID); err == nil {
			return nil, utils.Error("coding sessions use a fixed workspace snapshot")
		} else if !gorm.IsRecordNotFoundError(err) {
			return nil, err
		}
	}
	switch target := req.GetTarget().(type) {
	case *ypb.MoveAISessionWorkSpaceRequest_WorkSpaceId:
		if target.WorkSpaceId == 0 {
			if err := yakit.UnbindAISessionWorkSpace(project, sessionID, expected); err != nil {
				return nil, err
			}
			return &ypb.AIWorkSpace{}, nil
		}
		workspace, err := yakit.MoveAISessionWorkSpace(project, profile, sessionID, expected, target.WorkSpaceId, "")
		if err != nil {
			return nil, err
		}
		return workspace.ToGRPC(), nil
	case *ypb.MoveAISessionWorkSpaceRequest_NewWorkSpace:
		workspace := schema.GRPC2AIWorkSpace(target.NewWorkSpace)
		if err := yakit.MoveAISessionToNewWorkSpace(project, profile, sessionID, expected, workspace); err != nil {
			return nil, err
		}
		return workspace.ToGRPC(), nil
	default:
		return nil, utils.Error("workspace target is required")
	}
}

func (s *Server) CreateAIWorkSpace(ctx context.Context, req *ypb.AIWorkSpace) (*ypb.DbOperateMessage, error) {
	workspace := schema.GRPC2AIWorkSpace(req)
	if err := yakit.CreateAIWorkSpace(s.GetProfileDatabase(), workspace); err != nil {
		return nil, err
	}
	return &ypb.DbOperateMessage{
		TableName:  aiWorkSpaceTableName,
		Operation:  DbOperationCreate,
		EffectRows: 1,
		CreateID:   int64(workspace.ID),
	}, nil
}

func (s *Server) UpdateAIWorkSpace(ctx context.Context, req *ypb.AIWorkSpace) (*ypb.DbOperateMessage, error) {
	if req.GetId() <= 0 {
		return nil, utils.Error("AI workspace id is required")
	}
	workspace := schema.GRPC2AIWorkSpace(req)
	if workspace == nil {
		return nil, utils.Error("AI workspace is nil")
	}
	workspace.ID = uint(req.GetId())
	if err := yakit.UpdateAIWorkSpace(s.GetProfileDatabase(), workspace); err != nil {
		return nil, err
	}
	return &ypb.DbOperateMessage{
		TableName:  aiWorkSpaceTableName,
		Operation:  DbOperationUpdate,
		EffectRows: 1,
	}, nil
}

func (s *Server) DeleteAIWorkSpace(ctx context.Context, req *ypb.DeleteAIWorkSpaceRequest) (*ypb.DbOperateMessage, error) {
	profile := s.GetProfileDatabase()
	workspaceIDs, err := yakit.QueryAIWorkSpaceIDsForDelete(profile, req.GetFilter())
	if err != nil {
		return nil, err
	}
	count, err := yakit.DeleteAIWorkSpacesWithCleanup(ctx, profile, workspaceIDs, func() error {
		return s.cleanupAIWorkSpaceSessions(ctx, workspaceIDs, req.GetKeepAISessions())
	})
	if err != nil {
		return nil, err
	}
	return &ypb.DbOperateMessage{
		TableName:  aiWorkSpaceTableName,
		Operation:  DbOperationDelete,
		EffectRows: count,
	}, nil
}

func (s *Server) cleanupAIWorkSpaceSessions(ctx context.Context, workspaceIDs []int64, keep bool) error {
	// Deleting a workspace cascades to its sessions by default. Reuse the
	// DeleteAISession flow so quiesce, schedule cancellation, workdir/memory
	// cleanup and runtime/event removal stay in one place.
	if !keep {
		if _, err := s.DeleteAISession(ctx, &ypb.DeleteAISessionRequest{
			Filter: &ypb.DeleteAISessionFilter{WorkSpaceId: workspaceIDs},
		}); err != nil {
			return utils.Errorf("delete AI sessions bound to the AI workspaces failed: %s", err)
		}
		return nil
	}

	// KeepAISessions also detaches bindings. Check the entire batch before
	// changing any ordinary sessions or deleting the workspace owners.
	profile := s.GetProfileDatabase()
	if profile.HasTable(&schema.AICodingSession{}) {
		var binding schema.AICodingSession
		err := profile.Select("id").Where("workspace_id IN (?)", workspaceIDs).First(&binding).Error
		if err == nil {
			return utils.Error("cannot detach coding sessions when deleting a workspace")
		}
		if !gorm.IsRecordNotFoundError(err) {
			return err
		}
	}

	// Detach first: if the project write fails, keep the workspace so the
	// original delete filter can be retried without leaving dangling bindings.
	if err := s.GetProjectDatabase().Model(&schema.AISession{}).
		Where("work_space_id IN (?)", workspaceIDs).UpdateColumn("work_space_id", 0).Error; err != nil {
		return err
	}
	schema.NotifyAIWorkSpaceChanged()
	return nil
}

func (s *Server) QueryAIWorkSpace(ctx context.Context, req *ypb.QueryAIWorkSpaceRequest) (*ypb.QueryAIWorkSpaceResponse, error) {
	paging, data, err := yakit.QueryAIWorkSpace(s.GetProfileDatabase(), req.GetFilter(), req.GetPagination())
	if err != nil {
		return nil, err
	}

	return &ypb.QueryAIWorkSpaceResponse{
		Pagination: &ypb.Paging{
			Page:     int64(paging.Page),
			Limit:    int64(paging.Limit),
			OrderBy:  req.GetPagination().GetOrderBy(),
			Order:    req.GetPagination().GetOrder(),
			RawOrder: req.GetPagination().GetRawOrder(),
		},
		Data: lo.Map(data, func(workspace *schema.AIWorkSpace, _ int) *ypb.AIWorkSpace {
			return workspace.ToGRPC()
		}),
		Total: int64(paging.TotalRecord),
	}, nil
}
