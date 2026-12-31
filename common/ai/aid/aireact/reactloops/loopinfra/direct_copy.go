package loopinfra

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/tidwall/gjson"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aireact/reactloops"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
)

const directCopyField = "directly_call_copy"

// Paths admit literal keys and array indexes only. In particular no wildcards,
// filters, modifiers or expressions may reach the JSON path evaluator.
var directCopyAssignment = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_.-]*)(\[\])?=([1-9][0-9]{0,18}):(?:([1-9][0-9]{0,4})-([1-9][0-9]{0,4})|\$\.([A-Za-z0-9_-]+(?:\.[A-Za-z0-9_-]+)*))$`)

func directCopyOption() aitool.ToolOption {
	return aitool.WithStringParam(directCopyField, aitool.WithParam_Description("仅限单调用，逐行引用本任务结果，参数中省略目标字段。FIELD=ID:FIRST-LAST 复制原文行（从 1 开始，含行尾），FIELD=ID:$.path 取字符串，FIELD[]=ID:$.path 取单元素字符串数组。"))
}

func directCopySpec(action *aicommon.Action) (string, error) {
	raw, _ := lookupCanonicalActionParam(action, directCopyField)
	if raw == nil {
		return "", nil
	}
	spec, ok := raw.(string)
	if !ok {
		return "", fmt.Errorf("%s must be a string", directCopyField)
	}
	return strings.TrimSpace(spec), nil
}

// Resolve before validation and review. Stage all fields so a bad reference
// cannot leave a partial assignment. Never interpret literal argument values.
func resolveDirectCopy(loop *reactloops.ReActLoop, spec string, tool *aitool.Tool, params aitool.InvokeParams) error {
	if spec == "" {
		return nil
	}
	task := loop.GetCurrentTask()
	if task == nil || tool == nil || tool.Tool == nil || tool.InputSchema.Properties == nil || params == nil {
		return fmt.Errorf("%s requires a current task and tool schema", directCopyField)
	}
	results := currentCopyResults(loop, task)
	staged := make(aitool.InvokeParams)
	for _, line := range strings.Split(spec, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := directCopyAssignment.FindStringSubmatch(line)
		if parts == nil {
			return fmt.Errorf("%s expects FIELD=ID:FIRST-LAST or FIELD=ID:$.path", directCopyField)
		}
		key, array := parts[1], parts[2] != ""
		_, supplied := params[key]
		_, assigned := staged[key]
		if supplied || assigned {
			return fmt.Errorf("%s cannot overwrite %q", directCopyField, key)
		}
		schema, _ := tool.InputSchema.Properties.Get(key)
		prop, _ := schema.(map[string]any)
		if array {
			if prop["type"] != "array" || parts[6] == "" {
				return fmt.Errorf("%s requires a JSON path and string array destination for []", directCopyField)
			}
			prop, _ = prop["items"].(map[string]any)
		}
		if prop["type"] != "string" {
			return fmt.Errorf("%s requires a string destination for %q", directCopyField, key)
		}
		id, err := strconv.ParseInt(parts[3], 10, 64)
		if err != nil || results[id] == nil {
			return fmt.Errorf("%s result %s unavailable in this task", directCopyField, parts[3])
		}
		if path := parts[6]; path != "" {
			value := gjson.Get(aicommon.VisibleResultJSON(results[id]), path)
			if value.Type != gjson.String {
				return fmt.Errorf("%s requires a string at the exact JSON path", directCopyField)
			}
			if array {
				staged[key] = []any{value.Str}
			} else {
				staged[key] = value.Str
			}
			continue
		}
		first, _ := strconv.Atoi(parts[4])
		last, _ := strconv.Atoi(parts[5])
		lines := aicommon.VisibleVerbatimLines(results[id])
		if first > last || last > len(lines) {
			return fmt.Errorf("%s range outside visible verbatim result", directCopyField)
		}
		staged[key] = strings.Join(lines[first-1:last], "")
	}
	for key, value := range staged {
		params[key] = value
	}
	return nil
}

// Task history may outlive an item removed by timeline compression or rollback.
func currentCopyResults(loop *reactloops.ReActLoop, task aicommon.AIStatefulTask) map[int64]*aitool.ToolResult {
	var visible map[int64]bool
	if provider, ok := loop.GetConfig().(interface{ GetTimeline() *aicommon.Timeline }); ok {
		if timeline := provider.GetTimeline(); timeline != nil {
			visible = make(map[int64]bool)
			for _, id := range timeline.GetTimelineItemIDs() {
				visible[id] = true
			}
		}
	}
	results := make(map[int64]*aitool.ToolResult)
	for _, result := range task.GetAllToolCallResults() {
		if result != nil && (visible == nil || visible[result.ID]) {
			results[result.ID] = result
		}
	}
	return results
}
