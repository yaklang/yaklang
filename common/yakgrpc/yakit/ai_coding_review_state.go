package yakit

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/ai/aid/coding"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

var codingReviewStateMu sync.Mutex

type CodingReviewSuggestion struct {
	ID                string `json:"id"`
	Scope             string `json:"scope"`
	Path              string `json:"path,omitempty"`
	Side              string `json:"side,omitempty"`
	Start             int    `json:"start,omitempty"`
	End               int    `json:"end,omitempty"`
	Snippet           string `json:"snippet,omitempty"`
	Text              string `json:"text"`
	Selected          bool   `json:"selected"`
	Resolved          bool   `json:"resolved,omitempty"`
	FileVersion       string `json:"fileVersion,omitempty"`
	ComparisonVersion string `json:"comparisonVersion,omitempty"`
}
type CodingReviewDraft struct {
	Suggestions    []CodingReviewSuggestion `json:"suggestions"`
	ViewedVersions map[string]string        `json:"viewedVersions"`
	ViewedHunks    []string                 `json:"viewedHunks"`
}

func CodingReviewKey(db *gorm.DB, req *ypb.AICodingReviewRequest) (string, error) {
	binding, err := GetAICodingSession(db, req.GetSessionID())
	if err != nil {
		return "", err
	}
	if binding.SessionDeletedAt != 0 || req.GetProjectIndex() < 0 || int(req.GetProjectIndex()) >= len(binding.WorkspaceRoots) {
		return "", fmt.Errorf("invalid review session or directory")
	}
	kind := req.GetRange()
	if kind == "" {
		kind = coding.ReviewRangeSession
	}
	switch kind {
	case coding.ReviewRangeSession, coding.ReviewRangeWorking, coding.ReviewRangeCommit, coding.ReviewRangeBranch:
	default:
		return "", fmt.Errorf("invalid review range")
	}
	commit := req.GetCommit()
	if kind == coding.ReviewRangeCommit {
		// Persist against an immutable commit ID, never a moving branch name.
		if len(commit) != 40 && len(commit) != 64 {
			return "", fmt.Errorf("review requires a full commit ID")
		}
		for _, c := range commit {
			if !strings.ContainsRune("0123456789abcdef", c) {
				return "", fmt.Errorf("invalid commit ID")
			}
		}
	} else if commit != "" {
		return "", fmt.Errorf("unexpected review commit")
	}
	key, _ := json.Marshal([]interface{}{binding.SessionID, req.GetProjectIndex(), kind, commit})
	return fmt.Sprintf("%x", sha256.Sum256(key)), nil
}
func ParseCodingReviewDraft(raw string) (*CodingReviewDraft, error) {
	if len(raw) > 2*1024*1024 {
		return nil, fmt.Errorf("review draft exceeds 2 MiB")
	}
	if !json.Valid([]byte(raw)) {
		return nil, fmt.Errorf("invalid review JSON")
	}
	var draft CodingReviewDraft
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&draft); err != nil {
		return nil, err
	}
	if len(draft.Suggestions) > 1000 || len(draft.ViewedVersions) > 5000 || len(draft.ViewedHunks) > 10000 {
		return nil, fmt.Errorf("review draft exceeds item limit")
	}
	ids := map[string]bool{}
	for _, s := range draft.Suggestions {
		if s.ID == "" || ids[s.ID] || len(s.ID) > 128 || strings.TrimSpace(s.Text) == "" || len(s.Text) > 65536 {
			return nil, fmt.Errorf("invalid review suggestion")
		}
		ids[s.ID] = true
		if s.Scope != "overall" && s.Scope != "file" && s.Scope != "line" {
			return nil, fmt.Errorf("invalid review scope")
		}
		if s.Scope != "overall" && s.Path == "" {
			return nil, fmt.Errorf("missing review path")
		}
		if s.Scope == "line" && (s.Start < 1 || s.End < s.Start || (s.Side != "before" && s.Side != "after")) {
			return nil, fmt.Errorf("invalid review line anchor")
		}
	}
	if draft.Suggestions == nil {
		draft.Suggestions = []CodingReviewSuggestion{}
	}
	if draft.ViewedVersions == nil {
		draft.ViewedVersions = map[string]string{}
	}
	if draft.ViewedHunks == nil {
		draft.ViewedHunks = []string{}
	}
	return &draft, nil
}
func GetCodingReviewState(ctx context.Context, db *gorm.DB, req *ypb.AICodingReviewRequest) (*ypb.AICodingReviewStateResponse, error) {
	codingLifecycleMu.RLock()
	defer codingLifecycleMu.RUnlock()
	key, err := CodingReviewKey(db, req)
	if err != nil {
		return nil, err
	}
	var item schema.AICodingReviewState
	err = db.Where("review_key = ?", key).First(&item).Error
	if gorm.IsRecordNotFoundError(err) {
		return &ypb.AICodingReviewStateResponse{StateJSON: `{"suggestions":[],"viewedVersions":{},"viewedHunks":[]}`}, nil
	}
	if err != nil {
		return nil, err
	}
	return &ypb.AICodingReviewStateResponse{Revision: item.Revision, StateJSON: item.StateJSON}, nil
}
func SaveCodingReviewState(ctx context.Context, db *gorm.DB, req *ypb.SaveAICodingReviewStateRequest) (*ypb.AICodingReviewStateResponse, error) {
	codingLifecycleMu.RLock()
	defer codingLifecycleMu.RUnlock()
	codingReviewStateMu.Lock()
	defer codingReviewStateMu.Unlock()
	key, err := CodingReviewKey(db, req.GetReview())
	if err != nil {
		return nil, err
	}
	draft, err := ParseCodingReviewDraft(req.GetStateJSON())
	if err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(draft)
	var item schema.AICodingReviewState
	err = db.Where("review_key = ?", key).First(&item).Error
	if err != nil && !gorm.IsRecordNotFoundError(err) {
		return nil, err
	}
	if item.Revision != req.GetExpectedRevision() || req.GetExpectedRevision() < 0 {
		return nil, status.Error(codes.Aborted, "Review changed in another tab; export your draft before reloading")
	}
	if item.ID == 0 {
		item = schema.AICodingReviewState{ReviewKey: key, SessionID: req.GetReview().GetSessionID(), Revision: 1, StateJSON: string(raw)}
		err = db.Create(&item).Error
	} else {
		nextRevision := item.Revision + 1
		result := db.Model(&item).Where("revision = ?", item.Revision).Updates(map[string]interface{}{"revision": nextRevision, "state_json": string(raw)})
		err = result.Error
		if err == nil && result.RowsAffected != 1 {
			return nil, status.Error(codes.Aborted, "Review revision conflict")
		}
		item.Revision = nextRevision
		item.StateJSON = string(raw)
	}
	if err != nil {
		return nil, err
	}
	return &ypb.AICodingReviewStateResponse{Revision: item.Revision, StateJSON: item.StateJSON}, nil
}

func deleteCodingReviewStates(db *gorm.DB, sessionIDs []string) error {
	if len(sessionIDs) == 0 || !db.HasTable(&schema.AICodingReviewState{}) {
		return nil
	}
	if db.HasTable(&schema.AICodingReviewSubmission{}) {
		if err := db.Unscoped().Where("session_id IN (?)", sessionIDs).Delete(&schema.AICodingReviewSubmission{}).Error; err != nil {
			return err
		}
	}
	return db.Unscoped().Where("session_id IN (?)", sessionIDs).Delete(&schema.AICodingReviewState{}).Error
}
