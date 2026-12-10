package schema

import (
	"github.com/yaklang/gorm"
)

// AICommandRuleHit records one command-security rule verdict for the audit
// page. It stores the rule's own action and the action the tool call actually
// took after the session review policy was applied.
type AICommandRuleHit struct {
	gorm.Model

	SessionID string `json:"session_id" gorm:"index;type:varchar(128)"`
	ToolName  string `json:"tool_name" gorm:"type:varchar(64)"`
	// Command is kept for schema compatibility and is always empty: audit rows
	// must not persist raw command text because bash commands routinely carry
	// credentials and truncation is not redaction.
	Command         string `json:"command" gorm:"type:text"`
	Action          string `json:"action" gorm:"type:varchar(16);index"`
	EffectiveAction string `json:"effective_action" gorm:"type:varchar(16)"`
	RuleName        string `json:"rule_name" gorm:"type:varchar(255)"`
	RuleTitle       string `json:"rule_title" gorm:"type:text"`
	RuleDescription string `json:"rule_description" gorm:"type:text"`
	// Source is builtin or custom.
	Source  string `json:"source" gorm:"type:varchar(16);index"`
	Blocked bool   `json:"blocked" gorm:"default:false"`
}

func (a *AICommandRuleHit) TableName() string {
	return "ai_command_rule_hits"
}
