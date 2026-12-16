package yakgrpc

import (
	"context"
	"io"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aitool/buildinaitools"
	"github.com/yaklang/yaklang/common/browser"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/mcp"
	mcpclient "github.com/yaklang/yaklang/common/mcp/mcp-go/client"
	mcpmodel "github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	rawmcp "github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

var tierTestNameSanitizer = regexp.MustCompile(`[^a-z0-9_]+`)

func sanitizeTierTestName(name string) string {
	name = strings.ToLower(name)
	name = strings.ReplaceAll(name, "/", "_")
	return tierTestNameSanitizer.ReplaceAllString(name, "_")
}

func syncBridgeToolsForTierTest(t *testing.T, srvName string) {
	t.Helper()
	grpcSrv, err := NewServer()
	require.NoError(t, err)
	_, err = grpcSrv.GetMCPToolList(context.Background(), &ypb.GetMCPToolListRequest{
		Source:     schema.MCPClientToolSourceBridge,
		ServerName: srvName,
		ForceSync:  true,
		Pagination: &ypb.Paging{Page: 1, Limit: 50},
	})
	require.NoError(t, err)
}

func seedBridgeMCPServerForTierTest(t *testing.T, remoteToolName string) (srvName, bridgeCanonical string, cleanup func()) {
	t.Helper()
	remoteTool := mcpmodel.NewTool(remoteToolName, mcpmodel.WithDescription(remoteToolName+" description"))
	serverURL, closeServer := newStreamableMCPServer(t, remoteTool)
	srvName = sanitizeTierTestName(t.Name())
	if len(srvName) > 48 {
		srvName = srvName[:48]
	}
	bridgeCanonical = buildBridgeToolName(srvName, remoteToolName)
	cleanupServer := seedMCPServer(t, srvName, serverURL)
	cleanup = func() {
		cleanupServer()
		closeServer()
		cleanupClientToolConfigs(bridgeCanonical)
	}
	return srvName, bridgeCanonical, cleanup
}

func mustSetMCPToolEnabled(t *testing.T, toolName string, enable bool) {
	t.Helper()
	grpcSrv, err := NewServer()
	require.NoError(t, err)
	resp, err := grpcSrv.SetMCPToolEnabled(context.Background(), &ypb.SetMCPToolEnabledRequest{
		ToolName: toolName,
		Enable:   enable,
	})
	require.NoError(t, err)
	require.True(t, resp.GetOk(), "SetMCPToolEnabled(%q, %v) failed: %s", toolName, enable, resp.GetReason())
}

func ensureMCPToolConfigExists(t *testing.T, toolName, source, serverName string) {
	t.Helper()
	db := consts.GetGormProfileDatabase()
	_, err := yakit.GetOrCreateMCPClientToolConfig(db, toolName, source, serverName, "")
	require.NoError(t, err)
}

// withOnlyEnabledMCPServer disables every other MCP server row in the profile DB
// so bridge sync/start tests only dial the in-process mock server.
func withOnlyEnabledMCPServer(t *testing.T, keepServerName string, fn func()) {
	t.Helper()
	db := consts.GetGormProfileDatabase()
	var servers []*schema.MCPServer
	require.NoError(t, db.Find(&servers).Error)

	previous := make(map[uint]bool, len(servers))
	for _, srv := range servers {
		previous[srv.ID] = srv.Enable
		wantEnable := srv.Name == keepServerName
		if srv.Enable != wantEnable {
			require.NoError(t, db.Model(&schema.MCPServer{}).Where("id = ?", srv.ID).UpdateColumn("enable", wantEnable).Error)
		}
	}

	t.Cleanup(func() {
		for id, enable := range previous {
			_ = db.Model(&schema.MCPServer{}).Where("id = ?", id).UpdateColumn("enable", enable).Error
		}
	})
	fn()
}

// startMCPListToolNames boots StartMcpServer with the given tier flags and returns
// the tool names exposed by the running MCP server.
func startMCPListToolNames(t *testing.T, req *ypb.StartMcpServerRequest) []string {
	t.Helper()

	client, err := NewLocalClient()
	require.NoError(t, err)
	return startMCPListToolNamesWithClient(t, client, req)
}

func startMCPListToolNamesWithClient(t *testing.T, client ypb.YakClient, req *ypb.StartMcpServerRequest) []string {
	t.Helper()
	tools := startMCPListToolsWithClient(t, client, req)
	names := make([]string, 0, len(tools))
	for _, tool := range tools {
		names = append(names, tool.Name)
	}
	return names
}

func startMCPListToolsWithClient(t *testing.T, client ypb.YakClient, req *ypb.StartMcpServerRequest) []*rawmcp.Tool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	stream, err := client.StartMcpServer(ctx, req)
	require.NoError(t, err)

	var serverURL string
	for {
		resp, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			if serverURL != "" && strings.Contains(err.Error(), "context canceled") {
				break
			}
			require.NoError(t, err)
		}
		if resp.GetServerUrl() != "" {
			serverURL = resp.GetServerUrl()
		}
		if resp.GetStatus() == "running" {
			break
		}
	}
	require.NotEmpty(t, serverURL)

	mcpClient, err := mcpclient.NewSSEMCPClient(serverURL)
	require.NoError(t, err)
	defer mcpClient.Close()

	clientCtx, clientCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer clientCancel()

	require.NoError(t, mcpClient.Start(clientCtx))

	initReq := rawmcp.InitializeRequest{}
	initReq.Params.ProtocolVersion = rawmcp.LATEST_PROTOCOL_VERSION
	initReq.Params.ClientInfo = rawmcp.Implementation{Name: "tier-test-client", Version: "1.0.0"}
	_, err = mcpClient.Initialize(clientCtx, initReq)
	require.NoError(t, err)

	toolsResult, err := mcpClient.ListTools(clientCtx, rawmcp.ListToolsRequest{})
	if err != nil {
		// Some MCP clients return this when the server exposes zero tools.
		if strings.Contains(strings.ToLower(err.Error()), "tools not supported") {
			return nil
		}
		require.NoError(t, err)
	}

	// Tear down the streaming StartMcpServer call so bridge MCP clients release
	// their outbound connections before httptest mock servers are closed.
	cancel()
	time.Sleep(200 * time.Millisecond)
	return toolsResult.Tools
}

func TestGRPC_StartMcpServer_InteractiveBeforeEditorConnects(t *testing.T) {
	client, err := NewLocalClient()
	require.NoError(t, err)
	require.False(t, yakit.WebFuzzerEditorConnected())
	tools := startMCPListToolsWithClient(t, client, &ypb.StartMcpServerRequest{
		Host: "127.0.0.1", Tool: []string{"web_fuzzer"},
	})
	for _, tool := range tools {
		if tool.Name == "focus_web_fuzzer_sequence" {
			require.True(t, strings.HasPrefix(tool.Description, "Interactive mode."), tool.Description)
			require.Contains(t, tool.InputSchema.Required, "expectedRevision")
			return
		}
	}
	t.Fatal("missing focus_web_fuzzer_sequence")
}

func containsTool(names []string, target string) bool {
	for _, name := range names {
		if name == target {
			return true
		}
	}
	return false
}

func TestGRPC_StartMcpServer_TierRawOnly_NoTools(t *testing.T) {
	names := startMCPListToolNames(t, &ypb.StartMcpServerRequest{
		Host:                    "127.0.0.1",
		Port:                    0,
		EnableAll:               false,
		DisableTool:             append([]string{}, mcp.DefaultMCPToolSets...),
		EnableAIToolFramework:   false,
		EnableBridgeExternalMCP: false,
	})
	assert.Empty(t, names, "raw MCP server should not expose tools when all tiers are disabled")
}

func TestGRPC_StartMcpServer_TierDefaultCoreOnly(t *testing.T) {
	names := startMCPListToolNames(t, &ypb.StartMcpServerRequest{
		Host:                  "127.0.0.1",
		Port:                  0,
		EnableAll:             false,
		EnableAIToolFramework: false,
	})

	assert.True(t, containsTool(names, "port_scan"), "default core sets should expose port_scan")
	assert.True(t, containsTool(names, "require_dnslog_domain"), "default core sets should expose reverse_platform")
	assert.False(t, containsTool(names, "hybrid_scan"), "non-default sets should stay hidden")
}

func TestGRPC_StartMcpServer_ExplicitOptionalToolSetOverridesTierDisable(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	grpcSrv, err := NewServer()
	require.NoError(t, err)
	ctx := context.Background()

	_, err = grpcSrv.GetMCPToolList(ctx, &ypb.GetMCPToolListRequest{
		Source:     schema.MCPClientToolSourceBuiltin,
		Pagination: &ypb.Paging{Page: 1, Limit: 200},
	})
	require.NoError(t, err)

	cfg, err := yakit.GetMCPClientToolConfigByName(consts.GetGormProfileDatabase(), "create_project_database")
	require.NoError(t, err)
	require.False(t, cfg.Enable, "optional project_database tools should be tier-disabled in DB")

	names := startMCPListToolNames(t, &ypb.StartMcpServerRequest{
		Host:                  "127.0.0.1",
		Port:                  0,
		Tool:                  []string{"project_database"},
		EnableAll:             false,
		EnableAIToolFramework: false,
	})

	assert.True(t, containsTool(names, "create_project_database"), "explicit optional set should expose tier-disabled tools")
	assert.True(t, containsTool(names, "list_project_databases"))
}

func TestGRPC_StartMcpServer_TierLegacyOnly(t *testing.T) {
	names := startMCPListToolNames(t, &ypb.StartMcpServerRequest{
		Host:                  "127.0.0.1",
		Port:                  0,
		EnableAll:             true,
		EnableAIToolFramework: false,
	})

	assert.True(t, containsTool(names, "port_scan"), "legacy tier should expose port_scan")
	assert.False(t, containsTool(names, "now"), "aitool-only builtin should not appear without EnableAIToolFramework")
}

func TestGRPC_StartMcpServer_TierAIToolFrameworkOnly(t *testing.T) {
	names := startMCPListToolNames(t, &ypb.StartMcpServerRequest{
		Host:                  "127.0.0.1",
		Port:                  0,
		EnableAll:             false,
		DisableTool:           append([]string{}, mcp.DefaultMCPToolSets...),
		EnableAIToolFramework: true,
	})

	assert.True(t, containsTool(names, "now"), "aitool-framework tier should expose now")
	assert.False(t, containsTool(names, "port_scan"), "legacy tool should not appear when default sets are disabled")
}

func TestGRPC_StartMcpServer_TierBothEnabled(t *testing.T) {
	names := startMCPListToolNames(t, &ypb.StartMcpServerRequest{
		Host:                  "127.0.0.1",
		Port:                  0,
		EnableAll:             true,
		EnableAIToolFramework: true,
	})

	assert.True(t, containsTool(names, "port_scan"))
	assert.True(t, containsTool(names, "now"))
}

func TestGRPC_StartMcpServer_DisabledToolNotExposed(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	grpcSrv, err := NewServer()
	require.NoError(t, err)
	ctx := context.Background()

	const legacyTool = "port_scan"
	_, err = grpcSrv.GetMCPToolList(ctx, &ypb.GetMCPToolListRequest{
		Pagination: &ypb.Paging{Page: 1, Limit: 200},
	})
	require.NoError(t, err)

	resp, err := grpcSrv.SetMCPToolEnabled(ctx, &ypb.SetMCPToolEnabledRequest{
		ToolName: legacyTool,
		Enable:   false,
	})
	require.NoError(t, err)
	require.True(t, resp.GetOk())
	t.Cleanup(func() {
		_, _ = grpcSrv.SetMCPToolEnabled(ctx, &ypb.SetMCPToolEnabledRequest{
			ToolName: legacyTool,
			Enable:   true,
		})
	})

	names := startMCPListToolNames(t, &ypb.StartMcpServerRequest{
		Host:                  "127.0.0.1",
		Port:                  0,
		EnableAll:             true,
		EnableAIToolFramework: false,
	})
	assert.False(t, containsTool(names, legacyTool), "per-tool disable should hide tool on next start")
}

func TestGRPC_GetMCPToolList_SourceSeparation(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	grpcSrv, err := NewServer()
	require.NoError(t, err)
	ctx := context.Background()

	db := consts.GetGormProfileDatabase()
	legacyNames := make(map[string]struct{})
	for name := range mcp.GlobalBuiltinTools() {
		legacyNames[name] = struct{}{}
	}
	aitoolNames := make(map[string]struct{})
	for _, tool := range buildinaitools.GetAllToolsDynamically(db) {
		if tool != nil && tool.Name != "" {
			aitoolNames[tool.Name] = struct{}{}
		}
	}
	require.NotEmpty(t, legacyNames)
	require.NotEmpty(t, aitoolNames)

	resp, err := grpcSrv.GetMCPToolList(ctx, &ypb.GetMCPToolListRequest{
		Pagination: &ypb.Paging{Page: 1, Limit: 500},
	})
	require.NoError(t, err)
	require.NotNil(t, resp)

	var legacyCount, aitoolCount int
	for _, tool := range resp.GetTools() {
		switch tool.GetSource() {
		case schema.MCPClientToolSourceBuiltin:
			legacyCount++
			assert.Contains(t, legacyNames, tool.GetToolName())
		case schema.MCPClientToolSourceAITool:
			aitoolCount++
			assert.Contains(t, aitoolNames, tool.GetToolName())
		case schema.MCPClientToolSourceBridge:
			// optional in this test
		default:
			t.Fatalf("unexpected source %q for tool %q", tool.GetSource(), tool.GetToolName())
		}
	}

	assert.Greater(t, legacyCount, 0, "legacy builtin tools should be listed separately")
	assert.Greater(t, aitoolCount, 0, "aitool-framework builtins should be listed separately")
}

func TestGRPC_GetMCPToolList_AIToolHasParams(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	grpcSrv, err := NewServer()
	require.NoError(t, err)
	ctx := context.Background()

	resp, err := grpcSrv.GetMCPToolList(ctx, &ypb.GetMCPToolListRequest{
		Source:     schema.MCPClientToolSourceAITool,
		Pagination: &ypb.Paging{Page: 1, Limit: 200},
	})
	require.NoError(t, err)

	var nowTool *ypb.MCPClientToolConfig
	for _, tool := range resp.GetTools() {
		if tool.GetToolName() == "now" {
			nowTool = tool
			break
		}
	}
	require.NotNil(t, nowTool, "aitool source should include now")
	assert.NotEmpty(t, nowTool.GetDescription())
	assert.NotEmpty(t, nowTool.GetParams(), "aitool builtin should attach params metadata")
}

// ─────────────────────────────────────────────────────────────────────────────
// StartMcpServer tier integration — mock bridge + MCP client ListTools
// ─────────────────────────────────────────────────────────────────────────────

func TestGRPCMUSTPASS_StartMcpServer_TierBridgeOnly(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	const remoteTool = "tier_bridge_echo"
	srvName, bridgeCanonical, cleanup := seedBridgeMCPServerForTierTest(t, remoteTool)
	defer cleanup()

	withOnlyEnabledMCPServer(t, srvName, func() {
		syncBridgeToolsForTierTest(t, srvName)

		names := startMCPListToolNames(t, &ypb.StartMcpServerRequest{
			Host:                    "127.0.0.1",
			Port:                    0,
			EnableAll:               false,
			DisableTool:             append([]string{}, mcp.DefaultMCPToolSets...),
			EnableAIToolFramework:   false,
			EnableBridgeExternalMCP: true,
		})

		assert.True(t, containsTool(names, bridgeCanonical), "bridge tier should expose synced bridge tool")
		assert.False(t, containsTool(names, "port_scan"), "legacy tool must stay hidden when default sets are disabled")
		assert.False(t, containsTool(names, "now"), "aitool builtin must stay hidden when EnableAIToolFramework=false")
	})
}

func TestGRPCMUSTPASS_StartMcpServer_TierAllThreeSources(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	const remoteTool = "tier_all_three_tool"
	srvName, bridgeCanonical, cleanup := seedBridgeMCPServerForTierTest(t, remoteTool)
	defer cleanup()

	withOnlyEnabledMCPServer(t, srvName, func() {
		syncBridgeToolsForTierTest(t, srvName)

		names := startMCPListToolNames(t, &ypb.StartMcpServerRequest{
			Host:                    "127.0.0.1",
			Port:                    0,
			EnableAll:               true,
			EnableAIToolFramework:   true,
			EnableBridgeExternalMCP: true,
		})

		assert.True(t, containsTool(names, "port_scan"), "legacy builtin should be exposed")
		assert.True(t, containsTool(names, "now"), "aitool-framework builtin should be exposed")
		assert.True(t, containsTool(names, bridgeCanonical), "bridge tool should be exposed")
	})
}

func TestGRPCMUSTPASS_StartMcpServer_AIToolWithoutBridge(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	const remoteTool = "tier_ai_no_bridge_tool"
	srvName, bridgeCanonical, cleanup := seedBridgeMCPServerForTierTest(t, remoteTool)
	defer cleanup()

	withOnlyEnabledMCPServer(t, srvName, func() {
		syncBridgeToolsForTierTest(t, srvName)

		names := startMCPListToolNames(t, &ypb.StartMcpServerRequest{
			Host:                    "127.0.0.1",
			Port:                    0,
			EnableAll:               false,
			DisableTool:             append([]string{}, mcp.DefaultMCPToolSets...),
			EnableAIToolFramework:   true,
			EnableBridgeExternalMCP: false,
		})

		assert.True(t, containsTool(names, "now"))
		assert.False(t, containsTool(names, "port_scan"))
		assert.False(t, containsTool(names, bridgeCanonical), "bridge tools must not load without EnableBridgeExternalMCP")
	})
}

func TestGRPCMUSTPASS_StartMcpServer_DisabledBridgeToolNotExposed(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	const remoteTool = "tier_bridge_disable_me"
	srvName, bridgeCanonical, cleanup := seedBridgeMCPServerForTierTest(t, remoteTool)
	defer func() {
		ensureMCPToolConfigExists(t, bridgeCanonical, schema.MCPClientToolSourceBridge, srvName)
		mustSetMCPToolEnabled(t, bridgeCanonical, true)
		cleanup()
	}()

	withOnlyEnabledMCPServer(t, srvName, func() {
		syncBridgeToolsForTierTest(t, srvName)
		ensureMCPToolConfigExists(t, bridgeCanonical, schema.MCPClientToolSourceBridge, srvName)
		mustSetMCPToolEnabled(t, bridgeCanonical, false)

		names := startMCPListToolNames(t, &ypb.StartMcpServerRequest{
			Host:                    "127.0.0.1",
			Port:                    0,
			EnableAll:               false,
			EnableAIToolFramework:   false,
			EnableBridgeExternalMCP: true,
		})
		assert.False(t, containsTool(names, bridgeCanonical), "disabled bridge tool must be filtered on start")
	})
}

func TestGRPCMUSTPASS_StartMcpServer_DisabledAIToolNotExposed(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	const aitoolName = "now"
	t.Cleanup(func() {
		mustSetMCPToolEnabled(t, aitoolName, true)
	})

	grpcSrv, err := NewServer()
	require.NoError(t, err)
	_, err = grpcSrv.GetMCPToolList(context.Background(), &ypb.GetMCPToolListRequest{
		Source:     schema.MCPClientToolSourceAITool,
		Pagination: &ypb.Paging{Page: 1, Limit: 50},
	})
	require.NoError(t, err)
	mustSetMCPToolEnabled(t, aitoolName, false)

	names := startMCPListToolNames(t, &ypb.StartMcpServerRequest{
		Host:                    "127.0.0.1",
		Port:                    0,
		EnableAll:               false,
		DisableTool:             append([]string{}, mcp.DefaultMCPToolSets...),
		EnableAIToolFramework:   true,
		EnableBridgeExternalMCP: false,
	})
	assert.False(t, containsTool(names, aitoolName), "disabled aitool builtin must be filtered on start")
}

func TestGRPCMUSTPASS_GetMCPToolListIncludesBrowserExtensionTools(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	manager, err := browser.NewExtensionBridgeManager(
		browser.NewExtensionBridgeFileIdentityStore(t.TempDir()+"/identity.json"),
		nil,
	)
	require.NoError(t, err)
	server := &Server{browserBridge: manager}
	t.Cleanup(func() {
		syncMCPToolConfigSources(consts.GetGormProfileDatabase())
	})

	response, err := server.GetMCPToolList(context.Background(), &ypb.GetMCPToolListRequest{
		Source:     schema.MCPClientToolSourceBuiltin,
		Pagination: &ypb.Paging{Page: 1, Limit: 500},
	})
	require.NoError(t, err)

	tools := make(map[string]*ypb.MCPClientToolConfig, len(response.GetTools()))
	for _, tool := range response.GetTools() {
		tools[tool.GetToolName()] = tool
	}
	for _, name := range []string{
		"browser.instances.list",
		"browser.capability.catalog",
		"browser.capability.call",
		"browser.crypto.inspect",
		"browser.transform.prepare",
		"browser.handoff.request",
		"browser.http.test",
	} {
		require.Contains(t, tools, name)
		require.Equal(t, schema.MCPClientToolSourceBuiltin, tools[name].GetSource())
		require.True(t, tools[name].GetEnable())
		require.NotEmpty(t, tools[name].GetDescription())
	}

	response, err = server.GetMCPToolList(context.Background(), &ypb.GetMCPToolListRequest{
		Source:     schema.MCPClientToolSourceBuiltin,
		Pagination: &ypb.Paging{Page: 1, Limit: 500},
	})
	require.NoError(t, err)
	for _, tool := range response.GetTools() {
		if strings.HasPrefix(tool.GetToolName(), "browser.") {
			require.True(t, tool.GetEnable(), tool.GetToolName())
		}
	}
}

func TestGRPCMUSTPASS_StartMcpServer_BrowserExtensionToolSet(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	client, server, err := NewLocalClientAndServerWithTempDatabase(t)
	require.NoError(t, err)
	manager, err := browser.NewExtensionBridgeManager(
		browser.NewExtensionBridgeFileIdentityStore(t.TempDir()+"/identity.json"),
		nil,
	)
	require.NoError(t, err)
	server.browserBridge = manager

	browserNames := []string{
		"browser.instances.list",
		"browser.capability.catalog",
		"browser.capability.call",
		"browser.crypto.inspect",
		"browser.transform.prepare",
		"browser.handoff.request",
		"browser.http.test",
	}
	for _, tc := range []struct {
		name    string
		request *ypb.StartMcpServerRequest
		exposed bool
	}{
		{"default", &ypb.StartMcpServerRequest{}, true},
		{"all", &ypb.StartMcpServerRequest{EnableAll: true}, true},
		{"browser only", &ypb.StartMcpServerRequest{Tool: []string{"browser_extension"}}, true},
		{"other set only", &ypb.StartMcpServerRequest{Tool: []string{"codec"}}, false},
		{"browser disabled", &ypb.StartMcpServerRequest{DisableTool: []string{"browser_extension"}}, false},
		{"disable wins", &ypb.StartMcpServerRequest{Tool: []string{"browser_extension"}, DisableTool: []string{"browser_extension"}}, false},
		{"raw only", &ypb.StartMcpServerRequest{DisableTool: append([]string{}, mcp.DefaultMCPToolSets...)}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			names := startMCPListToolNamesWithClient(t, client, tc.request)
			for _, name := range browserNames {
				require.Equal(t, tc.exposed, containsTool(names, name), name)
			}
			if tc.name == "browser only" {
				require.ElementsMatch(t, browserNames, names)
			}
			if tc.name == "raw only" || tc.name == "disable wins" {
				require.Empty(t, names)
			}
		})
	}

	// Per-tool switches must use this server's profile DB, not the global DB.
	_, err = server.GetMCPToolList(context.Background(), &ypb.GetMCPToolListRequest{})
	require.NoError(t, err)
	response, err := server.SetMCPToolEnabled(context.Background(), &ypb.SetMCPToolEnabledRequest{
		ToolName: "browser.http.test", Enable: false,
	})
	require.NoError(t, err)
	require.True(t, response.GetOk())
	names := startMCPListToolNamesWithClient(t, client, &ypb.StartMcpServerRequest{})
	require.NotContains(t, names, "browser.http.test")
	require.Contains(t, names, "browser.transform.prepare")

	// Instance-bound callbacks must never leak into another MCP configuration.
	require.Empty(t, mcp.ToolNamesInSet("browser_extension"))
	server.browserBridge = nil
	names = startMCPListToolNamesWithClient(t, client, &ypb.StartMcpServerRequest{Tool: []string{"browser_extension"}})
	require.Empty(t, names)
}
