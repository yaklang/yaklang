package yakgrpc

import (
	"context"
	"encoding/json"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/coding"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
	"os"
	"path/filepath"
	"testing"
)

func TestCodingReviewRPC(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, db.AutoMigrate(&schema.AICodingWorkspace{}, &schema.AICodingSession{}, &schema.AICodingWorktree{}, &schema.AISession{}, &schema.AICodingReviewState{}, &schema.AICodingReviewSubmission{}).Error)
	server, ctx := &Server{profileDatabase: db}, context.Background()
	roots := []string{t.TempDir(), t.TempDir()}
	for _, root := range roots {
		require.NoError(t, os.WriteFile(filepath.Join(root, "a.txt"), []byte("initial"), 0600))
	}
	workspace, err := server.CreateAICodingWorkspace(ctx, &ypb.CreateAICodingWorkspaceRequest{Name: "review", RootPaths: roots})
	require.NoError(t, err)
	params := &ypb.AIStartParams{AgentMode: ypb.AgentModeCoding, CodingWorkspaceID: workspace.ID}
	require.NoError(t, yakit.ResolveCodingSessionBinding(ctx, db, db, "review-session", params))
	binding, err := yakit.GetAICodingSession(db, "review-session")
	require.NoError(t, err)
	require.NotEmpty(t, binding.ReviewBaselines)
	var baselines []coding.ReviewBaseline
	require.NoError(t, json.Unmarshal([]byte(binding.ReviewBaselines), &baselines))
	require.Len(t, baselines, 2)
	require.NoError(t, os.WriteFile(filepath.Join(roots[1], "a.txt"), []byte("modified"), 0600))
	primary, err := server.GetAICodingReview(ctx, &ypb.AICodingReviewRequest{SessionID: "review-session"})
	require.NoError(t, err)
	require.Empty(t, primary.Files)
	require.False(t, primary.BaselineLate)
	secondary, err := server.GetAICodingReview(ctx, &ypb.AICodingReviewRequest{SessionID: "review-session", ProjectIndex: 1})
	require.NoError(t, err)
	require.Len(t, secondary.Files, 1)
	require.Equal(t, "initial", secondary.Files[0].Before)
	_, err = server.GetAICodingReview(ctx, &ypb.AICodingReviewRequest{SessionID: "missing"})
	require.Error(t, err)
	_, err = server.GetAICodingReview(ctx, &ypb.AICodingReviewRequest{SessionID: "review-session", ProjectIndex: -1})
	require.Error(t, err)
	_, err = server.GetAICodingReview(ctx, &ypb.AICodingReviewRequest{SessionID: "review-session", ProjectIndex: 2})
	require.Error(t, err)

	reviewReq := &ypb.AICodingReviewRequest{SessionID: "review-session", Range: "session"}
	state, err := server.GetAICodingReviewState(ctx, reviewReq)
	require.NoError(t, err)
	require.Zero(t, state.Revision)
	raw := `{"suggestions":[{"id":"comment-1","scope":"line","path":"a.txt","side":"after","start":1,"end":1,"text":"keep this draft","selected":true}],"viewedVersions":{"a.txt":"v1"},"viewedHunks":["h1"]}`
	saved, err := server.SaveAICodingReviewState(ctx, &ypb.SaveAICodingReviewStateRequest{Review: reviewReq, StateJSON: raw})
	require.NoError(t, err)
	require.EqualValues(t, 1, saved.Revision)
	// Another tab cannot overwrite the newer revision.
	_, err = server.SaveAICodingReviewState(ctx, &ypb.SaveAICodingReviewStateRequest{Review: reviewReq, StateJSON: raw})
	require.Error(t, err)
	restored, err := (&Server{profileDatabase: db}).GetAICodingReviewState(ctx, reviewReq)
	require.NoError(t, err)
	require.JSONEq(t, raw, restored.StateJSON)
	other, err := server.GetAICodingReviewState(ctx, &ypb.AICodingReviewRequest{SessionID: "review-session", ProjectIndex: 1})
	require.NoError(t, err)
	require.Zero(t, other.Revision)
	_, err = server.SaveAICodingReviewState(ctx, &ypb.SaveAICodingReviewStateRequest{Review: reviewReq, ExpectedRevision: 1, StateJSON: `{"suggestions":[{"id":"bad","scope":"line","text":"bad","start":0}]}`})
	require.Error(t, err)

	result, err := yakit.DeleteCodingSessions(ctx, db, []string{"review-session"}, func() error { return nil })
	require.NoError(t, err)
	require.EqualValues(t, 1, result.DeletedSessions)
	var count int
	require.NoError(t, db.Model(&schema.AICodingReviewState{}).Count(&count).Error)
	require.Zero(t, count)
	_, err = server.GetAICodingReview(ctx, &ypb.AICodingReviewRequest{SessionID: "review-session"})
	require.Error(t, err)
}
