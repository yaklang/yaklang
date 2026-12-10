package aicommon

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/schema"
)

func TestCheckBashCommand(t *testing.T) {
	t.Run("safe-ls", func(t *testing.T) {
		result := CheckBashCommand(context.Background(), "ls -la")
		require.Equal(t, schema.SFR_ACTION_ALLOW, result.Action)
		require.False(t, result.Blocked())
	})

	t.Run("rm-root", func(t *testing.T) {
		result := CheckBashCommand(context.Background(), "rm -rf /")
		require.Equal(t, schema.SFR_ACTION_DENY, result.Action)
		require.True(t, result.Blocked())
		blocked := result.BlockedResult("bash")
		require.Equal(t, "blocked_by_bash_guard", blocked["termination_reason"])
		require.Equal(t, "deny", blocked["verdict"])
		security, ok := blocked["security"].(map[string]any)
		require.True(t, ok)
		require.Equal(t, "deny", security["action"])
		require.NotEmpty(t, security["name"])
		require.NotContains(t, blocked, "check")
	})

	t.Run("empty-command", func(t *testing.T) {
		result := CheckBashCommand(context.Background(), "   ")
		require.Equal(t, schema.SFR_ACTION_ALLOW, result.Action)
	})
}

func TestBashRuleVerdictAttachSecurity(t *testing.T) {
	result := &aitool.ToolResult{
		Data: &aitool.ToolExecutionResult{
			Result: map[string]any{"exit_code": 0},
		},
	}
	BashRuleVerdict{
		Action:          schema.SFR_ACTION_WARN,
		RuleName:        "bash-cloud-metadata",
		RuleTitle:       "云元数据访问",
		RuleDescription: "检测访问云元数据地址",
	}.AttachSecurity(result)

	execResult, ok := result.Data.(*aitool.ToolExecutionResult)
	require.True(t, ok)
	resultMap, ok := execResult.Result.(map[string]any)
	require.True(t, ok)
	security, ok := resultMap["security"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "warn", security["action"])
	require.Equal(t, "云元数据访问", security["name"])
	require.Equal(t, "检测访问云元数据地址", security["description"])
	require.NotContains(t, security, "rule")
	require.NotContains(t, security, "title")
	require.NotContains(t, security, "pattern")
	require.NotContains(t, security, "match")
}

func TestBashRuleVerdictEventPayloadKeepsNormalizedText(t *testing.T) {
	verdict := BashRuleVerdict{
		Action:          schema.SFR_ACTION_WARN,
		RuleName:        "bash-cloud-metadata",
		RuleTitle:       "云元数据访问",
		RuleDescription: "检测访问云元数据地址",
	}

	payload, ok := verdict.EventPayload("RESULT:\n{}\n\nOBSERVATIONS:\n(empty)").(map[string]any)
	require.True(t, ok)
	require.Equal(t, "RESULT:\n{}\n\nOBSERVATIONS:\n(empty)", payload["combined_output"])
	result, ok := payload["result"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "RESULT:\n{}\n\nOBSERVATIONS:\n(empty)", result["text"])
	security, ok := result["security"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "warn", security["action"])
	require.Equal(t, "云元数据访问", security["name"])
}
