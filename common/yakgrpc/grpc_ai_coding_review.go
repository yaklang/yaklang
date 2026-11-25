package yakgrpc

import (
	"context"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func (s *Server) GetAICodingReview(ctx context.Context, req *ypb.AICodingReviewRequest) (*ypb.AICodingReviewResponse, error) {
	return yakit.GetCodingReview(ctx, s.GetProfileDatabase(), req)
}
