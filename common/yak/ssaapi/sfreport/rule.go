package sfreport

import (
	"slices"
	"strings"

	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

type Rule struct {
	RuleName string             `json:"rule_name"`
	Language ssaconfig.Language `json:"language"`

	Title       string `json:"title"`
	TitleZh     string `json:"title_zh"`
	Description string `json:"description"`
	Solution    string `json:"solution"`
	Severity    string `json:"severity"`

	Content string `json:"content"`

	Risks []string `json:"risks"` // risk hash list
}

func NewRule(rule *schema.SyntaxFlowRule) *Rule {
	return &Rule{
		RuleName:    ruleReportName(rule),
		Language:    rule.Language,
		Title:       rule.Title,
		TitleZh:     rule.TitleZh,
		Severity:    string(rule.Severity),
		Description: rule.Description,
		Solution:    rule.Solution,
		Content:     rule.Content,
	}
}

// ruleReportName is the stable identity the report groups findings by.
// rule_name is the schema's unique name, but rules loaded from a .sf file may
// declare only rule_id; falling back to it keeps two such rules apart even
// when they reuse an alert title.
func ruleReportName(rule *schema.SyntaxFlowRule) string {
	if rule == nil {
		return ""
	}
	if name := strings.TrimSpace(rule.RuleName); name != "" {
		return name
	}
	if id := strings.TrimSpace(rule.RuleId); id != "" {
		return id
	}
	return strings.TrimSpace(rule.Title)
}

func (r *Rule) AddRisk(risk *Risk) {
	if slices.Contains(r.Risks, risk.GetHash()) {
		return
	}
	r.Risks = append(r.Risks, risk.GetHash())
}
