package yakit

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestWebFuzzerRevisionIgnoresViewState(t *testing.T) {
	db := fuzzerCacheTestDB(t)
	save := func(value string) string {
		t.Helper()
		require.NoError(t, SaveWebFuzzerLiveCache(db, value))
		snap, err := ReadWebFuzzerSnapshot(db, false)
		require.NoError(t, err)
		return snap.Revision
	}
	token := save(`[{"id":"a","groupId":"0","pageParams":{"request":"draft"}}]`)
	require.Equal(t, token, save(`[{"groupId":"0","id":"a","expand":true,"pageParams":{"request":"draft","requestHeadersHidden":true}}]`))
	require.NotEqual(t, token, save(`[{"id":"a","groupId":"0","pageParams":{"request":"other"}}]`))
}

func TestWebFuzzerEditorRoundTripKeepsRevision(t *testing.T) {
	const saved = `[{"id":"tab","groupId":"a-group","sortFieId":1,"pageParams":{"groupId":"a-group","request":"draft"}},{"id":"a-group","groupId":"0","sortFieId":1,"pageParams":null}]`
	const rendered = `[{"id":"a-group","groupId":"0","sortFieId":1,"pageParams":{"request":"placeholder"}},{"id":"tab","groupId":"a-group","sortFieId":1,"pageParams":{"request":"draft","concurrent":20,"proxy":[],"matchers":[],"extractors":[],"repeatTimes":0,"minDelaySeconds":0,"maxDelaySeconds":0,"hotPatchCode":"","actualHost":"","lastSelectedHistory":{"showAll":false}}}]`
	require.True(t, sameWorkspaceContent(saved, rendered))
	for _, edit := range []string{`"concurrent":7`, `"proxy":["local"]`, `"repeatTimes":2`, `"hotPatchCode":"edited"`, `"matchers":[{}]`} {
		require.False(t, sameWorkspaceContent(saved, strings.Replace(saved, `"request":`, edit+`,"request":`, 1)), edit)
	}
	require.False(t, sameWorkspaceContent(saved, strings.Replace(saved, `"sortFieId":1`, `"sortFieId":2`, 1)))
}

func TestWebFuzzerAtomicWorkspaceCommit(t *testing.T) {
	db := fuzzerCacheTestDB(t)
	require.NoError(t, db.AutoMigrate(&schema.WebFuzzerConfig{}).Error)
	const original = `[{"id":"a","groupId":"0"}]`
	require.NoError(t, SaveWebFuzzerLiveCache(db, original))
	_, err := CreateOrUpdateWebFuzzerConfig(db, &schema.WebFuzzerConfig{PageId: "a", Config: original})
	require.NoError(t, err)
	before, err := ReadWebFuzzerSnapshot(db, false)
	require.NoError(t, err)
	require.Equal(t, "user", before.ChangedBy)
	require.NoError(t, SaveWebFuzzerLiveCache(db, original))
	require.NoError(t, SetProjectKey(db, WebFuzzerSequenceKey, "broken"))
	edit := WebFuzzerChange{Base: &before, Cache: `[{"id":"b","groupId":"0"}]`,
		Changed: []*ypb.FuzzerConfig{{PageId: "b", Config: `{"id":"b"}`}}, Deleted: []string{"a"}, NewIDs: []string{"b"}}
	_, err = CommitWebFuzzerWorkspace(context.Background(), db, edit)
	require.ErrorContains(t, err, "sequence cache")
	after, err := ReadWebFuzzerSnapshot(db, false)
	require.NoError(t, err)
	require.Equal(t, before, after)
	var rows []schema.WebFuzzerConfig
	require.NoError(t, db.Find(&rows).Error)
	require.Len(t, rows, 1)
	require.Equal(t, "a", rows[0].PageId)

	require.NoError(t, SetProjectKey(db, WebFuzzerSequenceKey, "[]"))
	version, err := CommitWebFuzzerWorkspace(context.Background(), db, edit)
	require.NoError(t, err)
	require.NotEqual(t, before.Revision, version)
	_, err = CommitWebFuzzerWorkspace(context.Background(), db, edit)
	require.ErrorAs(t, err, new(*WebFuzzerConflict))
	after, err = ReadWebFuzzerSnapshot(db, true)
	require.NoError(t, err)
	require.Equal(t, "mcp", after.ChangedBy)
	require.Equal(t, version, after.Revision)
	require.JSONEq(t, edit.Cache, after.Cache)
}
