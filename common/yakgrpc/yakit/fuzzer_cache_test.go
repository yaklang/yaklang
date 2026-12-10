package yakit

import (
	"encoding/json"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
)

func fuzzerCacheTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, db.AutoMigrate(&schema.ProjectGeneralStorage{}).Error)
	return db
}

func TestWebFuzzerCacheRemovesEmptyGroupsAndSequenceReferences(t *testing.T) {
	db := fuzzerCacheTestDB(t)
	require.NoError(t, SetProjectKey(db, WebFuzzerCacheProjectKey, `[{"id":"g-group","groupId":"0"},{"id":"a","groupId":"g-group"}]`))
	require.NoError(t, SetProjectKey(db, "fuzzer_sequence_cache", `[{"groupId":"g-group","cacheData":[{"id":"step","pageId":"a","inheritCookies":true}]}]`))
	require.NoError(t, SaveWebFuzzerLiveCache(db, `[{"id":"g-group","groupId":"0"},{"id":"a","groupId":"0","futureField":{"keep":true}}]`))
	var nodes []map[string]any
	require.NoError(t, json.Unmarshal([]byte(GetProjectKey(db, WebFuzzerCacheProjectKey)), &nodes))
	require.Len(t, nodes, 1)
	require.Equal(t, "a", nodes[0]["id"])
	require.Equal(t, map[string]any{"keep": true}, nodes[0]["futureField"])
	require.JSONEq(t, "[]", GetProjectKey(db, "fuzzer_sequence_cache"))
}

func TestWebFuzzerCacheRepairPreservesRealGroupMetadata(t *testing.T) {
	db := fuzzerCacheTestDB(t)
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

func TestWebFuzzerCachePreservesTruncatedCacheBeforeRecovery(t *testing.T) {
	db := fuzzerCacheTestDB(t)
	raw := `[{"id":"a","groupId":"0","pageParams":{"request":"truncated`
	require.NoError(t, SetProjectKey(db, WebFuzzerCacheProjectKey, raw))
	require.NoError(t, SaveWebFuzzerLiveCache(db, `[{"id":"a","groupId":"0"}]`))
	var backups []schema.ProjectGeneralStorage
	require.NoError(t, db.Where("key LIKE ?", `"fuzzer-list-cache-recovery:%`).Find(&backups).Error)
	require.Len(t, backups, 1)
	require.Equal(t, strconv.Quote(raw), backups[0].Value)
}
