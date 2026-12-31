package buildinaitools

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/log"
)

// MCPServerSession owns profile-backed connections for one tool manager.
// Different servers can initialize in parallel. One server's startup, hot
// mount, refresh and removal are serialized on its own binding.
type MCPServerSession struct {
	ctx                 context.Context
	db                  *gorm.DB
	manager             *AiToolManager
	recordDocumentation func(name, text string)
	servers             sync.Map // exact server name -> *mcpBinding
}

type mcpBinding struct {
	sync.Mutex
	client aitool.MCPClientCloser
	tools  []*aitool.Tool
}

func NewMCPServerSession(ctx context.Context, db *gorm.DB, manager *AiToolManager, record func(name, text string)) *MCPServerSession {
	s := &MCPServerSession{ctx: ctx, db: db, manager: manager, recordDocumentation: record}
	if manager != nil && !manager.DisallowMCPServers() && manager.onlyTools == nil {
		// Session binding must not override an explicit denial.
		manager.registryMu.RLock()
		_, disabled := manager.disableTools[mcpManagementName]
		allowed := !disabled && (!manager.restrictToTools || manager.toolEnabled[mcpManagementName])
		manager.registryMu.RUnlock()
		if allowed {
			manager.OverrideToolByName(newMCPManagementTool(s))
		}
	}
	context.AfterFunc(ctx, func() {
		// A session ending is not a registry deletion. Preserve the journal for restore.
		s.servers.Range(func(_, value any) bool {
			b := value.(*mcpBinding)
			b.Lock()
			s.closeBinding(b)
			b.Unlock()
			return true
		})
	})
	return s
}

func (s *MCPServerSession) binding(name string) *mcpBinding {
	entry, _ := s.servers.LoadOrStore(name, new(mcpBinding))
	return entry.(*mcpBinding)
}

// Preload records the exact owner of each cached stub before startup.
func (s *MCPServerSession) Preload(name string, tools []*aitool.Tool) {
	name = strings.TrimSpace(name)
	b := s.binding(name)
	b.Lock()
	defer b.Unlock()
	if b.client == nil && s.ctx.Err() == nil {
		b.tools = tools
		s.manager.AppendTools(tools...)
	}
}

func (s *MCPServerSession) MountMCPServer(name string) ([]*aitool.Tool, error) {
	name = strings.TrimSpace(name)
	b := s.binding(name)
	b.Lock()
	defer b.Unlock()
	return s.mountLocked(b, name)
}

func (s *MCPServerSession) mountLocked(b *mcpBinding, name string) ([]*aitool.Tool, error) {
	if s.manager == nil || s.manager.DisallowMCPServers() {
		return nil, fmt.Errorf("MCP servers are disabled for this session")
	}
	if err := s.ctx.Err(); err != nil {
		return nil, err
	}
	if b.client != nil {
		return slices.Clone(b.tools), nil
	}

	var owner aitool.MCPClientCloser
	onToolsListChanged := func(_ string, current []*aitool.Tool, _ []string) {
		b.Lock()
		defer b.Unlock()
		if owner != nil && b.client == owner && s.ctx.Err() == nil {
			b.replace(s.manager, current)
		}
	}
	tools, err := aitool.LoadAIToolFromMCPServers(s.db, s.ctx, name, onToolsListChanged)
	if err != nil {
		return nil, err
	}
	owner = tools[0].BridgeMCPClient
	if err := s.ctx.Err(); err != nil {
		_ = owner.Close()
		return nil, err
	}
	b.client = owner
	b.replace(s.manager, tools)
	return slices.Clone(tools), nil
}

// A refresh is a full snapshot, including when the last tool disappears.
// Remove only our own registrations, even for colliding compound names.
func (b *mcpBinding) replace(manager *AiToolManager, tools []*aitool.Tool) {
	current := make(map[string]bool, len(tools))
	for _, tool := range tools {
		manager.OverrideToolByName(tool)
		current[tool.Name] = true
	}
	for _, old := range b.tools {
		if !current[old.Name] {
			manager.RemoveToolByName(old.Name, old)
		}
	}
	b.tools = tools
}

func (s *MCPServerSession) UnmountMCPServer(name string) {
	name = strings.TrimSpace(name)
	b := s.binding(name)
	b.Lock()
	defer b.Unlock()
	s.unmountLocked(b, name)
}

func (s *MCPServerSession) unmountLocked(b *mcpBinding, name string) {
	s.closeBinding(b)
	if s.recordDocumentation != nil {
		s.recordDocumentation(name, "")
	}
}

func (s *MCPServerSession) closeBinding(b *mcpBinding) {
	b.replace(s.manager, nil)
	if b.client != nil {
		if err := b.client.Close(); err != nil {
			log.Debugf("close MCP server: %v", err)
		}
		b.client = nil
	}
}
