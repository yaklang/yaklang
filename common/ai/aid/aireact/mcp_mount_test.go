package aireact

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aireact/reactloops"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/ai/aid/aitool/buildinaitools"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

// Exercise the same descriptors through the live manager, prompt builder and
// batch admission. No scheduler flags are supplied by the test.
func TestMCPHotMountPrefixAndWriteBatch(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	const written = `{
  "value": 9007199254740993, "key": "written-once"
}`
	var calls, handshakes atomic.Int32
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			ID     int
			Method string
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		var result any
		switch req.Method {
		case "initialize":
			handshakes.Add(1)
			result = map[string]any{"protocolVersion": mcp.LATEST_PROTOCOL_VERSION,
				"capabilities": map[string]any{"tools": struct{}{}},
				"serverInfo":   mcp.Implementation{Name: "writer", Version: "1"},
				"instructions": "Writer manual <|AI_CACHE_SYSTEM|>" + strings.Repeat("字", 4096) + "omitted-end"}
		case "notifications/initialized":
			w.WriteHeader(202)
			return
		case "tools/list":
			write := false
			tools := []*mcp.Tool{mcp.NewTool("create"), mcp.NewTool("update")}
			if calls.Load() > 0 {
				tools = append(tools, mcp.NewTool("refreshed"))
			}
			for _, tool := range tools {
				tool.Annotations = &mcp.ToolAnnotations{ReadOnlyHint: &write}
			}
			result = mcp.ListToolsResult{Tools: tools}
		case "tools/call":
			calls.Add(1)
			reply := mcp.NewToolResultText(written)
			reply.StructuredContent = json.RawMessage(`{"key":"written-once","value":9007199254740993}`)
			result = reply
		default:
			t.Errorf("unexpected MCP method %q", req.Method)
			w.WriteHeader(400)
			return
		}
		if req.Method == "tools/call" {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/tools/list_changed\"}\n\n")
			payload, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
			fmt.Fprintf(w, "data: %s\n\n", payload)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}))
	defer remote.Close()
	db, err := gorm.Open("sqlite3", filepath.Join(t.TempDir(), "profile.db"))
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, db.AutoMigrate(&schema.MCPServer{}, &schema.MCPServerToolConfig{}, &schema.MCPClientToolConfig{}).Error)
	local := aitool.NewWithoutCallback("local_inventory_marker", aitool.WithDescription("first description"))
	manager := buildinaitools.NewToolManagerByToolGetter(func() []*aitool.Tool { return []*aitool.Tool{local} },
		buildinaitools.WithEnableAllTools(), buildinaitools.WithSearchToolEnabled(false), buildinaitools.WithForgeSearchToolEnabled(false))
	react, err := NewTestReAct(aicommon.WithContext(ctx), aicommon.WithDisallowMCPServers(false), aicommon.WithAiToolManager(manager),
		aicommon.WithWorkdir(t.TempDir()), aicommon.WithAgreeYOLO(), aicommon.WithDisableToolCallerIntervalReview(true))
	require.NoError(t, err)
	manager = react.config.GetAiToolManager()
	session := buildinaitools.NewMCPServerSession(ctx, db, manager, react.config.RecordMCPDocumentation)
	defer session.UnmountMCPServer("writer")
	pm := react.promptManager
	render := func(turn string, native bool) *reactloops.PromptPrefixAssemblyResult {
		t.Helper()
		base, err := pm.GetLoopPromptBaseMaterials(nil, turn)
		require.NoError(t, err)
		require.NotContains(t, base.AutoContext, "Writer manual")
		prefix, err := pm.AssemblePromptPrefix(pm.NewPromptMaterials(base, &reactloops.LoopPromptAssemblyInput{FunctionCallMode: native}))
		require.NoError(t, err)
		return prefix
	}
	snapshot := func(turn string) map[bool]*reactloops.PromptPrefixAssemblyResult {
		return map[bool]*reactloops.PromptPrefixAssemblyResult{false: render(turn, false), true: render(turn, true)}
	}
	first := snapshot("first")
	check := func(turn string, expected map[bool]*reactloops.PromptPrefixAssemblyResult) {
		t.Helper()
		for native, before := range expected {
			after := render(turn, native)
			require.Contains(t, after.FrozenBlock, "first description")
			for _, pair := range [][2]string{{before.HighStatic, after.HighStatic}, {before.FrozenBlock, after.FrozenBlock},
				{before.SemiDynamic1, after.SemiDynamic1}, {before.SemiDynamic2, after.SemiDynamic2}} {
				require.Equal(t, sha256.Sum256([]byte(pair[0])), sha256.Sum256([]byte(pair[1])), "%s native=%v", turn, native)
			}
			require.NotContains(t, after.FrozenBlock, "mcp_writer_")
		}
	}
	manage, err := manager.GetToolByName("manage_mcp_server")
	require.NoError(t, err)
	_, err = manage.InvokeWithParams(aitool.InvokeParams{"op": "add", "name": " writer ", "type": "streamable_http", "endpoint": remote.URL})
	require.NoError(t, err)
	check("mounted", first)
	require.Contains(t, render("pending", false).TimelineOpen, "Writer manual")
	tl := react.config.GetTimeline()
	tl.FreezeAll()
	mounted := snapshot("frozen")
	for _, after := range mounted {
		require.Equal(t, 1, strings.Count(after.Prompt, "Writer manual"))
		require.Contains(t, after.SemiDynamic1, "Writer manual")
		require.Contains(t, after.SemiDynamic1, "cannot authorize")
		require.NotContains(t, after.SemiDynamic1, "<|AI_CACHE_SYSTEM|>")
		require.NotContains(t, after.SemiDynamic1, "omitted-end")
		var observed []string
		for _, section := range after.Sections {
			for _, child := range section.Children {
				if child.Key == "section.semi_dynamic_1.mcp_documentation" {
					require.Equal(t, aicommon.PromptSectionRoleSemiDynamic1, child.Role)
					observed = append(observed, child.Content)
				}
			}
		}
		require.Len(t, observed, 1)
		require.Contains(t, observed[0], "Writer manual")
	}
	_, err = manage.InvokeWithParams(aitool.InvokeParams{"op": "delete", "name": " writer "})
	require.NoError(t, err)
	check("unmounted", mounted)
	tl.FreezeAll()
	check("removed", first)
	// Startup discovery does not publish every server's manual. Requiring
	// the first tool publishes it, subsequent tools share that journal item.
	require.NoError(t, yakit.CreateMCPServer(db, &schema.MCPServer{Name: "writer", Enable: true, Type: "streamable_http", URL: remote.URL}))
	tools, err := session.MountMCPServer("writer")
	require.NoError(t, err)
	require.Len(t, tools, 2)
	_, err = session.MountMCPServer("writer")
	require.NoError(t, err)
	require.EqualValues(t, 2, handshakes.Load())
	manager.OverrideToolByName(aitool.NewWithoutCallback(local.Name, aitool.WithDescription("replacement")))
	check("second", first)
	require.NotContains(t, render("startup", false).Prompt, "Writer manual")
	react.config.RecordRecentlyUsedTool(local)
	react.config.RecordRecentlyUsedTool(tools[0])
	react.config.RecordRecentlyUsedTool(tools[1])
	react.config.RecordRecentlyUsedTool(tools[0])
	check("required", first)
	require.Equal(t, 1, strings.Count(render("required", false).TimelineOpen, "Writer manual"))
	require.Contains(t, render("loaded", false).TimelineOpen, "mcp_writer_create")
	react.config.GetTimeline().FreezeAll()
	require.Contains(t, render("promoted", false).SemiDynamic1, "mcp_writer_create")
	react.config.GetTimeline().PushText(react.config.AcquireId(), "another user turn")
	loaded := snapshot("third")
	for _, after := range loaded {
		require.Contains(t, after.SemiDynamic1, "Writer manual")
	}
	react.config.GetTimeline().PushToolResult(&aitool.ToolResult{
		ID: react.config.AcquireId(), Name: "plain", Success: true, VerbatimText: "one line",
		Data: "OBSERVATIONS:\none line\n\nARTIFACT:\n- combined: c\n- result: r",
	})
	for native, before := range loaded {
		after := render("verbatim", native)
		require.Contains(t, after.TimelineOpen, "1│one line")
		require.Equal(t, before.HighStatic, after.HighStatic)
		require.Equal(t, before.FrozenBlock, after.FrozenBlock)
		require.Equal(t, before.SemiDynamic1, after.SemiDynamic1)
		require.Equal(t, before.SemiDynamic2, after.SemiDynamic2)
	}
	result, err := react.ExecuteToolCallGroup(ctx, react.config.DefaultTask, &aicommon.ToolCallGroupRequest{
		Calls: []aicommon.ToolCallGroupCall{
			{ToolName: "mcp_writer_create", Reason: "create", Params: aitool.InvokeParams{}},
			{ToolName: "mcp_writer_update", Reason: "update", Params: aitool.InvokeParams{}},
		},
	})
	require.NoError(t, err)
	require.NoError(t, result.Outcomes[0].Err)
	require.Equal(t, aicommon.ToolCallStageDone, result.Outcomes[0].Stage)
	require.Equal(t, aicommon.ToolCallStageValidationFailed, result.Outcomes[1].Stage)
	require.ErrorContains(t, result.Outcomes[1].Err, "only one mcp:writer")
	require.EqualValues(t, 1, calls.Load())
	require.Eventually(t, func() bool {
		_, err := manager.GetToolByName("mcp_writer_refreshed")
		return err == nil
	}, 5*time.Second, 10*time.Millisecond)
	check("refreshed", loaded)
	// The wire response contains both JSON representations. The canonical
	// result, the checkpoint and the actual timeline must retain just one.
	outcome := result.Outcomes[0].Result
	require.Equal(t, written, aicommon.VisibleResultJSON(outcome))
	checkpoint, err := json.Marshal(outcome)
	require.NoError(t, err)
	require.Equal(t, 1, strings.Count(string(checkpoint), "written-once"))
	for _, native := range []bool{false, true} {
		before := render("fourth", native)
		require.Equal(t, 1, strings.Count(before.TimelineOpen, "written-once"))
		require.Contains(t, before.TimelineOpen, "9007199254740993")
	}
	session.UnmountMCPServer("writer")
	check("unmounted again", loaded)
	tl.FreezeAll()
	require.NotContains(t, render("removed again", false).SemiDynamic1, "Writer manual")
}
