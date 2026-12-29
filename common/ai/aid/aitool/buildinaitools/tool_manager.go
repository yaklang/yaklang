package buildinaitools

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/samber/lo"

	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/ai/aid/aitool/buildinaitools/searchtools"
	"github.com/yaklang/yaklang/common/ai/aid/aitool/buildinaitools/yakscripttools"
	"github.com/yaklang/yaklang/common/ai/ytoken"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

const defaultRecentToolCacheMaxTokens = 30 * 1024

// RecentToolEntry records a recently used tool for directly_call_tool action.
type RecentToolEntry struct {
	Name          string `json:"name"`
	Description   string `json:"description"`
	SchemaSnippet string `json:"schema_snippet"`
	Usage         string `json:"usage"`
	Size          int    `json:"size"`
}

// RecentToolCacheMutation is the prompt-visible delta caused by an LRU update.
// Reuse carries the unchanged entry for journal recovery, but the Timeline
// normally records only its name. Deleted entries are immediate runtime evictions.
type RecentToolCacheMutation struct {
	Upsert  *RecentToolEntry
	Reuse   *RecentToolEntry
	Deleted []*RecentToolEntry
}

// AiToolManager 是工具管理器的默认实现
type AiToolManager struct {
	// The source getter stays immutable after construction. Replacements are
	// indexed by name so a refresh never retains a chain of obsolete clients.
	registryMu    sync.RWMutex
	overrides     map[string]*aitool.Tool // nil value masks a removed source tool
	overrideOrder []string

	// onlyTools is an explicit authority boundary; nil preserves ordinary lookup.
	onlyTools             map[string]*aitool.Tool
	toolsGetter           func() []*aitool.Tool
	toolEnabled           map[string]bool // 记录工具是否开启
	enableSearchTool      bool            // 是否开启工具搜索 (legacy)
	enableForgeSearchTool bool            // 是否开启forge工具搜索 (legacy)
	aiToolsSearcher       searchtools.AISearcher[*aitool.Tool]
	aiForgeSearcher       searchtools.AISearcher[*schema.AIForge]
	disableTools          map[string]struct{} // 禁用的工具列表 优先级最高
	searchTool            []*aitool.Tool
	forgeSearchTool       []*aitool.Tool
	noCacheTools          bool        // 是否不缓存工具
	enableAllTools        bool        // 是否开启所有工具
	disallowMCPServers    atomic.Bool // when true, hide MCP tools from search/list/lookup paths
	searchToolsMu         sync.Mutex
	restrictToTools       bool // when true, disabled names must not fall back to profile DB/plugin lookup

	recentToolsCache []*RecentToolEntry
	recentToolsMu    sync.Mutex
	maxCacheTokens   int
}

// ToolManagerOption 定义工具管理器的配置选项
type ToolManagerOption func(*AiToolManager)

// WithRecentToolCacheMaxTokens sets the recent-schema LRU budget. Non-positive
// values use the default. One oversized newest entry is retained for progress.
func WithRecentToolCacheMaxTokens(tokens int) ToolManagerOption {
	return func(m *AiToolManager) { m.maxCacheTokens = tokens }
}

// WithAIToolsSearcher 设置搜索器
func WithAIToolsSearcher(searcher searchtools.AISearcher[*aitool.Tool]) ToolManagerOption {
	return func(m *AiToolManager) {
		m.aiToolsSearcher = searcher
	}
}

// WithNoToolsCache 设置不缓存工具
func WithNoToolsCache() ToolManagerOption {
	return func(m *AiToolManager) {
		m.noCacheTools = true
	}
}

// WithEnableAllTools 设置开启所有工具
func WithEnableAllTools() ToolManagerOption {
	return func(m *AiToolManager) {
		m.enableAllTools = true
	}
}

// WithAiForgeSearcher 设置forge搜索器
func WithAiForgeSearcher(searcher searchtools.AISearcher[*schema.AIForge]) ToolManagerOption {
	return func(m *AiToolManager) {
		m.aiForgeSearcher = searcher
	}
}

func WithForgeSearchToolEnabled(enabled bool) ToolManagerOption {
	return func(m *AiToolManager) {
		m.enableForgeSearchTool = enabled
	}
}

func WithDisableTools(toolsName []string) ToolManagerOption {
	return func(m *AiToolManager) {
		if m.disableTools == nil {
			m.disableTools = make(map[string]struct{})
		}
		for _, name := range toolsName {
			m.disableTools[name] = struct{}{}
		}
	}
}

func WithExtendTools(tools []*aitool.Tool, suggested ...bool) ToolManagerOption {
	return func(m *AiToolManager) {
		var enable = len(suggested) > 0 && suggested[0]
		var allTools []*aitool.Tool
		if m.toolsGetter != nil {
			allTools = m.toolsGetter()
		}

		toolsMap := map[string]*aitool.Tool{}
		for _, tool := range allTools {
			toolsMap[tool.Name] = tool
		}

		var extTools []*aitool.Tool
		lo.ForEach(tools, func(tool *aitool.Tool, _ int) {
			if enable {
				m.EnableTool(tool.Name)
			}
			if _, ok := toolsMap[tool.Name]; !ok {
				extTools = append(extTools, tool)
			}
		})

		originGetter := m.toolsGetter
		m.toolsGetter = func() []*aitool.Tool {
			if originGetter == nil {
				return slices.Clone(extTools)
			}
			return append(slices.Clone(originGetter()), extTools...)
		}
	}
}

// WithEnabledTools 设置开启的工具列表
func WithEnabledTools(toolNames []string) ToolManagerOption {
	return func(m *AiToolManager) {
		toolEnabled := map[string]bool{}
		// 开启指定工具
		for _, name := range toolNames {
			toolEnabled[name] = true
		}
		m.toolEnabled = toolEnabled
	}
}

// WithToolEnabled 设置单个工具的开启状态
func WithToolEnabled(name string, enabled bool) ToolManagerOption {
	return func(m *AiToolManager) {
		m.toolEnabled[name] = enabled
	}
}

// WithSearchToolEnabled 设置是否开启工具搜索
func WithSearchToolEnabled(enabled bool) ToolManagerOption {
	return func(m *AiToolManager) {
		m.enableSearchTool = enabled
	}
}

// WithDisallowMCPServers hides MCP tools from search, prompt inventory, and name lookup.
func WithDisallowMCPServers(disallow bool) ToolManagerOption {
	return func(m *AiToolManager) {
		m.SetDisallowMCPServers(disallow)
	}
}

// WithOnlyTools restricts inventory and lookup to exact runtime-owned tool objects.
// No database, MCP, dynamic tool or later extension can expand this authority.
func WithOnlyTools(tools ...*aitool.Tool) ToolManagerOption {
	return func(m *AiToolManager) {
		m.onlyTools = make(map[string]*aitool.Tool, len(tools))
		for _, tool := range tools {
			if tool != nil {
				m.onlyTools[tool.Name] = tool
			}
		}
		m.enableSearchTool = false
		m.enableForgeSearchTool = false
		m.disallowMCPServers.Store(true)
	}
}

func NewToolManagerByToolGetter(getter func() []*aitool.Tool, options ...ToolManagerOption) *AiToolManager {
	manager := &AiToolManager{
		toolsGetter:           getter,
		toolEnabled:           make(map[string]bool),
		enableSearchTool:      true,
		enableForgeSearchTool: true,
	}

	// 应用选项
	for _, option := range options {
		option(manager)
	}

	return manager
}

// ForkForSession copies registry policy and recent-tool state for a private
// session without writing changes back to the caller's manager.
// The recent-tool cache is copied under its own lock.
// Tool definitions and dynamic source/searcher functions remain shared inputs.
func (m *AiToolManager) ForkForSession() *AiToolManager {
	if m == nil {
		return nil
	}
	m.registryMu.RLock()
	defer m.registryMu.RUnlock()
	getter := m.toolsGetter
	fork := &AiToolManager{
		overrides:     maps.Clone(m.overrides),
		overrideOrder: slices.Clone(m.overrideOrder),
		toolsGetter: func() []*aitool.Tool {
			if getter == nil {
				return nil
			}
			// Registry appends must not reuse the source getter's backing array.
			return append([]*aitool.Tool(nil), getter()...)
		},
		toolEnabled:           make(map[string]bool, len(m.toolEnabled)),
		enableSearchTool:      m.enableSearchTool,
		enableForgeSearchTool: m.enableForgeSearchTool,
		aiToolsSearcher:       m.aiToolsSearcher,
		aiForgeSearcher:       m.aiForgeSearcher,
		disableTools:          make(map[string]struct{}, len(m.disableTools)),
		noCacheTools:          m.noCacheTools,
		enableAllTools:        m.enableAllTools,
		restrictToTools:       m.restrictToTools,
		onlyTools:             maps.Clone(m.onlyTools),
		maxCacheTokens:        m.maxCacheTokens,
	}
	fork.disallowMCPServers.Store(m.disallowMCPServers.Load())
	for name, enabled := range m.toolEnabled {
		fork.toolEnabled[name] = enabled
	}
	for name := range m.disableTools {
		fork.disableTools[name] = struct{}{}
	}
	// Do not copy searchTool/forgeSearchTool: their cached callbacks can capture
	// this manager's getters and policy. Rebuild them against the fork instead.
	m.recentToolsMu.Lock()
	defer m.recentToolsMu.Unlock()
	for _, entry := range m.recentToolsCache {
		copy := *entry
		fork.recentToolsCache = append(fork.recentToolsCache, &copy)
	}
	return fork
}

// SetDisallowMCPServers updates MCP visibility policy and invalidates cached search tools.
func (m *AiToolManager) SetDisallowMCPServers(disallow bool) {
	if m == nil {
		return
	}
	m.searchToolsMu.Lock()
	defer m.searchToolsMu.Unlock()
	m.disallowMCPServers.Store(disallow)
	m.searchTool = nil
}

// DisallowMCPServers reports whether MCP tools are hidden from this manager.
func (m *AiToolManager) DisallowMCPServers() bool {
	if m == nil {
		return false
	}
	return m.disallowMCPServers.Load()
}

// NewToolManager 创建一个新的默认工具管理器实例
func NewToolManager(options ...ToolManagerOption) *AiToolManager {
	basicToolsOptions := []ToolManagerOption{
		WithExtendTools(GetBasicBuildInTools(), true),
	} // 默认开启基础工具
	options = append(basicToolsOptions, options...)

	manager := NewToolManagerByToolGetter(GetAllTools, options...) //候选工具由GetAllTools提供
	if manager.enableAllTools {
		manager = NewToolManagerByToolGetter(func() []*aitool.Tool {
			return GetAllToolsDynamically(consts.GetGormProfileDatabase())
		}, options...)
	}
	return manager
}

func (m *AiToolManager) safeToolsGetter() []*aitool.Tool {
	return m.registryTools(false)
}

// Call dynamic providers outside the lock. Merge the source and apply policy
// under a single read lock so readers never see half of a replacement.
func (m *AiToolManager) registryTools(enabledOnly bool) []*aitool.Tool {
	if m.onlyTools != nil {
		var result []*aitool.Tool
		for _, tool := range m.onlyTools {
			if tool != nil && schema.AIToolDeprecationError(tool.Name) == nil {
				result = append(result, tool)
			}
		}
		sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })
		return result
	}
	var source []*aitool.Tool
	if m.toolsGetter != nil {
		source = m.toolsGetter()
	}
	m.registryMu.RLock()
	defer m.registryMu.RUnlock()
	disallowMCP := m.disallowMCPServers.Load()
	result := make([]*aitool.Tool, 0, len(source)+len(m.overrideOrder))
	seen := make(map[string]bool, len(m.overrides))
	add := func(tool *aitool.Tool) {
		if tool == nil || schema.AIToolDeprecationError(tool.Name) != nil {
			return
		}
		if _, disabled := m.disableTools[tool.Name]; disabled || disallowMCP && IsMCPRelatedToolName(tool.Name) {
			return
		}
		if !enabledOnly || m.enableAllTools || m.toolEnabled[tool.Name] {
			result = append(result, tool)
		}
	}
	for _, tool := range source {
		if tool == nil {
			continue
		}
		if replacement, ok := m.overrides[tool.Name]; ok {
			if !seen[tool.Name] {
				seen[tool.Name] = true
				add(replacement)
			}
		} else {
			add(tool)
		}
	}
	for _, name := range m.overrideOrder {
		if !seen[name] {
			add(m.overrides[name])
		}
	}
	return result
}

// GetEnableTools 获取所有可用的工具
func (m *AiToolManager) GetEnableTools() ([]*aitool.Tool, error) {
	enabledTools := m.registryTools(true)
	if m.onlyTools != nil {
		return enabledTools, nil
	}
	m.registryMu.RLock()
	search, forgeSearch := m.enableSearchTool, m.enableForgeSearchTool
	m.registryMu.RUnlock()
	if search {
		tool, err := m.getSearchTools()
		if err != nil {
			log.Errorf("getSearchTools err: %v", err)
		}
		if !utils.IsNil(tool) {
			enabledTools = append(enabledTools, tool...)
		}
	}
	if forgeSearch {
		tool, err := m.getForgeSearchTools()
		if err != nil {
			log.Errorf("getForgeSearchTools err: %v", err)
		}
		if !utils.IsNil(tool) {
			enabledTools = append(enabledTools, tool...)
		}
	}
	return enabledTools, nil
}

func (m *AiToolManager) getForgeSearchTools() ([]*aitool.Tool, error) {
	m.searchToolsMu.Lock()
	defer m.searchToolsMu.Unlock()
	if m.forgeSearchTool == nil {
		// aiforge search tools
		aiforgeSearchTools, err := searchtools.CreateAISearchTools(m.aiForgeSearcher, func() []*schema.AIForge {
			forgeList, err := yakit.GetAllAIForge(consts.GetGormProfileDatabase())
			if err != nil {
				log.Errorf("get all ai forge error: %v", err)
			}
			return forgeList
		}, searchtools.SearchForgeName, false)
		if err != nil {
			return nil, utils.Errorf("create ai forge search tools: %v", err)
		}
		m.forgeSearchTool = aiforgeSearchTools
	}
	return m.forgeSearchTool, nil
}

func (m *AiToolManager) getSearchTools() ([]*aitool.Tool, error) {
	m.searchToolsMu.Lock()
	defer m.searchToolsMu.Unlock()
	if m.searchTool == nil {
		var err error
		// ai tool search tools
		aiToolSearchTools, err := searchtools.CreateAISearchTools(
			m.aiToolsSearcher,
			m.safeToolsGetter,
			searchtools.SearchToolName,
			!m.disallowMCPServers.Load(),
		)
		if err != nil {
			log.Error(err)
		}
		m.searchTool = aiToolSearchTools
	}
	return m.searchTool, nil
}

// GetToolByName 通过工具名获取特定工具
func (m *AiToolManager) GetToolByName(name string) (*aitool.Tool, error) {
	if err := schema.AIToolDeprecationError(name); err != nil {
		return nil, err
	}
	if m.onlyTools != nil {
		if tool, ok := m.onlyTools[name]; ok {
			return tool, nil
		}
		return nil, fmt.Errorf("tool %q is outside the runtime capability set", name)
	}
	if m.disallowMCPServers.Load() && IsMCPRelatedToolName(name) {
		return nil, fmt.Errorf("MCP servers are disabled for this runtime")
	}
	tools, err := m.GetEnableTools()
	if err != nil {
		return nil, err
	}
	for _, tool := range tools {
		if tool.Name == name {
			return tool, nil
		}
	}
	// A restricted Session must fail closed here. Falling through to the profile
	// DB, YakScript plugin, or cached MCP lookups would bypass toolEnabled and
	// let a model invoke a local builtin such as read_file by name even though
	// the prompt inventory correctly exposed only the injected Session MCP set.
	m.registryMu.RLock()
	restricted := m.restrictToTools
	override, changed := m.overrides[name]
	m.registryMu.RUnlock()
	if changed && override == nil {
		return nil, fmt.Errorf("tool %q was removed from this session", name)
	}
	if restricted {
		return nil, fmt.Errorf("tool [%v] is outside the restricted tool set", name)
	}

	db := consts.GetGormProfileDatabase()

	// 从 ai_yak_tools 数据库中查找工具
	toolFromDB, err := yakit.GetAIYakTool(db, name)
	if err == nil {
		convertedTools := yakscripttools.ConvertTools([]*schema.AIYakTool{toolFromDB})
		if len(convertedTools) > 0 {
			return convertedTools[0], nil
		}
		log.Errorf("convert tool [%s] from ai_yak_tools database failed", name)
	}

	// 从 yak_scripts 数据库中查找 enable_for_ai=true 的 Yakit 插件
	scriptFromDB, scriptErr := yakit.GetYakScriptByNameForAI(db, name)
	if scriptErr == nil {
		convertedTool, convertErr := yakscripttools.ConvertYakScriptPlugin(scriptFromDB)
		if convertErr == nil && convertedTool != nil {
			return convertedTool, nil
		}
		if convertErr != nil {
			log.Errorf("convert YakScript plugin [%s] failed: %v", name, convertErr)
		}
	}

	// Look up cached MCP tool metadata using the compound name "mcp_{server}_{tool}".
	// Skip when MCP servers are disabled for this runtime.
	if !m.disallowMCPServers.Load() {
		mcpCfg, mcpErr := yakit.GetMCPServerToolConfigByFullName(db, name)
		if mcpErr == nil && mcpCfg.Enable && mcpCfg.Description != "" {
			stub := buildStubToolFromMCPCache(name, mcpCfg)
			if stub != nil {
				return stub, nil
			}
		}
	}

	return nil, fmt.Errorf("cannot find [%v] in ai_yak_tools, yak_scripts, mcp cache, or enabled tools", name)
}

// SearchTools 通过字符串搜索相关工具
func (m *AiToolManager) SearchTools(method string, query string) ([]*aitool.Tool, error) {
	if m.onlyTools != nil {
		return nil, fmt.Errorf("dynamic tool discovery is disabled for this runtime")
	}
	m.registryMu.RLock()
	enabled, searcher := m.enableSearchTool, m.aiToolsSearcher
	m.registryMu.RUnlock()
	if !enabled || searcher == nil {
		return nil, fmt.Errorf("工具搜索功能已被禁用")
	}
	res, err := searcher(query, m.safeToolsGetter())
	if err != nil {
		return nil, err
	}
	return lo.Filter(res, func(tool *aitool.Tool, _ int) bool {
		return tool != nil && schema.AIToolDeprecationError(tool.Name) == nil
	}), nil
}

// EnableTool 开启单个工具
func (m *AiToolManager) EnableTool(name string) {
	m.registryMu.Lock()
	defer m.registryMu.Unlock()
	m.enableToolLocked(name)
}

func (m *AiToolManager) enableToolLocked(name string) {
	m.toolEnabled[name] = true
	delete(m.disableTools, name)
}

// DisableTool 关闭单个工具
func (m *AiToolManager) DisableTool(name string) {
	m.registryMu.Lock()
	defer m.registryMu.Unlock()
	m.disableToolLocked(name)
}

func (m *AiToolManager) disableToolLocked(name string) {
	m.toolEnabled[name] = false
	if m.disableTools == nil {
		m.disableTools = make(map[string]struct{})
	}
	m.disableTools[name] = struct{}{}
}

func (m *AiToolManager) overrideLocked(tool *aitool.Tool) {
	if m.overrides == nil {
		m.overrides = make(map[string]*aitool.Tool)
	}
	if m.overrides[tool.Name] == nil {
		m.overrideOrder = append(m.overrideOrder, tool.Name)
	}
	m.overrides[tool.Name] = tool
	m.enableToolLocked(tool.Name)
}

func (m *AiToolManager) AppendTools(tools ...*aitool.Tool) error {
	_, err := m.appendTools(false, tools...)
	return err
}

// AppendScopedTool admits a call-scoped tool without overriding explicit
// denials or expanding an already restricted inventory.
func (m *AiToolManager) AppendScopedTool(tool *aitool.Tool) (bool, error) {
	if tool == nil || m.onlyTools != nil {
		return false, nil
	}
	return m.appendTools(true, tool)
}

func (m *AiToolManager) appendTools(scoped bool, tools ...*aitool.Tool) (bool, error) {
	source := make(map[string]bool)
	if m.toolsGetter != nil {
		for _, t := range m.toolsGetter() {
			if t != nil {
				source[t.Name] = true
			}
		}
	}
	m.registryMu.Lock()
	defer m.registryMu.Unlock()
	for _, t := range tools {
		if t == nil {
			continue
		}
		if scoped {
			_, disabled := m.disableTools[t.Name]
			enabled, exists := m.toolEnabled[t.Name]
			if disabled || (exists || m.restrictToTools) && !enabled {
				return false, nil
			}
		}
		current, changed := m.overrides[t.Name]
		if current != nil || !changed && source[t.Name] {
			if scoped {
				return false, fmt.Errorf("scoped tool %q conflicts with an existing tool", t.Name)
			}
			m.enableToolLocked(t.Name)
			continue
		}
		m.overrideLocked(t)
	}
	return true, nil
}

// RestrictToTools confines the manager to exactly the named tools: it clears the
// "enable all" shortcut and both searchers, then enables only the given names.
// Session-scoped MCP mounts use this so the agent cannot reach builtin/profile
// tools (e.g. the local "ssa-risk" yak tool) and is limited to the injected set.
func (m *AiToolManager) RestrictToTools(names ...string) {
	if m == nil {
		return
	}
	m.registryMu.Lock()
	defer m.registryMu.Unlock()
	m.enableAllTools = false
	m.enableSearchTool = false
	m.enableForgeSearchTool = false
	m.restrictToTools = true
	enabled := make(map[string]bool, len(names))
	for _, name := range names {
		enabled[name] = true
	}
	m.toolEnabled = enabled
}

// OverrideToolByName replaces all tools with the given name, keeping only the new one.
// If no tool with that name exists, the new tool is appended.
func (m *AiToolManager) OverrideToolByName(newTool *aitool.Tool) {
	m.registryMu.Lock()
	defer m.registryMu.Unlock()
	m.overrideLocked(newTool)
}

// RemoveToolByName drops a name, optionally only if it is still the exact
// registration installed by the caller. A stale connection cannot remove
// another server's replacement.
func (m *AiToolManager) RemoveToolByName(name string, expected ...*aitool.Tool) {
	if name == "" {
		return
	}
	m.registryMu.Lock()
	defer m.registryMu.Unlock()
	if len(expected) > 0 && m.overrides[name] != expected[0] {
		return
	}
	if m.overrides == nil {
		m.overrides = make(map[string]*aitool.Tool)
	}
	m.overrides[name] = nil
	m.overrideOrder = slices.DeleteFunc(m.overrideOrder, func(n string) bool { return n == name })
	m.disableToolLocked(name)
	m.recentToolsMu.Lock()
	defer m.recentToolsMu.Unlock()
	m.recentToolsCache = slices.DeleteFunc(m.recentToolsCache, func(t *RecentToolEntry) bool { return t.Name == name })
}

func (m *AiToolManager) EnableAIToolSearch(searcher searchtools.AISearcher[*aitool.Tool]) error {
	m.searchToolsMu.Lock()
	defer m.searchToolsMu.Unlock()
	m.registryMu.Lock()
	defer m.registryMu.Unlock()
	m.searchTool = nil
	m.enableSearchTool = true
	m.aiToolsSearcher = searcher
	return nil
}

func (m *AiToolManager) EnableAIForgeSearch(searcher searchtools.AISearcher[*schema.AIForge]) error {
	m.searchToolsMu.Lock()
	defer m.searchToolsMu.Unlock()
	m.registryMu.Lock()
	defer m.registryMu.Unlock()
	m.forgeSearchTool = nil
	m.enableForgeSearchTool = true
	m.aiForgeSearcher = searcher
	return nil
}

func (m *AiToolManager) getMaxCacheTokens() int {
	if m.maxCacheTokens > 0 {
		return m.maxCacheTokens
	}
	return defaultRecentToolCacheMaxTokens
}

func (m *AiToolManager) GetRecentToolCacheMaxTokens() int {
	return m.getMaxCacheTokens()
}

func (m *AiToolManager) totalCacheSize() int {
	total := 0
	for _, entry := range m.recentToolsCache {
		total += entry.Size
	}
	return total
}

// AddRecentlyUsedTool caches a tool for later directly_call_tool usage.
// Duplicates are moved to the tail (most recent); FIFO eviction when over budget.
func (m *AiToolManager) AddRecentlyUsedTool(tool *aitool.Tool) RecentToolCacheMutation {
	return m.AddRecentlyUsedToolForMode(tool, true)
}

// AddRecentlyUsedToolForMode renders examples for the consuming loop protocol.
func (m *AiToolManager) AddRecentlyUsedToolForMode(tool *aitool.Tool, native bool) RecentToolCacheMutation {
	var mutation RecentToolCacheMutation
	if tool == nil {
		return mutation
	}
	m.recentToolsMu.Lock()
	defer m.recentToolsMu.Unlock()

	return m.addRecentlyUsedToolLocked(tool, native)
}

func (m *AiToolManager) addRecentlyUsedToolLocked(tool *aitool.Tool, native bool) RecentToolCacheMutation {
	return m.addRecentToolEntryLocked(newRecentToolEntry(tool, native))
}

func (m *AiToolManager) addRecentToolEntryLocked(newEntry *RecentToolEntry) RecentToolCacheMutation {
	var mutation RecentToolCacheMutation
	name := newEntry.Name
	if schema.AIToolDeprecationError(name) != nil {
		return mutation
	}

	// remove existing entry with same name (will be re-appended at tail)
	filtered := make([]*RecentToolEntry, 0, len(m.recentToolsCache))
	var previous *RecentToolEntry
	for _, e := range m.recentToolsCache {
		if e.Name != name {
			filtered = append(filtered, e)
		} else {
			previous = e
		}
	}
	m.recentToolsCache = filtered

	m.recentToolsCache = append(m.recentToolsCache, newEntry)
	if previous == nil || previous.Description != newEntry.Description || previous.SchemaSnippet != newEntry.SchemaSnippet || previous.Usage != newEntry.Usage {
		cp := *newEntry
		mutation.Upsert = &cp
	} else {
		cp := *newEntry
		mutation.Reuse = &cp
	}

	maxTokens := m.getMaxCacheTokens()
	for m.totalCacheSize() > maxTokens && len(m.recentToolsCache) > 1 {
		evicted := m.recentToolsCache[0]
		m.recentToolsCache = m.recentToolsCache[1:]
		if evicted != nil && evicted.Name != name {
			cp := *evicted
			mutation.Deleted = append(mutation.Deleted, &cp)
		}
	}
	return mutation
}

// RestoreRecentlyUsedTools replaces runtime membership in oldest-to-newest order.
// It does not append journal events; the session owner reconciles the returned
// bounded snapshot with its persisted Timeline. Returned entries are copies.
func (m *AiToolManager) RestoreRecentlyUsedTools(tools []*aitool.Tool) []*RecentToolEntry {
	return m.RestoreRecentlyUsedToolsForMode(tools, true)
}

func (m *AiToolManager) RestoreRecentlyUsedToolsForMode(tools []*aitool.Tool, native bool) []*RecentToolEntry {
	m.recentToolsMu.Lock()
	defer m.recentToolsMu.Unlock()
	m.recentToolsCache = nil
	for _, tool := range tools {
		if tool != nil {
			m.addRecentlyUsedToolLocked(tool, native)
		}
	}
	entries := make([]*RecentToolEntry, 0, len(m.recentToolsCache))
	for _, entry := range m.recentToolsCache {
		cp := *entry
		entries = append(entries, &cp)
	}
	return entries
}

// RenderRecentToolEntryForPromotion renders one stable, params-only schema.
// Collection ordering and the shared routing instructions are owned by the
// Timeline promoted-state projection.
func RenderRecentToolEntryForPromotion(entry *RecentToolEntry) string {
	if entry == nil {
		return ""
	}
	return strings.TrimSpace(utils.MustRenderTemplate(recentToolEntryTemplate, map[string]interface{}{
		"Name":                 entry.Name,
		"Nonce":                RecentToolCacheStableNonce,
		"Description":          entry.Description,
		"DisplaySchemaSnippet": renderDirectlyCallParamsSchema(entry.SchemaSnippet),
		"Usage":                entry.Usage,
	}))
}

func (m *AiToolManager) IsRecentlyUsedTool(name string) bool {
	m.recentToolsMu.Lock()
	defer m.recentToolsMu.Unlock()
	for _, e := range m.recentToolsCache {
		if e.Name == name {
			return true
		}
	}
	return false
}

func (m *AiToolManager) GetRecentToolNames() []string {
	m.recentToolsMu.Lock()
	defer m.recentToolsMu.Unlock()
	names := make([]string, 0, len(m.recentToolsCache))
	for _, e := range m.recentToolsCache {
		names = append(names, e.Name)
	}
	return names
}

func (m *AiToolManager) HasRecentlyUsedTools() bool {
	m.recentToolsMu.Lock()
	defer m.recentToolsMu.Unlock()
	return len(m.recentToolsCache) > 0
}

// RecentToolCacheStableNonce is a literal suffix shared by cache rendering
// and text-mode parameter parsing. It never authorizes aiprojection splitting.
const RecentToolCacheStableNonce = "[current-nonce]"

const recentToolEntryTemplate = `<|TOOL_{{ .Name }}_{{ .Nonce }}|>
## Tool: {{ .Name }}
Description: {{ .Description }}
Direct Params Schema (for directly_call_tool only):
Pass this object as directly_call_tool_params; do not add an action/tool wrapper.
{{ .DisplaySchemaSnippet }}
{{ if .Usage }}__USAGE__: {{ .Usage }}
{{ end }}<|TOOL_{{ .Name }}_END_{{ .Nonce }}|>
`

func extractDirectlyCallParamsSchema(schemaSnippet string) aitool.InvokeParams {
	if strings.TrimSpace(schemaSnippet) == "" {
		return nil
	}

	var fullSchema aitool.InvokeParams
	if err := json.Unmarshal([]byte(schemaSnippet), &fullSchema); err != nil {
		return nil
	}

	properties := fullSchema.GetObject("properties")
	if properties.GetObject("@action").GetString("const") == "call-tool" && properties.GetObject("tool").GetString("const") != "" {
		if paramsSchema := properties.GetObject("params"); len(paramsSchema) > 0 {
			return paramsSchema
		}
	}

	if fullSchema.GetString("type") == "object" {
		return fullSchema
	}

	return nil
}

func extractDirectlyCallParamNamesFromSchema(schemaSnippet string) []string {
	paramsSchema := extractDirectlyCallParamsSchema(schemaSnippet)
	if len(paramsSchema) == 0 {
		return nil
	}

	properties := paramsSchema.GetObject("properties")
	if len(properties) == 0 {
		return nil
	}

	names := make([]string, 0, len(properties))
	for key := range properties {
		names = append(names, key)
	}
	sort.Strings(names)
	return names
}

func renderDirectlyCallParamsSchema(schemaSnippet string) string {
	paramsSchema := extractDirectlyCallParamsSchema(schemaSnippet)
	if len(paramsSchema) == 0 {
		return schemaSnippet
	}

	// Preserve the entire parameter contract, including allOf/oneOf/$defs and
	// descriptions. Output-protocol instructions belong to the loop, not here.
	// encoding/json sorts map keys, keeping the rendered bytes deterministic.
	jsonBytes, err := json.MarshalIndent(paramsSchema, "", "  ")
	if err != nil {
		return schemaSnippet
	}
	return string(jsonBytes)
}

func (m *AiToolManager) GetRecentToolParamNames() []string {
	m.recentToolsMu.Lock()
	defer m.recentToolsMu.Unlock()
	return m.getRecentToolParamNamesLocked()
}

func (m *AiToolManager) getRecentToolParamNamesLocked() []string {
	if len(m.recentToolsCache) == 0 {
		return nil
	}

	seen := make(map[string]struct{})
	names := make([]string, 0)
	for _, entry := range m.recentToolsCache {
		for _, paramName := range extractDirectlyCallParamNamesFromSchema(entry.SchemaSnippet) {
			if _, ok := seen[paramName]; ok {
				continue
			}
			seen[paramName] = struct{}{}
			names = append(names, paramName)
		}
	}
	sort.Strings(names)
	return names
}

func (m *AiToolManager) GetRecentToolParamNamesByTool(name string) []string {
	m.recentToolsMu.Lock()
	for _, entry := range m.recentToolsCache {
		if entry.Name == name {
			paramNames := extractDirectlyCallParamNamesFromSchema(entry.SchemaSnippet)
			m.recentToolsMu.Unlock()
			return paramNames
		}
	}
	m.recentToolsMu.Unlock()

	tool, err := m.GetToolByName(name)
	if err != nil || tool == nil {
		return nil
	}
	return extractDirectlyCallParamNamesFromSchema(tool.ToJSONSchemaString())
}

// BuildStubToolFromMCPCachePublic is the exported wrapper for buildStubToolFromMCPCache.
// Use this when pre-loading MCP stubs from outside the package (e.g., aireact).
func BuildStubToolFromMCPCachePublic(fullName string, cfg *schema.MCPServerToolConfig) *aitool.Tool {
	return buildStubToolFromMCPCache(fullName, cfg)
}

// buildStubToolFromMCPCache constructs a minimal aitool.Tool from cached MCP metadata.
// The stub carries a real Callback that returns TOOL_INITIALIZING so the AI receives a
// meaningful error and can fall back gracefully. If the MCP server comes back online,
// the live tool (with a real network Callback) takes precedence via the in-memory tool
// list populated by loadMCPServers.
func buildStubToolFromMCPCache(fullName string, cfg *schema.MCPServerToolConfig) *aitool.Tool {
	serverName := cfg.ServerName
	toolName := cfg.ToolName

	// Normalize description to match live tool format: [MCP:server] desc.
	desc := cfg.Description
	prefix := fmt.Sprintf("[MCP:%s] ", serverName)
	if desc == "" {
		desc = fmt.Sprintf("[MCP:%s] Tool from MCP server: %s (not yet connected)", serverName, serverName)
	} else if !strings.HasPrefix(desc, prefix) {
		desc = prefix + desc
	}

	opts := []aitool.ToolOption{
		aitool.WithMCPPendingStub(true),
		aitool.WithDescription(desc),
		aitool.WithKeywords([]string{"mcp", serverName, toolName, "external", "remote"}),
		aitool.WithVerboseName(fmt.Sprintf("%s", toolName)),
		aitool.WithVerboseNameZh(fmt.Sprintf("%s", toolName)),
		// Callback returns a retryable error so AI can degrade gracefully
		// instead of crashing when the MCP server is still initializing.
		aitool.WithSimpleCallback(func(params aitool.InvokeParams, stdout io.Writer, stderr io.Writer) (any, error) {
			msg := fmt.Sprintf(
				"MCP tool %q (server: %s) is not yet available — the MCP server is still connecting or unreachable. "+
					"Please try a different approach or wait for the server to become ready.",
				toolName, serverName,
			)
			fmt.Fprintln(stderr, msg)
			return nil, utils.Errorf("%s %s", MCPToolInitializingErrPrefix, msg)
		}),
	}

	// Reconstruct parameters from cached JSON.
	if cfg.ParamsJSON != "" && cfg.ParamsJSON != "[]" {
		type paramEntry struct {
			Name        string `json:"name"`
			Type        string `json:"type"`
			Description string `json:"description"`
			Default     string `json:"default"`
			Required    bool   `json:"required"`
		}
		var entries []paramEntry
		if err := json.Unmarshal([]byte(cfg.ParamsJSON), &entries); err == nil {
			for _, e := range entries {
				name := e.Name
				paramOpts := []aitool.PropertyOption{
					aitool.WithParam_Description(e.Description),
				}
				if e.Required {
					paramOpts = append(paramOpts, aitool.WithParam_Required(true))
				}
				if e.Default != "" {
					paramOpts = append(paramOpts, aitool.WithParam_Default(e.Default))
				}
				// Cached params are serialized as string type; numeric/boolean params
				// will still work since MCP arguments are passed as interface{} values.
				opts = append(opts, aitool.WithStringParam(name, paramOpts...))
			}
		}
	}

	tool := aitool.NewWithoutCallback(fullName, opts...)
	return tool
}

// PreloadRecentlyUsedToolForMode admits optional schemas without evicting the
// working set. Admission and insertion share one lock; an oversized preload is
// skipped rather than relying on the ordinary single-oversized-entry fallback.
func (m *AiToolManager) PreloadRecentlyUsedToolForMode(tool *aitool.Tool, native bool) RecentToolCacheMutation {
	if tool == nil {
		return RecentToolCacheMutation{}
	}
	m.recentToolsMu.Lock()
	defer m.recentToolsMu.Unlock()
	candidate := newRecentToolEntry(tool, native)
	total := m.totalCacheSize() + candidate.Size
	for _, entry := range m.recentToolsCache {
		if entry.Name == candidate.Name {
			total -= entry.Size
		}
	}
	if total > m.getMaxCacheTokens() {
		return RecentToolCacheMutation{}
	}
	return m.addRecentToolEntryLocked(candidate)
}

func newRecentToolEntry(tool *aitool.Tool, native bool) *RecentToolEntry {
	name := tool.GetName()
	desc := tool.GetDescription()
	schemaStr := tool.ToJSONSchemaString()
	usage := tool.GetUsage()
	renderedUsage, err := aitool.RenderUsageForMode(usage, native)
	if err != nil {
		log.Warnf("cannot render Usage for cached tool %q: %v", name, err)
		renderedUsage = ""
	}
	size := ytoken.CalcTokenCount(name) + ytoken.CalcTokenCount(desc) + ytoken.CalcTokenCount(schemaStr) + ytoken.CalcTokenCount(renderedUsage)

	return &RecentToolEntry{Name: name, Description: desc, SchemaSnippet: schemaStr, Usage: renderedUsage, Size: size}
}
