package yakit

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/ai/aid/coding"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

var codingReviewMu sync.Mutex

// Persist once, before the first model turn. Old sessions get an explicitly late
// baseline on first review; it must never be presented as their original state.
func EnsureCodingReviewBaselines(ctx context.Context, db *gorm.DB, binding *schema.AICodingSession, late bool) error {
	codingReviewMu.Lock()
	defer codingReviewMu.Unlock()
	var saved schema.AICodingSession
	if err := db.Where("session_id = ?", binding.SessionID).First(&saved).Error; err != nil {
		return err
	}
	if saved.ReviewBaselines != "" {
		binding.ReviewBaselines = saved.ReviewBaselines
		return nil
	}
	var baselines []coding.ReviewBaseline
	for i, root := range binding.WorkspaceRoots {
		fixed := ""
		if i == 0 && binding.WorktreeID != "" {
			worktree, err := GetAICodingWorktree(db, binding.WorkspaceID, binding.WorktreeID, "")
			if err != nil {
				return err
			}
			fixed = worktree.BaseCommit
		}
		baseline := coding.CaptureReviewBaseline(ctx, root, binding.SessionID, fixed)
		baseline.Late = late && fixed == ""
		baselines = append(baselines, baseline)
	}
	data, err := json.Marshal(baselines)
	if err != nil {
		return err
	}
	if err := db.Model(&saved).Update("review_baselines", string(data)).Error; err != nil {
		for _, baseline := range baselines {
			_ = coding.ReleaseReviewBaseline(ctx, baseline)
		}
		return err
	}
	binding.ReviewBaselines = string(data)
	return nil
}

func GetCodingReview(ctx context.Context, db *gorm.DB, req *ypb.AICodingReviewRequest) (*ypb.AICodingReviewResponse, error) {
	codingLifecycleMu.RLock()
	defer codingLifecycleMu.RUnlock()
	binding, err := GetAICodingSession(db, req.GetSessionID())
	if err != nil {
		return nil, err
	}
	if binding.SessionDeletedAt != 0 {
		return nil, fmt.Errorf("session deleted")
	}
	if err := validateCodingBinding(ctx, db, binding, nil); err != nil {
		return nil, err
	}
	if err := EnsureCodingReviewBaselines(ctx, db, binding, true); err != nil {
		return nil, err
	}
	var baselines []coding.ReviewBaseline
	if err := json.Unmarshal([]byte(binding.ReviewBaselines), &baselines); err != nil {
		return nil, err
	}
	index := int(req.GetProjectIndex())
	if index < 0 || index >= len(baselines) || index >= len(binding.WorkspaceRoots) {
		return nil, fmt.Errorf("invalid session project index")
	}
	baseline := baselines[index]
	if baseline.Root != binding.WorkspaceRoots[index] {
		return nil, fmt.Errorf("review baseline belongs to another project")
	}
	if index == 0 && binding.WorktreeID != "" && (req.GetRange() == coding.ReviewRangeAuto || req.GetRange() == coding.ReviewRangeBranch) {
		worktree, err := GetAICodingWorktree(db, binding.WorkspaceID, binding.WorktreeID, "")
		if err != nil {
			return nil, err
		}
		baseline.BaseRef = worktree.BaseRef
	}
	comparison, err := coding.CompareReview(ctx, baseline, req.GetRange(), req.GetCommit())
	if err != nil {
		return nil, err
	}
	result := &ypb.AICodingReviewResponse{
		SessionID: binding.SessionID, WorkspaceID: binding.WorkspaceID,
		ProjectDirs: binding.WorkspaceRoots, ProjectIndex: int32(index),
		Base: comparison.Base, BaseRef: comparison.BaseRef, Head: comparison.Head,
		Version: comparison.Version, Range: comparison.Range,
		InitialDirty: baseline.InitialDirty, BaselineLate: baseline.Late, IsGit: baseline.GitRoot != "",
	}
	for _, file := range comparison.Files {
		f := &ypb.AICodingReviewFile{Path: file.Path, OldPath: file.OldPath, Status: file.Status, Before: file.Before, After: file.After, Notice: file.Notice, Version: file.Version}
		for _, h := range file.Hunks {
			f.Hunks = append(f.Hunks, &ypb.AICodingReviewHunk{
				BeforeOffset: int32(h.BeforeOffset), BeforeCount: int32(h.BeforeCount),
				AfterOffset: int32(h.AfterOffset), AfterCount: int32(h.AfterCount),
			})
		}
		result.Files = append(result.Files, f)
	}
	for _, commit := range comparison.Commits {
		result.Commits = append(result.Commits, &ypb.AICodingReviewCommit{ID: commit.ID, Title: commit.Title})
	}
	return result, nil
}

func releaseCodingReviewBaselines(ctx context.Context, bindings []*schema.AICodingSession) error {
	for _, binding := range bindings {
		if binding.ReviewBaselines == "" {
			continue
		}
		var baselines []coding.ReviewBaseline
		if err := json.Unmarshal([]byte(binding.ReviewBaselines), &baselines); err != nil {
			return err
		}
		for _, baseline := range baselines {
			if baseline.Ref == "" {
				continue
			}
			if _, err := coding.Directory(baseline.GitRoot); err != nil {
				continue
			} // The source repo itself was removed.
			if err := coding.ReleaseReviewBaseline(ctx, baseline); err != nil {
				return err
			}
		}
	}
	return nil
}
