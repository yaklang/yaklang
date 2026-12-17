package yakgrpc

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/mcp"
	rawmcp "github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/lowhttp"
	"github.com/yaklang/yaklang/common/yakgrpc/mitmv2"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestGRPCMUSTPASS_MCP_MITMV2_StreamControl(t *testing.T) {
	client := isolateMITMTestSideEffects(t)
	// Keep real gRPC transport and the isolated backend. MCP owns the MITM
	// stream itself; the test never sends MITMV2 control messages directly.
	server, err := mcp.NewMCPServer(mcp.WithEnableMITMToolSet(), mcp.WithGRPCClient(&Client{YakClient: client}))
	require.NoError(t, err)
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	call := func(name string, args map[string]any) {
		t.Helper()
		result, err := mcp.CallBuiltinTool(server, ctx, name, args)
		require.NoError(t, err)
		require.NotNil(t, result)
		require.False(t, result.IsError)
	}
	port := utils.GetRandomAvailableTCPPort()
	address := utils.HostPort("127.0.0.1", port)
	setFilter := func(data map[string]any) { call("set_mitm_filter", map[string]any{"filterData": data}) }
	setFilter(map[string]any{})
	call("start_mitm_v2", map[string]any{"host": "127.0.0.1", "port": port, "disableSystemProxy": true})
	require.NoError(t, utils.WaitConnect(address, 5))
	traffic := mitmSessionTraffic(t)
	checkTraffic := func(path string, want int) string {
		t.Helper()
		return traffic(port, path, want)
	}
	checkTraffic("/blocked", 1)
	setFilter(map[string]any{"excludeUri": []any{map[string]any{"matcherType": "word", "group": []string{"/blocked"}}}})
	checkTraffic("/blocked", 0)
	checkTraffic("/allowed", 1)
	setFilter(map[string]any{"excludeMIME": []any{map[string]any{"matcherType": "mime", "group": []string{"text/plain"}}}})
	checkTraffic("/allowed", 0)
	setFilter(map[string]any{})
	checkTraffic("/blocked", 1)
	setFilter(map[string]any{"filterBundledStaticJS": true})
	checkTraffic("/static/js/main.js", 0)
	setFilter(map[string]any{"filterBundledStaticJS": false})
	checkTraffic("/static/js/main.js", 1)

	// A second kind of command goes through the same session.
	call("set_current_rules", map[string]any{"rules": []any{map[string]any{
		"rule": "original-body", "result": "patched-body", "enableForResponse": true, "enableForBody": true,
	}}})
	require.Equal(t, "patched-body", checkTraffic("/allowed", 1))
	call("set_current_rules", map[string]any{"rules": []any{}})
	require.Equal(t, "original-body", checkTraffic("/allowed", 1))
}

func mitmSessionTraffic(t *testing.T) func(int, string, int) string {
	t.Helper()
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		if strings.HasSuffix(r.URL.Path, ".js") {
			w.Header().Set("Content-Type", "application/javascript")
		}
		fmt.Fprint(w, "original-body")
	}))
	t.Cleanup(target.Close)
	return func(port int, path string, want int) string {
		t.Helper()
		address := utils.HostPort("127.0.0.1", port)
		token := uuid.NewString()
		response, err := lowhttp.HTTPWithoutRedirect(
			lowhttp.WithPacketBytes([]byte(fmt.Sprintf("GET %s?token=%s HTTP/1.1\r\nHost: %s\r\n\r\n", path, token, strings.TrimPrefix(target.URL, "http://")))),
			lowhttp.WithProxy("http://"+address),
		)
		require.NoError(t, err)
		waitMITMFlowWrites(t)
		require.Equal(t, want, yakit.QuickSearchMITMHTTPFlowCount(token), "capture count for %s", path)
		return string(lowhttp.GetHTTPPacketBody(response.RawPacket))
	}
}

// The original gRPC client owns the first proxy throughout the test. MCP
// starts with no stream and shares only the current project with that client.
func TestGRPCMUSTPASS_MCP_MITMV2_YakitSession(t *testing.T) {
	client := isolateMITMTestSideEffects(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	server, err := mcp.NewMCPServer(mcp.WithEnableMITMToolSet(),
		mcp.WithGRPCClient(&Client{YakClient: client}),
		mcp.WithDatabaseProvider(nil, consts.GetGormProjectDatabase))
	require.NoError(t, err)
	defer server.Close()
	call := func(name string, args map[string]any) string {
		t.Helper()
		result, err := mcp.CallBuiltinTool(server, ctx, name, args)
		require.NoError(t, err)
		require.False(t, result.IsError)
		return result.Content[0].(rawmcp.TextContent).Text
	}
	list := func() []mitmv2.Info {
		t.Helper()
		var sessions []mitmv2.Info
		require.NoError(t, json.Unmarshal([]byte(call("list_mitm_sessions", nil)), &sessions))
		return sessions
	}
	require.Empty(t, list())
	call("set_mitm_filter", map[string]any{"filterData": map[string]any{}})
	call("set_current_rules", map[string]any{"rules": []any{}})
	traffic := mitmSessionTraffic(t)
	port := utils.GetRandomAvailableTCPPort()
	guiCtx, stopGUI := context.WithCancel(ctx)
	defer stopGUI()
	stream, err := client.MITMV2(guiCtx)
	require.NoError(t, err)
	require.NoError(t, stream.Send(&ypb.MITMV2Request{Host: "127.0.0.1", Port: uint32(port), DisableSystemProxy: true}))
	require.True(t, waitMITMV2Started(stream, 5*time.Second))
	sessions := list()
	require.Len(t, sessions, 1)
	guiID := sessions[0].ID
	require.NotEmpty(t, guiID)
	require.Equal(t, port, sessions[0].Port)

	nextEvent := func() *ypb.MITMV2Response {
		t.Helper()
		for {
			rsp, err := stream.Recv()
			require.NoError(t, err)
			if rsp.GetJustFilter() || rsp.GetJustContentReplacer() {
				return rsp
			}
		}
	}
	block := map[string]any{"filterData": map[string]any{"excludeUri": []any{map[string]any{"matcherType": "word", "group": []string{"/blocked"}}}}}
	traffic(port, "/blocked", 1)
	call("set_mitm_filter", block)
	// Success means the next request uses the new filter even before the
	// external gRPC client reads its asynchronous notification.
	traffic(port, "/blocked", 0)
	require.Equal(t, []string{"/blocked"}, nextEvent().GetFilterData().GetExcludeUri()[0].GetGroup())
	require.Contains(t, call("get_mitm_filter", nil), "/blocked")
	traffic(port, "/allowed", 1)

	// A command on the owning stream must remain usable and visible to MCP.
	require.NoError(t, stream.Send(&ypb.MITMV2Request{UpdateFilter: true, FilterData: &ypb.MITMFilterData{}}))
	require.Empty(t, nextEvent().GetFilterData().GetExcludeUri())
	require.NotContains(t, call("get_mitm_filter", nil), "/blocked")
	traffic(port, "/blocked", 1)

	secondPort := utils.GetRandomAvailableTCPPort()
	var started struct {
		ID string `json:"sessionId"`
	}
	require.NoError(t, json.Unmarshal([]byte(call("start_mitm_v2", map[string]any{
		"host": "127.0.0.1", "port": secondPort, "disableSystemProxy": true,
	})), &started))
	require.NotEmpty(t, started.ID)
	require.NotEqual(t, guiID, started.ID)
	require.Len(t, list(), 2)
	for _, name := range []string{"get_mitm_filter", "get_current_rules", "set_mitm_filter", "set_current_rules"} {
		_, err := mcp.CallBuiltinTool(server, ctx, name, nil)
		require.ErrorContains(t, err, "sessionId")
		require.ErrorContains(t, err, guiID)
		require.ErrorContains(t, err, started.ID)
	}
	block["sessionId"] = guiID
	call("set_mitm_filter", block)
	require.Equal(t, []string{"/blocked"}, nextEvent().GetFilterData().GetExcludeUri()[0].GetGroup())
	traffic(port, "/blocked", 0)
	traffic(secondPort, "/blocked", 1)
	gui := map[string]any{"sessionId": guiID}
	other := map[string]any{"sessionId": started.ID}
	require.Contains(t, call("get_mitm_filter", gui), "/blocked")
	require.NotContains(t, call("get_mitm_filter", other), "/blocked")

	call("set_current_rules", map[string]any{"sessionId": guiID, "rules": []any{map[string]any{
		"rule": "original-body", "result": "gui-body", "enableForResponse": true, "enableForBody": true,
	}}})
	require.Equal(t, "gui-body", nextEvent().GetReplacers()[0].GetResult())
	require.Contains(t, call("get_current_rules", gui), "gui-body")
	require.NotContains(t, call("get_current_rules", other), "gui-body")
	require.Equal(t, "gui-body", traffic(port, "/allowed", 1))
	require.Equal(t, "original-body", traffic(secondPort, "/allowed", 1))

	// Updates to a closed target must not fall back to the remaining proxy
	// or change the persisted defaults.
	stopGUI()
	project := consts.GetGormProjectDatabase().DB()
	require.Eventually(t, func() bool { return len(mitmv2.Sessions.List(project)) == 1 }, 3*time.Second, 10*time.Millisecond)
	require.Equal(t, started.ID, list()[0].ID)
	_, err = mcp.CallBuiltinTool(server, ctx, "set_mitm_filter", map[string]any{"sessionId": guiID, "filterData": map[string]any{}})
	require.ErrorContains(t, err, "not found")
	saved, err := client.GetMITMFilter(ctx, &ypb.Empty{})
	require.NoError(t, err)
	require.Equal(t, []string{"/blocked"}, saved.GetFilterData().GetExcludeUri()[0].GetGroup())
	require.NotContains(t, call("get_mitm_filter", nil), "/blocked")
	traffic(secondPort, "/blocked", 1)
	server.Close()
	require.Eventually(t, func() bool { return len(mitmv2.Sessions.List(project)) == 0 }, 3*time.Second, 10*time.Millisecond)
}
