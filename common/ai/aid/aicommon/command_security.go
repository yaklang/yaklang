package aicommon

import (
	"github.com/yaklang/gorm"

	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

// ResolveCommandSecuritySwitches merges the global defaults with session values.
// A session only overrides a layer when the optional proto field is present.
func ResolveCommandSecuritySwitches(params *ypb.AIStartParams, global *ypb.AIGlobalConfig) (masterDisabled, builtinDisabled bool) {
	if global != nil {
		masterDisabled = global.GetDisableCommandSecurityRules()
		builtinDisabled = global.GetDisableBuiltinSyntaxFlowRules()
	}
	if params != nil {
		if params.DisableCommandSecurityRules != nil {
			masterDisabled = params.GetDisableCommandSecurityRules()
		}
		if params.DisableBuiltinSyntaxFlowRules != nil {
			builtinDisabled = params.GetDisableBuiltinSyntaxFlowRules()
		}
	}
	return
}

// recordCommandRuleHit stores one rule verdict for the audit page. It is
// best-effort: an audit failure must never break the tool call.
func recordCommandRuleHit(config AICallerConfigIf, toolName, command string, verdict BashRuleVerdict, effective schema.SyntaxFlowAction) {
	if config == nil {
		return
	}
	var sessionID string
	if provider, ok := config.(interface{ GetPersistentSessionID() string }); ok {
		sessionID = provider.GetPersistentSessionID()
	}
	RecordCommandRuleHitToDB(config.GetDB(), sessionID, toolName, command, verdict, effective)
}

// RecordCommandRuleHitToDB is the DB-level audit entry point used by the bash
// tool preflight, which has no AICallerConfigIf.
//
// Audit rows persist the rule, action, session linkage and tool name only. The
// command argument is intentionally accepted but never stored: bash commands
// routinely carry credentials ("mysql -p...", "curl -u user:pass", exported
// tokens) and a length cap is not redaction. Callers that need a command
// summary must persist a redacted representation instead of the raw text.
func RecordCommandRuleHitToDB(db *gorm.DB, sessionID, toolName, command string, verdict BashRuleVerdict, effective schema.SyntaxFlowAction) {
	if verdict.Action == schema.SFR_ACTION_ALLOW && effective == schema.SFR_ACTION_ALLOW {
		return
	}
	if db == nil {
		db = consts.GetGormProjectDatabase()
	}
	if db == nil {
		return
	}
	_ = command
	hit := &schema.AICommandRuleHit{
		SessionID:       sessionID,
		ToolName:        toolName,
		Action:          verdict.Action.String(),
		EffectiveAction: effective.String(),
		RuleName:        verdict.RuleName,
		RuleTitle:       verdict.RuleTitle,
		RuleDescription: verdict.RuleDescription,
		Source:          verdict.RuleSource,
		Blocked:         effective == schema.SFR_ACTION_DENY,
	}
	if err := db.Create(hit).Error; err != nil {
		log.Warnf("record command security rule hit failed: %v", err)
	}
}
