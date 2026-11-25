package yakgrpc

import (
	"context"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func (s *Server) GetAICodingReview(ctx context.Context, req *ypb.AICodingReviewRequest) (*ypb.AICodingReviewResponse, error) {
	return yakit.GetCodingReview(ctx, s.GetProfileDatabase(), req)
}

func (s *Server) GetAICodingReviewState(ctx context.Context, req *ypb.AICodingReviewRequest) (*ypb.AICodingReviewStateResponse, error) {
	return yakit.GetCodingReviewState(ctx, s.GetProfileDatabase(), req)
}
func (s *Server) SaveAICodingReviewState(ctx context.Context, req *ypb.SaveAICodingReviewStateRequest) (*ypb.AICodingReviewStateResponse, error) {
	return yakit.SaveCodingReviewState(ctx, s.GetProfileDatabase(), req)
}
