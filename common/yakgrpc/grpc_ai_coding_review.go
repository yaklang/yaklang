package yakgrpc

import (
	"context"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aireact/sessionruntime"
	"github.com/yaklang/yaklang/common/schema"
	"time"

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

func (s *Server) SubmitAICodingReview(ctx context.Context, req *ypb.SubmitAICodingReviewRequest) (*ypb.SubmitAICodingReviewResponse, error) {
	result, err := yakit.SubmitCodingReview(ctx, s.GetProfileDatabase(), req, func(ctx context.Context, sessionID, prompt, inputID string) (string, error) {
		attachCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		runtime := s.getReActSessionRuntime()
		connection, err := runtime.Connect(attachCtx, sessionruntime.ConnectRequest{StartParams: &ypb.AIStartParams{TimelineSessionID: sessionID, Attach: true}}, func(*schema.AiOutputEvent) error { return nil })
		if err != nil {
			return yakit.ReviewDeliveryFailed, err
		}
		defer connection.Close()
		queued := runtime.IsSessionBusy(sessionID)
		err = connection.Send(&ypb.AIInputEvent{IsFreeInput: true, FreeInput: prompt, AttachedResourceInfo: []*ypb.AttachedResourceInfo{{Type: aicommon.USER_FREE_INPUT_UUID, Value: inputID}}})
		if err != nil {
			return yakit.ReviewDeliveryUnknown, err
		}
		if queued {
			return yakit.ReviewDeliveryQueued, nil
		}
		return yakit.ReviewDeliveryAccepted, nil
	})
	if err != nil {
		return &ypb.SubmitAICodingReviewResponse{SubmissionID: req.GetSubmissionID(), Status: yakit.ReviewDeliveryFailed, Message: err.Error()}, nil
	}
	return result, nil

}
