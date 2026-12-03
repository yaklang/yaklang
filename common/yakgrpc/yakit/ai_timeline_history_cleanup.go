package yakit

import (
	"fmt"
	"strings"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
)

// aiTimelineOrphanCleanupKey marks the one-shot startup repair as completed in
// the profile database, following the same pattern as other bootstrap
// migrations. Deletion itself is idempotent, the marker only spares users a
// repeated scan on every start.
const aiTimelineOrphanCleanupKey = "yakit.ai_timeline_history.orphan_cleanup.v1"

const (
	aiTimelineOrphanDefaultBatchSize    = 500
	aiTimelineOrphanMaxSampleSessions   = 20
	aiTimelineOrphanSessionColumnFilter = "session_id IS NOT NULL AND session_id <> ''"
)

// AITimelineOrphanCleanupOptions controls the idempotent orphan repair.
type AITimelineOrphanCleanupOptions struct {
	// DryRun only reports what would be deleted.
	DryRun bool
	// BatchSize bounds how many rows are removed per transaction. Zero picks a
	// safe default; values outside 1..5000 are clamped.
	BatchSize int
}

// AITimelineOrphanCleanupResult is auditable output for CLI / gRPC callers.
type AITimelineOrphanCleanupResult struct {
	DryRun bool `json:"dry_run"`
	// Matched counts rows selected for deletion; a dry run only reports it.
	Matched int64 `json:"matched"`
	// Deleted counts rows actually removed (0 for a dry run).
	Deleted int64 `json:"deleted"`
	// Sessions lists orphan session IDs, used as a dry-run audit trail.
	Sessions []string `json:"sessions,omitempty"`
}

func (r *AITimelineOrphanCleanupResult) String() string {
	if r == nil {
		return "<nil>"
	}
	if r.DryRun {
		return fmt.Sprintf("dry-run: %d orphan timeline histories across %d sessions", r.Matched, len(r.Sessions))
	}
	return fmt.Sprintf("deleted %d orphan timeline histories", r.Deleted)
}

// aiTimelineSessionLivenessSources describes every table that still proves an
// AI session exists. Timeline history is only treated as orphaned when none of
// them references its session_id. The table list deliberately errs on the side
// of keeping data: a missing table is skipped, never assumed empty.
func aiTimelineSessionLivenessSources() []struct {
	Model  any
	Column string
} {
	return []struct {
		Model  any
		Column string
	}{
		{&schema.AISession{}, "session_id"},
		{&schema.AIAgentRuntime{}, "persistent_session"},
		{&schema.AiOutputEvent{}, "session_id"},
		{&schema.AISessionTaskInput{}, "session_id"},
		{&schema.AISessionPlanAndExec{}, "session_id"},
		{&schema.AITrajectory{}, "persistent_session_id"},
	}
}

// aiTimelineOrphanCondition builds the SQL predicate that selects timeline
// history rows whose session has no surviving record anywhere else in the
// project database.
func aiTimelineOrphanCondition(db *gorm.DB) string {
	clauses := []string{aiTimelineOrphanSessionColumnFilter}
	for _, source := range aiTimelineSessionLivenessSources() {
		if !db.HasTable(source.Model) {
			continue
		}
		table := quoteAITimelineIdent(db.NewScope(source.Model).TableName())
		column := quoteAITimelineIdent(source.Column)
		// Unscoped subqueries keep soft-deleted rows as evidence of a live
		// session; the current deletion paths remove rows physically.
		clauses = append(clauses, fmt.Sprintf(
			"%s NOT IN (SELECT %s FROM %s WHERE %s IS NOT NULL AND %s <> '')",
			"session_id", column, table, column, column,
		))
	}
	return strings.Join(clauses, " AND ")
}

// orphanAITimelineHistoryQuery applies the orphan predicate to the timeline
// history table.
func orphanAITimelineHistoryQuery(db *gorm.DB, condition string) *gorm.DB {
	return db.Unscoped().
		Model(&schema.AITimelineHistory{}).
		Where(condition)
}

// quoteAITimelineIdent quotes an internal identifier for SQLite/MySQL. Values
// never reach this helper: table and column names come from schema models.
func quoteAITimelineIdent(identifier string) string {
	return "`" + strings.ReplaceAll(identifier, "`", "``") + "`"
}

func normalizeAITimelineOrphanBatchSize(size int) int {
	if size <= 0 {
		return aiTimelineOrphanDefaultBatchSize
	}
	if size > 5000 {
		return 5000
	}
	return size
}

// CleanupOrphanAITimelineHistories removes archived timeline originals whose
// session no longer exists in the project database. It is safe, idempotent and
// keeps the external-content FTS index in sync through its triggers.
func CleanupOrphanAITimelineHistories(db *gorm.DB, options AITimelineOrphanCleanupOptions) (*AITimelineOrphanCleanupResult, error) {
	if db == nil {
		return nil, utils.Errorf("timeline orphan cleanup requires a database")
	}
	result := &AITimelineOrphanCleanupResult{DryRun: options.DryRun}
	if !db.HasTable(&schema.AITimelineHistory{}) {
		return result, nil
	}
	// The condition is resolved once per run: it depends only on which tables
	// exist, never on the rows being deleted.
	condition := aiTimelineOrphanCondition(db)

	if options.DryRun {
		if err := orphanAITimelineHistoryQuery(db, condition).Count(&result.Matched).Error; err != nil {
			return nil, err
		}
		if result.Matched > 0 {
			if err := orphanAITimelineHistoryQuery(db, condition).
				Group("session_id").
				Order("session_id ASC").
				Limit(aiTimelineOrphanMaxSampleSessions).
				Pluck("session_id", &result.Sessions).Error; err != nil {
				return nil, err
			}
		}
		return result, nil
	}

	if err := ensureAITimelineHistoryFTSTriggers(db); err != nil {
		return nil, err
	}
	batchSize := normalizeAITimelineOrphanBatchSize(options.BatchSize)
	emptyBatches := 0
	for {
		var ids []int64
		if err := orphanAITimelineHistoryQuery(db, condition).
			Order("id ASC").
			Limit(batchSize).
			Pluck("id", &ids).Error; err != nil {
			return nil, err
		}
		if len(ids) == 0 {
			return result, nil
		}
		var deleted int64
		err := utils.GormTransaction(db, func(tx *gorm.DB) error {
			res := tx.Unscoped().Where("id IN (?)", ids).Delete(&schema.AITimelineHistory{})
			deleted = res.RowsAffected
			return res.Error
		})
		if err != nil {
			return result, err
		}
		result.Deleted += deleted
		result.Matched += deleted
		if deleted == 0 {
			// Another writer already removed this batch; re-query a bounded
			// number of times so concurrent cleanup cannot spin forever.
			emptyBatches++
			if emptyBatches >= 3 {
				return result, nil
			}
			continue
		}
		emptyBatches = 0
	}
}

// cleanupOrphanAITimelineHistoriesOnStartup runs the repair once per profile
// database version marker. Subsequent starts only read one KV row.
func cleanupOrphanAITimelineHistoriesOnStartup(profileDB, projectDB *gorm.DB) error {
	if profileDB == nil || projectDB == nil {
		return nil
	}
	if GetKey(profileDB, aiTimelineOrphanCleanupKey) != "" {
		return nil
	}
	if !projectDB.HasTable(&schema.AITimelineHistory{}) {
		return SetKey(profileDB, aiTimelineOrphanCleanupKey, "skipped:no-timeline-table")
	}
	result, err := CleanupOrphanAITimelineHistories(projectDB, AITimelineOrphanCleanupOptions{})
	if err != nil {
		return err
	}
	if result.Deleted > 0 {
		log.Warnf("removed %d orphan AI timeline histories left by older session deletion", result.Deleted)
	}
	return SetKey(profileDB, aiTimelineOrphanCleanupKey, fmt.Sprintf("done:deleted=%d", result.Deleted))
}

func init() {
	// Best-effort one-shot repair. It never blocks startup: failures are logged
	// and the marker is left unset so the next start can retry.
	RegisterPostInitDatabaseFunction(func() error {
		err := cleanupOrphanAITimelineHistoriesOnStartup(consts.GetGormProfileDatabase(), consts.GetGormProjectDatabase())
		if err != nil {
			log.Errorf("cleanup orphan ai timeline histories failed: %v", err)
		}
		return nil
	}, "cleanup-orphan-ai-timeline-histories")
}
