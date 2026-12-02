package aicommon

import (
	"context"

	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
)

// ToolCallRuleGate inspects an explicit tool call before review and execution.
// Returning nil means no rule matched (equivalent to allow).
type ToolCallRuleGate func(ctx context.Context, toolName string, params aitool.InvokeParams) *BashRuleVerdict

// WithToolCaller_RuleGate installs a deterministic security gate before the
// tool review step.
func WithToolCaller_RuleGate(gate ToolCallRuleGate) ToolCallerOption {
	return func(tc *ToolCaller) {
		tc.ruleGate = gate
	}
}

func (t *ToolCaller) applyToolCallRuleGate(tool *aitool.Tool, params aitool.InvokeParams) (decision *BashRuleVerdict) {
	if t == nil || t.ruleGate == nil || tool == nil {
		return nil
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			log.Warnf("tool rule gate panicked for tool[%v]: %v", tool.Name, recovered)
			decision = &BashRuleVerdict{
				Action:          schema.SFR_ACTION_DENY,
				RuleDescription: "security rule evaluation failed",
			}
		}
	}()
	return t.ruleGate(t.ctx, tool.Name, params)
}
