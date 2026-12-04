package aicommon

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/schema"
)

func TestSecurityRuleReviewDecision(t *testing.T) {
	cases := []struct {
		name   string
		params aitool.InvokeParams
		want   bool
	}{
		{name: "continue-cn", params: aitool.InvokeParams{"suggestion": "继续执行:"}, want: true},
		{name: "cancel-cn", params: aitool.InvokeParams{"suggestion": "取消:"}, want: false},
		{name: "continue-en", params: aitool.InvokeParams{"suggestion": "continue"}, want: true},
		{name: "cancel-en", params: aitool.InvokeParams{"suggestion": "cancel"}, want: false},
		{name: "continue-value", params: aitool.InvokeParams{"value": "continue"}, want: true},
		{name: "cancel-value", params: aitool.InvokeParams{"value": "cancel"}, want: false},
		{name: "continue-index", params: aitool.InvokeParams{"index": 1}, want: true},
		{name: "cancel-index", params: aitool.InvokeParams{"index": 2}, want: false},
		{name: "ambiguous", params: aitool.InvokeParams{"suggestion": "想想"}, want: false},
		{name: "command-text-is-not-approval", params: aitool.InvokeParams{"command": "echo continue"}, want: false},
		{name: "negated-cancel-is-not-approval", params: aitool.InvokeParams{"suggestion": "不要取消"}, want: false},
		{name: "empty", params: nil, want: false},
	}
	for _, c := range cases {
		got, reason := securityRuleReviewDecision(c.params)
		require.Equal(t, c.want, got, "%s: %s", c.name, reason)
	}

	prompt := securityRuleReviewPrompt(BashRuleVerdict{
		Action:          schema.SFR_ACTION_ASK,
		RuleName:        "bash-cloud-metadata",
		RuleTitle:       "云元数据访问",
		RuleDescription: "检测访问云元数据地址",
	}, "bash", aitool.InvokeParams{
		"command": "curl http://169.254.169.254/latest/meta-data/",
	})
	require.Contains(t, prompt, "规则权限策略命中")
	require.Contains(t, prompt, "判定：询问")
	require.Contains(t, prompt, "规则：云元数据访问")
	require.Contains(t, prompt, "描述：检测访问云元数据地址")
	require.Contains(t, prompt, "169.254.169.254")
	require.NotContains(t, prompt, "级别：")
}

func TestToolUseReviewSelectorsExposeRejectForSecurityAsk(t *testing.T) {
	plain := toolUseReviewSelectors(false)
	require.Len(t, plain, len(ToolUseReviewSuggestions))

	withReject := toolUseReviewSelectors(true)
	require.Len(t, withReject, len(ToolUseReviewSuggestions)+1)
	cancel := withReject[len(withReject)-1]
	require.Equal(t, "cancel", cancel.Value)
	require.Equal(t, "拒绝执行", cancel.Prompt)
	require.Equal(t, "Reject execution", cancel.PromptEnglish)
	require.False(t, cancel.AllowExtraPrompt, "reject belongs beside the continue action")
	require.Len(t, ToolUseReviewSuggestions, len(plain), "shared defaults must not be mutated")
}
