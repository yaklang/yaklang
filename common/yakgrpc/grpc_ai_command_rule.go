package yakgrpc

import (
	"context"

	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func (s *Server) QueryAICommandRuleHit(ctx context.Context, req *ypb.QueryAICommandRuleHitRequest) (*ypb.QueryAICommandRuleHitResponse, error) {
	if req == nil {
		req = &ypb.QueryAICommandRuleHitRequest{}
	}
	paging := req.GetPagination()
	if paging == nil {
		paging = &ypb.Paging{Page: 1, Limit: 30, OrderBy: "created_at", Order: "desc"}
	}
	pag, records, err := yakit.QueryAICommandRuleHitPaging(s.GetProjectDatabase(), req, paging)
	if err != nil {
		return nil, err
	}
	data := make([]*ypb.AICommandRuleHit, 0, len(records))
	for _, hit := range records {
		if hit == nil {
			continue
		}
		data = append(data, &ypb.AICommandRuleHit{
			Id:        int64(hit.ID),
			CreatedAt: hit.CreatedAt.Unix(),
			SessionID: hit.SessionID,
			ToolName:  hit.ToolName,
			// Audit responses never echo command text; only the rule verdict
			// and session linkage are exposed. This also scrubs legacy rows
			// written before raw-command persistence was removed.
			Command:         "",
			Action:          hit.Action,
			EffectiveAction: hit.EffectiveAction,
			RuleName:        hit.RuleName,
			RuleTitle:       hit.RuleTitle,
			RuleDescription: hit.RuleDescription,
			Source:          hit.Source,
			Blocked:         hit.Blocked,
		})
	}
	return &ypb.QueryAICommandRuleHitResponse{
		Pagination: &ypb.Paging{
			Page:    int64(pag.Page),
			Limit:   int64(pag.Limit),
			OrderBy: paging.GetOrderBy(),
			Order:   paging.GetOrder(),
		},
		Data:  data,
		Total: int64(pag.TotalRecord),
	}, nil
}
