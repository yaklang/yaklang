package yakgrpc

import (
	"context"
	"fmt"

	"github.com/yaklang/yaklang/common/ai/aid/coding"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func (s *Server) codingWorktreeProto(ctx context.Context, item *schema.AICodingWorktree) (*ypb.AICodingWorktree, error) {
	result := &ypb.AICodingWorktree{ID: item.WorktreeID, WorkspaceID: item.WorkspaceID, OwnerSessionID: item.OwnerSessionID,
		Path: item.Path, SourceDirectory: item.SourceDirectory, RepositoryRoot: item.RepositoryRoot, GitCommonDir: item.GitCommonDir,
		WorkingDirectory: item.WorkingDirectory, BaseRef: item.BaseRef, BaseCommit: item.BaseCommit, State: item.State, LastError: item.LastError}
	var sessions []*schema.AICodingSession
	if err := s.GetProfileDatabase().Where("worktree_id = ? AND (session_deleted_at IS NULL OR session_deleted_at = 0)", item.WorktreeID).Order("id asc").Find(&sessions).Error; err != nil {
		return nil, err
	}
	for _, session := range sessions {
		result.SessionIDs = append(result.SessionIDs, session.SessionID)
	}
	if item.State == "ready" {
		live, err := coding.InspectWorktree(ctx, item.Path, item.GitCommonDir, item.WorkingDirectory)
		if err != nil {
			result.State, result.LastError = "unavailable", err.Error()
		} else {
			result.Head, result.Branch, result.Detached = live.Head, live.Branch, live.Detached
			result.Locked, result.Prunable, result.Bare = live.Locked, live.Prunable, live.Bare
		}
	}
	return result, nil
}

func (s *Server) ListAICodingWorktrees(ctx context.Context, req *ypb.AICodingWorkspaceRequest) (*ypb.ListAICodingWorktreesResponse, error) {
	if _, err := yakit.CodingWorkspaceByID(s.GetProfileDatabase(), req.GetWorkspaceID()); err != nil {
		return nil, err
	}
	trees, err := yakit.ListAICodingWorktrees(s.GetProfileDatabase(), req.GetWorkspaceID())
	if err != nil {
		return nil, err
	}
	result := &ypb.ListAICodingWorktreesResponse{}
	for _, tree := range trees {
		item, err := s.codingWorktreeProto(ctx, tree)
		if err != nil {
			return nil, err
		}
		result.Data = append(result.Data, item)
	}
	return result, nil
}

func (s *Server) GetAICodingWorktree(ctx context.Context, req *ypb.GetAICodingWorktreeRequest) (*ypb.AICodingWorktree, error) {
	item, err := yakit.GetAICodingWorktree(s.GetProfileDatabase(), req.GetWorkspaceID(), req.GetWorktreeID(), req.GetPath())
	if err != nil {
		return nil, err
	}
	result, err := s.codingWorktreeProto(ctx, item)
	if err != nil || result.State != "ready" {
		return result, err
	}
	// Only inspect changes on demand, not for every entry on each list refresh.
	result.ChangeState, err = coding.WorktreeChangeState(ctx, item.Path)
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (s *Server) ListAICodingSessions(ctx context.Context, req *ypb.AICodingWorkspaceRequest) (*ypb.ListAICodingSessionsResponse, error) {
	if _, err := yakit.CodingWorkspaceByID(s.GetProfileDatabase(), req.GetWorkspaceID()); err != nil {
		return nil, err
	}
	items, err := yakit.ListAICodingSessions(s.GetProfileDatabase(), req.GetWorkspaceID())
	if err != nil {
		return nil, err
	}
	result := &ypb.ListAICodingSessionsResponse{}
	for _, item := range items {
		result.Data = append(result.Data, &ypb.AICodingSession{SessionID: item.SessionID, WorkspaceID: item.WorkspaceID,
			WorktreeID: item.WorktreeID, WorkingDirectory: item.WorkingDirectory, SourceRoots: item.SourceRoots, WorkspaceRoots: item.WorkspaceRoots,
			SessionTitle: item.SessionTitle, SessionDeletedAt: item.SessionDeletedAt})
	}
	return result, nil
}

func (s *Server) ListAICodingBranches(ctx context.Context, req *ypb.AICodingWorkspaceRequest) (*ypb.ListAICodingBranchesResponse, error) {
	workspace, err := yakit.CodingWorkspaceByID(s.GetProfileDatabase(), req.GetWorkspaceID())
	if err != nil {
		return nil, err
	}
	dirs := workspace.GetDirectories()
	if len(dirs) == 0 {
		return nil, fmt.Errorf("workspace has no source directories")
	}
	branches, err := coding.ListBranches(ctx, dirs[0])
	if err != nil {
		return nil, err
	}
	result := &ypb.ListAICodingBranchesResponse{CurrentBranch: branches.CurrentBranch,
		CurrentCommit: branches.CurrentCommit, DefaultRef: branches.DefaultRef, HasLocalChanges: branches.HasLocalChanges}
	for _, branch := range branches.Data {
		result.Data = append(result.Data, &ypb.AICodingBranch{Name: branch.Name, Ref: branch.Ref, Commit: branch.Commit, Remote: branch.Remote})
	}
	return result, nil
}

// DeleteAISession only unbinds sessions. Removing the checkout is explicit.
func (s *Server) DeleteAICodingWorktree(ctx context.Context, req *ypb.DeleteAICodingWorktreeRequest) (*ypb.Empty, error) {
	if err := yakit.DeleteAICodingWorktree(ctx, s.GetProfileDatabase(), req); err != nil {
		return nil, err
	}
	return &ypb.Empty{}, nil
}
