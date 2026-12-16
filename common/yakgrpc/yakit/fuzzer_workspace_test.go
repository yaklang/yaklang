package yakit

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestWebFuzzerAdvancedDefaultsKeepRevision(t *testing.T) {
	params := map[string]any{"request": "draft"}
	encode := func() string {
		t.Helper()
		data, err := json.Marshal([]any{map[string]any{"id": "tab", "groupId": "0", "pageParams": params}})
		require.NoError(t, err)
		return string(data)
	}
	original := encode()
	for key, value := range workspaceEditorDefaults {
		params[key] = value
	}
	params["params"] = []any{map[string]any{"Key": "", "Value": "", "Type": "raw"}}
	params["headers"] = []any{map[string]any{"Key": "", "Value": ""}}
	rendered := encode()
	require.True(t, sameWorkspaceContent(original, rendered))
	db := fuzzerCacheTestDB(t)
	require.NoError(t, SaveWebFuzzerLiveCache(db, original))
	before, err := ReadWebFuzzerSnapshot(db, false)
	require.NoError(t, err)
	require.NoError(t, SaveWebFuzzerLiveCache(db, rendered))
	after, err := ReadWebFuzzerSnapshot(db, false)
	require.NoError(t, err)
	require.Equal(t, before.Revision, after.Revision)
	// A real settings edit, and an explicit reset, must both advance the revision.
	for key, value := range map[string]any{"disableHotPatch": false, "timeout": 5, "headers": []any{map[string]any{"Key": "X-Test", "Value": ""}}} {
		old := params[key]
		params[key] = value
		changed := encode()
		require.False(t, sameWorkspaceContent(rendered, changed), key)
		require.False(t, sameWorkspaceContent(changed, rendered), key)
		params[key] = old
	}
}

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
	const saved = `[{"id":"tab","groupId":"a-group","sortFieId":1,"pageParams":{"groupId":"a-group","proxy":[],"request":"draft"}},{"id":"a-group","groupId":"0","sortFieId":1,"pageParams":null}]`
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

func TestWebFuzzerSequenceMembership(t *testing.T) {
	db := fuzzerCacheTestDB(t)
	const initial = `[{"id":"g-group","groupId":"0"},{"id":"a","groupId":"g-group"},{"id":"b","groupId":"g-group"}]`
	const steps = `[{"groupId":"g-group","cacheData":[
		{"id":"a1","pageId":"a","inheritVariables":true},
		{"id":"b","pageId":"b"},
		{"id":"a2","pageId":"a","inheritVariables":false}
	]}]`
	require.NoError(t, SaveWebFuzzerLiveCache(db, initial))
	require.NoError(t, SetProjectKey(db, WebFuzzerSequenceKey, steps))
	commit := func(cache, wantSequence string) {
		t.Helper()
		base, err := ReadWebFuzzerSnapshot(db, false)
		require.NoError(t, err)
		revision, err := CommitWebFuzzerWorkspace(context.Background(), db, WebFuzzerChange{Base: &base, Cache: cache})
		require.NoError(t, err)
		after, err := ReadWebFuzzerSnapshot(db, true)
		require.NoError(t, err)
		require.Equal(t, revision, after.Revision)
		require.JSONEq(t, wantSequence, after.Sequence)
	}

	// Tab order and step order are independent. A repeated tab can have
	// different settings at each step.
	commit(`[{"id":"g-group","groupId":"0"},{"id":"b","groupId":"g-group"},{"id":"a","groupId":"g-group"}]`, steps)
	commit(`[{"id":"g-group","groupId":"0"},{"id":"b","groupId":"0"},{"id":"a","groupId":"g-group"}]`,
		`[{"groupId":"g-group","cacheData":[
			{"id":"a1","pageId":"a","inheritVariables":true},
			{"id":"a2","pageId":"a","inheritVariables":false}
		]}]`)
	commit(`[{"id":"b","groupId":"0"},{"id":"a","groupId":"0"}]`, "[]")
}

func TestWebFuzzerSequenceRevision(t *testing.T) {
	db := fuzzerCacheTestDB(t)
	ctx := context.Background()
	snapshot := func() WebFuzzerSnapshot {
		s, err := ReadWebFuzzerSnapshot(db, true)
		require.NoError(t, err)
		return s
	}
	initial := snapshot()
	revision, err := SaveWebFuzzerSequence(ctx, db, nil, "[]", 0)
	require.NoError(t, err)
	require.Equal(t, initial.Revision, revision)
	const draft = `[{"groupId":"g-group","cacheData":[{"id":"s","name":"Draft"}]}]`
	revision, err = SaveWebFuzzerSequence(ctx, db, nil, draft, 0)
	require.NoError(t, err)
	saved := snapshot()
	require.Equal(t, revision, saved.Revision)
	require.NotEqual(t, initial.Revision, revision)
	require.Equal(t, "user", saved.ChangedBy)
	_, err = SaveWebFuzzerSequence(ctx, db, &initial, "[]", 0)
	require.ErrorAs(t, err, new(*WebFuzzerConflict))
	require.Equal(t, saved, snapshot())
	revision, err = SaveWebFuzzerSequence(ctx, db, &saved, "[]", 0)
	require.NoError(t, err)
	require.NotEqual(t, saved.Revision, revision)
	require.Equal(t, "mcp", snapshot().ChangedBy)
	require.Equal(t, initial.Cache, snapshot().Cache)
	_, err = CommitWebFuzzerWorkspace(ctx, db, WebFuzzerChange{Base: &saved, Cache: "[]"})
	require.ErrorAs(t, err, new(*WebFuzzerConflict))
}

func TestWebFuzzerExplicitProfileOverridesAdvanceRevision(t *testing.T) {
	const inherited = `[{"id":"tab","groupId":"0","pageParams":{"request":"draft"}}]`
	for _, field := range []string{`"disableUseConnPool":false`, `"noSystemProxy":false`, `"proxy":[]`, `"dnsServers":[]`, `"etcHosts":[]`} {
		t.Run(field, func(t *testing.T) {
			db := fuzzerCacheTestDB(t)
			require.NoError(t, SaveWebFuzzerLiveCache(db, inherited))
			before, err := ReadWebFuzzerSnapshot(db, false)
			require.NoError(t, err)
			explicit := strings.Replace(inherited, `"request":`, field+`,"request":`, 1)
			require.NoError(t, SaveWebFuzzerLiveCache(db, explicit))
			after, err := ReadWebFuzzerSnapshot(db, false)
			require.NoError(t, err)
			require.NotEqual(t, before.Revision, after.Revision)
			require.Equal(t, "user", after.ChangedBy)
			require.False(t, sameWorkspaceContent(explicit, inherited))
		})
	}
}
