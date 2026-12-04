package aicommon

import (
	"strings"

	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
)

// SecurityAskContextKey tells DoWaitAgree that an AI-review failure must
// escalate to a human instead of auto-continuing.
const SecurityAskContextKey = "security_ask"

type securityReviewMode string

const (
	securityReviewNone  securityReviewMode = ""
	securityReviewHuman securityReviewMode = "human"
	securityReviewAI    securityReviewMode = "ai"
)

func agreePolicyFromConfig(cfg AICallerConfigIf) AgreePolicyType {
	if cfg == nil {
		return AgreePolicyManual
	}
	if provider, ok := cfg.(interface{ GetAgreePolicy() AgreePolicyType }); ok {
		return provider.GetAgreePolicy()
	}
	return AgreePolicyManual
}

// resolveSecurityReviewAction applies the review policy to a rule action.
func resolveSecurityReviewAction(policy AgreePolicyType, action schema.SyntaxFlowAction) (schema.SyntaxFlowAction, securityReviewMode) {
	switch action {
	case schema.SFR_ACTION_DENY:
		return schema.SFR_ACTION_DENY, securityReviewNone
	case schema.SFR_ACTION_ASK:
		switch policy {
		case AgreePolicyYOLO, AgreePolicyAuto:
			return schema.SFR_ACTION_WARN, securityReviewNone
		case AgreePolicyAI, AgreePolicyAIAuto:
			return schema.SFR_ACTION_ASK, securityReviewAI
		default:
			return schema.SFR_ACTION_ASK, securityReviewHuman
		}
	case schema.SFR_ACTION_WARN:
		return schema.SFR_ACTION_WARN, securityReviewNone
	default:
		return schema.SFR_ACTION_ALLOW, securityReviewNone
	}
}

func securityRuleReviewPrompt(verdict BashRuleVerdict, toolName string, params aitool.InvokeParams) string {
	var b strings.Builder
	b.WriteString("规则权限策略命中，需要确认\n\n")
	b.WriteString("工具：")
	b.WriteString(toolName)
	b.WriteString("\n")
	b.WriteString("判定：")
	b.WriteString(verdictLabel(verdict.Action))
	b.WriteString("\n")
	ruleTitle := strings.TrimSpace(verdict.RuleTitle)
	if ruleTitle == "" {
		ruleTitle = strings.TrimSpace(verdict.RuleName)
	}
	if ruleTitle != "" {
		b.WriteString("规则：")
		b.WriteString(ruleTitle)
		b.WriteString("\n")
	}
	if description := strings.TrimSpace(verdict.RuleDescription); description != "" {
		b.WriteString("描述：")
		b.WriteString(description)
		b.WriteString("\n")
	}
	if toolName == "bash" {
		if cmd := strings.TrimSpace(utils.InterfaceToString(params["command"])); cmd != "" {
			b.WriteString("\n命令：\n")
			b.WriteString(cmd)
			b.WriteString("\n")
		}
	}
	b.WriteString("\n是否继续执行？选择“取消”将终止本次工具调用。")
	return b.String()
}

func verdictLabel(action schema.SyntaxFlowAction) string {
	switch action {
	case schema.SFR_ACTION_DENY:
		return "拒绝"
	case schema.SFR_ACTION_ASK:
		return "询问"
	case schema.SFR_ACTION_WARN:
		return "警告"
	default:
		return "通过"
	}
}

// toolUseReviewSelectors returns the per-request review choices. A security
// escalation appends an explicit reject option; AllowExtraPrompt=false makes
// clients place it beside the continue action instead of in the feedback list.
func toolUseReviewSelectors(includeReject bool) []*ToolUseReviewSuggestion {
	selectors := make([]*ToolUseReviewSuggestion, 0, len(ToolUseReviewSuggestions)+1)
	selectors = append(selectors, ToolUseReviewSuggestions...)
	if includeReject {
		selectors = append(selectors, &ToolUseReviewSuggestion{
			Value:            "cancel",
			Prompt:           "拒绝执行",
			PromptEnglish:    "Reject execution",
			AllowExtraPrompt: false,
		})
	}
	return selectors
}

// securityRuleReviewDecision only treats an explicit approval as consent.
func securityRuleReviewDecision(params aitool.InvokeParams) (bool, string) {
	const (
		cancelReason = "bash command cancelled by security rule review"
		noApproval   = "bash command cancelled: security rule review did not explicitly approve execution"
	)
	if params == nil {
		return false, noApproval
	}

	if index, ok := params["index"]; ok {
		switch utils.InterfaceToInt(index) {
		case 1:
			return true, ""
		case 2:
			return false, cancelReason
		}
	}

	for _, key := range []string{"suggestion", "value"} {
		text := strings.ToLower(strings.TrimSpace(strings.TrimRight(utils.InterfaceToString(params[key]), ":：")))
		switch text {
		case "continue", "allow", "1", "继续", "继续执行", "允许":
			return true, ""
		case "cancel", "deny", "2", "取消", "拒绝":
			return false, cancelReason
		}
	}
	return false, noApproval
}
