package mcp

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestWebFuzzerResponseDetails(t *testing.T) {
	srv, ctx := newWebFuzzerToolTestServer(t, WithMode(ModeHeadless))
	db := srv.getProjectDatabase()
	task := &schema.WebFuzzerTask{Ok: true}
	require.NoError(t, db.Create(task).Error)
	raw, err := json.Marshal(&ypb.FuzzerResponse{Ok: true, StatusCode: 200, ResponseRaw: []byte{'a', 0xff, 'b'}, RequestRaw: []byte("request"), ExtractedResults: []*ypb.KVPair{{Key: "token", Value: "value"}}, MatchedByMatcher: true, MatcherMarkFail: true, HitColor: "red"})
	require.NoError(t, err)
	stored := &schema.WebFuzzerResponse{WebFuzzerTaskId: int(task.ID), Content: string(raw)}
	require.NoError(t, db.Create(stored).Error)
	t.Cleanup(func() { db.Delete(stored); db.Delete(task) })
	call := func(args map[string]any) map[string]any {
		args["taskId"], args["responseId"] = task.ID, stored.ID
		return invokeWebFuzzerTool(t, ctx, srv, "get_web_fuzzer_response", args)
	}
	first := call(map[string]any{"limitBytes": 2})
	require.Equal(t, "base64", first["encoding"])
	data, err := base64.StdEncoding.DecodeString(first["data"].(string))
	require.NoError(t, err)
	require.Equal(t, []byte{'a', 0xff}, data)
	require.EqualValues(t, 2, first["nextOffset"])
	require.Equal(t, true, first["matcherMarkFail"])
	require.Equal(t, "value", first["extractedResults"].([]any)[0].(map[string]any)["Value"])
	last := call(map[string]any{"offset": first["nextOffset"], "limitBytes": 2})
	require.Equal(t, "b", last["data"])
	require.NotContains(t, last, "nextOffset")
	require.Equal(t, "request", call(map[string]any{"packet": "request"})["data"])
	require.NotContains(t, call(map[string]any{"packet": "none"}), "data")
	for _, args := range []map[string]any{
		{"taskId": task.ID + 1, "responseId": stored.ID}, {"taskId": task.ID, "responseId": stored.ID, "offset": 99},
		{"taskId": task.ID, "responseId": stored.ID, "offset": -1}, {"taskId": task.ID, "responseId": stored.ID, "limitBytes": 0},
	} {
		_, err := InvokeBuiltinTool(ctx, srv, "get_web_fuzzer_response", args)
		require.Error(t, err)
	}
}

func TestWebFuzzerSpilledResponsePages(t *testing.T) {
	dir := t.TempDir()
	header, body := filepath.Join(dir, "header"), filepath.Join(dir, "body")
	require.NoError(t, os.WriteFile(header, []byte("head"), 0600))
	require.NoError(t, os.WriteFile(body, []byte("body"), 0600))
	rsp := &ypb.FuzzerResponse{IsTooLargeResponse: true, TooLargeResponseHeaderFile: header, TooLargeResponseBodyFile: body}
	page, total, err := webFuzzerPacketPage(rsp, "response", 2, 4)
	require.NoError(t, err)
	require.EqualValues(t, 8, total)
	require.Equal(t, "adbo", string(page))
	page, _, err = webFuzzerPacketPage(rsp, "response", 6, 4)
	require.NoError(t, err)
	require.Equal(t, "dy", string(page))
	require.NoError(t, os.Remove(body))
	_, _, err = webFuzzerPacketPage(rsp, "response", 0, 4)
	require.Error(t, err)
}
