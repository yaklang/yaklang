package yakit

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/ai/aid/coding"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func init() {
	RegisterPostInitDatabaseFunction(func() error {
		return migrateCodingWorktreeOwners(consts.GetGormProfileDatabase())
	}, "migrate-coding-worktree-owners")
}

// AutoMigrate does not drop the legacy unique index. Multiple retained
// worktrees must be able to have an empty owner at the same time.
func migrateCodingWorktreeOwners(db *gorm.DB) error {
	if err := db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS uix_ai_coding_worktrees_bound_owner
		ON ai_coding_worktrees(owner_session_id) WHERE owner_session_id <> ''`).Error; err != nil {
		return err
	}
	return db.Exec("DROP INDEX IF EXISTS uix_ai_coding_worktrees_owner_session_id").Error
}

// Validate the allocation layout and each existing parent before destructive
// operations. A symlink replacing a bucket must not redirect cleanup elsewhere.
func validateManagedWorktreePath(item *schema.AICodingWorktree) error {
	base, err := coding.Directory(consts.GetDefaultYakitBaseDir())
	if err != nil {
		return err
	}
	for _, id := range []string{item.WorkspaceID, item.WorktreeID} {
		if id == "" || id == "." || id == ".." || filepath.Base(id) != id {
			return fmt.Errorf("invalid managed worktree identifier")
		}
	}
	expected := filepath.Join(base, "coding-worktrees", item.WorkspaceID, item.WorktreeID)
	if item.Path != expected {
		return fmt.Errorf("worktree path is outside its managed allocation")
	}
	for path := expected; path != base; path = filepath.Dir(path) {
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("managed worktree path contains a non-directory or symlink: %s", path)
		}
	}
	return nil
}

type CodingCleanupResult struct {
	DeletedSessions   int64
	DeletedWorktrees  int64
	RetainedWorktrees int64
}

func removeCodingWorktreeFiles(ctx context.Context, db *gorm.DB, item *schema.AICodingWorktree, discardChanges bool) error {
	if err := validateManagedWorktreePath(item); err != nil {
		return err
	}
	// Recheck on deletion: the user may have edited or locked the checkout
	// since opening the confirmation dialog.
	if _, err := os.Lstat(item.Path); err == nil {
		live, err := coding.InspectWorktree(ctx, item.Path, item.GitCommonDir, item.Path)
		if err != nil {
			if item.State != "failed" && item.State != "creating" {
				return err
			}
		} else if live.Locked {
			return fmt.Errorf("managed worktree is locked")
		} else if !discardChanges {
			state, err := coding.WorktreeChangeState(ctx, item.Path)
			if err != nil {
				return err
			}
			if state != "clean" {
				return fmt.Errorf("worktree has local changes; confirm before discarding them")
			}
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	// A retry after interruption must finish deletion, never recreate the checkout.
	wasReady := item.State == "ready"
	if wasReady {
		if err := db.Model(item).Update("state", "deleting").Error; err != nil {
			return err
		}
	}
	if err := coding.RemoveWorktree(ctx, item.RepositoryRoot, item.Path, item.GitCommonDir, discardChanges); err != nil {
		updates := map[string]interface{}{"last_error": err.Error()}
		// Git can refuse removal if files or locks changed after the preflight.
		if wasReady {
			if _, inspectErr := coding.InspectWorktree(ctx, item.Path, item.GitCommonDir, item.WorkingDirectory); inspectErr == nil {
				updates["state"] = "ready"
			}
		}
		if saveErr := db.Model(item).Updates(updates).Error; saveErr != nil {
			return fmt.Errorf("remove worktree: %v; persist failure: %w", err, saveErr)
		}
		return err
	}
	// Remove only an empty workspace bucket, never recursively remove siblings.
	_ = os.Remove(filepath.Dir(item.Path))
	return nil
}

// DeleteAICodingWorktree explicitly removes an unbound checkout, a never-started
// reservation or the remains of an interrupted cleanup.
func DeleteAICodingWorktree(ctx context.Context, db *gorm.DB, req *ypb.DeleteAICodingWorktreeRequest) error {
	workspaceID, id := req.GetWorkspaceID(), req.GetWorktreeID()
	if workspaceID == "" || id == "" {
		return fmt.Errorf("workspace ID and worktree ID are required")
	}
	codingLifecycleMu.Lock()
	defer codingLifecycleMu.Unlock()
	item, err := GetAICodingWorktree(db, workspaceID, id, "")
	if gorm.IsRecordNotFoundError(err) {
		return nil // A repeated delete is harmless.
	}
	if err != nil {
		return err
	}
	var count int
	if err := db.Model(&schema.AICodingSession{}).Where("worktree_id = ? AND (session_deleted_at IS NULL OR session_deleted_at = 0)", id).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 && item.State != "creating" && item.State != "failed" && item.State != "deleting" {
		return fmt.Errorf("worktree is used by %d session(s); delete the associated sessions first", count)
	}
	var bindings []*schema.AICodingSession
	if err := db.Where("worktree_id = ?", id).Find(&bindings).Error; err != nil {
		return err
	}
	if err := releaseCodingReviewBaselines(ctx, bindings); err != nil {
		return err
	}
	if err := removeCodingWorktreeFiles(ctx, db, item, req.GetDiscardChanges()); err != nil {
		return err
	}
	tx := db.Begin()
	if tx.Error != nil {
		return tx.Error
	}
	defer tx.Rollback()
	var reviewSessions []string
	for _, binding := range bindings {
		reviewSessions = append(reviewSessions, binding.SessionID)
	}
	if err := deleteCodingReviewStates(tx, reviewSessions); err != nil {
		return err
	}
	if err := tx.Unscoped().Where("worktree_id = ?", id).Delete(&schema.AICodingSession{}).Error; err != nil {
		return err
	}
	if err := tx.Unscoped().Delete(item).Error; err != nil {
		return err
	}
	return tx.Commit().Error
}

// DeleteCodingSessions unbinds sessions only after their history was deleted.
// A managed checkout outlives its last session, including when clearing all history.
func DeleteCodingSessions(ctx context.Context, db *gorm.DB, sessionIDs []string, deleteHistory func() error) (CodingCleanupResult, error) {
	result := CodingCleanupResult{}
	codingLifecycleMu.Lock()
	defer codingLifecycleMu.Unlock()
	if db == nil || !db.HasTable(&schema.AICodingSession{}) || len(sessionIDs) == 0 {
		return result, deleteHistory()
	}
	var bindings []*schema.AICodingSession
	if err := db.Where("session_id IN (?)", sessionIDs).Find(&bindings).Error; err != nil {
		return result, err
	}
	if err := deleteHistory(); err != nil {
		return result, err
	}
	tx := db.Begin()
	if tx.Error != nil {
		return result, tx.Error
	}
	defer tx.Rollback()
	if err := deleteCodingReviewStates(tx, sessionIDs); err != nil {
		return result, err
	}
	deleted := tx.Unscoped().Where("session_id IN (?)", sessionIDs).Delete(&schema.AICodingSession{})
	if deleted.Error != nil {
		return result, deleted.Error
	}
	result.DeletedSessions = deleted.RowsAffected
	retained := make(map[string]bool)
	for _, binding := range bindings {
		id := binding.WorktreeID
		if id == "" || retained[id] {
			continue
		}
		retained[id] = true
		// Profile bindings include surviving sessions from other project databases.
		var next schema.AICodingSession
		err := tx.Select("session_id").Where("worktree_id = ? AND (session_deleted_at IS NULL OR session_deleted_at = 0)", id).
			Order("id asc").First(&next).Error
		if err != nil && !gorm.IsRecordNotFoundError(err) {
			return result, err
		}
		if err := tx.Model(&schema.AICodingWorktree{}).Where("worktree_id = ? AND owner_session_id IN (?)", id, sessionIDs).
			Update("owner_session_id", next.SessionID).Error; err != nil {
			return result, err
		}
	}
	if err := tx.Commit().Error; err != nil {
		return CodingCleanupResult{}, err
	}
	result.RetainedWorktrees = int64(len(retained))
	// Only session-private review refs can be released. Never clean the checkout.
	if err := releaseCodingReviewBaselines(ctx, bindings); err != nil {
		log.Warnf("release deleted sessions' coding review refs: %v", err)
	}
	return result, nil
}
