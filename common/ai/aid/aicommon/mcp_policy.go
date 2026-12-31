package aicommon

import (
	"github.com/yaklang/yaklang/common/ai/aid/aitool/buildinaitools"
	"github.com/yaklang/yaklang/common/consts"
)

// MCPServerSession uses the agent lifetime, not the individual tool call.
func (c *Config) MCPServerSession() *buildinaitools.MCPServerSession {
	if c == nil || c.m == nil || c.Ctx == nil {
		return nil
	}
	c.m.Lock()
	defer c.m.Unlock()
	if c.inheritedToolManager || c.DisallowMCPServers || c.RestrictToolsToExtraMCPServers || c.AiToolManager == nil || c.AiToolManager.DisallowMCPServers() {
		return nil
	}
	if c.mcpServers == nil {
		c.mcpServers = buildinaitools.NewMCPServerSession(c.Ctx, consts.GetGormProfileDatabase(), c.AiToolManager, c.RecordMCPDocumentation)
	}
	return c.mcpServers
}

// IsMCPServersAllowedConfig reports whether MCP tools may be discovered, listed,
// or recommended for this runtime config.
func IsMCPServersAllowedConfig(cfg AICallerConfigIf) bool {
	if cfg == nil {
		return true
	}
	if c, ok := cfg.(*Config); ok && c.DisallowMCPServers {
		return false
	}
	return true
}

// IsMCPServersAllowedRuntime reports whether MCP tools may be discovered, listed,
// or recommended for this invoke runtime.
func IsMCPServersAllowedRuntime(invoker AIInvokeRuntime) bool {
	if invoker == nil {
		return true
	}
	return IsMCPServersAllowedConfig(invoker.GetConfig())
}
