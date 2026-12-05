package reactloops

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon/aiskillloader"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/ai/aid/aitool/buildinaitools"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

const CapabilityCatalogChunkSize = 30 * 1024

type CapabilityDetail struct {
	CapabilityName string `json:"capability_name"`
	CapabilityType string `json:"capability_type"`
	Description    string `json:"description"`
}

type CapabilitySearchInput struct {
	Query                   string
	Queries                 []string
	RecommendedCapabilities []string
	IncludeCatalogMatch     bool
	Limit                   int
}

type CapabilitySearchResult struct {
	SearchResultsMarkdown string
	ContextEnrichment     string

	MatchedToolNames      []string
	MatchedForgeNames     []string
	MatchedSkillNames     []string
	MatchedFocusModeNames []string

	RecommendedCapabilities []string
	CatalogMatchedNames     []string
	Details                 []CapabilityDetail
}

var capabilityTypeUsageGuides = map[string]string{
	"tool":       "本轮已广告工具专用 action 时，直接按其 Schema 填参调用；使用通用工具入口时，`require_tool` 仅加载定义，随后用 `directly_call_tool` 执行；已有 Schema 直接复用。/ Invoke an advertised dedicated action with its schema-defined arguments; otherwise use require_tool only to load the schema, then execute via directly_call_tool. Reuse a visible schema.",
	"mcp-tool":   "MCP 工具使用完整名称 mcp_{server}_{tool}；`require_tool` 仅加载定义，不执行，按 Schema 用 `directly_call_tool` 执行；若已广告同名专用 action 则直接调用该 action。/ Use the full MCP tool name. require_tool only loads its schema; execute via directly_call_tool, or invoke an advertised dedicated action.",
	"forge":      "通过 `require_ai_blueprint` 调用蓝图，由蓝图系统负责自动化执行编排。/ Use `require_ai_blueprint` to execute the blueprint workflow.",
	"skill":      "技能会被自动加载到上下文中，提供特定领域的知识和方法指引。/ Skills are auto-loaded into context.",
	"focus_mode": "通过 `load_capability` 的 `capability_identifier` 指定能力标识进入专注模式，内部按本轮广告的 action 执行。/ Use load_capability with capability_identifier to enter focus mode, then follow that mode's advertised actions.",
}

var capabilityTypeLabels = map[string]string{
	"tool":       "Tools (工具)",
	"mcp-tool":   "MCP Tools (外部 MCP 工具)",
	"forge":      "Forges / Blueprints (AI 蓝图)",
	"skill":      "Skills (技能)",
	"focus_mode": "Focus Modes (专注模式)",
}

var capabilityTypeOrder = []string{"tool", "mcp-tool", "forge", "skill", "focus_mode"}

func SearchCapabilities(r aicommon.AIInvokeRuntime, loop *ReActLoop, input CapabilitySearchInput) (*CapabilitySearchResult, error) {
	queries := normalizeCapabilityStrings(append([]string{input.Query}, input.Queries...))
	if len(queries) == 0 {
		return &CapabilitySearchResult{}, nil
	}
	limit := input.Limit
	if limit <= 0 {
		limit = 10
	}

	result := &CapabilitySearchResult{}
	var markdown strings.Builder
	markdown.WriteString(fmt.Sprintf("## Capability Search Results for: %s\n\n", strings.Join(queries, " | ")))

	for _, query := range queries {
		keywords := normalizeCapabilityStrings(strings.Fields(query))
		if len(keywords) == 0 {
			continue
		}
		searchToolsAndForges(r, loop, query, keywords, limit, result, &markdown)
		searchSkillsFromLoader(r, query, limit, result, &markdown)
		searchFocusModes(query, result, &markdown)
	}

	if input.IncludeCatalogMatch {
		catalog := BuildCapabilityCatalog(r)
		matched := MatchIdentifiersFromCapabilityCatalog(r, catalog, strings.Join(queries, " "))
		if len(matched) > 0 {
			verified := VerifyCapabilityIdentifiers(loop, matched)
			result.CatalogMatchedNames = verified
			if len(verified) > 0 {
				markdown.WriteString("### Pre-matched from Capability Catalog\n")
				markdown.WriteString(strings.Join(verified, ","))
				markdown.WriteString("\n\n")
			}
		}
	}

	result.MatchedToolNames = normalizeCapabilityStrings(result.MatchedToolNames)
	result.MatchedForgeNames = normalizeCapabilityStrings(result.MatchedForgeNames)
	result.MatchedSkillNames = normalizeCapabilityStrings(result.MatchedSkillNames)
	result.MatchedFocusModeNames = normalizeCapabilityStrings(result.MatchedFocusModeNames)
	result.Details = dedupeCapabilityDetails(result.Details)

	recommended := normalizeCapabilityStrings(append(input.RecommendedCapabilities, result.CatalogMatchedNames...))
	recommended = VerifyCapabilityIdentifiers(loop, recommended)
	if len(recommended) == 0 {
		recommended = normalizeCapabilityStrings(append(
			append(append([]string{}, result.MatchedToolNames...), result.MatchedForgeNames...),
			append(result.MatchedSkillNames, result.MatchedFocusModeNames...)...,
		))
	}
	result.RecommendedCapabilities = recommended

	recSet := make(map[string]bool, len(recommended))
	for _, name := range recommended {
		recSet[name] = true
	}
	result.ContextEnrichment = BuildCapabilityEnrichmentMarkdown(result.Details, recSet)
	result.SearchResultsMarkdown = strings.TrimSpace(markdown.String())
	return result, nil
}

func ApplyCapabilitySearchResult(r aicommon.AIInvokeRuntime, loop *ReActLoop, result *CapabilitySearchResult) {
	if r == nil || loop == nil || result == nil {
		return
	}
	if result.SearchResultsMarkdown != "" {
		loop.Set("capability_search_results", result.SearchResultsMarkdown)
	}
	if result.ContextEnrichment != "" {
		loop.Set("capability_context_enrichment", result.ContextEnrichment)
	}
	if len(result.MatchedToolNames) > 0 {
		loop.Set("matched_tool_names", strings.Join(result.MatchedToolNames, ","))
	}
	if len(result.MatchedForgeNames) > 0 {
		loop.Set("matched_forge_names", strings.Join(result.MatchedForgeNames, ","))
	}
	if len(result.MatchedSkillNames) > 0 {
		loop.Set("matched_skill_names", strings.Join(result.MatchedSkillNames, ","))
	}
	if len(result.MatchedFocusModeNames) > 0 {
		loop.Set("matched_loop_names", strings.Join(result.MatchedFocusModeNames, ","))
	}
	if len(result.RecommendedCapabilities) > 0 {
		loop.Set("recommended_capabilities", strings.Join(result.RecommendedCapabilities, ","))
		PreloadSingleRecommendedTool(loop, result.RecommendedCapabilities)
	}
	PopulateExtraCapabilitiesFromCapabilitySearchResult(r, loop, result)
}

func PopulateExtraCapabilitiesFromCapabilitySearchResult(r aicommon.AIInvokeRuntime, loop *ReActLoop, result *CapabilitySearchResult) {
	if r == nil || loop == nil || result == nil {
		return
	}
	ecm := loop.GetExtraCapabilities()
	if ecm == nil {
		return
	}

	cfg := r.GetConfig()
	if len(result.MatchedToolNames) > 0 {
		toolMgr := cfg.GetAiToolManager()
		if toolMgr != nil {
			for _, name := range result.MatchedToolNames {
				tool, err := toolMgr.GetToolByName(name)
				if err != nil {
					log.Debugf("capability search: skip tool %q: %v", name, err)
					continue
				}
				ecm.AddTools(tool)
			}
		}
	}

	if len(result.MatchedForgeNames) > 0 && IsPlanAndExecAllowed(loop, r) {
		type forgeManagerProvider interface {
			GetAIForgeManager() aicommon.AIForgeFactory
		}
		if provider, ok := cfg.(forgeManagerProvider); ok {
			forgeMgr := provider.GetAIForgeManager()
			if forgeMgr != nil {
				for _, name := range result.MatchedForgeNames {
					forge, err := forgeMgr.GetAIForge(name)
					if err != nil {
						log.Debugf("capability search: skip forge %q: %v", name, err)
						continue
					}
					ecm.AddForges(ExtraForgeInfo{
						Name:        forge.ForgeName,
						VerboseName: forge.ForgeVerboseName,
						Description: forge.Description,
					})
				}
			}
		}
	}

	if len(result.MatchedSkillNames) > 0 {
		type skillLoaderProvider interface {
			GetSkillLoader() aiskillloader.SkillLoader
		}
		if provider, ok := cfg.(skillLoaderProvider); ok {
			skillLoader := provider.GetSkillLoader()
			if skillLoader != nil && skillLoader.HasSkills() {
				for _, name := range result.MatchedSkillNames {
					meta, err := aiskillloader.LookupSkillMeta(skillLoader, name)
					if err != nil || meta == nil {
						log.Debugf("capability search: skip skill %q: %v", name, err)
						continue
					}
					AddUnloadedSkillsToExtraCapabilities(loop, ExtraSkillInfo{Name: meta.Name, Description: meta.Description})
				}
			}
		}
	}

	for _, name := range result.MatchedFocusModeNames {
		if meta, ok := GetLoopMetadata(name); ok {
			ecm.AddFocusModes(ExtraFocusModeInfo{Name: meta.Name, Description: meta.Description})
		}
	}

	if cfg, ok := r.GetConfig().(*aicommon.Config); ok {
		aicommon.NotifySessionSnapshotEmit(cfg, true)
	}
}

func BuildCapabilityCatalog(r aicommon.AIInvokeRuntime) string {
	var sb strings.Builder

	db := consts.GetGormProfileDatabase()
	if db != nil {
		GenerateYakToolsCatalog(&sb)

		forges, err := yakit.GetAllAIForge(db)
		if err != nil {
			log.Warnf("capability catalog: failed to load forges: %v", err)
		} else {
			for _, forge := range forges {
				name := forge.ForgeVerboseName
				if name == "" {
					name = forge.ForgeName
				}
				desc := utils.ShrinkString(forge.Description, 120)
				line := fmt.Sprintf("[forge:%s]: %s - %s", forge.ForgeName, name, desc)
				if forge.ToolKeywords != "" {
					line += fmt.Sprintf(". keywords: %s", utils.ShrinkString(forge.ToolKeywords, 80))
				}
				sb.WriteString(line)
				sb.WriteString("\n")
			}
		}

		// Include enabled MCP tools with cached descriptions so the LLM
		// catalog-match pass can also discover them.
		if IsMCPServersAllowed(r) {
			mcpToolConfigs, mcpErr := yakit.GetAllEnabledMCPServerToolConfigs(db)
			if mcpErr != nil {
				log.Warnf("capability catalog: failed to load MCP tool configs: %v", mcpErr)
			} else {
				for _, t := range mcpToolConfigs {
					if t.Description == "" {
						continue
					}
					fullName := fmt.Sprintf("mcp_%s_%s", t.ServerName, t.ToolName)
					desc := utils.ShrinkString(t.Description, 120)
					// Use [mcp-tool:] prefix to distinguish MCP tools from built-in tools.
					sb.WriteString(fmt.Sprintf("[mcp-tool:%s]: %s - %s\n", fullName, fullName, desc))
				}
			}
		}
	}

	type skillLoaderProvider interface {
		GetSkillLoader() aiskillloader.SkillLoader
	}
	cfg := r.GetConfig()
	if provider, ok := cfg.(skillLoaderProvider); ok {
		skillLoader := provider.GetSkillLoader()
		if skillLoader != nil && skillLoader.HasSkills() {
			for _, meta := range skillLoader.AllSkillMetas() {
				desc := utils.ShrinkString(meta.Description, 120)
				sb.WriteString(fmt.Sprintf("[skill:%s]: %s - %s\n", meta.Name, meta.Name, desc))
			}
		}
	}

	for _, meta := range GetAllLoopMetadata() {
		if meta.IsHidden {
			continue
		}
		desc := utils.ShrinkString(meta.Description, 120)
		sb.WriteString(fmt.Sprintf("[focus_mode:%s]: %s - %s\n", meta.Name, meta.Name, desc))
	}
	return sb.String()
}

var capabilityCatalogMatchOutputs = []aitool.ToolOption{
	aitool.WithStringArrayParamEx("matched_identifiers", []aitool.PropertyOption{
		aitool.WithParam_Description("List of matched capability identifiers from the catalog. Only include identifiers that actually exist in the catalog."),
		aitool.WithParam_Required(true),
	}),
}

func MatchIdentifiersFromCapabilityCatalog(r aicommon.AIInvokeRuntime, catalog string, query string) []string {
	if catalog == "" || query == "" {
		return nil
	}
	chunks := SplitCapabilityCatalogIntoChunks(catalog, CapabilityCatalogChunkSize)
	if len(chunks) == 0 {
		return nil
	}
	config := r.GetConfig()
	ctx := config.GetContext()

	var mu sync.Mutex
	var allIdentifiers []string
	var wg sync.WaitGroup
	for index, chunk := range chunks {
		wg.Add(1)
		go func(chunkIndex int, chunkData string) {
			defer wg.Done()
			config.ScheduleAuxiliaryTask(ctx,
				aicommon.CallerLabelCapabilityCatalogMatch,
				func() string {
					nonce := utils.RandStringBytes(6)
					return fmt.Sprintf(`<|INSTRUCTION_%s|>
You are a capability matcher. Given a user query and a catalog of available capabilities,
select ALL capabilities that are relevant to the user's intent or scenario.

CRITICAL RULES:
- You MUST ONLY select identifiers that appear in the catalog below. Do NOT invent or fabricate any identifier.
- If the user's input directly contains a capability identifier, that identifier MUST be included.
- Consider both Chinese and English meanings when matching.
- Return ONLY the identifier part (the text after the type prefix, e.g., "web_search" from "[tool:web_search]").
<|INSTRUCTION_END_%s|>

<|USER_QUERY_%s|>
%s
<|USER_QUERY_END_%s|>

<|CAPABILITY_CATALOG_%s|>
%s
<|CAPABILITY_CATALOG_END_%s|>`, nonce, nonce, nonce, query, nonce, nonce, chunkData, nonce)
				},
				func(action *aicommon.Action) {
					ids := action.GetStringSlice("matched_identifiers")
					if len(ids) > 0 {
						mu.Lock()
						allIdentifiers = append(allIdentifiers, ids...)
						mu.Unlock()
					}
				},
				aicommon.WithAuxiliaryOutputs(capabilityCatalogMatchOutputs...),
			)
		}(index, chunk)
	}
	wg.Wait()
	return normalizeCapabilityStrings(allIdentifiers)
}

func SplitCapabilityCatalogIntoChunks(catalog string, maxChunkBytes int) []string {
	if len(catalog) <= maxChunkBytes {
		return []string{catalog}
	}
	lines := strings.Split(catalog, "\n")
	var chunks []string
	var current strings.Builder
	for _, line := range lines {
		if current.Len()+len(line)+1 > maxChunkBytes && current.Len() > 0 {
			chunks = append(chunks, current.String())
			current.Reset()
		}
		current.WriteString(line)
		current.WriteString("\n")
	}
	if current.Len() > 0 {
		chunks = append(chunks, current.String())
	}
	return chunks
}

func VerifyCapabilityIdentifiers(loop *ReActLoop, identifiers []string) []string {
	if loop == nil {
		return normalizeCapabilityStrings(identifiers)
	}
	var verified []string
	for _, id := range normalizeCapabilityStrings(identifiers) {
		resolved := loop.ResolveIdentifier(id)
		if resolved.IsUnknown() {
			log.Infof("capability catalog: identifier %q not resolved, skipping", id)
			continue
		}
		verified = append(verified, id)
	}
	return verified
}

func BuildCapabilityEnrichmentMarkdown(details []CapabilityDetail, recommendedNames map[string]bool) string {
	if len(details) == 0 {
		return ""
	}
	grouped := make(map[string][]CapabilityDetail)
	for _, detail := range details {
		if len(recommendedNames) > 0 && !recommendedNames[detail.CapabilityName] {
			continue
		}
		grouped[detail.CapabilityType] = append(grouped[detail.CapabilityType], detail)
	}

	var md strings.Builder
	md.WriteString("### Recommended Capabilities / 推荐能力\n\n")
	hasContent := false
	for _, capType := range capabilityTypeOrder {
		caps := grouped[capType]
		if len(caps) == 0 {
			continue
		}
		hasContent = true
		label := capabilityTypeLabels[capType]
		if label == "" {
			label = capType
		}
		md.WriteString(fmt.Sprintf("#### %s\n", label))
		if guide, ok := capabilityTypeUsageGuides[capType]; ok {
			md.WriteString(guide)
			md.WriteString("\n\n")
		}
		for _, cap := range caps {
			md.WriteString(fmt.Sprintf("- **%s**: %s\n", cap.CapabilityName, cap.Description))
		}
		md.WriteString("\n")
	}
	if !hasContent {
		return ""
	}
	return md.String()
}

func MarshalCapabilityDetails(details []CapabilityDetail) string {
	if len(details) == 0 {
		return ""
	}
	data, err := json.Marshal(details)
	if err != nil {
		log.Warnf("capability search: failed to marshal capability details: %v", err)
		return ""
	}
	return string(data)
}

func ParseCapabilityDetails(jsonStr string) []CapabilityDetail {
	if jsonStr == "" {
		return nil
	}
	var details []CapabilityDetail
	if err := json.Unmarshal([]byte(jsonStr), &details); err != nil {
		log.Warnf("capability search: failed to parse capability details: %v", err)
		return nil
	}
	return details
}

func searchToolsAndForges(r aicommon.AIInvokeRuntime, loop *ReActLoop, query string, keywords []string, limit int, result *CapabilitySearchResult, markdown *strings.Builder) {
	searchConfiguredIMSender(r, query, result, markdown)
	// Go 注册的内置工具不在 profile DB 的 ai_yak_tools 索引里，BM25 查不到，
	// 这里补一遍运行时工具匹配（与 searchConfiguredIMSender 同一动机）。
	searchRuntimeBuiltinTools(r, query, keywords, limit, result, markdown)

	db := consts.GetGormProfileDatabase()
	if db == nil {
		markdown.WriteString("### Tools & Forges\nDatabase not available.\n\n")
		return
	}
	tools, err := yakit.SearchAIYakToolBM25(db, &yakit.AIYakToolFilter{Keywords: keywords}, limit, 0)
	if err != nil {
		log.Warnf("capability search: BM25 tool search failed: %v", err)
	} else if len(tools) > 0 {
		markdown.WriteString(fmt.Sprintf("### Matched Tools for: %s\n", query))
		for _, tool := range tools {
			name := tool.Name
			if tool.VerboseName != "" {
				name = tool.VerboseName + " (" + tool.Name + ")"
			}
			desc := utils.ShrinkString(tool.Description, 200)
			markdown.WriteString(fmt.Sprintf("- **%s**: %s\n", name, desc))
			result.MatchedToolNames = append(result.MatchedToolNames, tool.Name)
			result.Details = append(result.Details, CapabilityDetail{CapabilityName: tool.Name, CapabilityType: "tool", Description: desc})
		}
		markdown.WriteString("\n")
	}

	yakScripts, err := yakit.SearchYakScriptForAIBM25(db, &yakit.YakScriptForAIFilter{Keywords: keywords}, limit, 0)
	if err != nil {
		log.Warnf("capability search: yakit plugin search failed: %v", err)
	} else if len(yakScripts) > 0 {
		markdown.WriteString(fmt.Sprintf("### Matched Yakit Plugins for: %s\n", query))
		for _, script := range yakScripts {
			pluginType := strings.ToUpper(script.Type)
			desc := script.AIDesc
			if desc == "" {
				desc = script.Help
			}
			desc = utils.ShrinkString(desc, 200)
			markdown.WriteString(fmt.Sprintf("- **[%s] %s**: %s\n", pluginType, script.ScriptName, desc))
			result.MatchedToolNames = append(result.MatchedToolNames, script.ScriptName)
			result.Details = append(result.Details, CapabilityDetail{CapabilityName: script.ScriptName, CapabilityType: "yakit_plugin_" + script.Type, Description: desc})
		}
		markdown.WriteString("\n")
	}

	forges, err := yakit.SearchAIForgeBM25(db, &yakit.AIForgeSearchFilter{ForgeTypes: schema.RunnableForgeTypes(), Keywords: keywords}, limit, 0)
	if err != nil {
		log.Warnf("capability search: BM25 forge search failed: %v", err)
	} else if len(forges) > 0 {
		markdown.WriteString(fmt.Sprintf("### Matched AI Forges (Blueprints) for: %s\n", query))
		for _, forge := range forges {
			name := forge.ForgeName
			if forge.ForgeVerboseName != "" {
				name = forge.ForgeVerboseName + " (" + forge.ForgeName + ")"
			}
			desc := utils.ShrinkString(forge.Description, 200)
			markdown.WriteString(fmt.Sprintf("- **%s**: %s\n", name, desc))
			result.MatchedForgeNames = append(result.MatchedForgeNames, forge.ForgeName)
			result.Details = append(result.Details, CapabilityDetail{CapabilityName: forge.ForgeName, CapabilityType: "forge", Description: desc})
		}
		markdown.WriteString("\n")
	}

	// Search cached MCP tool metadata using BM25 when MCP servers are enabled.
	if r != nil && IsMCPServersAllowed(r) {
		mcpTools, err := yakit.SearchMCPServerToolsBM25(db, query, limit)
		if err != nil {
			log.Warnf("capability search: MCP tool BM25 search failed: %v", err)
		} else if len(mcpTools) > 0 {
			markdown.WriteString(fmt.Sprintf("### Matched MCP Tools for: %s\n", query))
			for _, t := range mcpTools {
				fullName := fmt.Sprintf("mcp_%s_%s", t.ServerName, t.ToolName)
				desc := utils.ShrinkString(t.Description, 200)
				markdown.WriteString(fmt.Sprintf("- **%s** [MCP:%s]: %s\n", fullName, t.ServerName, desc))
				result.MatchedToolNames = append(result.MatchedToolNames, fullName)
				result.Details = append(result.Details, CapabilityDetail{
					CapabilityName: fullName,
					CapabilityType: "mcp-tool",
					Description:    desc,
				})
			}
			markdown.WriteString("\n")
		}
	}
}

// searchConfiguredIMSender keeps the built-in IM sender discoverable even
// though capability search's database index only contains persisted tool
// records. Go-registered tools live in the runtime tool manager instead.
func searchConfiguredIMSender(r aicommon.AIInvokeRuntime, query string, result *CapabilitySearchResult, markdown *strings.Builder) {
	queryLower := strings.ToLower(query)
	hasPlatform := strings.Contains(queryLower, "飞书") || strings.Contains(queryLower, "feishu") ||
		strings.Contains(queryLower, "lark") || strings.Contains(queryLower, "钉钉") || strings.Contains(queryLower, "dingtalk")
	hasSendIntent := strings.Contains(queryLower, "发送") || strings.Contains(queryLower, "推送") ||
		strings.Contains(queryLower, "通知") || strings.Contains(queryLower, "消息") ||
		strings.Contains(queryLower, "send") || strings.Contains(queryLower, "通道")
	if !hasPlatform || !hasSendIntent || r == nil || r.GetConfig() == nil {
		return
	}
	for _, name := range result.MatchedToolNames {
		if name == "send_im_message" {
			return
		}
	}

	toolManager := r.GetConfig().GetAiToolManager()
	if toolManager == nil {
		return
	}
	tool, err := toolManager.GetToolByName("send_im_message")
	if err != nil || tool == nil {
		return
	}

	name := tool.Name
	if tool.VerboseName != "" {
		name = tool.VerboseName + " (" + tool.Name + ")"
	}
	description := utils.ShrinkString(tool.Description, 200)
	markdown.WriteString(fmt.Sprintf("### Matched Runtime Tools for: %s\n", query))
	markdown.WriteString(fmt.Sprintf("- **%s**: %s\n\n", name, description))
	result.MatchedToolNames = append(result.MatchedToolNames, tool.Name)
	result.Details = append(result.Details, CapabilityDetail{
		CapabilityName: tool.Name,
		CapabilityType: "tool",
		Description:    description,
	})
}

// searchRuntimeBuiltinTools makes Go-registered builtin tools discoverable.
// capability search's BM25 index only covers persisted tool records in the
// profile database; tools registered through buildinaitools (for example
// incident_collector) live in the runtime tool manager and would otherwise be
// invisible no matter how the user phrases the query.
func searchRuntimeBuiltinTools(r aicommon.AIInvokeRuntime, query string, keywords []string, limit int, result *CapabilitySearchResult, markdown *strings.Builder) {
	if r == nil || r.GetConfig() == nil || result == nil || markdown == nil {
		return
	}
	manager := r.GetConfig().GetAiToolManager()
	if manager == nil {
		return
	}
	tools, err := manager.GetEnableTools()
	if err != nil || len(tools) == 0 {
		return
	}
	if limit <= 0 {
		limit = 10
	}

	matched := make(map[string]bool, len(result.MatchedToolNames))
	for _, name := range result.MatchedToolNames {
		matched[name] = true
	}

	type runtimeToolHit struct {
		tool  *aitool.Tool
		score int
	}
	var hits []runtimeToolHit
	for _, tool := range tools {
		if tool == nil || strings.TrimSpace(tool.Name) == "" || matched[tool.Name] {
			continue
		}
		// MCP 工具由专用链路检索，避免重复。
		if buildinaitools.IsMCPToolName(tool.Name) || buildinaitools.IsMCPRelatedToolName(tool.Name) {
			continue
		}
		score := scoreRuntimeToolMatch(query, keywords, tool)
		if score <= 0 {
			continue
		}
		hits = append(hits, runtimeToolHit{tool: tool, score: score})
	}
	if len(hits) == 0 {
		return
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		return hits[i].tool.Name < hits[j].tool.Name
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}

	markdown.WriteString(fmt.Sprintf("### Matched Runtime Tools for: %s\n", query))
	for _, hit := range hits {
		name := hit.tool.Name
		if hit.tool.VerboseName != "" {
			name = hit.tool.VerboseName + " (" + hit.tool.Name + ")"
		}
		desc := utils.ShrinkString(hit.tool.Description, 200)
		markdown.WriteString(fmt.Sprintf("- **%s**: %s\n", name, desc))
		result.MatchedToolNames = append(result.MatchedToolNames, hit.tool.Name)
		result.Details = append(result.Details, CapabilityDetail{
			CapabilityName: hit.tool.Name,
			CapabilityType: "tool",
			Description:    desc,
		})
	}
	markdown.WriteString("\n")
}

// scoreRuntimeToolMatch scores one runtime tool against a query. Matching is
// intentionally simple and deterministic: exact name beats phrase beats token
// hits, and keywords declared on the tool (including Chinese aliases) count.
func scoreRuntimeToolMatch(query string, keywords []string, tool *aitool.Tool) int {
	if tool == nil {
		return 0
	}
	haystack := strings.ToLower(strings.Join([]string{
		tool.Name,
		tool.VerboseName,
		tool.VerboseNameZh,
		tool.Description,
		tool.Usage,
		strings.Join(tool.Keywords, " "),
	}, " "))
	trimmedQuery := strings.ToLower(strings.TrimSpace(query))
	if trimmedQuery == "" && len(keywords) == 0 {
		return 0
	}

	score := 0
	if trimmedQuery != "" && strings.EqualFold(tool.Name, trimmedQuery) {
		score += 50
	}
	if trimmedQuery != "" && strings.Contains(haystack, trimmedQuery) {
		score += 10
	}

	seen := make(map[string]bool)
	tokens := make([]string, 0, len(keywords)+4)
	tokens = append(tokens, keywords...)
	tokens = append(tokens, strings.Fields(trimmedQuery)...)
	for _, token := range tokens {
		token = strings.ToLower(strings.TrimSpace(token))
		if token == "" || seen[token] || len([]rune(token)) < 2 {
			continue
		}
		seen[token] = true
		if strings.Contains(haystack, token) {
			score++
		}
	}
	return score
}

func searchSkillsFromLoader(r aicommon.AIInvokeRuntime, query string, limit int, result *CapabilitySearchResult, markdown *strings.Builder) {
	type skillLoaderProvider interface {
		GetSkillLoader() aiskillloader.SkillLoader
	}
	cfg := r.GetConfig()
	provider, ok := cfg.(skillLoaderProvider)
	if !ok {
		return
	}
	skillLoader := provider.GetSkillLoader()
	if skillLoader == nil || !skillLoader.HasSkills() {
		return
	}
	matchedSkills, err := aiskillloader.SearchSkillMetas(skillLoader, query, limit)
	if err != nil {
		log.Warnf("capability search: skill search failed: %v", err)
		return
	}
	if len(matchedSkills) == 0 {
		return
	}
	markdown.WriteString(fmt.Sprintf("### Matched Skills for: %s\n", query))
	for _, skill := range matchedSkills {
		desc := utils.ShrinkString(skill.Description, 200)
		markdown.WriteString(fmt.Sprintf("- **%s**: %s\n", skill.Name, desc))
		result.MatchedSkillNames = append(result.MatchedSkillNames, skill.Name)
		result.Details = append(result.Details, CapabilityDetail{CapabilityName: skill.Name, CapabilityType: "skill", Description: desc})
	}
	markdown.WriteString("\n")
}

func searchFocusModes(query string, result *CapabilitySearchResult, markdown *strings.Builder) {
	matched := searchLoopMetadata(query)
	if len(matched) == 0 {
		return
	}
	markdown.WriteString(fmt.Sprintf("### Matched Focus Modes for: %s\n", query))
	for _, meta := range matched {
		markdown.WriteString(fmt.Sprintf("- **%s**: %s\n", meta.Name, meta.Description))
		result.MatchedFocusModeNames = append(result.MatchedFocusModeNames, meta.Name)
		result.Details = append(result.Details, CapabilityDetail{CapabilityName: meta.Name, CapabilityType: "focus_mode", Description: meta.Description})
	}
	markdown.WriteString("\n")
}

func searchLoopMetadata(query string) []*LoopMetadata {
	allMeta := GetAllLoopMetadata()
	queryLower := strings.ToLower(query)
	queryTokens := strings.Fields(queryLower)
	var matched []*LoopMetadata
	for _, meta := range allMeta {
		if meta.IsHidden {
			continue
		}
		searchText := strings.ToLower(meta.Name + " " + meta.Description + " " + meta.UsagePrompt)
		if strings.Contains(searchText, queryLower) {
			matched = append(matched, meta)
			continue
		}
		if len(queryTokens) > 1 {
			meaningfulTokens := 0
			matchCount := 0
			for _, token := range queryTokens {
				if len(token) < 2 {
					continue
				}
				meaningfulTokens++
				if strings.Contains(searchText, token) {
					matchCount++
				}
			}
			if meaningfulTokens > 0 && matchCount > 0 && matchCount >= (meaningfulTokens+1)/2 {
				matched = append(matched, meta)
			}
		}
	}
	return matched
}

func normalizeCapabilityStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	result := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func dedupeCapabilityDetails(details []CapabilityDetail) []CapabilityDetail {
	if len(details) == 0 {
		return nil
	}
	result := make([]CapabilityDetail, 0, len(details))
	seen := make(map[string]struct{}, len(details))
	for _, detail := range details {
		key := detail.CapabilityType + ":" + detail.CapabilityName
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, detail)
	}
	return result
}

func GenerateYakToolsCatalog(sb *strings.Builder) {
	db := consts.GetGormProfileDatabase()
	if db == nil {
		return
	}
	tools, err := yakit.SearchAIYakTool(db, "")
	if err != nil {
		log.Warnf("capability catalog: failed to load tools: %v", err)
	} else {
		for _, t := range tools {
			name := t.VerboseName
			if name == "" {
				name = t.Name
			}
			desc := utils.ShrinkString(t.Description, 120)
			line := fmt.Sprintf("[tool:%s]: %s - %s", t.Name, name, desc)
			if t.Keywords != "" {
				line += fmt.Sprintf(". keywords: %s", utils.ShrinkString(t.Keywords, 80))
			}
			sb.WriteString(line)
			sb.WriteString("\n")
		}
	}
}
