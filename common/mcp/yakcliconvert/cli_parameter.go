package yakcliconvert

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"

	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/omap"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
)

func ConvertCliParameterToTool(toolName string, prog *ssaapi.Program) *mcp.Tool {
	tool, _ := ConvertCliParameterToToolChecked(toolName, prog)
	return tool
}

// ConvertCliParameterToToolChecked reports malformed explicit parameter schemas
// so a caller can reject declarations that cannot safely be offered to a model.
func ConvertCliParameterToToolChecked(toolName string, prog *ssaapi.Program) (*mcp.Tool, error) {
	var schemaErr error
	properties := make(map[string]any)
	description := ""
	requiredProperties := make([]string, 0)

	getConstString := func(v *ssaapi.Value) string {
		if str, ok := v.GetConstValue().(string); ok {
			return str
		}
		return ""
	}
	getConstBool := func(v *ssaapi.Value) bool {
		if b, ok := v.GetConstValue().(bool); ok {
			return b
		}
		return false
	}

	handleJsonSchemaType := func(result map[string]any, funcName string) bool {
		addType := func(jsonType string, description ...string) {
			result["type"] = jsonType
			if len(description) > 0 {
				result["description"] = description[0]
			}
		}
		addArrayItemType := func(jsonType string) {
			result["items"] = map[string]any{"type": jsonType}
		}

		switch funcName {
		case "cli.String", "cli.Text":
			addType("string")
		case "cli.Bool":
			addType("boolean")
		case "cli.Int", "cli.Integer":
			addType("integer")
		case "cli.Double", "cli.Float":
			addType("number")
		case "cli.File":
			addType("string", "(filepath)")
		case "cli.FileNames", "cli.LineDict":
			addType("array", "(multi-filepaths)")
			addArrayItemType("string")
		case "cli.FolderName":
			addType("string", "(folder-path)")
		case "cli.FileOrContent":
			addType("string", "(filepath or content)")
		case "cli.StringSlice":
			addType("array")
			addArrayItemType("string")
		case "cli.YakCode":
			addType("string", "(code)")
		case "cli.HTTPPacket":
			addType("string", "(http-packet)")
		case "cli.Url", "cli.Urls":
			addType("array", "(url)")
			addArrayItemType("string")
		case "cli.Port", "cli.Ports":
			addType("array", "(port, allow ranges, e.g. 5-10)")
			addArrayItemType("string")
		case "cli.Net", "cli.Network", "cli.Host", "cli.Hosts":
			addType("array", "(host, allow cidr, e.g. 192.168.1.0/24)")
			addArrayItemType("string")
		case "cli.Json":
		default:
			return false
		}
		return true
	}

	handleOption := func(field map[string]any, opt *ssaapi.Value) {
		if !opt.IsCall() {
			// skip no function call
			return
		}
		arg1 := getConstString(opt.GetOperand(1))
		var enum []string

		switch opt.GetOperand(0).GetName() {
		case "cli.setHelp":
			if desc, ok := field["description"]; ok {
				field["description"] = fmt.Sprintf("%s %s", arg1, desc)
			} else {
				field["description"] = arg1
			}
		case "cli.setRequired":
			field["required"] = getConstBool(opt.GetOperand(1))
		case "cli.setDefault":
			defaultValue := opt.GetOperand(1).GetConstValue()
			if field["type"] == "array" {
				if value, ok := defaultValue.(string); ok {
					if value == "" {
						defaultValue = []string{}
					} else {
						defaultValue = strings.Split(value, ",")
					}
				}
			}
			field["default"] = defaultValue
		case "cli.setMultipleSelect":
			if field["type"] == "array" && !getConstBool(opt.GetOperand(1)) {
				field["maxItems"] = 1
			}
		case "cli.setSelectOption":
			enum = append(enum, getConstString(opt.GetOperand(2)))
		case "cli.setJsonSchema":
			schema := make(map[string]any)
			err := json.Unmarshal([]byte(arg1), &schema)
			if err != nil || schema == nil {
				if schemaErr == nil {
					schemaErr = fmt.Errorf("cli.setJsonSchema requires a valid JSON object")
				}
			} else {
				// A union schema without a top-level type intentionally replaces the
				// primitive type inferred from cli.String/cli.Int. Keeping both would
				// turn `oneOf: [string, object]` into `type: string AND oneOf`, causing
				// ReAct preflight validation to reject the documented object form before
				// the Yak script can normalize it or emit actionable output.
				_, hasExplicitType := schema["type"]
				_, hasOneOf := schema["oneOf"]
				_, hasAnyOf := schema["anyOf"]
				if !hasExplicitType && (hasOneOf || hasAnyOf) {
					delete(field, "type")
					delete(field, "items")
				}
				maps.Copy(field, schema)
			}
		}

		if len(enum) > 0 {
			enumSchema := field
			if field["type"] == "array" {
				itemSchema, ok := field["items"].(map[string]any)
				if !ok {
					itemSchema = make(map[string]any)
					field["items"] = itemSchema
				}
				enumSchema = itemSchema
			}
			old, ok := enumSchema["enum"].([]string)
			if ok {
				enumSchema["enum"] = append(old, enum...)
			} else {
				enumSchema["enum"] = enum
			}
		}
	}

	parseCliParameterFunc := func(v *ssaapi.Value, funcName string) {
		v.GetUsers().Filter(
			func(v *ssaapi.Value) bool {
				// only function call and must be reachable
				return v.IsCall() && v.IsReachable() != -1
			},
		).ForEach(func(v *ssaapi.Value) {
			if funcName == "cli.help" {
				// skip help function
				description = getConstString(v.GetOperand(1))
				return
			}

			nameValue := v.GetOperand(1)
			paramName := ""
			if nameValue.IsConstInst() {
				if c := nameValue.GetConst(); c.IsString() {
					paramName = c.VarString()
				}
			} else {
				paramName = nameValue.String()
			}

			if paramName == "" {
				return
			}

			field := make(map[string]any)
			valid := handleJsonSchemaType(field, funcName)
			// skip if meet cli options
			if !valid {
				return
			}

			opLen := len(v.GetOperands())
			// handler option
			for i := 2; i < opLen; i++ {
				handleOption(field, v.GetOperand(i))
			}

			// cli.Json consumes a JSON string at runtime, while the generated tool
			// schema exposes an object. Decode its default here so schema default
			// application does not inject a string that immediately fails validation.
			if funcName == "cli.Json" {
				if raw, ok := field["default"].(string); ok {
					var objectDefault map[string]any
					if err := json.Unmarshal([]byte(raw), &objectDefault); err == nil {
						field["default"] = objectDefault
					}
				}
			}

			// CLI list defaults use textual separators, while the tool supplies
			// an array. Keep host, port and URL expressions for the caller.
			if raw, ok := field["default"].(string); ok && field["type"] == "array" {
				if items, ok := field["items"].(map[string]any); ok && items["type"] == "string" {
					values := []string{}
					if funcName == "cli.LineDict" {
						values = append(values, utils.ParseStringToLines(raw)...)
					} else {
						values = append(values, utils.PrettifyListFromStringSplited(raw, ",")...)
					}
					field["default"] = values
				}
			}

			// Remove required from property schema and add to InputSchema.required
			if required, ok := field["required"].(bool); ok && required {
				delete(field, "required")
				requiredProperties = append(requiredProperties, paramName)
			}

			properties[paramName] = field
		})
	}

	prog.Ref("cli").GetOperands().ForEach(func(v *ssaapi.Value) {
		if !v.IsFunction() {
			return
		}
		funcName := v.GetName()
		if funcName == "cli.UI" {
			return
		}

		// cli parameter
		parseCliParameterFunc(v, v.GetName())
	})

	tool := mcp.NewTool(toolName)
	tool.Description = description
	tool.InputSchema.Required = requiredProperties

	// 将 map[string]any 转换为 OrderedMap
	orderedProps := omap.NewEmptyOrderedMap[string, any]()
	for k, v := range properties {
		orderedProps.Set(k, v)
	}
	tool.InputSchema.Properties = orderedProps

	return tool, schemaErr
}
