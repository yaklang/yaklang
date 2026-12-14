package mcp

import (
	"context"
	"maps"
	"sort"
	"strings"

	"github.com/samber/lo"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/server"
	"github.com/yaklang/yaklang/common/utils"
)

type ToolWithHandler struct {
	tool    *mcp.Tool
	handler ToolHandlerWrapperFunc
	byMode  map[ServerMode]*ToolWithHandler
}

// Select the definition and handler as one unit for both MCP and in-process calls.
func (t *ToolWithHandler) forServer(srv *MCPServer) *ToolWithHandler {
	if srv != nil {
		if variant := t.byMode[srv.mode]; variant != nil {
			return variant
		}
	}
	return t
}

// WithModeTools registers a neutral catalog and a separate binding for each mode.
// The catalog and bindings are immutable once registration finishes.
func WithModeTools(build func(ServerMode) ToolSetOption) ToolSetOption {
	return func(set *ToolSet) {
		catalog := &ToolSet{Tools: make(map[string]*ToolWithHandler)}
		build("")(catalog)
		for _, mode := range []ServerMode{ModeHeadless, ModeInteractive} {
			variant := &ToolSet{Tools: make(map[string]*ToolWithHandler)}
			build(mode)(variant)
			for name, base := range catalog.Tools {
				if base.byMode == nil {
					base.byMode = make(map[ServerMode]*ToolWithHandler)
				}
				base.byMode[mode] = variant.Tools[name]
			}
		}
		maps.Copy(set.Tools, catalog.Tools)
	}
}

var (
	globalTools    = make(map[string]*ToolWithHandler, 0)
	globalToolSets = make(map[string]*ToolSet, 0)
)

type ToolSet struct {
	Tools        map[string]*ToolWithHandler
	instructions func(ServerMode, map[string]bool) string
}

// Only describe tools still owned by the set after filtering and overrides.
// A server can expose a subset or just a single tool from a set.
func (cfg *MCPServerConfig) toolSetInstructions(tools map[string]*ToolWithHandler) string {
	var sections []string
	for _, set := range cfg.toolSets {
		if set.instructions == nil {
			continue
		}
		active := make(map[string]bool)
		for name, member := range set.Tools {
			if tools[name] == member {
				active[name] = true
			}
		}
		if len(active) > 0 {
			sections = append(sections, set.instructions(cfg.mode, active))
		}
	}
	sort.Strings(sections)
	return strings.Join(sections, "\n\n")
}

type ToolSetOption func(*ToolSet)
type ToolHandlerWrapperFunc func(*MCPServer) server.ToolHandlerFunc

func WithTool(tool *mcp.Tool, handler ToolHandlerWrapperFunc) ToolSetOption {
	return func(b *ToolSet) {
		b.Tools[tool.Name] = &ToolWithHandler{
			tool:    tool,
			handler: handler,
		}
	}
}

func AddGlobalToolSet(setName string, opts ...ToolSetOption) {
	b := &ToolSet{
		Tools: make(map[string]*ToolWithHandler),
	}
	for _, opt := range opts {
		opt(b)
	}

	globalToolSets[setName] = b
	maps.Copy(globalTools, b.Tools)
}

func GlobalToolSetList() []string {
	return lo.Keys(globalToolSets)
}

// GlobalBuiltinTools returns a snapshot of all builtin tools registered via
// AddGlobalToolSet. The returned map is a shallow copy — callers must not mutate it.
func GlobalBuiltinTools() map[string]*ToolWithHandler {
	snapshot := make(map[string]*ToolWithHandler, len(globalTools))
	maps.Copy(snapshot, globalTools)
	return snapshot
}

// GetBuiltinToolByName returns the builtin ToolWithHandler for the given tool
// name, or nil if not found.
func GetBuiltinToolByName(name string) *ToolWithHandler {
	return globalTools[name]
}

// ToolWithHandler accessors — kept minimal to avoid leaking internals.

// Tool returns the underlying mcp.Tool definition.
func (t *ToolWithHandler) Tool() *mcp.Tool {
	return t.tool
}

// Invoke runs the tool handler with the given arguments. It is intended for tests.
func (t *ToolWithHandler) Invoke(ctx context.Context, srv *MCPServer, arguments map[string]any) (*mcp.CallToolResult, error) {
	bound := t.forServer(srv)
	req := mcp.CallToolRequest{}
	if bound.tool != nil {
		req.Params.Name = bound.tool.Name
	}
	req.Params.Arguments = arguments
	return bound.handler(srv)(ctx, req)
}

// InvokeBuiltinTool runs a registered legacy builtin tool by name.
func InvokeBuiltinTool(ctx context.Context, srv *MCPServer, toolName string, arguments map[string]any) (*mcp.CallToolResult, error) {
	tool := GetBuiltinToolByName(toolName)
	if tool == nil {
		return nil, utils.Errorf("undefined tool: %s", toolName)
	}
	return tool.Invoke(ctx, srv, arguments)
}

// LegacyBuiltinToolNames returns sorted names of all legacy builtin tools.
func LegacyBuiltinToolNames() []string {
	return lo.Keys(globalTools)
}
