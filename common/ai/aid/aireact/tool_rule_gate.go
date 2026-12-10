package aireact

import (
	"context"
	"strings"

	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
)

// securityRuleGate hooks only the bash tool and returns ask/warn/deny verdicts.
// The master switch removes the gate entirely; the built-in switch only
// removes the built-in rule source, leaving user-authored rules active.
func securityRuleGate(cfg *aicommon.Config) aicommon.ToolCallRuleGate {
	if cfg.GetDisableCommandSecurityRules() {
		return nil
	}
	return func(ctx context.Context, toolName string, params aitool.InvokeParams) *aicommon.BashRuleVerdict {
		if !strings.EqualFold(strings.TrimSpace(toolName), "bash") {
			return nil
		}
		command := utils.InterfaceToString(params["command"])
		if strings.TrimSpace(command) == "" {
			return nil
		}

		check := aicommon.CheckBashCommand(
			ctx, command,
			aicommon.WithCheckBuiltinRules(!cfg.GetDisableBuiltinSyntaxFlowRules()),
		)
		if check.Action == schema.SFR_ACTION_ALLOW {
			return nil
		}
		return &check
	}
}
