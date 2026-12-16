package mcp

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

func TestWebFuzzerSequenceMetadata(t *testing.T) {
	srv, ctx := newWebFuzzerToolTestServer(t)
	db := srv.getProjectDatabase()
	const tabs = `[{"id":"g-group","groupId":"0","verbose":"Review"},{"id":"a","groupId":"g-group"},{"id":"h-group","groupId":"0","verbose":"Other"},{"id":"b","groupId":"h-group"}]`
	require.NoError(t, yakit.SaveWebFuzzerLiveCache(db, tabs))
	const draft = `[{"groupId":"g-group","extra":7,"cacheData":[{"id":"first","pageId":"a","name":"Original","opaque":{"x":1}},{"id":"again","pageId":"a","name":"Second","other":true}]},{"groupId":"h-group","cacheData":[{"id":"first","pageId":"b","name":"Other"}]}]`
	snapshot := func() yakit.WebFuzzerSnapshot {
		t.Helper()
		current, err := yakit.ReadWebFuzzerSnapshot(db, true)
		require.NoError(t, err)
		return current
	}
	read := func(name string, args map[string]any) map[string]any {
		t.Helper()
		return invokeWebFuzzerTool(t, ctx, srv, name, args)
	}
	group := map[string]any{"groupId": "g-group"}
	const list = "list_web_fuzzer_sequences"
	const get = "get_web_fuzzer_sequence"
	const rename = "rename_web_fuzzer_sequence_step"
	const clear = "clear_web_fuzzer_sequence"
	require.Empty(t, read(list, nil)["items"])
	empty := read(get, group)
	require.Equal(t, []any{}, empty["steps"])
	require.Equal(t, "empty", empty["structureStatus"])
	rev, err := yakit.SaveWebFuzzerSequence(ctx, db, nil, draft, 0)
	require.NoError(t, err)
	before := snapshot()
	page := read(list, map[string]any{"offset": 1, "limit": 1})
	require.EqualValues(t, 2, page["total"])
	require.Equal(t, rev, page["workspaceRevision"])
	require.Equal(t, []any{map[string]any{"groupId": "h-group", "groupName": "Other", "stepCount": float64(1), "draftCount": float64(0),
		"structureStatus": "bound", "invalidStepIdCount": float64(0), "unresolvedTabCount": float64(0)}}, page["items"])
	require.NotContains(t, page, "nextOffset")
	details := read(get, map[string]any{"groupId": "g-group", "offset": 1, "limit": 1})
	require.EqualValues(t, 2, details["stepCount"])
	require.Equal(t, []any{map[string]any{"tabId": "a", "stepId": "again", "name": "Second"}}, details["steps"])
	for _, tc := range []struct {
		name string
		args map[string]any
	}{
		{list, map[string]any{"limit": 0}},
		{get, map[string]any{"groupId": "a"}},
		{get, map[string]any{"groupId": "missing-group"}},
		{get, map[string]any{"groupId": "g-group", "offset": -1}},
		{rename, map[string]any{"groupId": "g-group", "stepId": "missing", "name": "New"}},
		{rename, map[string]any{"groupId": "g-group", "stepId": "first", "name": "   "}},
		{rename, map[string]any{"groupId": "g-group", "stepId": "first", "name": "1234567890123456789😀"}},
		{rename, map[string]any{"groupId": "g-group", "stepId": "first", "name": "New", "unexpected": true}},
		{clear, group},
		{clear, map[string]any{"groupId": "g-group", "confirm": false}},
	} {
		_, err := InvokeBuiltinTool(ctx, srv, tc.name, tc.args)
		require.Error(t, err, "%s %v", tc.name, tc.args)
	}
	require.Equal(t, before, snapshot())
	result := read(rename, map[string]any{"groupId": "g-group", "stepId": "again", "name": "复核", "expectedRevision": rev})
	require.Equal(t, true, result["persisted"])
	require.Equal(t, "not_attached", result["uiSync"])
	after := snapshot()
	require.Equal(t, before.Cache, after.Cache)
	require.NotEqual(t, rev, after.Revision)
	require.Equal(t, after.Revision, result["workspaceRevision"])
	require.JSONEq(t, `[{"groupId":"g-group","extra":7,"cacheData":[{"id":"first","pageId":"a","name":"Original","opaque":{"x":1}},{"id":"again","pageId":"a","name":"复核","other":true}]},{"groupId":"h-group","cacheData":[{"id":"first","pageId":"b","name":"Other"}]}]`, after.Sequence)
	stale, err := InvokeBuiltinTool(ctx, srv, clear, map[string]any{"groupId": "g-group", "confirm": true, "expectedRevision": rev})
	require.NoError(t, err)
	require.True(t, stale.IsError)
	require.Equal(t, "WORKSPACE_CHANGED", decodeWebFuzzerToolResult(t, stale)["code"])
	require.Equal(t, after, snapshot())
	read(clear, map[string]any{"groupId": "g-group", "confirm": true, "expectedRevision": after.Revision})
	require.Equal(t, []any{}, read(get, group)["steps"])
	require.EqualValues(t, 1, read(list, nil)["total"])
	require.Equal(t, before.Cache, snapshot().Cache)
	require.JSONEq(t, `[{"groupId":"h-group","cacheData":[{"id":"first","pageId":"b","name":"Other"}]}]`, snapshot().Sequence)
}

func TestWebFuzzerSequenceReviewPages(t *testing.T) {
	srv, ctx := newWebFuzzerToolTestServer(t)
	db := srv.getProjectDatabase()
	require.NoError(t, yakit.SaveWebFuzzerLiveCache(db, `[
		{"id":"g-group","groupId":"0","verbose":"Review"},
		{"id":"a","groupId":"g-group","verbose":"Current","pageParams":{
			"request":"GET / HTTP/1.1\r\n\r\nprivate-request","params":[{"Key":"","Value":""},{"Key":"private-key","Value":"private-value"}],
			"proxy":["private-proxy"],"hotPatchCode":"private-code",
			"extractors":[{"Name":"private-rule"}],"matchers":[{},{}]}},
		{"id":"h-group","groupId":"0"},
		{"id":"b","groupId":"h-group","verbose":"Other tab"}
	]`))
	rev, err := yakit.SaveWebFuzzerSequence(ctx, db, nil, `[
		{"groupId":"g-group","cacheData":[
			{"id":"one","name":"First","pageId":"a","pageName":"Outdated"},
			{"id":"two","name":"Again","pageId":"a"},
			{"id":"three","name":"Note","pageId":"","draft":true},
			{"id":"four","name":"Moved","pageId":"b"}]},
		{"groupId":"h-group","cacheData":[{"id":"other","pageId":"b"}]}
	]`, 0)
	require.NoError(t, err)
	list := invokeWebFuzzerTool(t, ctx, srv, "list_web_fuzzer_sequences", map[string]any{"limit": 1})
	require.EqualValues(t, 1, list["nextOffset"])
	require.EqualValues(t, 1, list["items"].([]any)[0].(map[string]any)["draftCount"])
	get := func(offset int) map[string]any {
		return invokeWebFuzzerTool(t, ctx, srv, "get_web_fuzzer_sequence", map[string]any{
			"groupId": "g-group", "limit": 2, "offset": offset,
		})
	}
	first := get(0)
	require.Equal(t, rev, first["workspaceRevision"])
	require.EqualValues(t, 4, first["stepCount"])
	require.Equal(t, "invalid", first["structureStatus"], "cross-group reference on the second page")
	require.EqualValues(t, 1, first["unresolvedTabCount"])
	require.Equal(t, first["structureStatus"], list["items"].([]any)[0].(map[string]any)["structureStatus"])
	require.EqualValues(t, 1, first["draftCount"], "count drafts on later pages too")
	require.EqualValues(t, 2, first["nextOffset"])
	steps := first["steps"].([]any)
	require.Len(t, steps, 2)
	for i, id := range []string{"one", "two"} {
		step := steps[i].(map[string]any)
		require.Equal(t, id, step["stepId"])
		require.Equal(t, "a", step["tabId"])
		require.NotContains(t, step, "tabName")
		require.NotContains(t, step, "ruleCounts")
	}
	tabs := first["tabsById"].(map[string]any)
	require.Len(t, tabs, 1)
	tab := tabs["a"].(map[string]any)
	require.Equal(t, "Current", tab["tabName"])
	single := invokeWebFuzzerTool(t, ctx, srv, "get_web_fuzzer_tab", map[string]any{"tabId": "a", "includeRequest": false})["node"].(map[string]any)
	require.Equal(t, tab["ruleCounts"], single["ruleCounts"])
	require.NotContains(t, single, "request")
	for _, summary := range []map[string]any{tab, single} {
		require.EqualValues(t, 1, summary["proxyCount"])
		require.Equal(t, true, summary["hasHotPatchCode"])
		require.NotContains(t, summary, "hotPatchCode")
		require.NotContains(t, summary, "proxy")
	}
	require.Equal(t, map[string]any{"params": float64(1), "extractors": float64(1), "matchers": float64(2)}, tab["ruleCounts"])
	encoded, err := json.Marshal([]any{first, single})
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "private-")
	last := get(2)
	require.Equal(t, rev, last["workspaceRevision"])
	require.NotContains(t, last, "nextOffset")
	require.Equal(t, []any{
		map[string]any{"stepId": "three", "name": "Note", "tabId": "", "draft": true},
		map[string]any{"stepId": "four", "name": "Moved", "tabId": "b"},
	}, last["steps"])
	require.Equal(t, map[string]any{"b": map[string]any{"unresolvedTab": true}}, last["tabsById"])
}

func TestWebFuzzerSequenceStructureInvalidIDs(t *testing.T) {
	rows, err := savedSequences(`[{"groupId":"g","cacheData":[
		{"id":"x","pageId":"","draft":true},{"id":"x","pageId":"","draft":true},
		{"id":"","pageId":"","draft":true},{"id":"y","pageId":"","draft":true}
	]}]`)
	require.NoError(t, err)
	summary := (&webFuzzerState{}).sequenceSummary(rows[0], "Review")
	require.Equal(t, "invalid", summary["structureStatus"])
	require.Equal(t, 3, summary["invalidStepIdCount"])
	require.Equal(t, 4, summary["draftCount"])
	require.Equal(t, 0, summary["unresolvedTabCount"])
}

func TestWebFuzzerSequenceAmbiguousIDs(t *testing.T) {
	for _, raw := range []string{"broken", "null", `[{}]`, `[{"groupId":"g","cacheData":null}]`, `[{"groupId":"g","cacheData":[]},{"groupId":"g","cacheData":[]}]`} {
		_, err := savedSequences(raw)
		require.Error(t, err)
	}
	seqs, err := savedSequences(`[{"groupId":"g","cacheData":[{"id":"a","name":"First"},{"id":"a","name":"Second"}]}]`)
	require.NoError(t, err)
	require.ErrorContains(t, seqs[0].rename("a", "New"), "ambiguous")
	require.Equal(t, "First", sequenceString(seqs[0].steps[0], "name"))
}

func TestWebFuzzerSequenceDrafts(t *testing.T) {
	srv, ctx := newWebFuzzerToolTestServer(t)
	db := srv.getProjectDatabase()
	require.NoError(t, yakit.SaveWebFuzzerLiveCache(db, `[{"id":"g-group","groupId":"0"},{"id":"a","groupId":"g-group"}]`))
	read := func() yakit.WebFuzzerSnapshot {
		current, err := yakit.ReadWebFuzzerSnapshot(db, true)
		require.NoError(t, err)
		return current
	}
	call := func(name string, args map[string]any) map[string]any {
		args["groupId"] = "g-group"
		return invokeWebFuzzerTool(t, ctx, srv, name, args)
	}
	const draft = "edit_web_fuzzer_sequence_draft"
	const remove = "remove_web_fuzzer_sequence_step"
	const get = "get_web_fuzzer_sequence"
	before := read()
	first := call(draft, map[string]any{"action": "add", "name": "First"})
	second := call(draft, map[string]any{"action": "add", "name": "Second", "expectedRevision": first["workspaceRevision"]})
	a, b := first["stepId"], second["stepId"]
	require.Equal(t, "draft", call(get, map[string]any{})["structureStatus"])
	require.NotEmpty(t, a)
	require.NotEqual(t, a, b)
	require.Equal(t, before.Cache, read().Cache)
	stable := read()
	for _, tc := range []struct {
		tool string
		args map[string]any
	}{
		{draft, map[string]any{"name": "Missing action"}},
		{draft, map[string]any{"action": "other"}},
		{draft, map[string]any{"action": "add", "name": "Bad", "tabId": "a"}},
		{draft, map[string]any{"action": "add", "name": "Bad", "stepId": a}},
		{draft, map[string]any{"action": "add", "name": "  "}},
		{draft, map[string]any{"action": "add", "name": "No anchor", "beforeStepId": "missing"}},
		{draft, map[string]any{"action": "move", "stepId": a, "name": "Bad"}},
		{draft, map[string]any{"action": "move", "stepId": a, "beforeStepId": "missing"}},
		{draft, map[string]any{"action": "move"}},
		{remove, map[string]any{"stepId": a}},
	} {
		tc.args["groupId"] = "g-group"
		_, err := InvokeBuiltinTool(ctx, srv, tc.tool, tc.args)
		require.Error(t, err)
		require.Equal(t, stable, read())
	}
	moved := call(draft, map[string]any{"action": "move", "stepId": b, "beforeStepId": a})
	require.EqualValues(t, 2, moved["stepCount"])
	require.Equal(t, []any{
		map[string]any{"stepId": b, "name": "Second", "draft": true, "tabId": "", "inheritCookies": false, "inheritVariables": false},
		map[string]any{"stepId": a, "name": "First", "draft": true, "tabId": "", "inheritCookies": false, "inheritVariables": false},
	}, call(get, map[string]any{})["steps"])
	require.Equal(t, moved["workspaceRevision"], call(draft, map[string]any{"action": "move", "stepId": b, "beforeStepId": a})["workspaceRevision"])
	inserted := call(draft, map[string]any{"action": "add", "name": "Middle", "beforeStepId": a})
	rows := call(get, map[string]any{})["steps"].([]any)
	require.Len(t, rows, 3)
	require.Equal(t, inserted["stepId"], rows[1].(map[string]any)["stepId"])
	require.EqualValues(t, 2, call(remove, map[string]any{"stepId": inserted["stepId"], "confirm": true})["stepCount"])
	require.EqualValues(t, 1, call(remove, map[string]any{"stepId": a, "confirm": true})["stepCount"])
	require.EqualValues(t, 0, call(remove, map[string]any{"stepId": b, "confirm": true})["stepCount"])
	require.JSONEq(t, "[]", read().Sequence)
	require.Equal(t, before.Cache, read().Cache)
}
