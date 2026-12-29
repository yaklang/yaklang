package test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/ai/aid/aitool/buildinaitools"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/server"
	"github.com/yaklang/yaklang/common/schema"
	_ "github.com/yaklang/yaklang/common/yak"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

// Real session-bound Go tool, isolated profiles,
// SQLite persistence and HTTP MCP. No MCP or database functions are mocked.
func TestMCPYakTools(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	profile, manager, runtimeConfig, execute := newMCPToolTestSession(t, ctx)
	remote := server.NewMCPServer("tool-fixture", "1")
	var pngBytes bytes.Buffer
	require.NoError(t, png.Encode(&pngBytes, image.NewRGBA(image.Rect(0, 0, 9, 7))))
	encodedImage := base64.StdEncoding.EncodeToString(pngBytes.Bytes())
	remote.AddTool(mcp.NewTool("capture"), func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		result := mcp.NewToolResultImage("screen capture", encodedImage, "image/png")
		result.StructuredContent = json.RawMessage(`{"window_id":9007199254740993,"state_id":"screen-1","image_content_index":1}`)
		return result, nil
	})
	remote.AddTool(mcp.NewTool("inspect"), func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{Content: []any{mcp.NewTextContent("inspect result")}, StructuredContent: json.RawMessage(`{"state_id":"text-only"}`)}, nil
	})
	remote.AddTool(mcp.NewTool("echo", mcp.WithString("message", mcp.Required())), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return mcp.NewToolResultText(req.Params.Arguments["message"].(string)), nil
	})
	remote.AddTool(mcp.NewTool("failure"), func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return mcp.NewToolResultError("EXPECTED_REMOTE_FAILURE"), nil
	})
	const recoveryState = `{"state_id":"latest","image_content_index":1,"task":{"checkpoint":{"id":23}},"error":{"code":"PopupChanged","execution_state":"NotStarted"}}`
	remote.AddTool(mcp.NewTool("recover"), func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{
			IsError:           true,
			StructuredContent: json.RawMessage(recoveryState),
			Content: []any{
				mcp.NewTextContent("Popup closed"),
				mcp.NewImageContent(encodedImage, "image/png"),
				mcp.NewTextContent("resume_from 23"),
			},
		}, nil
	})
	entered := make(chan struct{}, 2)
	remote.AddTool(mcp.NewTool("slow"), func(ctx context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		entered <- struct{}{}
		<-ctx.Done()
		return nil, ctx.Err()
	})
	handler := server.NewStreamableHTTPServer(remote, "")
	mux := http.NewServeMux()
	handler.RegisterHandlers(mux)
	authHeader := "Bearer " + uuid.NewString()
	var initializations atomic.Int32
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != authHeader {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodPost && r.Header.Get("Mcp-Session-Id") == "" {
			initializations.Add(1)
		}
		mux.ServeHTTP(w, r)
	}))
	defer httpServer.Close()
	defer handler.Shutdown(context.Background())
	// A failed connection must not reserve the name or leave cached tools behind.
	require.NoError(t, yakit.UpsertMCPServerToolMetadata(profile, "fixture", "stale", "old", "[]"))
	_, err := execute("manage_mcp_server", map[string]any{"op": "add", "name": " fixture ", "type": "streamable_http", "endpoint": httpServer.URL + "/mcp?secret=private-endpoint"})
	require.ErrorContains(t, err, "connection or tool discovery failed")
	require.NotContains(t, err.Error(), "private-endpoint")
	_, err = yakit.GetMCPServerByName(profile, "fixture")
	require.Error(t, err)
	stale, err := yakit.GetMCPServerToolConfig(profile, "fixture", "stale")
	require.NoError(t, err)
	require.Zero(t, stale.ID)
	require.NoError(t, yakit.UpsertMCPServerToolConfig(profile, "fixture", "disabled_tool", false))
	remote.AddTool(mcp.NewTool("disabled_tool"), func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return mcp.NewToolResultText("disabled"), nil
	})
	invoke := func(name string, params map[string]any) string {
		t.Helper()
		out, err := execute(name, params)
		require.NoError(t, err)
		require.NotEmpty(t, out.Stdout)
		var compact bytes.Buffer
		require.NoError(t, json.Compact(&compact, []byte(out.Stdout)))
		return compact.String()
	}
	added := invoke("manage_mcp_server", map[string]any{"op": "add", "name": " fixture ", "type": "streamable_http", "endpoint": httpServer.URL + "/mcp", "headers": map[string]any{"Authorization": authHeader}})
	require.Contains(t, added, "mcp_fixture_echo")
	require.Contains(t, added, "description")
	require.Contains(t, added, "require_tool")
	require.NotContains(t, added, "disabled_tool")
	require.NotContains(t, added, authHeader)
	stored, err := yakit.GetMCPServerByName(profile, "fixture")
	require.NoError(t, err)
	require.Equal(t, authHeader, stored.Headers["Authorization"])
	disabled := invoke("manage_mcp_server", map[string]any{"op": "add", "name": "disabled", "type": "stdio", "endpoint": `python3 "/tmp/file with spaces.py"`, "env": map[string]any{"TOKEN": "SECRET_ENV_VALUE"}, "disabled": true})
	require.Contains(t, disabled, `"enable":false`)
	listed := invoke("manage_mcp_server", map[string]any{"op": "list", "limit": 1})
	var page map[string]any
	require.NoError(t, json.Unmarshal([]byte(listed), &page))
	require.Equal(t, float64(2), page["total"])
	require.True(t, page["has_more"].(bool))
	require.NotContains(t, listed, "SECRET_ENV_VALUE")
	require.NotContains(t, listed, "SECRET_HEADER_VALUE")
	require.Contains(t, invoke("manage_mcp_server", map[string]any{"op": "list", "offset": 1, "limit": 1}), `"has_more":false`)
	echo, err := manager.GetToolByName("mcp_fixture_echo")
	require.NoError(t, err)
	require.Contains(t, echo.InputSchema.Required, "message")
	message := "hello from real Yak tool\n引号\""
	for range 2 {
		called, err := execute(echo.Name, map[string]any{"message": message})
		require.NoError(t, err)
		require.Equal(t, message, called.Result)
	}
	require.EqualValues(t, 1, initializations.Load())
	inspected, err := execute("mcp_fixture_inspect", nil)
	require.NoError(t, err)
	require.JSONEq(t, `{"state_id":"text-only"}`, string(inspected.Result.(*mcp.CallToolResult).StructuredContent))
	capture, err := execute("mcp_fixture_capture", nil)
	require.NoError(t, err)
	require.Len(t, capture.Images, 1)
	require.NotContains(t, capture.Stdout, encodedImage)
	require.Equal(t, 9, capture.Images[0].Width)
	result := capture.Result.(*mcp.CallToolResult)
	require.Equal(t, `{"window_id":9007199254740993,"state_id":"screen-1","image_content_index":1}`, string(result.StructuredContent))
	require.Len(t, result.Content, 2)
	require.Equal(t, capture.Images[0].ID, result.Content[1].(map[string]any)["image_id"])
	require.Equal(t, 0, result.Content[1].(map[string]any)["image_index"])
	require.NotContains(t, result.Content[1], "data")
	_, err = execute("mcp_fixture_failure", nil)
	require.ErrorContains(t, err, "EXPECTED_REMOTE_FAILURE")
	invokeMCP := func(ctx context.Context, name string, params map[string]any) (*aitool.ToolResult, error) {
		tool, err := manager.GetToolByName("mcp_fixture_" + name)
		require.NoError(t, err)
		require.Same(t, echo.BridgeMCPClient, tool.BridgeMCPClient)
		return tool.InvokeWithParams(params, aitool.WithContext(ctx),
			aitool.WithRuntimeConfig(runtimeConfig), aitool.WithWaitForCallbackOnCancel(true))
	}
	recovered, err := invokeMCP(ctx, "recover", nil)
	require.ErrorContains(t, err, "Popup closed")
	require.False(t, recovered.Success)
	require.Len(t, recovered.Images, 1)
	data, err := recovered.Images[0].Bytes(ctx)
	require.NoError(t, err)
	require.Equal(t, pngBytes.Bytes(), data)
	execution := recovered.Data.(*aitool.ToolExecutionResult)
	failure := execution.Result.(*mcp.CallToolResult)
	require.True(t, failure.IsError)
	require.Equal(t, recoveryState, string(failure.StructuredContent))
	require.Equal(t, recovered.Images[0].ID, failure.Content[1].(map[string]any)["image_id"])
	require.Contains(t, recovered.String(), "resume_from 23")
	require.NotContains(t, execution.Stdout, encodedImage)
	require.NotContains(t, recovered.String(), encodedImage)

	deadline, stop := context.WithTimeout(ctx, 250*time.Millisecond)
	defer stop()
	timedOut, err := invokeMCP(deadline, "slow", nil)
	require.ErrorContains(t, err, context.DeadlineExceeded.Error())
	require.False(t, timedOut.Success)
	require.Nil(t, timedOut.Data)
	require.Empty(t, timedOut.Images)
	select {
	case <-entered:
	default:
		t.Fatal("timeout test did not reach the remote tool")
	}
	cancelCtx, cancelCall := context.WithTimeout(ctx, 3*time.Second)
	defer cancelCall()
	go func() {
		select {
		case <-entered:
			cancelCall()
		case <-cancelCtx.Done():
		}
	}()
	cancelled, err := invokeMCP(cancelCtx, "slow", nil)
	require.ErrorIs(t, err, context.Canceled)
	require.False(t, cancelled.Success)
	require.Nil(t, cancelled.Data)
	require.Empty(t, cancelled.Images)
	checked, err := invokeMCP(ctx, "inspect", nil)
	require.NoError(t, err)
	require.True(t, checked.Success)
	for _, params := range []map[string]any{
		{"op": "add", "name": "invalid", "type": "stdio", "endpoint": "demo", "disabled": true, "headers": []string{"invalid"}},
		{"op": "invalid"}, {"op": "delete"}, {"op": "add", "name": "missing-transport"},
		{"op": "list", "offset": -1}, {"op": "add", "name": "fixture", "type": "stdio", "endpoint": "different"},
	} {
		_, err := execute("manage_mcp_server", params)
		require.Error(t, err, "%v", params)
	}
	other := aitool.NewWithoutCallback("mcp_fixture_other_echo")
	manager.OverrideToolByName(other)
	require.NoError(t, yakit.UpsertMCPServerToolMetadata(profile, "fixture", "cached", "metadata", "[]"))
	require.Contains(t, invoke("manage_mcp_server", map[string]any{"op": "delete", "name": " fixture "}), `"deleted":true`)
	_, err = yakit.GetMCPServerByName(profile, "fixture")
	require.Error(t, err)
	var count int
	require.NoError(t, profile.Model(&schema.MCPServerToolConfig{}).Where("server_name = ?", "fixture").Count(&count).Error)
	require.Zero(t, count)
	_, err = manager.GetToolByName(echo.Name)
	require.Error(t, err)
	remaining, err := manager.GetToolByName(other.Name)
	require.NoError(t, err)
	require.Same(t, other, remaining)
}

func newMCPToolTestSession(t *testing.T, ctx context.Context) (*gorm.DB, *buildinaitools.AiToolManager, *aitool.ToolRuntimeConfig, func(string, map[string]any) (*aitool.ToolExecutionResult, error)) {
	t.Helper()
	profile, err := gorm.Open("sqlite3", filepath.Join(t.TempDir(), "profile.db"))
	require.NoError(t, err)
	t.Cleanup(func() { profile.Close() })
	require.NoError(t, profile.AutoMigrate(&schema.MCPServer{}, &schema.MCPServerToolConfig{}, &schema.MCPClientToolConfig{}).Error)
	manager := buildinaitools.NewToolManagerByToolGetter(func() []*aitool.Tool { return nil },
		buildinaitools.WithSearchToolEnabled(false), buildinaitools.WithForgeSearchToolEnabled(false))
	runtimeConfig := &aitool.ToolRuntimeConfig{ProfileDatabase: profile}
	buildinaitools.NewMCPServerSession(ctx, profile, manager, nil)
	return profile, manager, runtimeConfig, func(name string, params map[string]any) (*aitool.ToolExecutionResult, error) {
		tool, err := manager.GetToolByName(name)
		if err != nil {
			return nil, err
		}
		cfg := aitool.NewToolInvokeConfig()
		aitool.WithRuntimeConfig(runtimeConfig)(cfg)
		return tool.ExecuteToolWithCapture(ctx, params, cfg)
	}
}

// Keep a socket open for the lifetime of the child. EOF proves the process
// exited, even on platforms without a portable way to poll a PID.
func TestMCPHotStdioChild(t *testing.T) {
	addr := os.Getenv("YAK_MCP_HOT_STDIO_CHILD")
	if addr == "" {
		return
	}
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		os.Exit(1)
	}
	defer conn.Close()
	scanner := bufio.NewScanner(os.Stdin)
	name := "initial"
	for scanner.Scan() {
		var req struct {
			Method string
			ID     int
		}
		if json.Unmarshal(scanner.Bytes(), &req) != nil {
			os.Exit(2)
		}
		var result any
		switch req.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": mcp.LATEST_PROTOCOL_VERSION, "capabilities": map[string]any{"tools": map[string]bool{"listChanged": true}}, "serverInfo": mcp.Implementation{Name: "hot", Version: "1"}}
		case "tools/list":
			result = mcp.ListToolsResult{Tools: []*mcp.Tool{mcp.NewTool(name)}}
		case "tools/call":
			name = "refreshed"
			fmt.Println(`{"jsonrpc":"2.0","method":"notifications/tools/list_changed"}`)
			result = mcp.NewToolResultText("changed")
		default:
			continue
		}
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}
	if os.Getenv("YAK_MCP_IGNORE_EOF") == "cancel" {
		time.Sleep(15 * time.Second)
	}
	os.Exit(0)
}

func TestMCPHotStdioRefreshAndClose(t *testing.T) {
	exe, err := os.Executable()
	require.NoError(t, err)
	for _, mode := range []string{"delete", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			_, manager, _, execute := newMCPToolTestSession(t, ctx)
			listener, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
			require.NoError(t, err)
			defer listener.Close()
			_, err = execute("manage_mcp_server", map[string]any{"op": "add", "name": "hot", "type": "stdio",
				"endpoint": strconv.Quote(exe) + " -test.run=^TestMCPHotStdioChild$",
				"env":      map[string]any{"YAK_MCP_HOT_STDIO_CHILD": listener.Addr().String(), "YAK_MCP_IGNORE_EOF": mode}})
			require.NoError(t, err)
			require.NoError(t, listener.SetDeadline(time.Now().Add(3*time.Second)))
			conn, err := listener.Accept()
			require.NoError(t, err)
			defer conn.Close()
			_, err = execute("mcp_hot_initial", nil)
			require.NoError(t, err)
			require.Eventually(t, func() bool {
				tools, err := manager.GetEnableTools()
				return err == nil && len(tools) == 2 && tools[1].Name == "mcp_hot_refreshed"
			}, 5*time.Second, 10*time.Millisecond)
			if mode == "delete" {
				_, err = execute("manage_mcp_server", map[string]any{"op": "delete", "name": "hot"})
				require.NoError(t, err)
			} else {
				cancel()
			}
			require.NoError(t, conn.SetReadDeadline(time.Now().Add(5*time.Second)))
			_, err = conn.Read(make([]byte, 1))
			require.ErrorIs(t, err, io.EOF)
			require.Eventually(t, func() bool {
				tools, err := manager.GetEnableTools()
				return err == nil && len(tools) == 1 && tools[0].Name == "manage_mcp_server"
			}, 5*time.Second, 10*time.Millisecond)
		})
	}
}

func TestMCPManagementSessionGate(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, manager, _, _ := newMCPToolTestSession(t, ctx)
	bound, err := manager.GetToolByName("manage_mcp_server")
	require.NoError(t, err)
	var catalogue *aitool.Tool
	for _, tool := range buildinaitools.GetBasicBuildInTools() {
		if tool.Name == bound.Name {
			catalogue = tool
			break
		}
	}
	require.NotNil(t, catalogue)
	checkDenied := func(tool *aitool.Tool) {
		t.Helper()
		for _, op := range []string{"list", "add", "delete"} {
			var out bytes.Buffer
			_, err := tool.Callback(context.Background(), aitool.InvokeParams{"op": op}, nil, &out, io.Discard)
			require.ErrorContains(t, err, "MCP-enabled agent session", op)
			require.Empty(t, out.String())
		}
	}
	checkDenied(catalogue)
	manager.SetDisallowMCPServers(true)
	checkDenied(bound) // a reference obtained before policy changed
	manager.SetDisallowMCPServers(false)
	cancel()
	checkDenied(bound)
}

func TestMCPManagementRollbackPreservesReplacement(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	db, manager, _, _ := newMCPToolTestSession(t, ctx)
	tool, err := manager.GetToolByName("manage_mcp_server")
	require.NoError(t, err)
	var replaced atomic.Bool
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if replaced.CompareAndSwap(false, true) {
			// Another session deletes and re-creates the server during initialize.
			old, err := yakit.GetMCPServerByName(db, "shared")
			if assert.NoError(t, err) {
				assert.NoError(t, yakit.DeleteMCPServer(db, int64(old.ID)))
				replacement := &schema.MCPServer{Name: "shared", Type: "stdio", Command: "replacement"}
				assert.NoError(t, yakit.CreateMCPServer(db, replacement))
				assert.NotEqual(t, old.ID, replacement.ID)
				assert.NoError(t, yakit.UpsertMCPServerToolMetadata(db, "shared", "new", "metadata", "[]"))
			}
		}
		http.Error(w, "private-endpoint", http.StatusForbidden)
	}))
	defer remote.Close()
	_, err = tool.Callback(ctx, aitool.InvokeParams{"op": "add", "name": "shared", "type": "streamable_http", "endpoint": remote.URL + "/mcp?secret=private-endpoint"}, nil, io.Discard, io.Discard)
	require.ErrorContains(t, err, "connection or tool discovery failed")
	require.ErrorContains(t, err, "rollback failed")
	require.NotContains(t, err.Error(), "private-endpoint")
	var joined interface{ Unwrap() []error }
	require.True(t, errors.As(err, &joined))
	require.Len(t, joined.Unwrap(), 2)
	kept, err := yakit.GetMCPServerByName(db, "shared")
	require.NoError(t, err)
	require.Equal(t, "replacement", kept.Command)
	cached, err := yakit.GetMCPServerToolConfig(db, "shared", "new")
	require.NoError(t, err)
	require.NotZero(t, cached.ID)
}
