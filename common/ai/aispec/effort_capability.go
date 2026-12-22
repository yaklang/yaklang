package aispec

import (
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// CanonicalReasoningEfforts defines the ordered reasoning effort spectrum from
// lowest thinking cost to highest thinking cost.
var CanonicalReasoningEfforts = []string{"none", "low", "medium", "high", "xhigh", "max"}

var canonicalEffortRank = map[string]int{
	"none": 0, "low": 1, "medium": 2, "high": 3, "xhigh": 4, "max": 5,
}

// NormalizeSupportedEfforts normalizes, deduplicates, filters to canonical
// effort names, and sorts from lowest to highest thinking cost.
func NormalizeSupportedEfforts(efforts []string) []string {
	if len(efforts) == 0 {
		return nil
	}
	present := make(map[string]bool, len(efforts))
	for _, raw := range efforts {
		if level := normalizeThinkingLevel(raw); level != "" {
			if _, ok := canonicalEffortRank[level]; ok {
				present[level] = true
			}
		}
	}
	if len(present) == 0 {
		return nil
	}
	out := make([]string, 0, len(present))
	for _, level := range CanonicalReasoningEfforts {
		if present[level] {
			out = append(out, level)
		}
	}
	return out
}

// ExtractExtendedEfforts returns the probed extended effort subset (xhigh/max)
// in canonical order.
func ExtractExtendedEfforts(supported []string) []string {
	var out []string
	for _, level := range NormalizeSupportedEfforts(supported) {
		if level == "xhigh" || level == "max" {
			out = append(out, level)
		}
	}
	return out
}

// LowestSupportedEffort returns the lowest thinking-cost effort in supported.
// When empty, ok is false, meaning no thinking parameters should be sent.
func LowestSupportedEffort(supported []string) (string, bool) {
	normalized := NormalizeSupportedEfforts(supported)
	if len(normalized) == 0 {
		return "", false
	}
	return normalized[0], true
}

// ClampThinkingLevelToSupported clamps a requested thinking level against a
// model's probed capabilities. When supportedProbed is false, it preserves
// legacy behavior (clamping only xhigh/max against legacyExtended).
func ClampThinkingLevelToSupported(requested string, supported []string, supportedProbed bool, legacyExtended []string) string {
	level := normalizeThinkingLevel(requested)
	if level == "" {
		return ""
	}
	if !supportedProbed {
		if level == "xhigh" || level == "max" {
			for _, e := range legacyExtended {
				if normalizeThinkingLevel(e) == level {
					return level
				}
			}
			return "high"
		}
		return level
	}

	normalized := NormalizeSupportedEfforts(supported)
	if len(normalized) == 0 {
		return ""
	}
	if slices.Contains(normalized, level) {
		return level
	}
	if level == "none" {
		return normalized[0]
	}

	reqRank, ok := canonicalEffortRank[level]
	if !ok {
		return ""
	}
	bestLower, lowestThinking := "", ""
	for _, cand := range normalized {
		if cand == "none" {
			continue
		}
		if lowestThinking == "" {
			lowestThinking = cand
		}
		if canonicalEffortRank[cand] <= reqRank {
			bestLower = cand
		}
	}
	if bestLower != "" {
		return bestLower
	}
	return lowestThinking
}

// ThinkingEffortErrorKind classifies an upstream AI error with respect to
// thinking/reasoning effort parameter compatibility.
type ThinkingEffortErrorKind int

const (
	ThinkingErrNone ThinkingEffortErrorKind = iota
	ThinkingErrTransient
	ThinkingErrUnsupportedParam
	ThinkingErrUnsupportedValue
	ThinkingErrOpaqueClientError
	ThinkingErrOtherClientError
)

var (
	httpStatusInErrorRe = regexp.MustCompile(`(?i)\bhttp\s+(\d{3})\b`)

	directThinkingNeedles = []string{
		"reasoning_effort", "reasoning.effort", "enable_thinking", "budget_tokens",
		"thinking_budget", "thinking_level", "thinking.type", `"thinking"`, `'thinking'`,
		`"reasoning"`, `'reasoning'`, "parameter 'thinking'", `parameter "thinking"`,
		"parameter 'reasoning'", `parameter "reasoning"`, "parameter 'effort'",
		`parameter "effort"`, "field 'thinking'", `field "thinking"`, "field 'reasoning'",
		`field "reasoning"`, "reasoning effort", "thinking mode", "thinking cannot",
		"thinking can not", "thinking is not", "disable thinking", "disabling thinking",
		"effort level",
	}
	unknownParamNeedles = []string{
		"unknown parameter", "unknown field", "unrecognized request argument",
		"unrecognized field", "unrecognized parameter", "extra_forbidden",
		"extra inputs are not permitted", "unexpected keyword argument",
		"additional properties are not allowed", "unsupported parameter",
		"not a valid parameter", "not allowed for this model",
		"does not support parameter", "未知参数", "不支持的参数", "多余参数",
	}
	unsupportedValueNeedles = []string{
		"invalid value", "unsupported value", "unsupported", "not supported",
		"not allowed", "must be one of", "supported values", "input should be",
		"invalid enum", "invalid choice", "cannot be disabled", "can not be disabled",
		"does not support", "不支持", "不合法", "无效", "非法",
	}
	nonThinkingClientNeedles = []string{
		"context_length", "context length", "maximum context", "too many tokens",
		"token limit", "model_not_found", "model not found", "does not exist",
		"invalid_api_key", "invalid api key", "unauthorized", "authentication",
		"insufficient_quota", "insufficient balance", "quota exceeded", "billing",
		"rate limit", "content_policy", "content filter", "safety", "moderation",
		"tool_calls", "tool_choice", "function_call", "image_url",
		"余额不足", "模型不存在", "无权限", "鉴权",
	}
)

func containsAny(s string, needles []string) bool {
	for _, n := range needles {
		if strings.Contains(s, n) {
			return true
		}
	}
	return false
}

// IsLikelyErrorResponseBody reports whether a payload looks like an API JSON
// error object (including HTTP-200 gateways that wrap error JSON in the body).
func IsLikelyErrorResponseBody(body string) bool {
	lower := strings.ToLower(strings.TrimSpace(body))
	return strings.Contains(lower, `"error"`) &&
		(strings.Contains(lower, `"message"`) || strings.Contains(lower, `"code"`) || strings.Contains(lower, `"type"`))
}

// ClassifyThinkingEffortError inspects an upstream status code, response body,
// and Go error to decide whether the failure is a thinking-effort rejection,
// another client error, or a transient/transport failure.
func ClassifyThinkingEffortError(statusCode int, body string, err error) ThinkingEffortErrorKind {
	if statusCode == 0 && err == nil && !IsLikelyErrorResponseBody(body) {
		return ThinkingErrNone
	}
	if err != nil && (errors.Is(err, ErrRequestSizeLimit) || errors.Is(err, ErrPromptOverflow) || IsUnsupportedImageInput(err)) {
		return ThinkingErrOtherClientError
	}

	errText := ""
	if err != nil {
		errText = err.Error()
	}
	if statusCode == 0 && errText != "" {
		if m := httpStatusInErrorRe.FindStringSubmatch(errText); len(m) == 2 {
			if parsed, convErr := strconv.Atoi(m[1]); convErr == nil {
				statusCode = parsed
			}
		}
	}

	if statusCode == 401 || statusCode == 403 || statusCode == 408 || statusCode == 429 || statusCode >= 500 {
		return ThinkingErrTransient
	}
	if statusCode == 404 {
		return ThinkingErrOtherClientError
	}

	isWrapped200Error := statusCode >= 200 && statusCode < 300 && IsLikelyErrorResponseBody(body)
	if statusCode == 0 {
		if !IsLikelyErrorResponseBody(body) && !IsLikelyErrorResponseBody(errText) {
			return ThinkingErrTransient
		}
	} else if statusCode != 400 && statusCode != 422 && !isWrapped200Error {
		if statusCode >= 200 && statusCode < 300 && err == nil {
			return ThinkingErrNone
		}
		return ThinkingErrTransient
	}

	combined := strings.ToLower(strings.TrimSpace(body + "\n" + errText))
	if combined == "" {
		return ThinkingErrOpaqueClientError
	}
	if hasThinkingFieldSignal(combined) {
		if containsAny(combined, unknownParamNeedles) {
			return ThinkingErrUnsupportedParam
		}
		return ThinkingErrUnsupportedValue
	}
	if containsAny(combined, nonThinkingClientNeedles) {
		return ThinkingErrOtherClientError
	}
	return ThinkingErrOpaqueClientError
}

// IsUnsupportedThinkingEffortError reports whether err clearly indicates that
// the upstream rejected a thinking/reasoning effort parameter or value.
func IsUnsupportedThinkingEffortError(err error) bool {
	if err == nil {
		return false
	}
	kind := ClassifyThinkingEffortError(0, "", err)
	return kind == ThinkingErrUnsupportedParam || kind == ThinkingErrUnsupportedValue
}

func hasThinkingFieldSignal(lower string) bool {
	if containsAny(lower, directThinkingNeedles) {
		return true
	}
	if (strings.Contains(lower, "effort") || strings.Contains(lower, "thinking")) &&
		(containsAny(lower, unknownParamNeedles) || containsAny(lower, unsupportedValueNeedles)) {
		return true
	}
	return (strings.Contains(lower, "'low'") || strings.Contains(lower, `"low"`)) &&
		(strings.Contains(lower, "'medium'") || strings.Contains(lower, `"medium"`) ||
			strings.Contains(lower, "'high'") || strings.Contains(lower, `"high"`))
}
