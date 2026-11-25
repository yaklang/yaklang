package yakit

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

const (
	ReviewDeliveryPreparing = "preparing"
	ReviewDeliveryAccepted  = "accepted"
	ReviewDeliveryQueued    = "queued"
	ReviewDeliveryFailed    = "failed"
	ReviewDeliveryUnknown   = "outcome-unknown"
)

var codingReviewSubmitMu sync.Mutex

// DeliverCodingReview attaches to the existing ReAct and sends an ordinary free
// input. Only errors known to precede Send may return failed (safe to retry).
type DeliverCodingReview func(context.Context, string, string, string) (string, error)

func SubmitCodingReview(ctx context.Context, db *gorm.DB, req *ypb.SubmitAICodingReviewRequest, deliver DeliverCodingReview) (*ypb.SubmitAICodingReviewResponse, error) {
	codingReviewSubmitMu.Lock()
	defer codingReviewSubmitMu.Unlock()
	if _, err := uuid.Parse(req.GetSubmissionID()); err != nil {
		return nil, fmt.Errorf("invalid submission ID")
	}
	if len(req.GetSuggestionIDs()) == 0 {
		return nil, fmt.Errorf("no review suggestions selected")
	}
	raw, _ := json.Marshal(req)
	hash := fmt.Sprintf("%x", sha256.Sum256(raw))
	var receipt schema.AICodingReviewSubmission
	err := db.Where("submission_id = ?", req.GetSubmissionID()).First(&receipt).Error
	if err != nil && !gorm.IsRecordNotFoundError(err) {
		return nil, err
	}
	response := func() *ypb.SubmitAICodingReviewResponse {
		state := receipt.Status
		if state == ReviewDeliveryPreparing {
			state = ReviewDeliveryUnknown
		}
		return &ypb.SubmitAICodingReviewResponse{SubmissionID: receipt.SubmissionID, Status: state, Message: receipt.Message}
	}
	if receipt.ID != 0 {
		if receipt.PayloadHash != hash || receipt.SessionID != req.GetReview().GetSessionID() {
			return nil, fmt.Errorf("submission ID already used for different feedback")
		}
		if receipt.Status != ReviewDeliveryFailed {
			return response(), nil
		}
	}
	comparison, err := GetCodingReview(ctx, db, req.GetReview())
	if err != nil {
		return nil, err
	}
	if comparison.Version != req.GetComparisonVersion() {
		return nil, fmt.Errorf("code changed; refresh the comparison before sending")
	}
	state, err := GetCodingReviewState(ctx, db, req.GetReview())
	if err != nil {
		return nil, err
	}
	if state.Revision != req.GetRevision() {
		return nil, fmt.Errorf("review changed; save or reload before sending")
	}
	draft, err := ParseCodingReviewDraft(state.StateJSON)
	if err != nil {
		return nil, err
	}
	prompt, err := CodingReviewFeedback(comparison, draft, req.GetSuggestionIDs())
	if err != nil {
		return nil, err
	}
	if receipt.ID == 0 {
		receipt = schema.AICodingReviewSubmission{SubmissionID: req.GetSubmissionID(), SessionID: comparison.SessionID, PayloadHash: hash}
	}
	receipt.Status = ReviewDeliveryPreparing
	receipt.Message = ""
	if err := db.Save(&receipt).Error; err != nil {
		return nil, err
	}
	status, sendErr := deliver(ctx, comparison.SessionID, prompt, receipt.SubmissionID)
	switch status {
	case ReviewDeliveryAccepted, ReviewDeliveryQueued, ReviewDeliveryFailed, ReviewDeliveryUnknown:
	default:
		status = ReviewDeliveryUnknown
	}
	if sendErr != nil {
		receipt.Message = sendErr.Error()
		if status == ReviewDeliveryAccepted || status == ReviewDeliveryQueued {
			status = ReviewDeliveryUnknown
		}
	}
	receipt.Status = status
	if err := db.Save(&receipt).Error; err != nil {
		return &ypb.SubmitAICodingReviewResponse{SubmissionID: receipt.SubmissionID, Status: ReviewDeliveryUnknown, Message: "Delivery result could not be saved; inspect the session before retrying"}, nil
	}
	return response(), nil
}

func CodingReviewFeedback(comparison *ypb.AICodingReviewResponse, draft *CodingReviewDraft, ids []string) (string, error) {
	selected := map[string]bool{}
	for _, id := range ids {
		if selected[id] {
			return "", fmt.Errorf("duplicate suggestion ID")
		}
		selected[id] = true
	}
	files := map[string]*ypb.AICodingReviewFile{}
	for _, file := range comparison.Files {
		files[file.Path] = file
	}
	var out strings.Builder
	fmt.Fprintf(&out, "请根据下面的代码评审建议继续调整当前项目，并验证改动。保留与建议无关的用户修改。\n项目目录：%s\n比较范围：%s\n比较版本：%s\n", comparison.ProjectDirs[comparison.ProjectIndex], comparison.Range, comparison.Version)
	count := 0
	for _, item := range draft.Suggestions {
		if !selected[item.ID] {
			continue
		}
		delete(selected, item.ID)
		if item.Resolved || !item.Selected {
			return "", fmt.Errorf("suggestion is resolved or unselected")
		}
		if item.Scope == "overall" {
			if item.ComparisonVersion != comparison.Version {
				return "", fmt.Errorf("overall suggestion is stale")
			}
		} else {
			file := files[item.Path]
			if file == nil || file.Version == "" || item.FileVersion != file.Version {
				return "", fmt.Errorf("suggestion file changed")
			}
			if item.Scope == "line" {
				source := file.After
				if item.Side == "before" {
					source = file.Before
				}
				lines := strings.Split(source, "\n")
				if file.Notice != "" || item.Start < 1 || item.End > len(lines) || item.End < item.Start || strings.Join(lines[item.Start-1:item.End], "\n") != item.Snippet {
					return "", fmt.Errorf("suggestion line anchor changed")
				}
			}
		}
		count++
		fmt.Fprintf(&out, "\n%d. [%s] %s", count, item.Scope, item.Path)
		if item.Scope == "line" {
			fmt.Fprintf(&out, " (%s L%d–L%d)\n", item.Side, item.Start, item.End)
			for _, line := range strings.Split(item.Snippet, "\n") {
				fmt.Fprintf(&out, "> %s\n", line)
			}
		}
		fmt.Fprintf(&out, "\n%s\n", item.Text)
	}
	if len(selected) != 0 || count == 0 {
		return "", fmt.Errorf("suggestion not found")
	}
	if out.Len() > 256*1024 {
		return "", fmt.Errorf("review feedback exceeds 256 KiB; send fewer suggestions")
	}
	return out.String(), nil
}
