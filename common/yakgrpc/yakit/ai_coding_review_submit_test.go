package yakit

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestCodingReviewSubmission(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, db.AutoMigrate(&schema.AICodingWorkspace{}, &schema.AICodingSession{}, &schema.AICodingWorktree{}, &schema.AISession{}, &schema.AICodingReviewState{}, &schema.AICodingReviewSubmission{}).Error)
	ctx := context.Background()
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "a.txt"), []byte("apple"), 0600))
	workspace, err := CreateAICodingWorkspace(ctx, db, "review", root)
	require.NoError(t, err)
	require.NoError(t, ResolveCodingSessionBinding(ctx, db, db, "session", &ypb.AIStartParams{AgentMode: ypb.AgentModeCoding, CodingWorkspaceID: workspace.WorkspaceID}))
	require.NoError(t, os.WriteFile(filepath.Join(root, "a.txt"), []byte("pear"), 0600))
	review := &ypb.AICodingReviewRequest{SessionID: "session", Range: "session"}
	comparison, err := GetCodingReview(ctx, db, review)
	require.NoError(t, err)
	draft := CodingReviewDraft{Suggestions: []CodingReviewSuggestion{{ID: "line", Scope: "line", Path: "a.txt", Side: "after", Start: 1, End: 1, Snippet: "pear", Text: "Use orange instead", Selected: true, FileVersion: comparison.Files[0].Version, ComparisonVersion: comparison.Version}}}
	raw, _ := json.Marshal(draft)
	saved, err := SaveCodingReviewState(ctx, db, &ypb.SaveAICodingReviewStateRequest{Review: review, StateJSON: string(raw)})
	require.NoError(t, err)
	saved, err = SaveCodingReviewState(ctx, db, &ypb.SaveAICodingReviewStateRequest{Review: review, ExpectedRevision: saved.Revision, StateJSON: string(raw)})
	require.NoError(t, err)
	require.EqualValues(t, 2, saved.Revision)
	stored, err := GetCodingReviewState(ctx, db, review)
	require.NoError(t, err)
	require.Equal(t, stored.Revision, saved.Revision)
	req := &ypb.SubmitAICodingReviewRequest{Review: review, Revision: saved.Revision, ComparisonVersion: comparison.Version, SuggestionIDs: []string{"line"}, SubmissionID: uuid.NewString()}
	calls := 0
	deliver := func(_ context.Context, session, prompt, id string) (string, error) {
		calls++
		require.Equal(t, "session", session)
		require.Contains(t, prompt, "after L1–L1")
		require.Contains(t, prompt, "> pear")
		require.Contains(t, prompt, "Use orange instead")
		return ReviewDeliveryQueued, nil
	}
	first, err := SubmitCodingReview(ctx, db, req, deliver)
	require.NoError(t, err)
	require.Equal(t, ReviewDeliveryQueued, first.Status)
	second, err := SubmitCodingReview(ctx, db, req, deliver)
	require.NoError(t, err)
	require.Equal(t, first, second)
	require.Equal(t, 1, calls)
	req.Revision++
	_, err = SubmitCodingReview(ctx, db, req, deliver)
	require.Error(t, err)
	req.Revision--
	// Explicitly known pre-delivery failures may retry with the same ID.
	req.SubmissionID = uuid.NewString()
	fail, err := SubmitCodingReview(ctx, db, req, func(context.Context, string, string, string) (string, error) {
		return ReviewDeliveryFailed, errors.New("session offline")
	})
	require.NoError(t, err)
	require.Equal(t, ReviewDeliveryFailed, fail.Status)
	_, err = SubmitCodingReview(ctx, db, req, deliver)
	require.NoError(t, err)
	require.Equal(t, 2, calls)
	// Timeout after Send is ambiguous: preserve the receipt and never duplicate it.
	req.SubmissionID = uuid.NewString()
	unknown, err := SubmitCodingReview(ctx, db, req, func(context.Context, string, string, string) (string, error) {
		return ReviewDeliveryUnknown, context.DeadlineExceeded
	})
	require.NoError(t, err)
	require.Equal(t, ReviewDeliveryUnknown, unknown.Status)
	_, err = SubmitCodingReview(ctx, db, req, deliver)
	require.NoError(t, err)
	require.Equal(t, 2, calls)
	// A changed working copy is rejected before any delivery.
	req.SubmissionID = uuid.NewString()
	require.NoError(t, os.WriteFile(filepath.Join(root, "a.txt"), []byte("banana"), 0600))
	_, err = SubmitCodingReview(ctx, db, req, deliver)
	require.ErrorContains(t, err, "code changed")
	require.Equal(t, 2, calls)
	_, err = DeleteCodingSessions(ctx, db, []string{"session"}, func() error { return nil })
	require.NoError(t, err)
	var count int
	require.NoError(t, db.Model(&schema.AICodingReviewSubmission{}).Count(&count).Error)
	require.Zero(t, count)
}

func TestCodingReviewFeedbackRejectsStaleAnchors(t *testing.T) {
	comparison := &ypb.AICodingReviewResponse{Version: "comparison", ProjectDirs: []string{"/repo"}, Files: []*ypb.AICodingReviewFile{{Path: "a", Version: "file", Before: "old", After: "new"}}}
	base := CodingReviewSuggestion{ID: "one", Scope: "line", Path: "a", Side: "after", Start: 1, End: 1, Snippet: "new", Text: "fix", Selected: true, FileVersion: "file"}
	for _, change := range []func(*CodingReviewSuggestion){func(s *CodingReviewSuggestion) { s.FileVersion = "old" }, func(s *CodingReviewSuggestion) { s.Snippet = "old" }, func(s *CodingReviewSuggestion) { s.End = 2 }, func(s *CodingReviewSuggestion) { s.Resolved = true }, func(s *CodingReviewSuggestion) { s.Selected = false }, func(s *CodingReviewSuggestion) { s.Path = "missing" }, func(s *CodingReviewSuggestion) { s.Scope = "overall"; s.ComparisonVersion = "old" }} {
		item := base
		change(&item)
		_, err := CodingReviewFeedback(comparison, &CodingReviewDraft{Suggestions: []CodingReviewSuggestion{item}}, []string{"one"})
		require.Error(t, err)
	}
	_, err := CodingReviewFeedback(comparison, &CodingReviewDraft{Suggestions: []CodingReviewSuggestion{base}}, []string{"one", "one"})
	require.Error(t, err)
}
