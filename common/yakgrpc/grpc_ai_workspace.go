package yakgrpc

import (
	"context"

	"github.com/samber/lo"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

const aiWorkSpaceTableName = "ai_workspaces_v1"

func (s *Server) CreateAIWorkSpace(ctx context.Context, req *ypb.AIWorkSpace) (*ypb.DbOperateMessage, error) {
	if err := yakit.MigrateAIWorkSpaceDefaults(s.GetProfileDatabase(), s.GetProjectDatabase()); err != nil {
		return nil, err
	}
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
	if err := yakit.MigrateAIWorkSpaceDefaults(s.GetProfileDatabase(), s.GetProjectDatabase()); err != nil {
		return nil, err
	}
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
	if err := yakit.MigrateAIWorkSpaceDefaults(s.GetProfileDatabase(), s.GetProjectDatabase()); err != nil {
		return nil, err
	}
	workspaceIDs, err := yakit.QueryAIWorkSpaceIDsForDelete(s.GetProfileDatabase(), req.GetFilter())
	if err != nil {
		return nil, err
	}

	// Deleting a workspace cascades to its sessions by default. Reuse the
	// DeleteAISession flow so quiesce, schedule cancellation, workdir/memory
	// cleanup and runtime/event removal stay in one place.
	if len(workspaceIDs) > 0 && !req.GetKeepAISessions() {
		if _, err := s.DeleteAISession(ctx, &ypb.DeleteAISessionRequest{
			Filter: &ypb.DeleteAISessionFilter{WorkSpaceId: workspaceIDs},
		}); err != nil {
			return nil, utils.Errorf("delete AI sessions bound to the AI workspaces failed: %s", err)
		}
	}

	// Detach first: if the project write fails, keep the workspace so the
	// original delete filter can be retried without leaving dangling bindings.
	if req.GetKeepAISessions() && len(workspaceIDs) > 0 {
		if err := s.GetProjectDatabase().Model(&schema.AISession{}).
			Where("work_space_id IN (?)", workspaceIDs).UpdateColumn("work_space_id", 0).Error; err != nil {
			return nil, err
		}
		schema.NotifyAIWorkSpaceBindingChanged()
	}
	count, err := yakit.DeleteAIWorkSpaceByIDs(s.GetProfileDatabase(), workspaceIDs)
	if err != nil {
		return nil, err
	}
	return &ypb.DbOperateMessage{
		TableName:  aiWorkSpaceTableName,
		Operation:  DbOperationDelete,
		EffectRows: count,
	}, nil
}

func (s *Server) QueryAIWorkSpace(ctx context.Context, req *ypb.QueryAIWorkSpaceRequest) (*ypb.QueryAIWorkSpaceResponse, error) {
	if err := yakit.MigrateAIWorkSpaceDefaults(s.GetProfileDatabase(), s.GetProjectDatabase()); err != nil {
		return nil, err
	}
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
