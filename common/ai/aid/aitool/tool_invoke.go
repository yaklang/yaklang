package aitool

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils/omap"

	"github.com/davecgh/go-spew/spew"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/yaklang/yaklang/common/jsonextractor"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
)

// ToolInvokeParams 表示工具调用的参数
type ToolInvokeParams struct {
	Tool   string         `json:"tool"`
	Action string         `json:"@action"`
	Params map[string]any `json:"params,omitempty"`
}

func formatParamValidationFailure(validationErrors []string) string {
	details := strings.Join(validationErrors, "; ")
	guidance := "修复建议: 按错误路径修正对应参数；可选参数没有值时应省略该字段。"
	lower := strings.ToLower(details)
	switch {
	case strings.Contains(lower, "got array, want object") || strings.Contains(lower, "maxitems"):
		guidance = "修复建议: 该参数需要 JSON 对象，例如 {\"key\":\"value\"}；没有值时省略或传 {}，不要传非空数组。"
	case strings.Contains(lower, "got object, want string"):
		guidance = "修复建议: 该参数需要字符串；例如 headers 使用 \"Name: value\\nName2: value2\"。若工具说明允许对象，请改用其结构化对象参数。"
	case strings.Contains(lower, "got string, want integer") || strings.Contains(lower, "got number, want integer"):
		guidance = "修复建议: 该参数需要整数，不要加引号或小数；例如 timeout=10、redirect-times=0。"
	case strings.Contains(lower, "missing") || strings.Contains(lower, "required"):
		guidance = "修复建议: 补齐错误中指出的必填参数；不要用空数组或空字符串代替必填值。"
	}
	return fmt.Sprintf("参数验证失败: %s。%s 修正参数后可直接重试；工具回调尚未执行，若这是发包工具，请求尚未发送。", details, guidance)
}

// InvokeWithJSON 使用JSON字符串调用工具
func (t *Tool) InvokeWithJSON(jsonStr string, opts ...ToolInvokeOptions) (*ToolResult, error) {
	// 解析JSON
	var params ToolInvokeParams
	if err := json.Unmarshal([]byte(jsonStr), &params); err != nil {
		return &ToolResult{
			Name:        t.Name,
			Description: t.Description,
			Param:       params,
			Success:     false,
			Error:       fmt.Sprintf("JSON解析错误: %v", err),
		}, err
	}

	// 验证工具名称
	if params.Tool != t.Name {
		return &ToolResult{
			Name:        t.Name,
			Description: t.Description,
			Param:       params,
			Success:     false,
			Error:       fmt.Sprintf("工具名称不匹配: 期望 %s, 实际 %s", t.Name, params.Tool),
		}, fmt.Errorf("工具名称不匹配: 期望 %s, 实际 %s", t.Name, params.Tool)
	}

	// 使用参数调用工具
	return t.InvokeWithParams(params.Params, opts...)
}

// InvokeWithOrderedJSON 使用JSON字符串调用工具，并保持参数顺序
func (t *Tool) InvokeWithOrderedJSON(jsonStr string, opts ...ToolInvokeOptions) (*ToolResult, error) {
	// 使用 OrderedMap 解析 JSON 以保持顺序
	orderedParams := omap.NewEmptyOrderedMap[string, any]()
	err := orderedParams.UnmarshalJSON([]byte(jsonStr))
	if err != nil {
		return &ToolResult{
			Name:        t.Name,
			Description: t.Description,
			Param:       nil,
			Success:     false,
			Error:       fmt.Sprintf("JSON解析失败: %v", err),
		}, fmt.Errorf("JSON解析失败: %v", err)
	}

	// 提取工具名称
	toolVal, hasTool := orderedParams.Get("tool")
	if !hasTool {
		return &ToolResult{
			Name:        t.Name,
			Description: t.Description,
			Param:       nil,
			Success:     false,
			Error:       "缺少 tool 字段",
		}, fmt.Errorf("缺少 tool 字段")
	}

	toolName, ok := toolVal.(string)
	if !ok {
		return &ToolResult{
			Name:        t.Name,
			Description: t.Description,
			Param:       nil,
			Success:     false,
			Error:       "tool 字段类型错误",
		}, fmt.Errorf("tool 字段类型错误")
	}

	// 验证工具名称
	if toolName != t.Name {
		return &ToolResult{
			Name:        t.Name,
			Description: t.Description,
			Param:       nil,
			Success:     false,
			Error:       fmt.Sprintf("工具名称不匹配: 期望 %s, 实际 %s", t.Name, toolName),
		}, fmt.Errorf("工具名称不匹配: 期望 %s, 实际 %s", t.Name, toolName)
	}

	// 提取参数
	paramsVal, hasParams := orderedParams.Get("params")
	if !hasParams {
		// 如果没有 params 字段，使用空的 OrderedMap
		return t.InvokeWithOrderedParams(omap.NewEmptyOrderedMap[string, any](), opts...)
	}

	// 尝试将参数转换为 OrderedMap
	var toolParams *omap.OrderedMap[string, any]
	switch p := paramsVal.(type) {
	case *omap.OrderedMap[string, any]:
		toolParams = p
	case map[string]any:
		// 如果是普通 map，转换为 OrderedMap（会丢失顺序，但至少能工作）
		toolParams = omap.NewEmptyOrderedMap[string, any]()
		for k, v := range p {
			toolParams.Set(k, v)
		}
	default:
		return &ToolResult{
			Name:        t.Name,
			Description: t.Description,
			Param:       nil,
			Success:     false,
			Error:       "params 字段类型错误",
		}, fmt.Errorf("params 字段类型错误")
	}

	// 使用有序参数调用工具
	return t.InvokeWithOrderedParams(toolParams, opts...)
}

func (t *Tool) InvokeWithRaw(raw string, opts ...ToolInvokeOptions) (*ToolResult, error) {
	for _, params := range jsonextractor.ExtractStandardJSON(raw) {
		var rawParam = make(map[string]any)
		err := json.Unmarshal([]byte(params), &rawParam)
		if err != nil {
			log.Errorf("parse params failed: %v", err)
			continue
		}
		if utils.MapGetString(rawParam, "tool") != t.Name {
			continue
		}
		actionName := utils.MapGetString(rawParam, "@action")
		if actionName != "" {
			log.Infof("actionName: %s", actionName)
		}
		params := utils.MapGetMapRaw(rawParam, "params")
		result, err := t.InvokeWithParams(params, opts...)
		if result != nil {
			result.Param = params
		}
		return result, err
	}
	return nil, utils.Errorf("no valid params found: %#v", raw)
}

// InvokeWithParams 使用参数映射调用工具
func (t *Tool) InvokeWithParams(params map[string]any, opts ...ToolInvokeOptions) (*ToolResult, error) {
	if err := schema.AIToolDeprecationError(t.Name); err != nil {
		return &ToolResult{Name: t.Name, Success: false, Error: err.Error()}, err
	}
	// Temporarily remove runtime_id (injected by ToolCaller.invoke) before validation,
	// since it's not part of the tool's declared schema.
	runtimeID, hasRuntimeID := params["runtime_id"]
	if hasRuntimeID {
		delete(params, "runtime_id")
	}

	valid, validationErrors := t.ValidateParams(params)

	if hasRuntimeID {
		params["runtime_id"] = runtimeID
	}

	if !valid {
		validationMessage := formatParamValidationFailure(validationErrors)
		log.Errorf("tool[%s] param validation failed: errors=%v, params_keys=%v",
			t.Name, validationErrors, func() []string {
				keys := make([]string, 0, len(params))
				for k := range params {
					keys = append(keys, k)
				}
				return keys
			}())
		return &ToolResult{
			Name:        t.Name,
			Description: t.Description,
			Param:       params,
			Success:     false,
			Error:       validationMessage,
		}, fmt.Errorf("%s", validationMessage)
	}
	if _, ok := params["@action"]; ok {
		delete(params, "@action")
	}
	cfg := NewToolInvokeConfig()
	for _, opt := range opts {
		opt(cfg)
	}
	execResult, err := t.ExecuteToolWithCapture(cfg.ctx, params, cfg)
	if err != nil {
		var remoteFailure *mcpToolExecutionError
		preserveResult := errors.As(err, &remoteFailure) && cfg.ctx.Err() == nil && execResult != nil && execResult.Result != nil
		result := &ToolResult{
			Param:       params,
			Name:        t.Name,
			Description: t.Description,
			Error:       fmt.Sprintf("工具调用协议失败: %v", err),
		}
		if cb := cfg.GetErrCallback(); cb != nil {
			result, err = cb(err)
		}
		if result != nil && preserveResult {
			result.Success = false
			result.Data = execResult
			result.Images = execResult.Images
		}
		return result, err
	}

	if cb := cfg.resCallback; cb != nil {
		result, cbErr := cb(execResult)
		if result != nil && cbErr == nil {
			result.Images = execResult.Images
		}
		return result, cbErr
	}

	return &ToolResult{
		Name:        t.Name,
		Description: t.Description,
		Param:       params,
		Success:     true,
		Data:        execResult,
		Images:      execResult.Images,
	}, nil
}

// InvokeWithOrderedParams 使用 OrderedMap 参数调用工具
func (t *Tool) InvokeWithOrderedParams(params *omap.OrderedMap[string, any], opts ...ToolInvokeOptions) (*ToolResult, error) {
	if err := schema.AIToolDeprecationError(t.Name); err != nil {
		return &ToolResult{Name: t.Name, Success: false, Error: err.Error()}, err
	}
	// 验证参数
	valid, validationErrors := t.ValidateOrderedParams(params)
	if !valid {
		validationMessage := formatParamValidationFailure(validationErrors)
		// 转换为普通 map 用于结果显示
		paramMap := make(map[string]any)
		if params != nil {
			params.ForEach(func(k string, v any) bool {
				paramMap[k] = v
				return true
			})
		}
		return &ToolResult{
			Name:        t.Name,
			Description: t.Description,
			Param:       paramMap,
			Success:     false,
			Error:       validationMessage,
		}, fmt.Errorf("%s", validationMessage)
	}

	// 转换为普通 map 用于执行
	paramMap := make(map[string]any)
	if params != nil {
		params.ForEach(func(k string, v any) bool {
			paramMap[k] = v
			return true
		})
	}

	// 调用已有的实现
	return t.InvokeWithParams(paramMap, opts...)
}

// handleLargeContent 处理大文本内容，将其截断并保存到临时文件。
// 超过 50KB 的内容会被保存到临时文件，原始内容被替换为 ShrinkTextBlock 风格的
// 截断标记（保留开头 + 中间省略 + 结尾 + 文件路径）。返回保存的文件路径；
// 内容未超阈值时返回空字符串。
func handleLargeContent(content *string, contentType string) string {
	if len(*content) <= 50*1024 {
		return ""
	}

	origContent := *content
	filename := handleLargeContentToFile(origContent, contentType)
	*content = buildSpillMarker(filename, len(origContent), origContent, 30*1024)
	return filename
}

// buildSpillMarker 生成截断标记文本：保留开头 previewBytes/2 字节和结尾 previewBytes/2
// 字节，中间插入省略信息和文件路径。总大小约为 previewBytes。
//
// previewBytes 是字节预算；切割时按 rune 边界对齐，保证不会截断 UTF-8 字符。
func buildSpillMarker(filename string, totalSize int, content string, previewBytes int) string {
	if previewBytes < 100 {
		previewBytes = 100
	}
	if len(content) <= previewBytes {
		return content
	}
	runes := []rune(content)
	half := previewBytes / 2

	// 从头部累加 rune 直到达到 half 字节
	headEnd := 0
	headBytes := 0
	for headEnd < len(runes) && headBytes+utf8.RuneLen(runes[headEnd]) <= half {
		headBytes += utf8.RuneLen(runes[headEnd])
		headEnd++
	}

	// 从尾部累加 rune 直到达到 half 字节
	tailStart := len(runes)
	tailBytes := 0
	for tailStart > headEnd && tailBytes+utf8.RuneLen(runes[tailStart-1]) <= half {
		tailBytes += utf8.RuneLen(runes[tailStart-1])
		tailStart--
	}

	head := string(runes[:headEnd])
	tail := string(runes[tailStart:])
	return fmt.Sprintf(
		"%s\n\n... (truncated, %d bytes total, saved to: %s) ...\n\n%s",
		head, totalSize, filename, tail,
	)
}

// handleLargeContentToFile 将大文本内容保存到临时文件并返回文件名
func handleLargeContentToFile(content string, contentType string) string {
	filename := fmt.Sprintf("*-result.%s.txt", contentType)
	fp, err := consts.TempFile(filename)
	if err != nil {
		return consts.TempFileFast(content)
	}

	fp.Write([]byte(content))
	fp.Close()
	return fp.Name()
}

// ValidateParams 验证参数 - 内部方法支持两种参数类型
func (t *Tool) validate(iSchema any, params any) (valid bool, errs []string) {
	// The compiler accepts decoded JSON values, not OrderedMap instances.
	// Normalize both parameter-only and full action schemas at this boundary.
	schemaJSON, err := json.Marshal(iSchema)
	if err != nil {
		return false, []string{fmt.Sprintf("Failed to marshal schema: %v", err)}
	}
	var plainSchema any
	if err := json.Unmarshal(schemaJSON, &plainSchema); err != nil {
		return false, []string{fmt.Sprintf("Failed to unmarshal schema: %v", err)}
	}
	// 将参数转换为普通 map 用于验证
	var paramMap map[string]any
	switch p := params.(type) {
	case *omap.OrderedMap[string, any]:
		paramMap = make(map[string]any)
		if p != nil {
			p.ForEach(func(k string, v any) bool {
				paramMap[k] = v
				return true
			})
		}
	case map[string]any:
		paramMap = p
	default:
		return false, []string{fmt.Sprintf("unsupported params type: %T", params)}
	}
	trimErrorFirstLine := func(err string) string {
		lines := strings.Split(err, "\n")
		if len(lines) > 0 && strings.HasPrefix(lines[0], "jsonschema validation ") {
			return strings.TrimSpace(strings.Join(lines[1:], "\n"))
		}
		return err
	}
	// Use an absolute synthetic URI so AddResource and internal $ref resolution
	// never depend on os.Getwd() (which breaks when cwd contains spaces).
	const schemaURI = "https://yaklang.local/schema.json"
	compiler := jsonschema.NewCompiler()
	err = compiler.AddResource(schemaURI, plainSchema)
	if err != nil {
		return false, []string{fmt.Sprintf("JSON Schema AddResource failed: %v", trimErrorFirstLine(err.Error()))}
	}
	schema, err := compiler.Compile(schemaURI)
	if err != nil {
		spew.Dump(err)
		return false, []string{fmt.Sprintf("JSON Schema Compile: %v", trimErrorFirstLine(err.Error()))}
	}
	applyDefault(schema, paramMap)

	err = schema.Validate(paramMap)
	valid = err == nil
	if !valid {
		validationErrorStr := trimErrorFirstLine(err.Error())
		errs = strings.Split(validationErrorStr, "\n")
	}

	return valid, errs
}

// ValidateParams 验证普通 map 参数
func (t *Tool) ValidateParams(params map[string]any) (bool, []string) {
	return t.validateWithSchema(params)
}

// ValidateOrderedParams 验证 OrderedMap 参数
func (t *Tool) ValidateOrderedParams(params *omap.OrderedMap[string, any]) (bool, []string) {
	return t.validateWithSchema(params)
}

// validateWithSchema 内部通用验证方法
func (t *Tool) validateWithSchema(params any) (bool, []string) {
	return t.validate(t.Tool.InputSchema.ToMap(), params)
}

func (t *Tool) Validate(params map[string]any) (bool, []string) {
	return t.validate(t.ToJSONSchema(), params)
}

// ValidateJSONString 验证JSON字符串是否符合工具的要求
func (t *Tool) ValidateJSONString(jsonStr string) (bool, []string) {
	// 解析JSON
	var data map[string]any
	if err := json.Unmarshal([]byte(jsonStr), &data); err != nil {
		return false, []string{fmt.Sprintf("无法解析JSON: %v", err)}
	}

	// 验证参数
	return t.validate(t.ToJSONSchema(), data)
}

// NewToolFromJSON 从JSON定义创建工具
func NewToolFromJSON(jsonStr string, callback func(params InvokeParams, stdout io.Writer, stderr io.Writer) (any, error)) (*Tool, error) {
	var toolDef struct {
		Name        string           `json:"name"`
		Description string           `json:"description"`
		Params      []map[string]any `json:"params"`
	}

	if err := json.Unmarshal([]byte(jsonStr), &toolDef); err != nil {
		return nil, fmt.Errorf("解析工具定义失败: %v", err)
	}

	// 创建工具
	tool, err := New(toolDef.Name,
		WithDescription(toolDef.Description),
		WithSimpleCallback(callback),
	)

	if err != nil {
		return nil, err
	}

	for _, paramDef := range toolDef.Params {
		name := utils.MapGetString(paramDef, "name")
		tool.Tool.InputSchema.Properties.Set(name, paramDef)
		if required, ok := paramDef["required"].(bool); ok && required {
			delete(paramDef, "required")
			tool.Tool.InputSchema.Required = append(tool.Tool.InputSchema.Required, name)
		}
	}

	return tool, nil
}

func applyDefault(schema *jsonschema.Schema, params map[string]any) {
	for key, prop := range schema.Properties {
		// 检查字段是否存在
		if _, exists := params[key]; !exists && prop.Default != nil {
			params[key] = *prop.Default
		}

		// prop.Types is nil when the schema property has no explicit "type" keyword,
		// which is valid JSON Schema (means any type). Guard before calling String().
		if prop.Types == nil {
			continue
		}
		types := prop.Types.String()

		// 处理嵌套对象
		if types == "[object]" && prop.Properties != nil {
			subParams, ok := params[key].(map[string]any)
			if ok {
				applyDefault(prop, subParams)
			}
		}

		// 处理数组
		var (
			arraySchema *jsonschema.Schema
			realParams  []any
			ok          bool
		)
		if types == "[array]" {
			if prop.Items2020 != nil {
				realParams, ok = params[key].([]any)
				if ok {
					arraySchema = prop.Items2020
				}
			} else if prop.Items != nil {
				switch items := prop.Items.(type) {
				case *jsonschema.Schema:
					realParams, ok = params[key].([]any)
					if ok {
						arraySchema = items
					}
				case []*jsonschema.Schema:
					// TODO handle this case
				}
			}
		}

		if arraySchema != nil && len(realParams) > 0 {
			for _, item := range realParams {
				if realParamMap, ok := item.(map[string]any); ok {
					applyDefault(arraySchema, realParamMap)
				}
			}
		}
	}
}
