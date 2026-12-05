// Package aiforge 提供了AI Forge的核心功能，用于构建和配置AI助手
package aiforge

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/coordinator"

	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/static_analyzer"
	"github.com/yaklang/yaklang/common/yak/static_analyzer/information"
	"github.com/yaklang/yaklang/common/yak/yaklib/codec"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"

	"github.com/yaklang/yaklang/common/ai/aid/aitool"
)

// ForgeBlueprint 定义了AI Forge的蓝图结构，包含配置AI助手所需的所有元素
type ForgeBlueprint struct {
	Name              string
	ResultActionNames []string

	// Tags 是 forge 的稳定标识标签（如 senso-role:incident-responder），
	// 供工具收口等策略匹配，避免依赖可变的 forge 名称。
	Tags []string

	// Plan
	PlanMocker func(config *coordinator.Session) *coordinator.PlanResponse

	// InitializePrompt 是AI助手初始化时使用的提示词，用于设置AI的基本行为和知识
	InitializePrompt string

	// PersistentPrompt 是在AI助手整个会话过程中持续存在的提示词，用于维持AI的行为一致性
	PersistentPrompt string

	// ResultPrompt 是AI助手生成结果时使用的提示词，用于设置AI的输出格式和内容
	ResultPrompt  string
	ResultHandler func(string, error)

	// ResultGenerator optionally replaces final-result generation using the rendered
	// prompt. The default calls GenerateResult once; ResultHandler receives the
	// completed result exactly once regardless of the generator implementation.
	ResultGenerator func(*ForgeExecution, string) (string, error)

	// Tools 是AI助手可以使用的工具列表，这些工具可以扩展AI的能力
	Tools []*aitool.Tool

	// AIOptions 是AI助手的其他配置选项
	AIOptions []aicommon.ConfigOption

	// ParameterRuleYaklangCode 是原始的Yaklang CLI代码，用于AI理解和操作Yaklang环境
	// 不执行这段代码，只通过代码生成表单
	ParameterRuleYaklangCode string

	ToolKeywords []string
	subForges    []subForgeBinding
}

func NewForgeBlueprint(name string, opts ...Option) *ForgeBlueprint {
	forge := &ForgeBlueprint{
		Name: name,
	}
	for _, opt := range opts {
		opt(forge)
	}
	return forge
}

// Option 是一个函数类型，用于实现选项模式来配置ForgeBlueprint
type Option func(*ForgeBlueprint)

// ForgeRoleIncidentResponderTag 是「主机取证 / 事件响应」角色的稳定标签。
// 工具收口等策略应匹配该标签而不是 forge 名字，避免改名后静默失效。
const ForgeRoleIncidentResponderTag = "senso-role:incident-responder"

// HasTag 判断 blueprint 是否声明了指定标签（忽略大小写与首尾空白）。
// 用于替代对 forge 名称的硬编码判断：名称可能改，角色标签不会。
func (f *ForgeBlueprint) HasTag(tag string) bool {
	if f == nil {
		return false
	}
	target := strings.ToLower(strings.TrimSpace(tag))
	if target == "" {
		return false
	}
	for _, item := range f.Tags {
		if strings.ToLower(strings.TrimSpace(item)) == target {
			return true
		}
	}
	return false
}

// requiresToolScope 判断该 forge 是否必须把声明工具当作 allowlist。
// 仅当角色标签命中且确实声明了工具时才生效：零工具 + 强制收窄会禁用所有能力。
func (f *ForgeBlueprint) requiresToolScope() bool {
	return f.HasTag(ForgeRoleIncidentResponderTag) && len(f.Tools) > 0
}

// WithTags 声明 blueprint 的标签，主要用于角色识别与策略匹配。
func WithTags(tags ...string) Option {
	return func(f *ForgeBlueprint) {
		f.Tags = append(f.Tags, tags...)
	}
}

// WithAIOptions 设置AI助手的配置选项
func WithAIOptions(options ...aicommon.ConfigOption) Option {
	return func(f *ForgeBlueprint) {
		f.AIOptions = append(f.AIOptions, options...)
	}
}

// WithPlanMocker 设置AI助手的计划生成器（导出名为 aiagent.forgePlanMocker）
// 参数:
//   - plan: 计划生成函数，参数为协调器，返回计划响应
//
// 返回值:
//   - Forge 可选项
//
// Example:
// ```
// opt = aiagent.forgePlanMocker(func(coordinator) { return nil })
// println(opt)
// ```
func WithPlanMocker(plan func(config *coordinator.Session) *coordinator.PlanResponse) Option {
	return func(f *ForgeBlueprint) {
		f.PlanMocker = plan
	}
}

// WithInitializePrompt 设置AI助手的初始化提示词（导出名为 aiagent.initPrompt）
// 这个提示词会在AI助手启动时被使用，用于定义AI的初始状态和行为
// 参数:
//   - prompt: 初始化提示词
//
// 返回值:
//   - Forge 可选项
//
// Example:
// ```
// opt = aiagent.initPrompt("you are a security expert")
// println(opt)
// ```
func WithInitializePrompt(prompt string) Option {
	return func(f *ForgeBlueprint) {
		f.InitializePrompt = prompt
	}
}

// WithResultPrompt 设置AI助手的生成结果提示词（导出名为 aiagent.resultPrompt）
// 这个提示词会在AI助手生成结果时被使用，用于定义AI的输出格式和内容
// 参数:
//   - prompt: 结果提示词
//
// 返回值:
//   - Forge 可选项
//
// Example:
// ```
// opt = aiagent.resultPrompt("summarize the findings in markdown")
// println(opt)
// ```
func WithResultPrompt(prompt string) Option {
	return func(f *ForgeBlueprint) {
		f.ResultPrompt = prompt
	}
}

// WithResultHandler 设置AI助手的结果处理函数（导出名为 aiagent.resultHandlerForge）
// 这个函数会在AI助手生成结果后被调用，用于处理AI的输出
// 参数:
//   - handler: 结果处理函数，参数为 (result, err)
//
// 返回值:
//   - Forge 可选项
//
// Example:
// ```
// opt = aiagent.resultHandlerForge(func(result, err) { println(result) })
// println(opt)
// ```
func WithResultHandler(handler func(string, error)) Option {
	return func(f *ForgeBlueprint) {
		f.ResultHandler = handler
	}
}

// WithPersistentPrompt 设置AI助手的持久提示词（导出名为 aiagent.persistentPrompt）
// 这个提示词会在整个会话过程中持续存在，确保AI行为的一致性
// 参数:
//   - persistentPrompt: 持久提示词
//
// 返回值:
//   - Forge 可选项
//
// Example:
// ```
// opt = aiagent.persistentPrompt("always respond in english")
// println(opt)
// ```
func WithPersistentPrompt(persistentPrompt string) Option {
	return func(f *ForgeBlueprint) {
		f.PersistentPrompt = persistentPrompt
	}
}

// WithToolKeywords 设置AI助手的工具关键词（导出名为 aiagent.toolKeywords）
// 这些关键词可以扩展AI的能力，使其能够执行特定的任务
// 参数:
//   - keywords: 工具关键词列表
//
// 返回值:
//   - Forge 可选项
//
// Example:
// ```
// opt = aiagent.toolKeywords(["scan", "vuln"])
// println(opt)
// ```
func WithToolKeywords(keywords []string) Option {
	return func(f *ForgeBlueprint) {
		f.ToolKeywords = append(f.ToolKeywords, keywords...)
	}
}

// WithTools 为AI助手添加可用的工具（导出名为 aiagent.forgeTools）
// 这些工具可以扩展AI的能力，使其能够执行特定的任务
// 参数:
//   - tools: 一个或多个 AI 工具对象
//
// 返回值:
//   - Forge 可选项
//
// Example:
// ```
// // tool 由 aitool 构造（示意性示例）
// opt = aiagent.forgeTools(tool)
// println(opt)
// ```
func WithTools(tools ...*aitool.Tool) Option {
	return func(f *ForgeBlueprint) {
		f.Tools = append(f.Tools, tools...)
	}
}

// WithOriginYaklangCliCode 设置原始的Yaklang CLI代码（导出名为 aiagent.originYaklangCliCode）
// 这个结构需要 Yak 引擎根据 CLI 代码构建出正确的用户需要输入的工具
// 这个结构是表单构建的核心依据，可以使用 Yak 原声插件基础设施直接构建表单
// 参数:
//   - originYaklangCliCode: 原始 Yaklang CLI 代码
//
// 返回值:
//   - Forge 可选项
//
// Example:
// ```
// opt = aiagent.originYaklangCliCode(`cli.String("target")`)
// println(opt)
// ```
func WithOriginYaklangCliCode(originYaklangCliCode string) Option {
	return func(f *ForgeBlueprint) {
		f.ParameterRuleYaklangCode = originYaklangCliCode
	}
}

// GenerateParameter
func (f *ForgeBlueprint) GenerateParameter() *ypb.YaklangInspectInformationResponse {
	prog, err := static_analyzer.SSAParse(f.ParameterRuleYaklangCode, "yak")
	if err != nil {
		log.Errorf("parse yaklang code failed: %v", err)
		return nil
	}
	cliInfo, uiInfo, pluginEnvKey := information.ParseCliParameter(prog)
	ret := &ypb.YaklangInspectInformationResponse{
		CliParameter: cliParam2grpc(cliInfo),
		UIInfo:       uiInfo2grpc(uiInfo),
		PluginEnvKey: pluginEnvKey,
	}
	return ret
}

// GenerateFirstPromptWithMemoryOption 用户根据 Origin
func (f *ForgeBlueprint) GenerateFirstPromptWithMemoryOption(
	params []*ypb.ExecParamItem,
) (string, []aicommon.ConfigOption, error) {
	query := ""
	for _, param := range params {
		if param != nil && param.Key == "query" {
			query = param.Value
			break
		}
	}
	initPrompt, err := f.renderInitPrompt(query, params...)
	if err != nil {
		return "", nil, utils.Errorf("render init prompt failed: %v", err)
	}

	persistentPrompt, err := f.renderPersistentPrompt(query)
	if err != nil {
		return "", nil, utils.Errorf("render persistent prompt failed: %v", err)
	}

	return initPrompt, f.coordinatorOptions(persistentPrompt), nil
}

func (f *ForgeBlueprint) GenerateFirstPromptWithMemoryOptionWithQuery(
	query string,
) (string, []aicommon.ConfigOption, error) {
	params := []*ypb.ExecParamItem{
		{
			Key:   "query",
			Value: query,
		},
	}
	return f.GenerateFirstPromptWithMemoryOption(params)
}

func (f *ForgeBlueprint) GenerateFirstPromptWithMemoryOptionWithQueryAndParams(
	query string,
	params []Parameter,
) (string, []aicommon.ConfigOption, error) {
	initPrompt, err := f.renderInitPromptWithParams(query, params)
	if err != nil {
		return "", nil, utils.Errorf("render init prompt failed: %v", err)
	}
	persistentPrompt, err := f.renderPersistentPromptWithParams(query, params)
	if err != nil {
		return "", nil, utils.Errorf("render persistent prompt failed: %v", err)
	}

	return initPrompt, f.coordinatorOptions(persistentPrompt), nil
}

// Keep option ordering shared while each entrypoint retains its own rendering
// and parameter-validation boundary.
func (f *ForgeBlueprint) coordinatorOptions(persistentPrompt string) []aicommon.ConfigOption {
	var opts []aicommon.ConfigOption
	if persistentPrompt != "" {
		opts = append(opts, aicommon.WithAppendPersistentContext(persistentPrompt))
	}
	if len(f.Tools) > 0 {
		opts = append(opts, aicommon.WithTools(f.Tools...))
	}
	if f.PlanMocker != nil {
		opts = append(opts, coordinator.WithPlanMocker(f.PlanMocker))
	}
	opts = append(opts, f.AIOptions...)
	if f.requiresToolScope() {
		// 主机取证类 forge 会接触采集端凭据与证据，必须把声明工具当作 allowlist。
		// coordinator 默认启用全部工具，仅靠提示词约束不足；这里在工具管理层
		// 直接收窄，do_http_request 等通用工具对该 forge 不可见。
		opts = append(opts, WithToolScope(f.Tools...))
	} else if f.HasTag(ForgeRoleIncidentResponderTag) {
		log.Warnf("forge %q is tagged %q but declares no tools; tool scope is not applied", f.Name, ForgeRoleIncidentResponderTag)
	}

	return opts
}

func cliParam2grpc(params []*information.CliParameter) []*ypb.YakScriptParam {
	ret := make([]*ypb.YakScriptParam, 0, len(params))

	for _, param := range params {
		defaultValue := ""
		if param.Default != nil {
			defaultValue = fmt.Sprintf("%v", param.Default)
		}
		extra := []byte{}
		if param.Type == "select" {
			paramSelect := &PluginParamSelect{
				Double: param.MultipleSelect,
				Data:   make([]PluginParamSelectData, 0),
			}
			param.SelectOption.ForEach(func(k string, v any) {
				paramSelect.Data = append(paramSelect.Data, PluginParamSelectData{
					Key:   k,
					Label: k,
					Value: codec.AnyToString(v),
				})
			})
			extra, _ = json.Marshal(paramSelect)
		}

		ret = append(ret, &ypb.YakScriptParam{
			Field:                    param.Name,
			DefaultValue:             string(defaultValue),
			TypeVerbose:              param.Type,
			FieldVerbose:             param.NameVerbose,
			Help:                     param.Help,
			Required:                 param.Required,
			Group:                    param.Group,
			SuggestionDataExpression: param.SuggestionValueExpression,
			ExtraSetting:             string(extra),
			MethodType:               param.MethodType,
			JsonSchema:               param.JsonSchema,
			UISchema:                 param.UISchema,
		})
	}

	return ret
}

func uiInfo2grpc(info []*information.UIInfo) []*ypb.YakUIInfo {
	ret := make([]*ypb.YakUIInfo, 0, len(info))
	for _, i := range info {
		ret = append(ret, &ypb.YakUIInfo{
			Typ:            i.Typ,
			Effected:       i.Effected,
			WhenExpression: i.WhenExpression,
		})
	}
	return ret
}

type PluginParamSelect struct {
	Double bool                    `json:"double"`
	Data   []PluginParamSelectData `json:"data"`
}

type PluginParamSelectData struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Value string `json:"value"`
}

// GenerateResult issues one final-result request for a rendered prompt without
// invoking ResultHandler. Callers retain ownership of request configuration.
func (f *ForgeBlueprint) GenerateResult(cod *ForgeExecution, prompt string) (string, error) {
	config := cod.Config
	rsp, err := config.CallAI(aicommon.NewAIRequest(prompt, aicommon.WithAIRequest_CallerLabel("forge-blueprint")))
	if err != nil {
		return "", utils.Errorf("render result failed: %v", err)
	}
	return readForgeResult(rsp.GetOutputStreamReader("forge", true, config.GetEmitter()))
}

// Preserve partial output alongside read failures for legacy ResultHandler callers.
func readForgeResult(reader io.Reader) (string, error) {
	raw, err := io.ReadAll(reader)
	if err == io.EOF {
		err = nil
	}
	return string(raw), err
}
