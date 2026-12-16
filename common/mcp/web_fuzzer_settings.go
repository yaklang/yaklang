package mcp

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"

	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
)

// These names and units match the editor cache, not the protobuf request.
type webFuzzerSetting struct {
	name, kind, description string
	values                  []string
	minimum                 float64
}

var webFuzzerSettings = []webFuzzerSetting{
	{name: "disableHotPatch", kind: "boolean", description: "false enables this tab's hotPatchCode; true disables it. New tabs default to true. Global engine hot patches have a separate switch."},
	{name: "timeout", kind: "number", minimum: 0.001, description: "Per-request timeout in seconds (default 30), distinct from execute timeoutSeconds for the entire run."},
	{name: "dialTimeoutSeconds", kind: "number", minimum: 0.001, description: "Connection timeout in seconds (default 10)."},
	{name: "repeatTimes", kind: "integer", description: "Repetition count. 0 or 1 sends once; N greater than 1 repeats each generated request N times."},
	{name: "maxBodySize", kind: "number", minimum: 0.001, description: "Response body limit in MiB (default 5)."},
	{name: "fuzzTagMode", kind: "string", values: []string{"standard", "close", "legacy"}, description: "standard expands Fuzztags; close sends literal tags; legacy uses the legacy parser."},
	{name: "fuzzTagSyncIndex", kind: "boolean", description: "Expand corresponding tag values at the same index."},
	{name: "noFollowRedirect", kind: "boolean", description: "true disables redirect following (default true)."},
	{name: "followJSRedirect", kind: "boolean", description: "Follow JavaScript redirects when redirect handling is enabled."},
	{name: "redirectCount", kind: "integer", description: "Maximum redirects (default 3)."},
	{name: "maxRetryTimes", kind: "integer", description: "Maximum retry attempts; 0 disables retries."},
	{name: "retry", kind: "boolean", description: "Enable retryConfiguration.statusCode."},
	{name: "noRetry", kind: "boolean", description: "Enable noRetryConfiguration.statusCode."},
	{name: "retryConfiguration", kind: "status", description: "Retry status codes, e.g. 500-599. Object fields are patched individually."},
	{name: "noRetryConfiguration", kind: "status", description: "Status codes excluded from retries."},
	{name: "retryWaitSeconds", kind: "number", description: "Initial retry wait in seconds."},
	{name: "retryMaxWaitSeconds", kind: "number", description: "Maximum retry wait in seconds."},
	{name: "noSystemProxy", kind: "boolean", description: "Ignore operating-system proxy settings."},
	{name: "disableUseConnPool", kind: "boolean", description: "Disable reusable HTTP connections."},
	{name: "noFixContentLength", kind: "boolean", description: "Preserve packet fields instead of automatic packet fixes."},
	{name: "isGmTLS", kind: "boolean", description: "Use GM/TLS when HTTPS is enabled."},
	{name: "randomJA3", kind: "boolean", description: "Randomize the TLS client fingerprint."},
	{name: "overwriteSNI", kind: "string", values: []string{"auto", "mandatory", "clear"}, description: "auto follows the request host; mandatory uses sNI; clear sends no SNI."},
	{name: "sNI", kind: "string", description: "SNI value when overwriteSNI=mandatory. Empty when clear."},
	{name: "enableRandomChunked", kind: "boolean", description: "Send the request body using random chunked segments."},
	{name: "randomChunkedMinLength", kind: "integer", description: "Minimum chunk size in bytes (default 10)."},
	{name: "randomChunkedMaxLength", kind: "integer", description: "Maximum chunk size in bytes (default 25)."},
	{name: "randomChunkedMinDelay", kind: "integer", description: "Milliseconds."},
	{name: "randomChunkedMaxDelay", kind: "integer", description: "Milliseconds."},
	{name: "dnsServers", kind: "strings", description: "DNS server addresses; [] clears per-tab selections."},
	{name: "etcHosts", kind: "pairs", description: "Host-to-IP overrides, as Key/Value objects."},
	{name: "methodGet", kind: "pairs", description: "GET query replacements, as Key/Value objects. Values may contain fuzztags."},
	{name: "methodPost", kind: "pairs", description: "POST form replacements, as Key/Value objects."},
	{name: "headers", kind: "pairs", description: "HTTP header replacements, as Key/Value objects."},
	{name: "cookie", kind: "pairs", description: "Cookie replacements, as Key/Value objects."},
}

func webFuzzerSettingsOption() mcp.ToolOption {
	options := make([]mcp.ToolOption, 0, len(webFuzzerSettings))
	for _, field := range webFuzzerSettings {
		schema := map[string]any{"type": field.kind, "description": field.description}
		switch field.kind {
		case "integer", "number":
			schema["minimum"] = field.minimum
		case "strings":
			schema["type"], schema["items"] = "array", map[string]any{"type": "string"}
		case "pairs":
			schema["type"], schema["items"] = "array", map[string]any{"type": "object", "required": []string{"Key", "Value"}, "additionalProperties": false, "properties": map[string]any{"Key": map[string]any{"type": "string", "description": "Parameter/header/cookie or hostname key."}, "Value": map[string]any{"type": "string", "description": "Replacement value or IP address."}}}
		case "status":
			schema["type"], schema["additionalProperties"], schema["properties"] = "object", false, map[string]any{"statusCode": map[string]any{"type": "string", "description": "Comma-separated status codes or ranges, e.g. 429,500-599."}, "keyWord": map[string]any{"type": "string", "description": "Editor metadata; the engine retry condition uses statusCode."}}
		}
		if field.values != nil {
			schema["enum"] = field.values
		}
		options = append(options, mcp.WithRaw(field.name, schema))
	}
	return mcp.WithStruct("settings", []mcp.PropertyOption{mcp.Description("Partial advanced settings using Yakit field names and units. Omitted fields are preserved. Arrays replace the whole field; [] clears. methodGet/methodPost/headers/cookie generate the original request plus separate mutation variants, not one merged request. Read includeSettings=true before editing. Unset fields use editor/engine defaults."), func(s map[string]any) { s["additionalProperties"] = false }}, options...)
}

func applyWebFuzzerSettings(params map[string]any, value any) error {
	var patch map[string]any
	if err := decodeWebFuzzerJSON(value, &patch, "settings"); err != nil {
		return err
	}
	if patch == nil {
		return fmt.Errorf("settings must be an object")
	}
	for key, value := range patch {
		index := slices.IndexFunc(webFuzzerSettings, func(field webFuzzerSetting) bool { return field.name == key })
		if index < 0 {
			return fmt.Errorf("unsupported settings.%s", key)
		}
		field := webFuzzerSettings[index]
		valid := false
		switch field.kind {
		case "boolean":
			_, valid = value.(bool)
		case "string":
			v, ok := value.(string)
			valid = ok && (field.values == nil || slices.Contains(field.values, v))
		case "integer", "number":
			v, ok := value.(float64)
			valid = ok && !math.IsNaN(v) && !math.IsInf(v, 0) && v >= field.minimum && v < math.MaxInt64 && (field.kind != "integer" || v == math.Trunc(v))
		case "strings":
			var items []string
			valid = decodeWebFuzzerJSON(value, &items, "settings."+key) == nil && items != nil
		case "pairs":
			var items []map[string]any
			valid = decodeWebFuzzerJSON(value, &items, "settings."+key) == nil && items != nil
			for _, item := range items {
				_, keyOK := item["Key"].(string)
				_, valOK := item["Value"].(string)
				valid = valid && len(item) == 2 && keyOK && valOK
			}
		case "status":
			v, ok := value.(map[string]any)
			valid = ok && v != nil
			merged := map[string]any{"statusCode": "", "keyWord": ""}
			if current, ok := params[key].(map[string]any); ok {
				for k, v := range current {
					merged[k] = v
				}
			}
			for k, v := range v {
				_, ok := v.(string)
				valid = valid && ok && (k == "statusCode" || k == "keyWord")
				merged[k] = v
			}
			value = merged
		}
		if !valid {
			return fmt.Errorf("invalid settings.%s", key)
		}
		params[key] = value
	}
	// Validate coupled fields after merging, so a one-field patch respects the saved other bound.
	for _, bounds := range []struct {
		min, max               string
		minDefault, maxDefault float64
	}{
		{"randomChunkedMinLength", "randomChunkedMaxLength", 10, 25},
		{"randomChunkedMinDelay", "randomChunkedMaxDelay", 50, 100},
	} {
		min, max := bounds.minDefault, bounds.maxDefault
		if v, ok := params[bounds.min].(float64); ok {
			min = v
		}
		if v, ok := params[bounds.max].(float64); ok {
			max = v
		}
		if min > max {
			return fmt.Errorf("settings.%s must not exceed %s", bounds.min, bounds.max)
		}
	}
	return nil
}

func savedWebFuzzerSettings(raw string) (map[string]any, error) {
	var cache struct{ PageParams map[string]json.RawMessage }
	if err := json.Unmarshal([]byte(raw), &cache); err != nil {
		return nil, err
	}
	result := map[string]any{}
	for _, field := range webFuzzerSettings {
		if v, ok := cache.PageParams[field.name]; ok {
			result[field.name] = v
		}
	}
	return result, nil
}
