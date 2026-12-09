package yakit

import (
	"encoding/json"
	"strconv"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestWebFuzzerWorkspaceConcurrentWriters(t *testing.T) {
	db := workspaceTestDB(t)
	_, token, err := ReadWebFuzzerWorkspace(db)
	require.NoError(t, err)
	start := make(chan struct{})
	results := make(chan error, 2)
	var workers sync.WaitGroup
	for _, raw := range []string{`[{"id":"a","groupId":"0"}]`, `[{"id":"b","groupId":"0"}]`} {
		workers.Add(1)
		go func(raw string) {
			defer workers.Done()
			<-start
			results <- CommitWebFuzzerWorkspace(db, token, raw, nil, nil)
		}(raw)
	}
	close(start)
	workers.Wait()
	close(results)
	succeeded := 0
	for err := range results {
		if err == nil {
			succeeded++
		} else {
			require.ErrorIs(t, err, ErrWebFuzzerWorkspaceConflict)
		}
	}
	require.Equal(t, 1, succeeded)
}

func workspaceTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, db.AutoMigrate(&schema.ProjectGeneralStorage{}, &schema.WebFuzzerConfig{}).Error)
	return db
}

func TestWebFuzzerWorkspaceRejectsStaleSaveAndProjectSwitch(t *testing.T) {
	db := workspaceTestDB(t)
	_, token, err := ReadWebFuzzerWorkspace(db)
	require.NoError(t, err)
	require.NoError(t, CommitWebFuzzerWorkspace(db, token, `[{"id":"a","groupId":"0"}]`, nil, nil))
	err = CommitWebFuzzerWorkspace(db, token, `[{"id":"b","groupId":"0"}]`, []*ypb.FuzzerConfig{{PageId: "b", Type: "page", Config: `{}`}}, nil)
	require.ErrorIs(t, err, ErrWebFuzzerWorkspaceConflict)
	require.Contains(t, GetProjectKey(db, WebFuzzerCacheProjectKey), `"a"`)
	var count int
	require.NoError(t, db.Model(&schema.WebFuzzerConfig{}).Count(&count).Error)
	require.Zero(t, count)
	other := workspaceTestDB(t)
	require.ErrorIs(t, CommitWebFuzzerWorkspace(other, token, "[]", nil, nil), ErrWebFuzzerWorkspaceConflict)
}

func TestWebFuzzerWorkspaceCommitRollsBackAllWrites(t *testing.T) {
	db := workspaceTestDB(t)
	require.NoError(t, SetProjectKey(db, WebFuzzerCacheProjectKey, "[]"))
	require.NoError(t, db.Exec(`CREATE TRIGGER fail_config BEFORE INSERT ON web_fuzzer_configs BEGIN SELECT RAISE(ABORT, 'injected config failure'); END`).Error)
	_, token, err := ReadWebFuzzerWorkspace(db)
	require.NoError(t, err)
	err = CommitWebFuzzerWorkspace(db, token, `[{"id":"a","groupId":"0"}]`, []*ypb.FuzzerConfig{{PageId: "a", Type: "page", Config: `{}`}}, nil)
	require.ErrorContains(t, err, "injected config failure")
	require.Equal(t, "[]", GetProjectKey(db, WebFuzzerCacheProjectKey))
}

func TestWebFuzzerWorkspaceRemovesEmptyGroupsAndSequenceReferences(t *testing.T) {
	db := workspaceTestDB(t)
	require.NoError(t, SetProjectKey(db, WebFuzzerCacheProjectKey, `[{"id":"g-group","groupId":"0"},{"id":"a","groupId":"g-group"}]`))
	require.NoError(t, SetProjectKey(db, "fuzzer_sequence_cache", `[{"groupId":"g-group","cacheData":[{"id":"step","pageId":"a","inheritCookies":true}]}]`))
	_, token, err := ReadWebFuzzerWorkspace(db)
	require.NoError(t, err)
	require.NoError(t, CommitWebFuzzerWorkspace(db, token, `[{"id":"g-group","groupId":"0"},{"id":"a","groupId":"0","futureField":{"keep":true}}]`, nil, nil))
	var nodes []map[string]any
	require.NoError(t, json.Unmarshal([]byte(GetProjectKey(db, WebFuzzerCacheProjectKey)), &nodes))
	require.Len(t, nodes, 1)
	require.Equal(t, "a", nodes[0]["id"])
	require.Equal(t, map[string]any{"keep": true}, nodes[0]["futureField"])
	require.JSONEq(t, "[]", GetProjectKey(db, "fuzzer_sequence_cache"))
	require.NoError(t, SaveWebFuzzerSequence(db, `[{"groupId":"g-group","cacheData":[{"id":"step","pageId":"a"}]}]`))
	require.JSONEq(t, "[]", GetProjectKey(db, "fuzzer_sequence_cache"), "a late frontend save cannot resurrect a deleted group's sequence")
}

func TestWebFuzzerWorkspaceRepairPreservesRealGroupMetadata(t *testing.T) {
	db := workspaceTestDB(t)
	raw := `[{"id":"g-group","groupId":"0","verbose":"真实分组","color":"orange","custom":1},{"id":"a","groupId":"g-group"},{"id":"g-group","groupId":"0","verbose":"未命名[恢复1]"}]`
	require.NoError(t, SetProjectKey(db, WebFuzzerCacheProjectKey, raw))
	require.NoError(t, RepairWebFuzzerLiveCache(db))
	repaired := GetProjectKey(db, WebFuzzerCacheProjectKey)
	require.Contains(t, repaired, "真实分组")
	require.Contains(t, repaired, "orange")
	require.NotContains(t, repaired, "未命名")
	var backups []schema.ProjectGeneralStorage
	require.NoError(t, db.Where("key LIKE ?", `"fuzzer-list-cache-recovery:%`).Find(&backups).Error)
	require.Len(t, backups, 1)
	require.NoError(t, RepairWebFuzzerLiveCache(db))
	require.Equal(t, repaired, GetProjectKey(db, WebFuzzerCacheProjectKey))
}

func TestWebFuzzerWorkspacePreservesTruncatedCacheBeforeRecovery(t *testing.T) {
	db := workspaceTestDB(t)
	raw := `[{"id":"a","groupId":"0","pageParams":{"request":"truncated`
	require.NoError(t, SetProjectKey(db, WebFuzzerCacheProjectKey, raw))
	_, token, err := ReadWebFuzzerWorkspace(db)
	require.Error(t, err)
	require.NotEmpty(t, token)
	require.NoError(t, CommitWebFuzzerWorkspace(db, token, `[{"id":"a","groupId":"0"}]`, nil, nil))
	var backups []schema.ProjectGeneralStorage
	require.NoError(t, db.Where("key LIKE ?", `"fuzzer-list-cache-recovery:%`).Find(&backups).Error)
	require.Len(t, backups, 1)
	require.Equal(t, strconv.Quote(raw), backups[0].Value)
}
