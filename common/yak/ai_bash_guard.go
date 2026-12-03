package yak

import (
	"context"
	"strings"

	"github.com/yaklang/gorm"

	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/antlr4yak"
)

type bashGuardSettings struct {
	masterDisabled  bool
	builtinDisabled bool
	gatedCommand    string
	db              *gorm.DB
	sessionID       string
}

// bashCommandGuard is the bash tool's own preflight deny hook.
// Returning nil means continue; a map is the semantic RESULT for a hard deny.
func bashCommandGuard(ctx context.Context, settings bashGuardSettings, command string) map[string]any {
	if settings.masterDisabled {
		return nil
	}
	cmd := strings.TrimSpace(utils.InterfaceToString(command))
	if cmd == "" {
		return nil
	}
	// The ReAct gate already evaluated this exact command; a command edited
	// during review no longer matches and must be checked again.
	if settings.gatedCommand != "" && settings.gatedCommand == cmd {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	check := aicommon.CheckBashCommand(
		ctx, cmd,
		aicommon.WithCheckBuiltinRules(!settings.builtinDisabled),
	)
	if check.Action == schema.SFR_ACTION_ALLOW {
		return nil
	}
	aicommon.RecordCommandRuleHitToDB(settings.db, settings.sessionID, "bash", cmd, check, check.Action)
	if check.Blocked() {
		return check.BlockedResult("bash")
	}
	return nil
}

// exportedBashCommandGuard is the default aiagent.BashCommandGuard for scripts
// that are not running under the AI tool host callback.
func exportedBashCommandGuard(command string) map[string]any {
	return bashCommandGuard(context.Background(), bashGuardSettings{}, command)
}

// bindBashCommandGuard installs a per-invocation guard that honors the runtime
// switches and the call's cancel context. When the ReAct gate already evaluated
// this exact command, the guard is a no-op; a command edited during review is
// evaluated again before execution.
func bindBashCommandGuard(engine *antlr4yak.Engine, ctx context.Context, runtimeConfig *aitool.ToolRuntimeConfig) {
	if engine == nil {
		return
	}
	settings := bashGuardSettings{}
	if runtimeConfig != nil {
		settings.masterDisabled = runtimeConfig.DisableCommandSecurityRules
		settings.builtinDisabled = runtimeConfig.DisableBuiltinSyntaxFlowRules
		settings.gatedCommand = runtimeConfig.GatedCommand
		settings.db = runtimeConfig.ProjectDatabase
		settings.sessionID = runtimeConfig.PersistentSessionID
	}
	guard := func(command string) map[string]any {
		return bashCommandGuard(ctx, settings, command)
	}
	exports := make(map[string]any)
	if value, ok := engine.GetVar("aiagent"); ok {
		if original, ok := value.(map[string]any); ok {
			for name, value := range original {
				exports[name] = value
			}
		}
	}
	exports["BashCommandGuard"] = guard
	engine.SetVars(map[string]any{"aiagent": exports})
}
