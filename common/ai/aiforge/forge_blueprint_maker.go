package aiforge

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aitool/buildinaitools"
	"github.com/yaklang/yaklang/common/ai/aid/aitool/buildinaitools/yakscripttools"
	"github.com/yaklang/yaklang/common/ai/aid/coordinator"

	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
)

type YakForgeBlueprintAIDOptionsConfig struct {
	DisableToolUse *bool `json:"disable_tool_use"`
	YOLO           *bool `json:"yolo"`
}

func NewYakForgeBlueprintAIDOptionsConfig() *YakForgeBlueprintAIDOptionsConfig {
	return &YakForgeBlueprintAIDOptionsConfig{
		DisableToolUse: nil,
		YOLO:           nil,
	}
}

func (c *YakForgeBlueprintAIDOptionsConfig) WithDisableToolUse(disableToolUse bool) *YakForgeBlueprintAIDOptionsConfig {
	c.DisableToolUse = &disableToolUse
	return c
}

func (c *YakForgeBlueprintAIDOptionsConfig) WithYOLO(yolo bool) *YakForgeBlueprintAIDOptionsConfig {
	c.YOLO = &yolo
	return c
}

func (c *YakForgeBlueprintAIDOptionsConfig) ToOptions() []aicommon.ConfigOption {
	var res []aicommon.ConfigOption
	if c.DisableToolUse != nil {
		res = append(res, aicommon.WithDisableToolUse(*c.DisableToolUse))
	}
	if c.YOLO != nil && *c.YOLO {
		res = append(res, aicommon.WithAgreeYOLO())
	}
	return res
}

type YakForgeBlueprintConfig struct {
	// prompt
	Name             string `json:"name,omitempty"`
	VerboseName      string `json:"verbose_name"`
	ForgeType        string `json:"forge_type,omitempty"`
	InitPrompt       string `json:"init_prompt,omitempty"`
	PersistentPrompt string `json:"persistent_prompt,omitempty"`
	PlanPrompt       string `json:"plan_prompt,omitempty"`
	ResultPrompt     string `json:"result_prompt,omitempty"`

	// cli code
	CLIParameterRuleYaklangCode string `json:"cli_parameter_rule_yaklang_code,omitempty"`

	// tools
	ToolKeywords       string `json:"tool_keywords,omitempty"`
	Tools              string `json:"tools,omitempty"`
	Description        string `json:"description,omitempty"`
	ForgeContent       string `json:"forge_content,omitempty"`
	FSBytes            []byte `json:"fs_bytes,omitempty"`
	ParamsUIConfig     string `json:"params_ui_config,omitempty"`
	UserPersistentData string `json:"user_persistent_data,omitempty"`
	Author             string `json:"author,omitempty"`
	// aid options
	YakForgeBlueprintAIDOptionsConfig *YakForgeBlueprintAIDOptionsConfig `json:"aid_options_config,omitempty"`

	// result handle
	ForgeResult *ForgeResult `json:"forge_result,omitempty"`
	Actions     string       `json:"actions,omitempty"`

	// tag
	Tags string `json:"tags,omitempty"`
}

// NewYakForgeBlueprintConfigFromJson 从Json数据创建Forge
func NewYakForgeBlueprintConfigFromJson(data any) (*ForgeBlueprint, error) {
	jsonData := utils.InterfaceToBytes(data)
	var config YakForgeBlueprintConfig
	if err := json.Unmarshal(jsonData, &config); err != nil {
		return nil, err
	}
	return config.Build()
}

// NewYakForgeBlueprintConfig 创建Forge Builder
func NewYakForgeBlueprintConfig(name string, initPrompt string, persistentPrompt string) *YakForgeBlueprintConfig {
	return &YakForgeBlueprintConfig{
		Name:             name,
		InitPrompt:       initPrompt,
		PersistentPrompt: persistentPrompt,
	}
}
func NewYakForgeBlueprintConfigFromSchemaForge(forge *schema.AIForge) *YakForgeBlueprintConfig {
	return NewYakForgeBlueprintConfig(forge.ForgeName, forge.InitPrompt, forge.PersistentPrompt).
		WithSchemaForge(forge)
}
func (c *YakForgeBlueprintConfig) WithSchemaForge(forge *schema.AIForge) *YakForgeBlueprintConfig {
	c.Name = forge.ForgeName
	c.ForgeType = forge.ForgeType
	c.VerboseName = forge.ForgeVerboseName
	c.InitPrompt = forge.InitPrompt
	c.PersistentPrompt = forge.PersistentPrompt
	c.PlanPrompt = forge.PlanPrompt
	c.ResultPrompt = forge.ResultPrompt
	c.ToolKeywords = forge.ToolKeywords
	c.Tools = forge.Tools
	c.Description = forge.Description
	c.Actions = forge.Actions
	c.ForgeContent = forge.ForgeContent
	c.FSBytes = append([]byte(nil), forge.FSBytes...)
	c.Tags = forge.Tags
	c.CLIParameterRuleYaklangCode = forge.Params
	c.ParamsUIConfig = forge.ParamsUIConfig
	c.UserPersistentData = forge.UserPersistentData
	c.Author = forge.Author
	return c
}
func (c *YakForgeBlueprintConfig) WithActionName(name string) *YakForgeBlueprintConfig {
	c.Actions = name
	return c
}

func (c *YakForgeBlueprintConfig) WithForgeContent(forgeContent string) *YakForgeBlueprintConfig {
	c.ForgeContent = forgeContent
	return c
}

func (c *YakForgeBlueprintConfig) WithAIDOptions(opts *YakForgeBlueprintAIDOptionsConfig) *YakForgeBlueprintConfig {
	c.YakForgeBlueprintAIDOptionsConfig = opts
	return c
}
func (c *YakForgeBlueprintConfig) WithPlanPrompt(planPrompt string) *YakForgeBlueprintConfig {
	c.PlanPrompt = planPrompt
	return c
}

func (c *YakForgeBlueprintConfig) WithInitPrompt(initPrompt string) *YakForgeBlueprintConfig {
	c.InitPrompt = initPrompt
	return c
}

func (c *YakForgeBlueprintConfig) WithPersistentPrompt(persistentPrompt string) *YakForgeBlueprintConfig {
	c.PersistentPrompt = persistentPrompt
	return c
}

func (c *YakForgeBlueprintConfig) WithResultPrompt(resultPrompt string) *YakForgeBlueprintConfig {
	c.ResultPrompt = resultPrompt
	return c
}

func (c *YakForgeBlueprintConfig) WithCLIParameterRuleYaklangCode(cliParameterRuleYaklangCode string) *YakForgeBlueprintConfig {
	c.CLIParameterRuleYaklangCode = cliParameterRuleYaklangCode
	return c
}

func (c *YakForgeBlueprintConfig) WithToolKeywords(toolKeywords ...string) *YakForgeBlueprintConfig {
	c.ToolKeywords = strings.Join(toolKeywords, ",")
	return c
}

func (c *YakForgeBlueprintConfig) WithTools(tools ...string) *YakForgeBlueprintConfig {
	c.Tools = strings.Join(tools, ",")
	return c
}

func (c *YakForgeBlueprintConfig) Validate() error {
	if c.Name == "" {
		return errors.New("name is required")
	}

	return nil
}

func (c *YakForgeBlueprintConfig) Build() (*ForgeBlueprint, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	config := c

	var aidOpts []aicommon.ConfigOption
	if c.YakForgeBlueprintAIDOptionsConfig != nil {
		aidOpts = c.YakForgeBlueprintAIDOptionsConfig.ToOptions()
	}

	var planMocker func(*coordinator.Session) *coordinator.PlanResponse
	if c.PlanPrompt != "" {
		plan, err := coordinator.ExtractPlan(nil, c.PlanPrompt)
		if err != nil {
			return nil, utils.Wrap(err, "invalid preset Forge plan")
		}
		planMocker = func(*coordinator.Session) *coordinator.PlanResponse { return plan }
	}

	var tools []*aitool.Tool
	if config.Tools != "" {
		tools = getForgeScopedTools(config.Tools)
	}
	name := config.Name
	cliCode := config.CLIParameterRuleYaklangCode
	if cliCode == "" {
		cliCode = config.ForgeContent
	}
	blueprint := NewForgeBlueprint(name,
		WithOriginYaklangCliCode(cliCode),
		WithToolKeywords(strings.Split(config.ToolKeywords, ",")),
		WithTags(splitForgeTags(config.Tags)...),
		WithTools(tools...),
		WithInitializePrompt(config.InitPrompt),
		WithPersistentPrompt(config.PersistentPrompt),
		WithPlanMocker(planMocker),
		WithResultPrompt(config.ResultPrompt),
		WithAIOptions(aidOpts...),
	)
	forgeResult := &ForgeResult{
		Forge: blueprint,
	}
	blueprint.ResultActionNames = strings.FieldsFunc(config.Actions, func(r rune) bool { return r == ',' })
	for i := range blueprint.ResultActionNames {
		blueprint.ResultActionNames[i] = strings.TrimSpace(blueprint.ResultActionNames[i])
	}
	config.ForgeResult = forgeResult
	return blueprint, nil
}

// splitForgeTags 规范化 forge 配置里逗号分隔的 tags：去空白、去空项、按大小写去重。
func splitForgeTags(rawTags string) []string {
	seen := make(map[string]struct{})
	tags := make([]string, 0)
	for _, rawTag := range strings.Split(rawTags, ",") {
		tag := strings.TrimSpace(rawTag)
		if tag == "" {
			continue
		}
		key := strings.ToLower(tag)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		tags = append(tags, tag)
	}
	return tags
}

// splitForgeToolNames 规范化 forge 配置里逗号分隔的工具名：去空白、去空项、去重。
func splitForgeToolNames(rawNames string) []string {
	wanted := make(map[string]struct{})
	names := make([]string, 0)
	for _, rawName := range strings.Split(rawNames, ",") {
		name := strings.TrimSpace(rawName)
		if name == "" {
			continue
		}
		if _, exists := wanted[name]; exists {
			continue
		}
		wanted[name] = struct{}{}
		names = append(names, name)
	}
	return names
}

// resolveForgeScopedTools 按名字解析 forge 声明的工具，同时返回解析不到的名字。
// 工具名写错或工具被移除时不能静默丢弃：allowlist 少一个工具，模型只会在
// 运行时才发现"工具不可用"，很难排查。
func resolveForgeScopedTools(names []string) ([]*aitool.Tool, []string) {
	if len(names) == 0 {
		return nil, nil
	}

	wanted := make(map[string]struct{}, len(names))
	for _, name := range names {
		wanted[name] = struct{}{}
	}

	tools := yakscripttools.GetYakScriptAiTools(names...)
	seen := make(map[string]struct{}, len(tools)+len(names))
	for _, tool := range tools {
		if tool != nil {
			seen[tool.Name] = struct{}{}
		}
	}
	for _, tool := range buildinaitools.GetBuiltinGoTools() {
		if tool == nil {
			continue
		}
		if _, allowed := wanted[tool.Name]; !allowed {
			continue
		}
		if _, exists := seen[tool.Name]; exists {
			continue
		}
		seen[tool.Name] = struct{}{}
		tools = append(tools, tool)
	}

	var missing []string
	for _, name := range names {
		if _, ok := seen[name]; !ok {
			missing = append(missing, name)
		}
	}
	return tools, missing
}

// getForgeScopedTools 解析 forge 工具清单；解析失败的名字会打警告，不静默丢弃。
func getForgeScopedTools(rawNames string) []*aitool.Tool {
	tools, missing := resolveForgeScopedTools(splitForgeToolNames(rawNames))
	for _, name := range missing {
		log.Warnf("forge tool %q is not registered; check the forge tools list for typos or a removed tool", name)
	}
	return tools
}

// missingForgeScopeTools 返回声明了但解析不到的工具名，供测试与诊断使用。
func missingForgeScopeTools(rawNames string) []string {
	_, missing := resolveForgeScopedTools(splitForgeToolNames(rawNames))
	return missing
}
