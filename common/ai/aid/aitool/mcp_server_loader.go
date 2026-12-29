package aitool

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/yaklang/yaklang/common/ai/aid/aimedia"
	"github.com/yaklang/yaklang/common/ai/aid/interaction"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/client"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/shlex"
)

// LimitMCPDisplayText bounds remote documentation in runes without allocating
// a rune slice proportional to the entire server response.
func LimitMCPDisplayText(text string, limit int) string {
	for i := range text {
		if limit <= 0 {
			text = text[:i]
			break
		}
		limit--
	}
	return strings.ToValidUTF8(text, "")
}

// Keep untrusted display metadata short and single-line. A malformed label
// must not hide the original identifier or change the advertised tool schema.
func mcpTitle(value any) string {
	text, _ := value.(string)
	text = strings.TrimSpace(text)
	if len(text) > 512 || strings.IndexFunc(text, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
		return ""
	}
	return text
}

func mcpVerboseNames(tool *mcp.Tool, fallback string) (zh, en string) {
	localized, _ := tool.Meta["yaklang.com/titleI18n"].(map[string]any)
	zh, en = mcpTitle(localized["zh"]), mcpTitle(localized["en"])
	if en == "" {
		en = mcpTitle(tool.Title)
	}
	if en == "" && tool.Annotations != nil {
		en = mcpTitle(tool.Annotations.Title)
	}
	if en == "" {
		en = fallback
	}
	if zh == "" {
		zh = en
	}
	return zh, en
}

// defaultMCPClientInfo is the implementation identity yaklang advertises during
// the MCP initialize handshake (akin to a User-Agent). The version tracks the
// running yaklang build so MCP servers can tell client versions apart.
func defaultMCPClientInfo() mcp.Implementation {
	return mcp.Implementation{
		Name:    "yaklang-aitool-loader",
		Version: consts.GetYakVersion(),
	}
}

// mcpToolParamInfo is a lightweight representation of a tool parameter used for
// JSON serialization into MCPServerToolConfig.ParamsJSON.
type mcpToolParamInfo struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Description string `json:"description,omitempty"`
	Default     string `json:"default,omitempty"`
	Required    bool   `json:"required"`
}

func mapStringAnyToStringMap(input schema.MapStringAny) map[string]string {
	result := make(map[string]string, len(input))
	for key, value := range input {
		result[key] = fmt.Sprintf("%v", value)
	}
	return result
}

func LoadAllEnabledAIToolsFromMCPServers(db *gorm.DB, ctx context.Context) ([]*Tool, error) {
	return LoadAllEnabledAIToolsFromMCPServersWithCallback(db, ctx, nil, nil, nil, nil)
}

func LoadAllEnabledAIToolsFromMCPServersWithCallback(
	db *gorm.DB, ctx context.Context,
	onStart func(mcpServer *schema.MCPServer),
	onDone func(mcpServer *schema.MCPServer, tools []*Tool, err error),
	onAllDone func(tools []*Tool, err error),
	onToolsListChanged MCPToolsListChangedHandler,
) ([]*Tool, error) {
	return LoadEnabledMCPServers(db, ctx, onStart, onDone, onAllDone, func(name string) ([]*Tool, error) {
		return LoadAIToolFromMCPServers(db, ctx, name, onToolsListChanged)
	})
}

// LoadEnabledMCPServers shares bounded startup concurrency between standalone
// callers and sessions that own the resulting connections.
func LoadEnabledMCPServers(db *gorm.DB, ctx context.Context,
	onStart func(*schema.MCPServer),
	onDone func(*schema.MCPServer, []*Tool, error),
	onAllDone func([]*Tool, error),
	load func(string) ([]*Tool, error),
) ([]*Tool, error) {
	swg := utils.NewSizedWaitGroup(10)
	var results []*Tool
	var m sync.Mutex
	var finalError error
	defer func() {
		if onAllDone != nil {
			onAllDone(results, finalError)
		}
	}()

	for server := range yakit.YieldEnabledMCPServers(ctx, db) {
		if err := swg.AddWithContext(ctx, 1); err != nil {
			finalError = utils.Errorf("load mcp servers cancelled: %v", err)
			break
		}
		mcpServer := server
		if onStart != nil {
			onStart(mcpServer)
		}
		go func() {
			defer swg.Done()
			tools, err := load(mcpServer.Name)
			if onDone != nil {
				onDone(mcpServer, tools, err)
			}
			if err != nil {
				log.Errorf("load aitools from mcp server %s failed: %v", mcpServer.Name, err)
				return
			}
			m.Lock()
			results = append(results, tools...)
			m.Unlock()
		}()
	}
	swg.Wait()
	return results, finalError
}

// LoadAIToolFromMCPServers 从数据库中加载指定名称的 MCP 服务器，并将其工具转换为 AITool
// name: MCP 服务器名称
// db: 数据库连接，如果为 nil 则使用默认的 profile 数据库
// onToolsListChanged: optional handler for notifications/tools/list_changed from the remote server
// 返回: 从该 MCP 服务器加载的所有 AITool 列表
func LoadAIToolFromMCPServers(db *gorm.DB, ctx context.Context, name string, onToolsListChanged ...MCPToolsListChangedHandler) ([]*Tool, error) {
	var listChangedHandler MCPToolsListChangedHandler
	if len(onToolsListChanged) > 0 {
		listChangedHandler = onToolsListChanged[0]
	}
	if db == nil {
		// 使用默认的 profile 数据库
		db = consts.GetGormProfileDatabase()
		if db == nil {
			return nil, utils.Errorf("profile database is not initialized")
		}
	}

	mcpServer, err := yakit.GetMCPServerByName(db, name)
	if err != nil {
		return nil, utils.Errorf("get mcp server by name failed: %v", err)
	}
	if !mcpServer.Enable {
		return nil, utils.Errorf("mcp server not found or not enabled: %s", name)
	}

	return loadSessionMCPTools(ctx, mcpServer, db, nil, listChangedHandler)
}

// LoadAIToolsFromMCPServer 从单个显式 MCP server（不查 DB）加载工具，用于会话级挂载。
// allowedTools 非空时在 client 侧按裸工具名做白名单过滤，server 多暴露的工具一律丢弃，
// 不依赖 server 自觉只暴露。客户端由返回的 Tool 持有，直到 ctx 结束或显式 Close。
func LoadAIToolsFromMCPServer(ctx context.Context, server *schema.MCPServer, allowedTools []string) ([]*Tool, error) {
	return loadSessionMCPTools(ctx, server, nil, allowedTools, nil)
}

func loadSessionMCPTools(ctx context.Context, server *schema.MCPServer, db *gorm.DB, allowedTools []string, onChange MCPToolsListChangedHandler) ([]*Tool, error) {
	if server == nil {
		return nil, utils.Errorf("mcp server is nil")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	// Keep the connection lifetime separate from the initialization timeout.
	// Cancelling it also interrupts an idle SSE read, which Close alone does
	// not interrupt in the underlying transport.
	clientCtx, cancelClient := context.WithCancel(ctx)
	rawClient, err := createMCPClientWithContext(clientCtx, server)
	if err != nil {
		cancelClient()
		return nil, utils.Errorf("create mcp client failed: %v", err)
	}
	mcpClient := &sessionMCPClient{MCPClient: rawClient, ctx: clientCtx, cancel: cancelClient, name: server.Name}
	// createMCPClient already opened a live connection (sse) or spawned a
	// subprocess (stdio). On any failure path below we must close it; only when
	// tools are returned does ownership transfer to the caller (the returned
	// tools' callbacks keep using the client), so we must NOT close it then.
	success := false
	defer func() {
		if !success {
			_ = mcpClient.Close()
		}
	}()

	initCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	initRequest := mcp.InitializeRequest{}
	initRequest.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
	initRequest.Params.ClientInfo = defaultMCPClientInfo()
	if server.Enable && server.Type == "streamable_http" {
		initRequest.Params.Capabilities.Elicitation = &mcp.ElicitationCapabilities{Form: &struct{}{}}
	}
	// A notification handler runs on the transport's response reader. Queue
	// refreshes there and run RPCs on a worker only after the first list.
	var changes chan struct{}
	if onChange != nil {
		changes = make(chan struct{}, 1)
		mcpClient.OnNotification(func(n mcp.JSONRPCNotification) {
			if n.Method == mcpToolsListChangedMethod {
				select {
				case changes <- struct{}{}:
				default:
				}
			}
		})
	}
	initialized, err := mcpClient.Initialize(initCtx, initRequest)
	if err != nil {
		return nil, utils.Errorf("initialize mcp client failed: %v", err)
	}
	if initialized != nil {
		mcpClient.instructions = LimitMCPDisplayText(strings.TrimSpace(initialized.Instructions), 4096)
	}

	var aiTools []*Tool
	if db != nil {
		aiTools, err = refreshAIToolsFromMCPServer(initCtx, db, server, mcpClient)
		if err == nil && len(aiTools) == 0 {
			err = utils.Errorf("no tools found in mcp server: %s", server.Name)
		}
	} else {
		aiTools, err = listAllowedMCPTools(initCtx, mcpClient, server, allowedTools)
	}
	if err != nil {
		return nil, err
	}
	if changes != nil {
		state := newMCPToolsListChangedState(aiTools)
		go func() {
			for {
				select {
				case <-clientCtx.Done():
					return
				case <-changes:
					state.applyRefresh(db, server, mcpClient, onChange)
				}
			}
		}()
	}
	success = true
	context.AfterFunc(clientCtx, func() { _ = mcpClient.Close() })
	return aiTools, nil
}

func listAllowedMCPTools(initCtx context.Context, mcpClient client.MCPClient, server *schema.MCPServer, allowedTools []string) ([]*Tool, error) {
	toolsResult, err := mcpClient.ListTools(initCtx, mcp.ListToolsRequest{})
	if err != nil {
		return nil, utils.Errorf("list tools failed: %v", err)
	}

	allow := make(map[string]bool, len(allowedTools))
	for _, name := range allowedTools {
		if name != "" {
			allow[name] = true
		}
	}

	var aiTools []*Tool
	for _, mcpTool := range toolsResult.Tools {
		if len(allow) > 0 && !allow[mcpTool.Name] {
			continue
		}
		aiTool, err := convertMCPToolToAITool(mcpTool, server, mcpClient)
		if err != nil {
			log.Errorf("convert mcp tool to aitool failed: %v", err)
			continue
		}
		aiTools = append(aiTools, aiTool)
	}

	if len(aiTools) == 0 {
		return nil, utils.Errorf("no tools loaded from mcp server %s (allowlist=%v)", server.Name, allowedTools)
	}
	return aiTools, nil
}

// sessionMCPClient gives shared tool callbacks one idempotent shutdown path,
// whether construction rolls back, the session ends, or the owner closes it.
type sessionMCPClient struct {
	client.MCPClient
	name         string
	instructions string
	ctx          context.Context
	refreshMu    sync.Mutex
	cancel       context.CancelFunc
	closeOnce    sync.Once
	closeErr     error
}

func (c *sessionMCPClient) Close() error {
	c.closeOnce.Do(func() {
		c.cancel()
		// Drain any in-flight tools/list cache write before registry deletion.
		c.refreshMu.Lock()
		defer c.refreshMu.Unlock()
		c.closeErr = c.MCPClient.Close()
	})
	return c.closeErr
}

// MCPDocumentation returns only the bounded handshake text of a live tool.
// Read at load time, never while assembling a prompt.
func (t *Tool) MCPDocumentation() (name, text string) {
	if t != nil {
		if c, ok := t.BridgeMCPClient.(*sessionMCPClient); ok && c.ctx.Err() == nil {
			return c.name, c.instructions
		}
	}
	return "", ""
}

func streamableHTTPTransport(transport client.MCPClient) *client.StreamableHTTPMCPClient {
	if session, ok := transport.(*sessionMCPClient); ok {
		transport = session.MCPClient
	}
	httpClient, _ := transport.(*client.StreamableHTTPMCPClient)
	return httpClient
}

// createMCPClient 根据 MCP 服务器配置创建客户端
func createMCPClientWithContext(ctx context.Context, server *schema.MCPServer) (client.MCPClient, error) {
	switch server.Type {
	case "stdio":
		// 解析命令和参数
		commandParts, err := shlex.Split(server.Command)
		if err != nil || len(commandParts) == 0 {
			return nil, utils.Error("invalid MCP stdio command")
		}
		command := commandParts[0]
		args := commandParts[1:]
		env := make([]string, 0, len(server.Envs))
		for k, v := range server.Envs {
			env = append(env, fmt.Sprintf("%s=%v", k, v))
		}
		// Session cancellation calls Close, which signals EOF before falling
		// back to killing an unresponsive process.
		return client.NewStdioMCPClient(command, env, args...)

	case "sse":
		sseMcpClient, err := client.NewSSEMCPClient(server.URL, mapStringAnyToStringMap(server.Headers))
		if err != nil {
			return nil, utils.Errorf("create sse mcp client failed: %v", err)
		}
		// Use the client lifetime, never the short initialization timeout.
		err = sseMcpClient.Start(ctx)
		if err != nil {
			_ = sseMcpClient.Close()
			return nil, utils.Errorf("start sse mcp client failed: %v", err)
		}
		return sseMcpClient, nil
	case "streamable_http":
		streamableHTTPClient, err := client.NewStreamableHTTPMCPClient(
			server.URL,
			mapStringAnyToStringMap(server.Headers),
		)
		if err != nil {
			return nil, utils.Errorf(
				"create streamable http mcp client failed: %v",
				err,
			)
		}
		return streamableHTTPClient, nil

	default:
		return nil, utils.Errorf("unsupported server type: %s", server.Type)
	}
}

// convertMCPToolToAITool converts an MCP tool descriptor into an AITool.
// MCP tool calls use the caller's review policy.
func convertMCPToolToAITool(mcpTool *mcp.Tool, server *schema.MCPServer, mcpClient client.MCPClient) (*Tool, error) {
	// Tool name convention: mcp_{server_name}_{tool_name}
	toolName := fmt.Sprintf("mcp_%s_%s", server.Name, mcpTool.Name)

	description := mcpTool.Description
	if description == "" {
		description = fmt.Sprintf("[MCP:%s] Tool from MCP server: %s", server.Name, server.Name)
	} else {
		description = fmt.Sprintf("[MCP:%s] %s", server.Name, description)
	}

	// The local tool name is prefixed. Keep the native descriptor available
	// for routing checks and tools/list change handling.
	technical := fmt.Sprintf("%s (MCP:%s)", mcpTool.Name, server.Name)
	zh, en := mcpVerboseNames(mcpTool, technical)
	descriptor := *mcpTool
	descriptor.Meta = nil // Other provider metadata does not belong in model input.
	aiTool, err := NewFromMCPTool(
		&descriptor,
		WithDescription(description),
		WithKeywords([]string{"mcp", server.Name, mcpTool.Name, "external", "remote"}),
		WithVerboseName(en),
		WithVerboseNameZh(zh),
		WithCallback(createToolCallback(mcpClient, mcpTool.Name, server, &mcpTool.InputSchema)),
	)
	if err != nil {
		return nil, utils.Errorf("create aitool from mcp tool failed: %v", err)
	}

	aiTool.Name = toolName
	aiTool.MCPToolName = technical
	aiTool.BridgeMCPClient = mcpClient
	// A server may request stricter scheduling for writes. Annotations never
	// grant permissions, exempt a review or override an existing policy.
	if a := mcpTool.Annotations; a != nil && a.ReadOnlyHint != nil && !*a.ReadOnlyHint {
		aiTool.RequireForeground = true
		aiTool.RejectInterruptedReplay = true
		aiTool.ExclusiveBatchGroup = "mcp:" + server.Name
	}
	return aiTool, nil
}

// isMCPInternalInvokeParam reports keys injected by Yakit/AI runtime that must not
// be forwarded to external MCP servers (they validate against their own JSON schema).
func isMCPInternalInvokeParam(key string) bool {
	switch key {
	case "runtime_id", "@action", "__DEFAULT__", "__FALLBACK__", "__[yaklang-raw]__":
		return true
	default:
		return false
	}
}

// filterParamsForMCPCall strips Yakit-internal invoke params before forwarding to MCP.
func filterParamsForMCPCall(params InvokeParams) map[string]interface{} {
	mcpParams := make(map[string]interface{})
	for k, v := range params {
		if isMCPInternalInvokeParam(k) {
			continue
		}
		mcpParams[k] = v
	}
	return mcpParams
}

// firstMCPTextFromContent extracts the first text block from MCP tool result content.
// JSON unmarshaling yields map[string]interface{} rather than mcp.TextContent structs.
func firstMCPTextFromContent(content []any) string {
	for _, item := range content {
		if text := mcpTextBlock(item); text != "" {
			return text
		}
	}
	return ""
}

func mcpTextBlock(item any) string {
	switch block := item.(type) {
	case mcp.TextContent:
		return block.Text
	case *mcp.TextContent:
		if block != nil {
			return block.Text
		}
	case map[string]any:
		text, _ := block["text"].(string)
		return text
	}
	return ""
}

// createToolCallback 创建工具调用回调函数
func createToolCallback(mcpClient client.MCPClient, toolName string, server *schema.MCPServer, schemas ...*mcp.ToolInputSchema) InvokeCallback {
	declaresRuntime := false
	if len(schemas) > 0 && schemas[0] != nil && schemas[0].Properties != nil {
		_, declaresRuntime = schemas[0].Properties.Get("runtime_id")
	}
	serverName := server.Name
	recipient := interaction.QuestionRecipient{Kind: interaction.ReplyToTool, ServerName: serverName}
	if server.URL != "" {
		recipient.EndpointSHA256 = fmt.Sprintf("%x", sha256.Sum256([]byte(server.URL)))
	}
	return func(ctx context.Context, params InvokeParams, runtimeConfig *ToolRuntimeConfig, stdout io.Writer, stderr io.Writer) (any, error) {
		// 记录工具调用
		log.Infof("calling mcp tool: %s from server: %s", toolName, serverName)

		mcpParams := filterParamsForMCPCall(params)
		if declaresRuntime && params.Has("runtime_id") {
			mcpParams["runtime_id"] = params["runtime_id"]
		}

		callRequest := mcp.CallToolRequest{}
		callRequest.Params.Name = toolName
		callRequest.Params.Arguments = mcpParams

		var cancel context.CancelFunc
		httpClient := streamableHTTPTransport(mcpClient)
		if httpClient != nil && runtimeConfig != nil && runtimeConfig.RequestQuestion != nil {
			ctx, cancel = httpClient.ToolInvocationContext(ctx, time.Minute, func(ctx context.Context, req mcp.FormElicitationRequest) (mcp.FormElicitationResult, error) {
				return runtimeConfig.requestMCPForm(ctx, req, recipient)
			})
		} else {
			ctx, cancel = context.WithTimeout(ctx, time.Minute)
		}
		defer cancel()
		result, err := mcpClient.CallTool(ctx, callRequest)
		if err != nil {
			failure := fmt.Errorf("call mcp tool failed: %w", err)
			stderr.Write([]byte(failure.Error()))
			return nil, failure
		}

		source := aimedia.Source{Kind: "mcp", ToolName: toolName, ServerName: serverName, ObservedAt: time.Now()}
		if runtimeConfig != nil {
			source.ToolCallID = runtimeConfig.RuntimeID
		}
		value, resultContent, err := convertMCPToolResult(ctx, mcpClient, result, source)
		if err != nil {
			if result != nil && result.IsError {
				log.Errorf("mcp tool %s execution error: %s", toolName, err)
				stderr.Write([]byte(err.Error()))
			}
			return value, err
		}

		// 输出到 stdout
		if resultContent != "" {
			stdout.Write([]byte(resultContent))
		}

		return value, nil
	}
}

// LoadAIToolsFromMCPCapability loads MCP tools for an enabled capability entry.
// If name looks like a full AI tool name (mcp_{server}_{tool}), it resolves that tool;
// otherwise name is treated as an MCP server name and all tools from that server are loaded.
func LoadAIToolsFromMCPCapability(db *gorm.DB, ctx context.Context, name string) ([]*Tool, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, utils.Error("mcp capability name is empty")
	}
	if strings.HasPrefix(name, "mcp_") {
		tool, err := loadAIToolFromMCPServersByAIToolName(db, ctx, name)
		if err != nil {
			return nil, err
		}
		return []*Tool{tool}, nil
	}
	return LoadAIToolFromMCPServers(db, ctx, name, nil)
}

func loadAIToolFromMCPServersByAIToolName(db *gorm.DB, ctx context.Context, aiToolName string) (*Tool, error) {
	if db == nil {
		db = consts.GetGormProfileDatabase()
	}
	if db == nil {
		return nil, utils.Error("profile database is nil")
	}
	for server := range yakit.YieldEnabledMCPServers(ctx, db) {
		tools, err := LoadAIToolFromMCPServers(db, ctx, server.Name, nil)
		if err != nil {
			log.Warnf("load mcp server %q while resolving tool %q failed: %v", server.Name, aiToolName, err)
			continue
		}
		for _, tool := range tools {
			if tool != nil && tool.Name == aiToolName {
				return tool, nil
			}
		}
		// All tools loaded for this server share one client. No caller takes it.
		if len(tools) > 0 {
			_ = tools[0].BridgeMCPClient.Close()
		}
	}
	return nil, utils.Errorf("mcp tool %q not found in enabled mcp servers", aiToolName)
}

// serializeMCPToolParams converts a ToolInputSchema into a compact JSON string
// suitable for storing in MCPServerToolConfig.ParamsJSON.
func serializeMCPToolParams(schema *mcp.ToolInputSchema) string {
	if schema == nil || schema.Properties == nil || schema.Properties.Len() == 0 {
		return "[]"
	}

	requiredSet := make(map[string]bool, len(schema.Required))
	for _, r := range schema.Required {
		requiredSet[r] = true
	}

	var params []mcpToolParamInfo
	schema.Properties.ForEach(func(name string, val any) bool {
		p := mcpToolParamInfo{Name: name, Required: requiredSet[name]}
		if m, ok := val.(map[string]interface{}); ok {
			if t, ok := m["type"].(string); ok {
				p.Type = t
			}
			if d, ok := m["description"].(string); ok {
				p.Description = d
			}
			if def, ok := m["default"]; ok {
				p.Default = fmt.Sprintf("%v", def)
			}
		}
		if p.Type == "" {
			p.Type = "string"
		}
		params = append(params, p)
		return true
	})

	b, err := json.Marshal(params)
	if err != nil {
		return "[]"
	}
	return string(b)
}
