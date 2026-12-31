package reifytools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strings"

	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/yak/binary/schema"
	"github.com/yaklang/yaklang/common/yak/binary/service"
)

const (
	minTimeoutSeconds = 1
	maxTimeoutSeconds = 600
)

func targetDefaults(defaultTimeout float64) map[string]any {
	return map[string]any{
		"loader":          "",
		"arch":            "",
		"bits":            0,
		"endian":          "",
		"base_addr":       "",
		"target_mode":     "",
		"store":           "",
		"hex":             true,
		"timeout_seconds": defaultTimeout,
	}
}

// isRuntimeMetadataKey reports keys injected by the AI runtime rather than the
// tool schema. Tool.InvokeWithParams restores runtime_id after validation, so
// callbacks receive it; strict service decoding must not treat it as a tool
// argument.
func isRuntimeMetadataKey(key string) bool {
	switch key {
	case "runtime_id", "@action", "__DEFAULT__", "__FALLBACK__", "__[yaklang-raw]__":
		return true
	default:
		return false
	}
}

func mergeDefaults(raw aitool.InvokeParams, defaults map[string]any) map[string]any {
	merged := make(map[string]any, len(defaults)+len(raw))
	for key, value := range defaults {
		merged[key] = value
	}
	for key, value := range raw {
		if value == nil || isRuntimeMetadataKey(key) {
			continue
		}
		merged[key] = value
	}
	return merged
}

func numericValue(value any) (float64, error) {
	switch typed := value.(type) {
	case int:
		return float64(typed), nil
	case int8:
		return float64(typed), nil
	case int16:
		return float64(typed), nil
	case int32:
		return float64(typed), nil
	case int64:
		return float64(typed), nil
	case uint:
		return float64(typed), nil
	case uint8:
		return float64(typed), nil
	case uint16:
		return float64(typed), nil
	case uint32:
		return float64(typed), nil
	case uint64:
		return float64(typed), nil
	case float32:
		return float64(typed), nil
	case float64:
		return typed, nil
	case json.Number:
		parsed, err := typed.Float64()
		if err != nil {
			return 0, err
		}
		return parsed, nil
	default:
		return 0, fmt.Errorf("not a number: %T", value)
	}
}

func validateIntField(values map[string]any, key string, min, max int) error {
	value, ok := values[key]
	if !ok || value == nil {
		return nil
	}
	number, err := numericValue(value)
	if err != nil {
		return fmt.Errorf("%s must be an integer", key)
	}
	if math.Trunc(number) != number {
		return fmt.Errorf("%s must be an integer", key)
	}
	if number < float64(min) || (max >= 0 && number > float64(max)) {
		if max >= 0 {
			return fmt.Errorf("%s=%v is out of range [%d,%d]", key, value, min, max)
		}
		return fmt.Errorf("%s=%v is below the minimum %d", key, value, min)
	}
	return nil
}

func validateTimeoutField(values map[string]any) error {
	return validateIntField(values, "timeout_seconds", minTimeoutSeconds, maxTimeoutSeconds)
}

func decodeToolParams[P any](raw aitool.InvokeParams, defaults map[string]any, validate func(map[string]any) error) (P, error) {
	var params P
	merged := mergeDefaults(raw, defaults)
	if validate != nil {
		if err := validate(merged); err != nil {
			return params, err
		}
	}
	encoded, err := json.Marshal(merged)
	if err != nil {
		return params, fmt.Errorf("encode params: %w", err)
	}
	if err := json.Unmarshal(encoded, &params); err != nil {
		return params, fmt.Errorf("decode params: %w", err)
	}
	return params, nil
}

func writeBusinessError(stderr io.Writer, report *schema.Report) {
	if stderr == nil || report == nil || report.OK || report.Error == nil {
		return
	}
	_, _ = fmt.Fprintf(stderr, "[reify:%s] %s\n", report.Error.Code, report.Error.Message)
}

func invokeThroughService[P any](
	ctx context.Context,
	raw aitool.InvokeParams,
	stderr io.Writer,
	defaults map[string]any,
	validate func(map[string]any) error,
	run func(context.Context, P) (map[string]any, *schema.Report, error),
) (any, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	params, err := decodeToolParams[P](raw, defaults, validate)
	if err != nil {
		return nil, err
	}
	runCtx, release := service.WithArtifactCache(ctx)
	defer release()
	result, report, err := run(runCtx, params)
	if err != nil {
		return nil, err
	}
	writeBusinessError(stderr, report)
	if result == nil {
		return nil, fmt.Errorf("reify returned an empty result")
	}
	return result, nil
}

func requireStringField(values map[string]any, key string) error {
	value, ok := values[key]
	if !ok || value == nil {
		return fmt.Errorf("%s is required", key)
	}
	text, ok := value.(string)
	if !ok {
		return fmt.Errorf("%s must be a string", key)
	}
	if strings.TrimSpace(text) == "" {
		return fmt.Errorf("%s is required", key)
	}
	return nil
}

func inspectDefaults() map[string]any {
	defaults := targetDefaults(60)
	for key, value := range map[string]any{
		"view":            "detect",
		"detail":          "summary",
		"filter":          "",
		"limit":           100,
		"offset":          0,
		"exec_only":       false,
		"program_headers": false,
		"symbol_include":  "",
		"symbol_kind":     "",
		"debug_file":      "",
		"with_plt":        false,
		"reachability":    false,
		"check_boundary":  false,
		"address":         "",
	} {
		defaults[key] = value
	}
	return defaults
}

func makeInspectHandler() aitool.InvokeCallback {
	return func(ctx context.Context, raw aitool.InvokeParams, _ *aitool.ToolRuntimeConfig, _, stderr io.Writer) (any, error) {
		return invokeThroughService(ctx, raw, stderr, inspectDefaults(), func(values map[string]any) error {
			if err := validateTimeoutField(values); err != nil {
				return err
			}
			if err := validateIntField(values, "limit", 1, 2000); err != nil {
				return err
			}
			return validateIntField(values, "offset", 0, -1)
		}, service.RunInspect)
	}
}

func analyzeDefaults() map[string]any {
	defaults := targetDefaults(120)
	for key, value := range map[string]any{
		"function":       "",
		"address":        "",
		"size":           "",
		"range":          "",
		"section":        "",
		"mode":           "ssair",
		"asm_syntax":     "intel",
		"annotate":       "",
		"jump_tables":    false,
		"code_only":      false,
		"self_contained": false,
		"callers":        false,
		"callees":        false,
		"class_scope":    false,
		"depth":          1,
		"reverse":        false,
		"all":            false,
		"struct_name":    "",
		"min_fields":     2,
		"class_name":     "",
		"decompile":      false,
		"jdk_version":    0,
		"line":           0,
		"inline":         false,
		"detail":         "",
		"limit":          200,
		"offset":         0,
	} {
		defaults[key] = value
	}
	return defaults
}

func makeAnalyzeHandler() aitool.InvokeCallback {
	return func(ctx context.Context, raw aitool.InvokeParams, _ *aitool.ToolRuntimeConfig, _, stderr io.Writer) (any, error) {
		return invokeThroughService(ctx, raw, stderr, analyzeDefaults(), func(values map[string]any) error {
			if err := requireStringField(values, "action"); err != nil {
				return err
			}
			if err := validateTimeoutField(values); err != nil {
				return err
			}
			if err := validateIntField(values, "limit", 1, 2000); err != nil {
				return err
			}
			if err := validateIntField(values, "offset", 0, -1); err != nil {
				return err
			}
			if err := validateIntField(values, "depth", 0, 16); err != nil {
				return err
			}
			if err := validateIntField(values, "min_fields", 1, -1); err != nil {
				return err
			}
			return validateIntField(values, "jdk_version", 0, -1)
		}, service.RunAnalyze)
	}
}

func searchDefaults() map[string]any {
	defaults := targetDefaults(90)
	for key, value := range map[string]any{
		"value":               "",
		"kind":                "",
		"substring":           false,
		"regex":               false,
		"case_insensitive":    false,
		"min_len":             4,
		"encoding":            "ascii",
		"sections":            []string{},
		"with_refs":           false,
		"used_by":             "",
		"address":             "",
		"addresses":           []string{},
		"sources":             "all",
		"from_strings":        "",
		"with_values":         false,
		"section":             "",
		"size":                0,
		"max_bytes":           4096,
		"file_offset":         false,
		"context":             0,
		"stride":              0,
		"count":               0,
		"fields":              []string{},
		"resolve_relocations": false,
		"deref_string":        false,
		"allow_zero_rows":     false,
		"limit":               100,
		"offset":              0,
		"detail":              "full",
	} {
		defaults[key] = value
	}
	return defaults
}

func makeSearchHandler() aitool.InvokeCallback {
	return func(ctx context.Context, raw aitool.InvokeParams, _ *aitool.ToolRuntimeConfig, _, stderr io.Writer) (any, error) {
		return invokeThroughService(ctx, raw, stderr, searchDefaults(), func(values map[string]any) error {
			if err := requireStringField(values, "action"); err != nil {
				return err
			}
			if err := validateTimeoutField(values); err != nil {
				return err
			}
			if err := validateIntField(values, "limit", 1, 2000); err != nil {
				return err
			}
			if err := validateIntField(values, "offset", 0, -1); err != nil {
				return err
			}
			if err := validateIntField(values, "min_len", 1, -1); err != nil {
				return err
			}
			if err := validateIntField(values, "max_bytes", 1, 65536); err != nil {
				return err
			}
			if err := validateIntField(values, "context", 0, 4096); err != nil {
				return err
			}
			if err := validateIntField(values, "stride", 0, -1); err != nil {
				return err
			}
			return validateIntField(values, "count", 0, -1)
		}, service.RunSearch)
	}
}

func projectDefaults() map[string]any {
	return map[string]any{
		"store":           "",
		"path":            "",
		"id":              "",
		"function":        "",
		"mode":            "",
		"limit":           100,
		"offset":          0,
		"workers":         0,
		"fast":            false,
		"all":             false,
		"force":           false,
		"max_functions":   0,
		"max_size":        "",
		"older_than":      "",
		"dry_run":         true,
		"hex":             true,
		"timeout_seconds": 180,
	}
}

func makeProjectHandler() aitool.InvokeCallback {
	return func(ctx context.Context, raw aitool.InvokeParams, _ *aitool.ToolRuntimeConfig, _, stderr io.Writer) (any, error) {
		return invokeThroughService(ctx, raw, stderr, projectDefaults(), func(values map[string]any) error {
			if err := requireStringField(values, "op"); err != nil {
				return err
			}
			if err := validateTimeoutField(values); err != nil {
				return err
			}
			if err := validateIntField(values, "limit", 1, 2000); err != nil {
				return err
			}
			if err := validateIntField(values, "offset", 0, -1); err != nil {
				return err
			}
			return validateIntField(values, "workers", 0, -1)
		}, service.RunProject)
	}
}
