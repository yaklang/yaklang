package aitool

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/yaklang/yaklang/common/utils"
)

// ToolExecutionStatus describes explicit execution semantics reported by a
// tool. It is deliberately separate from ToolResult.Success, which only says
// that the invocation protocol produced a result envelope.
type ToolExecutionStatus string

const (
	ToolExecutionStatusUnknown   ToolExecutionStatus = "unknown"
	ToolExecutionStatusSucceeded ToolExecutionStatus = "succeeded"
	ToolExecutionStatusFailed    ToolExecutionStatus = "failed"
)

// FreezeExecutionStatus captures the structured execution verdict on the
// ToolResult before canonicalization overwrites Data with a text preview.
func (t *ToolResult) FreezeExecutionStatus() {
	if t == nil {
		return
	}
	status, detail := t.GetExecutionStatus()
	if status != "" && status != ToolExecutionStatusUnknown {
		t.ExecutionStatus = status
		t.ExecutionStatusDetail = detail
	}
}

// GetExecutionStatus classifies only explicit, machine-readable outcome
// fields. Arbitrary tool results (including HTTP status codes) stay unknown so
// the task verifier can decide whether the observed result satisfies the goal.
func (t *ToolResult) GetExecutionStatus() (ToolExecutionStatus, string) {
	if t == nil || !t.Success {
		return ToolExecutionStatusUnknown, ""
	}
	if t.ExecutionStatus != "" && t.ExecutionStatus != ToolExecutionStatusUnknown {
		return t.ExecutionStatus, t.ExecutionStatusDetail
	}

	result := t.Data
	switch value := t.Data.(type) {
	case *ToolExecutionResult:
		if value == nil {
			return ToolExecutionStatusUnknown, ""
		}
		result = value.Result
	case ToolExecutionResult:
		result = value.Result
	case string:
		if parsed := parseCanonicalResultJSONFields(value); len(parsed) > 0 {
			result = parsed
		}
	default:
		if envelope := utils.InterfaceToGeneralMap(t.Data); len(envelope) > 0 {
			if semanticResult, ok := envelope["result"]; ok {
				result = semanticResult
			}
		}
	}

	fields := utils.InterfaceToGeneralMap(result)
	if len(fields) == 0 {
		return ToolExecutionStatusUnknown, ""
	}

	if timedOut, ok := explicitBool(fields["timed_out"]); ok && timedOut {
		return ToolExecutionStatusFailed, executionStatusDetail(fields,
			"timed_out", "exit_code", "exit_code_accepted", "termination_reason")
	}
	if accepted, ok := explicitBool(fields["exit_code_accepted"]); ok {
		status := ToolExecutionStatusFailed
		if accepted {
			status = ToolExecutionStatusSucceeded
		}
		return status, executionStatusDetail(fields,
			"exit_code", "exit_code_accepted", "timed_out", "termination_reason")
	}
	if transportError := strings.TrimSpace(utils.InterfaceToString(fields["transport_error"])); transportError != "" {
		return ToolExecutionStatusFailed, executionStatusDetail(fields,
			"transport_error", "response_received", "status_code")
	}
	if processError := strings.TrimSpace(utils.InterfaceToString(fields["process_error"])); processError != "" {
		return ToolExecutionStatusFailed, executionStatusDetail(fields,
			"process_error", "exit_code", "termination_reason")
	}

	if operationStatus, ok := fields["operation_status"].(string); ok {
		switch operationStatus {
		case "error", "dialog_open":
			return ToolExecutionStatusFailed, executionStatusDetail(fields, "operation", "operation_status", "session", "error", "recovery_operation")
		case "completed":
			return ToolExecutionStatusSucceeded, executionStatusDetail(fields, "operation", "operation_status", "session")
		}
	}
	if errMsg, ok := fields["error"].(string); ok && strings.TrimSpace(errMsg) != "" {
		return ToolExecutionStatusFailed, executionStatusDetail(fields, "error")
	}
	return ToolExecutionStatusUnknown, ""
}

func explicitBool(value any) (bool, bool) {
	switch typed := value.(type) {
	case bool:
		return typed, true
	case string:
		switch strings.ToLower(strings.TrimSpace(typed)) {
		case "true":
			return true, true
		case "false":
			return false, true
		}
	}
	return false, false
}

func executionStatusDetail(fields map[string]any, keys ...string) string {
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		value, ok := fields[key]
		if !ok || value == nil {
			continue
		}
		text := strings.TrimSpace(utils.InterfaceToString(value))
		if text == "" {
			continue
		}
		if runes := []rune(text); len(runes) > 160 {
			text = string(runes[:157]) + "..."
		}
		parts = append(parts, fmt.Sprintf("%s=%s", key, text))
	}
	return strings.Join(parts, "; ")
}

// parseCanonicalResultJSONFields extracts a JSON object from a canonicalized
// "RESULT:\n{...}\n\nOBSERVATIONS:\n..." preview string as a backward-compatible
// fallback for replayed checkpoints created before FreezeExecutionStatus.
func parseCanonicalResultJSONFields(data string) map[string]any {
	if !strings.HasPrefix(data, "RESULT:\n") {
		return nil
	}
	body := strings.TrimPrefix(data, "RESULT:\n")
	for _, sep := range []string{"\n\nOBSERVATIONS:\n", "\n\nARTIFACT:\n", "\n\nHINT:\n"} {
		if idx := strings.Index(body, sep); idx >= 0 {
			body = body[:idx]
		}
	}
	body = strings.TrimSpace(body)
	if !strings.HasPrefix(body, "{") {
		return nil
	}
	var fields map[string]any
	if err := json.Unmarshal([]byte(body), &fields); err != nil {
		return nil
	}
	return fields
}
