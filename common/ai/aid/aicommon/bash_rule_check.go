package aicommon

import (
	"context"
	"strings"
	"sync"

	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/syntaxflow/sfbuildin"
	"github.com/yaklang/yaklang/common/syntaxflow/sfdb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

const (
	// TerminationReasonBlockedByGuard marks a bash preflight denial for ReAct.
	TerminationReasonBlockedByGuard = "blocked_by_bash_guard"

	// BashRuleSourceBuiltin marks a verdict produced by a built-in SyntaxFlow rule.
	BashRuleSourceBuiltin = "builtin"
	// BashRuleSourceCustom marks a verdict produced by a user-authored rule.
	BashRuleSourceCustom = "custom"

	maxBashRuleCommandBytes = 64 * 1024
)

// BashRuleVerdict is the enforcement result returned to AI callers.
type BashRuleVerdict struct {
	Action          schema.SyntaxFlowAction `json:"action"`
	RuleName        string                  `json:"rule_name,omitempty"`
	RuleTitle       string                  `json:"rule_title,omitempty"`
	RuleDescription string                  `json:"rule_description,omitempty"`
	RuleSource      string                  `json:"rule_source,omitempty"`
}

// DisplayName is the single rule label shared by built-in and custom rules:
// the localized title when present, otherwise the rule name. Custom rules are
// named after their matched expression, so the expression is shown directly
// without a separate pattern field.
func (v BashRuleVerdict) DisplayName() string {
	if title := strings.TrimSpace(v.RuleTitle); title != "" {
		return title
	}
	return strings.TrimSpace(v.RuleName)
}

// Blocked reports whether execution must stop.
func (v BashRuleVerdict) Blocked() bool {
	return v.Action == schema.SFR_ACTION_DENY
}

// ReasonText summarizes the matched rule for model feedback and review prompts.
func (v BashRuleVerdict) ReasonText() string {
	var b strings.Builder
	if title := strings.TrimSpace(v.RuleTitle); title != "" {
		b.WriteString(title)
	}
	if name := strings.TrimSpace(v.RuleName); name != "" && name != v.RuleTitle {
		if b.Len() > 0 {
			b.WriteString(" / ")
		}
		b.WriteString(name)
	}
	if desc := strings.TrimSpace(v.RuleDescription); desc != "" {
		if b.Len() > 0 {
			b.WriteString(": ")
		}
		b.WriteString(desc)
	}
	return b.String()
}

// SecurityMap is the bash-only display metadata attached to the tool result.
func (v BashRuleVerdict) SecurityMap() map[string]any {
	return map[string]any{
		"action":      v.Action.String(),
		"name":        v.DisplayName(),
		"description": v.RuleDescription,
		"source":      v.RuleSource,
	}
}

// AttachSecurity merges the verdict into an already-produced bash result.
func (v BashRuleVerdict) AttachSecurity(result *aitool.ToolResult) {
	if result == nil || v.Action == schema.SFR_ACTION_ALLOW {
		return
	}
	security := v.SecurityMap()
	switch data := result.Data.(type) {
	case *aitool.ToolExecutionResult:
		if data == nil {
			return
		}
		if resultMap, ok := data.Result.(map[string]any); ok && resultMap != nil {
			resultMap["security"] = security
		}
	case map[string]any:
		if data != nil {
			data["security"] = security
		}
	}
}

// EventPayload builds the client-facing payload for a rule hit. Artifact
// finalization rewrites ToolResult.Data to canonical text before the result
// event is emitted, so a string payload would otherwise lose the verdict and
// the UI could not render the matched rule. Keep the text under "result" and
// expose the verdict at the top level in that case.
func (v BashRuleVerdict) EventPayload(data any) any {
	if v.Action == schema.SFR_ACTION_ALLOW {
		return data
	}
	security := v.SecurityMap()
	switch d := data.(type) {
	case nil:
		return map[string]any{"security": security}
	case string:
		// Keep the nested shape older clients already read, while also exposing
		// the verdict at the top level and retaining the text as the fallback
		// output channel.
		return map[string]any{
			"result":          map[string]any{"security": security, "text": d},
			"combined_output": d,
			"security":        security,
		}
	case *aitool.ToolExecutionResult:
		// AttachSecurity has already merged the verdict into the semantic result.
		if d == nil {
			return map[string]any{"security": security}
		}
		return d
	case map[string]any:
		if d == nil {
			return map[string]any{"security": security}
		}
		if _, ok := d["security"]; !ok {
			d["security"] = security
		}
		return d
	default:
		return map[string]any{"result": data, "security": security}
	}
}

// BlockedResult is the minimal payload returned when a bash tool call is denied.
func (v BashRuleVerdict) BlockedResult(shell string) map[string]any {
	if shell == "" {
		shell = "bash"
	}
	processError := "command denied by rule permission policy. The command was not executed. Do not retry this command through another shell, tool, encoding, path, script wrapper, MCP, or sub-agent."
	if reason := v.ReasonText(); reason != "" {
		processError += " Rule: " + reason
	}
	return map[string]any{
		"shell":               shell,
		"executed":            false,
		"process_started":     false,
		"process_completed":   false,
		"timed_out":           false,
		"exit_code":           nil,
		"exit_code_available": false,
		"termination_reason":  TerminationReasonBlockedByGuard,
		"process_error":       processError,
		"security_denied":     true,
		"security":            v.SecurityMap(),
		"verdict":             v.Action.String(),
	}
}

var (
	bashBuiltinOnce  sync.Once
	bashBuiltinRules []*schema.SyntaxFlowRule
)

// loadBashSFRules loads built-in Bash rules from the synced database and falls
// back to the embedded snapshot when the database is not ready.
func loadBashSFRules() []*schema.SyntaxFlowRule {
	bashBuiltinOnce.Do(func() {
		all, err := sfdb.GetRuleByLanguage(string(ssaconfig.BASH))
		if err == nil {
			for _, rule := range all {
				if rule != nil && rule.IsBuildInRule && strings.TrimSpace(rule.Content) != "" {
					bashBuiltinRules = append(bashBuiltinRules, rule)
				}
			}
		}
		if len(bashBuiltinRules) > 0 {
			return
		}
		embedded, err := sfbuildin.LoadEmbeddedRulesByLanguage(string(ssaconfig.BASH))
		if err != nil {
			log.Warnf("load embedded bash rules failed: %v", err)
			return
		}
		bashBuiltinRules = embedded
	})
	return bashBuiltinRules
}

type bashCheckConfig struct {
	builtinEnabled bool
}

// BashCheckOption tunes which rule sources CheckBashCommand evaluates.
type BashCheckOption func(*bashCheckConfig)

// WithCheckBuiltinRules controls the built-in SyntaxFlow rule source. Custom
// rows from the GUI are always evaluated; the master switch is handled by the
// caller before CheckBashCommand runs.
func WithCheckBuiltinRules(enabled bool) BashCheckOption {
	return func(c *bashCheckConfig) {
		c.builtinEnabled = enabled
	}
}

// CheckBashCommand runs enabled rule sources and returns the strongest action.
func CheckBashCommand(ctx context.Context, cmd string, opts ...BashCheckOption) BashRuleVerdict {
	cfg := bashCheckConfig{builtinEnabled: true}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	cmd = strings.ReplaceAll(strings.ReplaceAll(cmd, "\r\n", "\n"), "\r", "\n")
	if strings.TrimSpace(cmd) == "" || len(cmd) > maxBashRuleCommandBytes {
		return BashRuleVerdict{Action: schema.SFR_ACTION_ALLOW}
	}

	best := checkBashGuardRegexRules(cmd)
	if cfg.builtinEnabled && best.Action != schema.SFR_ACTION_DENY {
		if verdict := runBashSyntaxFlow(ctx, cmd, loadBashSFRules()); verdict.Action.Rank() > best.Action.Rank() {
			best = verdict
		}
	}
	return best
}

func runBashSyntaxFlow(ctx context.Context, cmd string, rules []*schema.SyntaxFlowRule) BashRuleVerdict {
	if len(rules) == 0 {
		return BashRuleVerdict{Action: schema.SFR_ACTION_ALLOW}
	}
	if ctx == nil {
		ctx = context.Background()
	}

	prog, err := ssaapi.Parse(cmd,
		ssaapi.WithLanguage(ssaconfig.BASH),
		ssaapi.WithMemory(),
		ssaapi.WithContext(ctx),
	)
	if err != nil {
		log.Warnf("bash rule check skipped unparsable command: %v", err)
		return BashRuleVerdict{Action: schema.SFR_ACTION_ALLOW}
	}
	if prog.GetLanguage() != ssaconfig.BASH {
		return BashRuleVerdict{Action: schema.SFR_ACTION_ALLOW}
	}

	best := BashRuleVerdict{Action: schema.SFR_ACTION_ALLOW}
	for _, rule := range rules {
		if rule == nil || strings.TrimSpace(rule.Content) == "" {
			continue
		}
		ruleCopy := *rule
		res, err := prog.SyntaxFlowRule(&ruleCopy)
		if err != nil || res == nil {
			continue
		}
		action := schema.SyntaxFlowActionForSeverity(schema.ValidSeverityType(rule.Severity))
		ruleName := strings.TrimSpace(rule.RuleName)
		if ruleName == "" {
			ruleName = strings.TrimSpace(rule.RuleId)
		}
		ruleTitle := strings.TrimSpace(rule.TitleZh)
		if ruleTitle == "" {
			ruleTitle = strings.TrimSpace(rule.Title)
		}
		ruleDescription := strings.TrimSpace(rule.Description)
		res.GetAlertValues().ForEach(func(alertName string, values ssaapi.Values) bool {
			if values == nil || values.Len() == 0 {
				return true
			}
			info, _ := res.GetAlertInfo(alertName)
			hitAction := action
			hitTitle := ruleTitle
			hitDescription := ruleDescription
			if info != nil {
				if info.Severity != "" {
					hitAction = schema.SyntaxFlowActionForSeverity(schema.ValidSeverityType(info.Severity))
				}
				if info.TitleZh != "" {
					hitTitle = info.TitleZh
				} else if info.Title != "" {
					hitTitle = info.Title
				}
				if info.Description != "" {
					hitDescription = info.Description
				}
			}
			if hitAction.Rank() > best.Action.Rank() {
				best = BashRuleVerdict{
					Action:          hitAction,
					RuleName:        ruleName,
					RuleTitle:       hitTitle,
					RuleDescription: hitDescription,
					RuleSource:      BashRuleSourceBuiltin,
				}
			}
			return true
		})
		if best.Action == schema.SFR_ACTION_DENY {
			break
		}
	}
	return best
}
