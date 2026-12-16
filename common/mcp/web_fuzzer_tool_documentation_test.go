package mcp

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	mcpserver "github.com/yaklang/yaklang/common/mcp/mcp-go/server"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

const webFuzzerGuideURI = "yaklang://docs/toolsets/web_fuzzer.md"

// A duplicate name silently replaces an earlier binding in ToolSet.Tools.
// Check the neutral entry, both handlers and the guide for each isolated tool.
func TestWebFuzzerCatalogBindings(t *testing.T) {
	set := globalToolSets[webFuzzerToolSetName]
	seen := make(map[string]bool)
	for _, spec := range webFuzzerCatalog {
		require.False(t, seen[spec.name], "duplicate tool %s", spec.name)
		seen[spec.name] = true
		base := set.Tools[spec.name]
		require.NotNil(t, base, spec.name)
		require.NotNil(t, base.handler, spec.name)
		for _, mode := range []ServerMode{ModeInteractive, ModeHeadless} {
			binding := base.byMode[mode]
			require.NotNil(t, binding, "%s in %s", spec.name, mode)
			require.NotNil(t, binding.handler, "%s in %s", spec.name, mode)
			require.Equal(t, spec.name, binding.tool.Name)
			require.NotSame(t, base.tool, binding.tool)
			only := set.guide.render(mode, map[string]bool{spec.name: true})
			require.Contains(t, only, spec.name)
			if spec.kind == webFuzzerSequenceRead || spec.kind == webFuzzerSequenceEdit {
				require.NotEmpty(t, spec.intent, spec.name)
				require.Contains(t, only, spec.name+" — "+spec.intent)
			}
			for _, other := range webFuzzerCatalog {
				if other.name != spec.name {
					require.NotContains(t, only, other.name, "guide for %s mentions a disabled tool", spec.name)
				}
			}
		}
		require.NotSame(t, base.byMode[ModeInteractive].tool, base.byMode[ModeHeadless].tool)
	}
	require.Len(t, set.Tools, len(seen))
}

// Inspect the actual tools/list response: external clients never see Go comments
// or the separate UI i18n descriptions. Examples must pass the advertised schema.
func TestWebFuzzerDocumentationOnMCPWire(t *testing.T) {
	for _, mode := range []ServerMode{ModeHeadless, ModeInteractive} {
		t.Run(string(mode), func(t *testing.T) { checkWebFuzzerWireMode(t, mode) })
	}
}

func checkWebFuzzerWireMode(t *testing.T, mode ServerMode) {
	srv, err := NewMCPServer(WithEnableAllToolSets(), WithMode(mode))
	require.NoError(t, err)
	testServer := mcpserver.NewTestServer(srv.server)
	defer testServer.Close()
	sse, endpoint := openMcpSSESession(t, testServer.URL)
	defer sse.Body.Close()
	initialized := postMcpJSONRequest(t, endpoint, map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "initialize",
		"params": map[string]any{"protocolVersion": "2024-11-05", "clientInfo": map[string]any{"name": "web-fuzzer-docs", "version": "1"}},
	})
	require.Equal(t, http.StatusAccepted, initialized.StatusCode)
	var initReply struct{ Result mcp.InitializeResult }
	require.NoError(t, json.NewDecoder(initialized.Body).Decode(&initReply))
	initialized.Body.Close()
	require.NotNil(t, initReply.Result.Capabilities.Resources)
	require.Contains(t, initReply.Result.Instructions, "resources/list")
	require.Contains(t, initReply.Result.Instructions, "resources/read")
	require.NotContains(t, initReply.Result.Instructions, "Web Fuzzer")
	require.NotContains(t, initReply.Result.Instructions, "web_fuzzer")
	guide := readWebFuzzerGuideOnWire(t, endpoint)
	for _, term := range []string{"Web Fuzzer (" + string(mode) + ")", "Standalone HTTP", "http_fuzzer", "Saved workspace", "get_web_fuzzer_workspace", "execute_web_fuzzer_tab", "query_web_fuzzer_execution_result", "taskId", "without bodies"} {
		require.Contains(t, guide, term)
	}
	require.Contains(t, guide, "stepId")
	for _, term := range []string{
		"Web Fuzzer Sequence", "independent of tab order", "same tabId", "tab owns",
		"structureStatus", "action=add", "action=move", "beforeStepId", "nextAfterResponseId", "afterResponseId",
		"nextOffset", "Omitted steps are deleted", "completed_with_skips", "separate evidence",
	} {
		require.Contains(t, guide, term)
	}
	if mode == ModeInteractive {
		require.Contains(t, guide, "WORKSPACE_CHANGED")
		require.NotContains(t, guide, "unavailable")
	} else {
		require.Contains(t, guide, "unavailable in headless mode")
		require.NotContains(t, guide, "visibly activates")
	}
	listed := postMcpJSONRequest(t, endpoint, map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/list", "params": map[string]any{}})
	defer listed.Body.Close()
	require.Equal(t, http.StatusAccepted, listed.StatusCode)
	raw, err := io.ReadAll(listed.Body)
	require.NoError(t, err)
	var response struct {
		Result struct {
			Tools []struct {
				Name, Description string
				InputSchema       map[string]any
			}
		}
		Error any
	}
	require.NoError(t, json.Unmarshal(raw, &response))
	require.Nil(t, response.Error)
	seen := map[string]bool{}
	for _, tool := range response.Result.Tools {
		examples, relevant := webFuzzerToolExamples[tool.Name]
		if !relevant {
			require.NotContains(t, tool.Description, "Interactive mode. ")
			require.NotContains(t, tool.Description, "Headless mode. ")
			continue
		}
		seen[tool.Name] = true
		t.Run(tool.Name, func(t *testing.T) {
			require.NotEmpty(t, examples)
			require.Contains(t, guide, tool.Name)
			checkWebFuzzerModeContract(t, mode, tool.Name, tool.Description, tool.InputSchema)
			checkWebFuzzerSequenceGuide(t, tool.Name, tool.Description)
			checkWebFuzzerParameterDocs(t, tool.Name, tool.InputSchema)
			require.True(t, strings.HasPrefix(tool.Description, map[ServerMode]string{ModeInteractive: "Interactive mode.", ModeHeadless: "Headless mode."}[mode]))
			properties := tool.InputSchema["properties"].(map[string]any)
			_, write := properties["expectedRevision"]
			if mode == ModeHeadless && tool.Name == "focus_web_fuzzer_sequence" {
				require.Contains(t, tool.Description, "Unavailable")
				require.NotContains(t, tool.Description, "Examples")
				return
			}
			if write {
				if mode == ModeInteractive {
					require.Contains(t, tool.InputSchema["required"], "expectedRevision")
					if tool.Name != "focus_web_fuzzer_sequence" {
						require.Contains(t, tool.Description, "changedBy=user")
					}
				} else {
					require.NotContains(t, tool.InputSchema["required"], "expectedRevision")
					if !strings.HasPrefix(tool.Name, "execute_") {
						require.Contains(t, tool.Description, "not_attached")
					}
				}
			}
			compiler := jsonschema.NewCompiler()
			require.NoError(t, compiler.AddResource("tool.json", tool.InputSchema))
			compiled, err := compiler.Compile("tool.json")
			require.NoError(t, err)
			for _, example := range examples {
				var args map[string]any
				require.NoError(t, json.Unmarshal([]byte(example.Arguments), &args), example.Purpose)
				published := example.Arguments
				if mode == ModeInteractive && write {
					published = strings.Replace(published, "{", `{"expectedRevision":"<workspaceRevision>",`, 1)
					args["expectedRevision"] = "<workspaceRevision>"
				}
				require.NoError(t, compiled.Validate(args), example.Purpose)
				require.Contains(t, tool.Description, published, "example must reach the external client")
			}
		})
	}
	for name := range webFuzzerToolExamples {
		require.True(t, seen[name], "documented tool missing from tools/list: %s", name)
	}
	for name := range globalToolSets[webFuzzerToolSetName].Tools {
		require.NotEmpty(t, webFuzzerToolExamples[name], "tool has no public example: %s", name)
	}
}

func readWebFuzzerGuideOnWire(t *testing.T, endpoint string) string {
	t.Helper()
	list := postMcpJSONRequest(t, endpoint, map[string]any{
		"jsonrpc": "2.0", "id": 3, "method": "resources/list", "params": map[string]any{},
	})
	defer list.Body.Close()
	require.Equal(t, http.StatusAccepted, list.StatusCode)
	var listed struct{ Result mcp.ListResourcesResult }
	require.NoError(t, json.NewDecoder(list.Body).Decode(&listed))
	var guide *mcp.Resource
	for _, resource := range listed.Result.Resources {
		if resource.URI == webFuzzerGuideURI {
			guide = resource
		}
	}
	require.NotNil(t, guide)
	require.Equal(t, "text/markdown", guide.MIMEType)
	require.NotEmpty(t, guide.Description)
	require.NotContains(t, guide.Description, "stepId")
	read := postMcpJSONRequest(t, endpoint, map[string]any{
		"jsonrpc": "2.0", "id": 4, "method": "resources/read", "params": map[string]any{"uri": guide.URI},
	})
	defer read.Body.Close()
	require.Equal(t, http.StatusAccepted, read.StatusCode)
	var reply struct {
		Result struct{ Contents []mcp.TextResourceContents }
	}
	require.NoError(t, json.NewDecoder(read.Body).Decode(&reply))
	require.Len(t, reply.Result.Contents, 1)
	doc := reply.Result.Contents[0]
	require.Equal(t, guide.URI, doc.URI)
	require.Equal(t, guide.MIMEType, doc.MIMEType)
	require.True(t, strings.HasPrefix(doc.Text, "# Web Fuzzer"))
	return doc.Text
}

// Some clients send only tools/list to the model. Keep the main distinctions
// in each relevant description even when the resource is never read.
func checkWebFuzzerSequenceGuide(t *testing.T, name, description string) {
	t.Helper()
	var terms []string
	switch name {
	case "get_web_fuzzer_workspace", "list_web_fuzzer_tabs":
		terms = []string{"ruleCounts", "Missing counts mean unknown", "does not confirm variable extraction"}
	case "create_web_fuzzer_tabs", "create_web_fuzzer_group", "update_web_fuzzer_tab":
		terms = []string{"updates accept params, extractors and matchers"}
	case "edit_web_fuzzer_sequence_draft":
		terms = []string{"unbound", "empty", "saved draft"}
	case "list_web_fuzzer_sequences":
		terms = []string{"structureStatus", "draftCount", "nextOffset", "stepCount"}
	case "get_web_fuzzer_sequence":
		terms = []string{"structureStatus", "unresolvedTabCount", "invalidStepIdCount", "nextOffset", "draftCount", "unresolvedTab", "ruleCounts", "tabsById", "tabName", "stepId"}
	case "set_web_fuzzer_sequence":
		terms = []string{"entire Sequence", "deleted", "partial page", "unbound drafts", "stepId", "inheritVariables controls inheritance only", "updates accept params, extractors and matchers"}
	case "get_web_fuzzer_tab":
		terms = []string{"includeExtractors=true"}
	case "execute_web_fuzzer_sequence":
		terms = []string{"stepId", "multiple taskIds", "even when ok=true", "matcher hit"}
	case "query_web_fuzzer_execution_result":
		terms = []string{"nextAfterResponseId", "extracted values and matcher results are omitted"}
	}
	for _, term := range terms {
		require.Contains(t, description, term)
	}
}

// Keep the expected public contract independent of the registration helpers.
// A missing argument must fail the test even if the description also disappears.
func checkWebFuzzerModeContract(t *testing.T, mode ServerMode, name, description string, schema map[string]any) {
	t.Helper()
	properties := schema["properties"].(map[string]any)
	_, revision := properties["expectedRevision"]
	flag, focus := properties["openFlag"].(map[string]any)
	var wantWrite, wantFocus, defaultFocus bool
	switch name {
	case "http_fuzzer":
		require.Contains(t, description, "No tab or editor")
	case "query_web_fuzzer_execution_result", "get_web_fuzzer_response":
		require.Contains(t, description, "No editor")
		require.Contains(t, description, "active tab unchanged")
	case "execute_web_fuzzer_tab":
		if mode == ModeHeadless {
			require.Contains(t, description, "Runs in the engine")
			require.NotContains(t, description, "UI task may continue")
		} else {
			require.Contains(t, description, "WORKSPACE_EDITOR_UNAVAILABLE")
			require.Contains(t, description, "live editor settings")
			require.Contains(t, description, "UI task may continue")
			require.NotContains(t, schema["required"], "expectedRevision")
			require.NotContains(t, description, "Timeout cancels the engine stream")
		}
	case "execute_web_fuzzer_sequence":
		require.Contains(t, description, "Sequence execution")
		for _, term := range []string{"status", "reason", "completed_with_skips", "failed", "not_executed", "incomplete"} {
			require.Contains(t, description, term)
		}
	case "focus_web_fuzzer_sequence":
		if mode == ModeHeadless {
			require.Contains(t, description, "INTERACTIVE_MODE_REQUIRED")
			require.Contains(t, description, "No request is sent")
		} else {
			require.Contains(t, description, "WORKSPACE_EDITOR_UNAVAILABLE")
			require.Contains(t, description, "SEQUENCE_FOCUS_FAILED")
			require.NotContains(t, description, "INTERACTIVE_MODE_REQUIRED")
		}
	case "get_web_fuzzer_workspace", "get_web_fuzzer_tab", "get_web_fuzzer_group",
		"list_web_fuzzer_tabs", "list_web_fuzzer_groups", "list_web_fuzzer_sequences", "get_web_fuzzer_sequence":
		require.Contains(t, description, "saved project snapshot")
		require.Contains(t, description, "workspaceRevision")
	case "create_web_fuzzer_tabs", "create_web_fuzzer_group":
		wantWrite, wantFocus, defaultFocus = true, true, mode == ModeInteractive
	case "update_web_fuzzer_tab", "update_web_fuzzer_group", "set_web_fuzzer_group_tabs",
		"move_web_fuzzer_tabs", "delete_web_fuzzer_group":
		wantWrite, wantFocus = true, true
	case "close_web_fuzzer_tabs", "rename_web_fuzzer_sequence_step", "clear_web_fuzzer_sequence",
		"edit_web_fuzzer_sequence_draft", "remove_web_fuzzer_sequence_step", "set_web_fuzzer_sequence":
		wantWrite = true
		require.Contains(t, description, "No focus request")
	default:
		t.Fatalf("missing mode contract for %s", name)
	}
	if name == "execute_web_fuzzer_sequence" || name == "execute_web_fuzzer_tab" {
		require.Contains(t, description, "projectChanged=true")
	}
	require.Equal(t, wantWrite || (mode == ModeInteractive && name == "focus_web_fuzzer_sequence") || name == "execute_web_fuzzer_sequence" || (mode == ModeHeadless && name == "execute_web_fuzzer_tab"), revision)
	require.Equal(t, wantFocus, focus)
	if name == "execute_web_fuzzer_sequence" || (name == "execute_web_fuzzer_tab" && mode == ModeHeadless) {
		require.Contains(t, description, "WORKSPACE_SYNC_FAILED")
		require.Contains(t, description, "does not request focus")
		require.Contains(t, description, "Timeout cancels the engine stream")
	}
	if wantWrite {
		for _, term := range []string{"persisted", "uiSync", "WORKSPACE_CHANGED", "WORKSPACE_EDITOR_UNAVAILABLE", "No HTTP request"} {
			require.Contains(t, description, term)
		}
		if mode == ModeHeadless {
			require.Contains(t, description, "shared editor")
			require.Contains(t, description, "never request focus")
		}
	}
	if wantFocus {
		require.Equal(t, defaultFocus, flag["default"])
		require.Contains(t, description, flag["description"].(string))
		if mode == ModeHeadless {
			require.Contains(t, description, "openFlag is ignored")
		} else {
			require.Contains(t, description, "True requests focus")
		}
	}
}

func TestWebFuzzerGuideRespectsEnabledTools(t *testing.T) {
	guide := func(opts ...McpServerOption) string {
		t.Helper()
		srv, err := NewMCPServer(opts...)
		require.NoError(t, err)
		msg := []byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","clientInfo":{"name":"test","version":"1"}}}`)
		ctx := context.Background()
		reply := srv.server.HandleMessage(ctx, msg).(mcp.JSONRPCResponse)
		hint := reply.Result.(mcp.InitializeResult).Instructions
		list := srv.server.HandleMessage(ctx, []byte(`{"jsonrpc":"2.0","id":2,"method":"resources/list"}`)).(mcp.JSONRPCResponse)
		found := false
		for _, resource := range list.Result.(mcp.ListResourcesResult).Resources {
			if resource.URI == webFuzzerGuideURI {
				found = true
			}
		}
		read := srv.server.HandleMessage(ctx, []byte(`{"jsonrpc":"2.0","id":3,"method":"resources/read","params":{"uri":"`+webFuzzerGuideURI+`"}}`))
		if !found {
			require.IsType(t, mcp.JSONRPCError{}, read, "guessing the URI must not bypass tool selection")
			require.Empty(t, hint)
			return ""
		}
		require.Contains(t, hint, "resources/read")
		contents := read.(mcp.JSONRPCResponse).Result.(mcp.ReadResourceResult).Contents
		require.Len(t, contents, 1)
		return contents[0].(mcp.TextResourceContents).Text
	}
	require.Empty(t, guide(WithEnableToolSet("codec")))
	require.Empty(t, guide(WithEnableDefaultToolSets(), WithDisableToolSet("web_fuzzer")))
	metadata := guide(WithEnableTool("get_web_fuzzer_sequence"))
	require.Contains(t, metadata, "ruleCounts")
	require.NotContains(t, metadata, "updates accept params, extractors and matchers")
	tabEdit := guide(WithEnableTool("update_web_fuzzer_tab"))
	require.Contains(t, tabEdit, "updates accept params, extractors and matchers")
	require.NotContains(t, tabEdit, "ruleCounts")
	require.Contains(t, metadata, "stepId")
	require.Contains(t, metadata, "get_web_fuzzer_sequence")
	require.NotContains(t, metadata, "expectedRevision")
	require.NotContains(t, metadata, "clear_web_fuzzer_sequence")
	require.NotContains(t, metadata, "Omitted steps are deleted")
	require.Contains(t, metadata, "nextOffset")
	require.Contains(t, metadata, "Restart pagination")
	for _, mode := range []ServerMode{ModeInteractive, ModeHeadless} {
		edit := guide(WithMode(mode), WithEnableTool("rename_web_fuzzer_sequence_step"))
		require.Contains(t, edit, "rename_web_fuzzer_sequence_step")
		require.Contains(t, edit, "expectedRevision")
		require.Contains(t, edit, "WORKSPACE_CHANGED")
		require.NotContains(t, edit, "get_web_fuzzer_workspace")
		require.NotContains(t, edit, "create_web_fuzzer_group")
		// A client can enable a single executor without requesting workspace tools.
		// Its resource must still explain the revision and UI contract.
		sequence := guide(WithMode(mode), WithEnableTool("execute_web_fuzzer_sequence"))
		require.NotContains(t, sequence, "execute_web_fuzzer_tab")
		require.Contains(t, sequence, "WORKSPACE_CHANGED")
		tab := guide(WithMode(mode), WithEnableTool("execute_web_fuzzer_tab"))
		require.NotContains(t, tab, "execute_web_fuzzer_sequence")
		if mode == ModeInteractive {
			require.Contains(t, sequence, "expectedRevision are required")
			require.Contains(t, tab, "accepts no expectedRevision")
			require.NotContains(t, tab, "WORKSPACE_CHANGED")
		} else {
			for _, instructions := range []string{tab, sequence} {
				require.Contains(t, instructions, "required with a shared editor")
				require.Contains(t, instructions, "does not request focus")
			}
		}
	}
	require.NotContains(t, metadata, "http_fuzzer")
	require.NotContains(t, metadata, "execute_web_fuzzer_tab")
	standalone := guide(WithEnableTool("http_fuzzer"))
	require.Contains(t, standalone, "Standalone HTTP")
	require.NotContains(t, standalone, "Saved workspace")
	history := guide(WithEnableTool("query_web_fuzzer_execution_result"))
	require.Contains(t, history, "query_web_fuzzer_execution_result")
	require.NotContains(t, history, "http_fuzzer")
	require.NotContains(t, history, "execute_web_fuzzer_tab")
	require.NotContains(t, history, "get_web_fuzzer_workspace")
	filtered := guide(WithEnableToolSet("web_fuzzer"), WithDisableTool("http_fuzzer"), WithDisableTool("execute_web_fuzzer_tab"))
	require.NotContains(t, filtered, "http_fuzzer")
	require.NotContains(t, filtered, "execute_web_fuzzer_tab")
	require.Contains(t, filtered, "get_web_fuzzer_workspace")
	// A different implementation under the same name must not inherit this guide.
	require.Empty(t, guide(WithEnableTool("http_fuzzer"), func(cfg *MCPServerConfig) error {
		cfg.extraAITools["http_fuzzer"] = &ToolWithHandler{tool: mcp.NewTool("http_fuzzer"), handler: handleWebFuzzerEditorRequired}
		return nil
	}))
}

func checkWebFuzzerParameterDocs(t *testing.T, path string, definition map[string]any) {
	t.Helper()
	if properties, ok := definition["properties"].(map[string]any); ok {
		for name, raw := range properties {
			property := raw.(map[string]any)
			description, _ := property["description"].(string)
			require.NotEmpty(t, strings.TrimSpace(description), "undocumented argument: %s.%s", path, name)
			checkWebFuzzerParameterDocs(t, path+"."+name, property)
		}
	}
	if items, ok := definition["items"].(map[string]any); ok {
		checkWebFuzzerParameterDocs(t, path+"[]", items)
	}
}

// Replay the published JSON, substituting only the example task ID. Creation
// and management never send HTTP. Execution is covered by the duplex task test.
func TestWebFuzzerDocumentationExamplesRun(t *testing.T) {
	for name, examples := range webFuzzerToolExamples {
		if name == "execute_web_fuzzer_sequence" || name == "execute_web_fuzzer_tab" || name == "http_fuzzer" || name == "focus_web_fuzzer_sequence" {
			continue
		}
		for _, example := range examples {
			t.Run(name+"/"+example.Purpose, func(t *testing.T) {
				srv, ctx := newWebFuzzerToolTestServer(t)
				invokeWebFuzzerTool(t, ctx, srv, "create_web_fuzzer_group", map[string]any{
					"groupId": "login-group", "groupName": "Login flow", "openFlag": false,
					"initialTabs": []any{
						map[string]any{"tabId": "tab-login", "tabName": "01 Login", "request": "GET /login HTTP/1.1\r\nHost: example.test\r\n\r\n", "isHttps": false},
						map[string]any{"tabId": "tab-profile", "tabName": "02 Profile", "request": "GET /profile HTTP/1.1\r\nHost: example.test\r\n\r\n", "isHttps": false},
					},
				})
				invokeWebFuzzerTool(t, ctx, srv, "create_web_fuzzer_tabs", map[string]any{
					"openFlag": false,
					"tabs":     []any{map[string]any{"tabId": "tab-status", "tabName": "Status", "request": "GET /status HTTP/1.1\r\nHost: example.test\r\n\r\n", "isHttps": false}},
				})
				var args map[string]any
				require.NoError(t, json.Unmarshal([]byte(example.Arguments), &args))
				if strings.Contains(name, "_sequence") && args["action"] != "add" {
					_, err := yakit.SaveWebFuzzerSequence(ctx, srv.getProjectDatabase(), nil, `[{"groupId":"login-group","cacheData":[{"id":"step-1","pageId":"tab-login","name":"Draft"},{"id":"draft-2","pageId":"","name":"Notes","draft":true}]}]`, 0)
					require.NoError(t, err)
				}
				if name == "query_web_fuzzer_execution_result" || name == "get_web_fuzzer_response" {
					db := srv.getProjectDatabase()
					require.NotNil(t, db)
					task := &schema.WebFuzzerTask{Ok: true, Reason: "normal exit"}
					require.NoError(t, db.Create(task).Error)
					t.Cleanup(func() { _ = db.Delete(task).Error })
					args["taskId"] = task.ID
					if name == "get_web_fuzzer_response" {
						row := &schema.WebFuzzerResponse{WebFuzzerTaskId: int(task.ID), Content: `{"Ok":true}`}
						require.NoError(t, db.Create(row).Error)
						t.Cleanup(func() { db.Delete(row) })
						args["responseId"] = row.ID
					}

				}
				result := invokeWebFuzzerTool(t, ctx, srv, name, args)
				if name == "create_web_fuzzer_tabs" || name == "create_web_fuzzer_group" {
					require.NotEmpty(t, result["tabIds"])
					require.Equal(t, true, result["persisted"])
					require.Equal(t, "not_attached", result["uiSync"])
				} else if name == "get_web_fuzzer_tab" || name == "get_web_fuzzer_group" {
					require.NotEmpty(t, result["node"])
				} else if name == "list_web_fuzzer_tabs" || name == "list_web_fuzzer_groups" {
					require.NotEmpty(t, result["items"])
					require.Contains(t, result, "total")
				} else if name == "get_web_fuzzer_workspace" {
					require.NotEmpty(t, result["nodes"])
				} else if name == "set_web_fuzzer_sequence" {
					saved := invokeWebFuzzerTool(t, ctx, srv, "get_web_fuzzer_sequence", map[string]any{"groupId": "login-group"})
					require.Equal(t, result["workspaceRevision"], saved["workspaceRevision"])
					require.EqualValues(t, 0, saved["draftCount"])
					steps := saved["steps"].([]any)
					require.Len(t, steps, 2)
					for i, id := range []string{"step-1", "draft-2"} {
						require.Equal(t, id, steps[i].(map[string]any)["stepId"])
					}
				}
			})
		}
	}
}
