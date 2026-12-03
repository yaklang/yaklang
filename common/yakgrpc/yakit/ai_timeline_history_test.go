package yakit

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
)

const (
	sessionATimelineMarker = "zzqalphatimelinemarker"
	sessionBTimelineMarker = "zzqbetatimelinemarker"
	sessionCTimelineMarker = "zzqgamatimelinemarker"
)

// countAITimelineHistoryFTSHits queries the FTS index directly. External-content
// FTS rows are invisible to searches once their base row is gone, so a plain
// join-based search cannot detect index drift; this helper can.
func countAITimelineHistoryFTSHits(t *testing.T, db *gorm.DB, token string) int64 {
	t.Helper()
	var count int64
	require.NoError(t, db.Table(timelineHistoryFTS.FTSTable).
		Where(timelineHistoryFTS.FTSTable+" MATCH ?", token).
		Count(&count).Error)
	return count
}

func archiveTimelineMarker(t *testing.T, db *gorm.DB, sessionID, historyID, marker string) {
	t.Helper()
	require.NoError(t, ArchiveAITimelineItems(db, sessionID, []schema.AITimelineHistory{{
		HistoryID:   historyID,
		ItemID:      1,
		Type:        "text",
		Content:     marker,
		ValueJSON:   `"` + marker + `"`,
		ContentHash: "hash-" + historyID,
	}}))
}

// TestGrepAITimelineHistory_SeesArchivedMarkers guards the FTS search path used
// by the deletion assertions below.
func TestGrepAITimelineHistory_SeesArchivedMarkers(t *testing.T) {
	db, err := newTimelineHistoryTestDB(t)
	require.NoError(t, err)
	archiveTimelineMarker(t, db, "session-search", "search-1", sessionCTimelineMarker)

	rows, err := GrepAITimelineHistory(context.Background(), db, sessionCTimelineMarker, AITimelineHistoryQuery{
		SessionID: "session-search",
		Mode:      "bm25",
		Limit:     10,
	})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "search-1", rows[0].HistoryID)
}

func newTimelineHistoryTestDB(t *testing.T) (*gorm.DB, error) {
	t.Helper()
	db, err := newAISessionCleanupTestDB()
	if err != nil {
		return nil, err
	}
	// The cleanup assertions rely on the external-content FTS index existing.
	if err := EnsureAITimelineHistory(db, true); err != nil {
		return nil, err
	}
	return db, nil
}
