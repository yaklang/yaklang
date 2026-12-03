package yakit

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
)

func newTestArtifactCleanupDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, db.AutoMigrate(
		&schema.AIYakTool{},
		&schema.AIForge{},
		&schema.AIStatsEntityHit{},
		&schema.MCPToolCallHistory{},
		&schema.AIUserDailyStats{},
	).Error)
	return db
}

func seedTestArtifacts(t *testing.T, db *gorm.DB) {
	t.Helper()
	rows := []any{
		&schema.AIYakTool{Name: "test_sleep_abc123"},
		&schema.AIYakTool{Name: "do_http_request"},
		&schema.AIForge{ForgeName: "test_forge_no_dup_1"},
		&schema.AIForge{ForgeName: "user_forge"},
		&schema.AIStatsEntityHit{EntityType: "tool", EntityName: "mock_search"},
		&schema.AIStatsEntityHit{EntityType: "tool", EntityName: "tcp_scan"},
		&schema.MCPToolCallHistory{ToolName: "tcp_scan", ClientName: "test-mcp-aitool-client"},
		&schema.MCPToolCallHistory{ToolName: "tcp_scan", ClientName: "claude-desktop"},
		&schema.AIUserDailyStats{UserKey: "persistent_session_42", Day: "2026-01-01"},
		&schema.AIUserDailyStats{UserKey: "default", Day: "2026-01-01"},
	}
	for _, row := range rows {
		require.NoError(t, db.Create(row).Error)
	}
}

func TestCleanupTestArtifacts_DryRunThenApply(t *testing.T) {
	db := newTestArtifactCleanupDB(t)
	seedTestArtifacts(t, db)

	dryResults, err := CleanupTestArtifacts(db, true)
	require.NoError(t, err)
	var dryDeleted int64
	for _, result := range dryResults {
		require.Zero(t, result.Deleted)
		dryDeleted += result.Matched
	}
	require.EqualValues(t, 5, dryDeleted)
	require.NotEmpty(t, dryResults[len(dryResults)-1].Samples)

	var remaining int64
	require.NoError(t, db.Model(&schema.AIYakTool{}).Count(&remaining).Error)
	require.EqualValues(t, 2, remaining, "dry run must not delete")

	applied, err := CleanupTestArtifacts(db, false)
	require.NoError(t, err)
	var deleted int64
	for _, result := range applied {
		deleted += result.Deleted
	}
	require.EqualValues(t, 5, deleted)

	var names []string
	require.NoError(t, db.Model(&schema.AIYakTool{}).Pluck("name", &names).Error)
	require.Equal(t, []string{"do_http_request"}, names)
	var forgeNames []string
	require.NoError(t, db.Model(&schema.AIForge{}).Pluck("forge_name", &forgeNames).Error)
	require.Equal(t, []string{"user_forge"}, forgeNames)
	var entityNames []string
	require.NoError(t, db.Model(&schema.AIStatsEntityHit{}).Pluck("entity_name", &entityNames).Error)
	require.Equal(t, []string{"tcp_scan"}, entityNames)
	var clients []string
	require.NoError(t, db.Model(&schema.MCPToolCallHistory{}).Pluck("client_name", &clients).Error)
	require.Equal(t, []string{"claude-desktop"}, clients)
	var userKeys []string
	require.NoError(t, db.Model(&schema.AIUserDailyStats{}).Pluck("user_key", &userKeys).Error)
	require.Equal(t, []string{"default"}, userKeys)

	// Idempotent: a second pass matches nothing.
	again, err := CleanupTestArtifacts(db, false)
	require.NoError(t, err)
	for _, result := range again {
		require.Zero(t, result.Matched)
	}
}

func TestCleanupTestArtifacts_LiteralUnderscoreIsNotWildcard(t *testing.T) {
	db := newTestArtifactCleanupDB(t)
	require.NoError(t, db.Create(&schema.AIYakTool{Name: "testing_tool"}).Error)
	require.NoError(t, db.Create(&schema.AIYakTool{Name: "testXsleepXtool"}).Error)

	results, err := CleanupTestArtifacts(db, false, TestArtifactCleanupRule{
		Table:    "ai_yak_tools",
		Column:   "name",
		Patterns: []string{`test\_sleep\_%`},
	})
	require.NoError(t, err)
	require.Len(t, results, 1)
	require.Zero(t, results[0].Matched, "escaped underscores must match literally")

	var count int64
	require.NoError(t, db.Model(&schema.AIYakTool{}).Count(&count).Error)
	require.EqualValues(t, 2, count)
}

func TestCleanupTestArtifacts_RejectsInvalidIdentifiers(t *testing.T) {
	db := newTestArtifactCleanupDB(t)
	_, err := CleanupTestArtifacts(db, true, TestArtifactCleanupRule{
		Table:    "ai_yak_tools; DROP TABLE users",
		Column:   "name",
		Patterns: []string{`test\_%`},
	})
	require.Error(t, err)

	_, err = CleanupTestArtifacts(db, true, TestArtifactCleanupRule{
		Table:    "ai_yak_tools",
		Column:   "name",
		Patterns: nil,
	})
	require.Error(t, err)
}
