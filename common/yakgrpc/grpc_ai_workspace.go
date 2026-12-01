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

func (s *Server) DeleteAIWorkSpace(ctx context.Context, req *ypb.AIWorkSpaceFilter) (*ypb.DbOperateMessage, error) {
	count, err := yakit.DeleteAIWorkSpace(s.GetProfileDatabase(), req)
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
