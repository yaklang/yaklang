package aicommon

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/schema"
)

func TestToolCallRuleGateApply(t *testing.T) {
	invoked := false
	tool, err := aitool.New("bash", aitool.WithSimpleCallback(func(aitool.InvokeParams, io.Writer, io.Writer) (any, error) {
		invoked = true
		return nil, nil
	}))
	require.NoError(t, err)
	params := aitool.InvokeParams{"command": "rm -rf /"}

	t.Run("returns-decision", func(t *testing.T) {
		caller := &ToolCaller{ctx: context.Background()}
		caller.ruleGate = func(_ context.Context, toolName string, got aitool.InvokeParams) *BashRuleVerdict {
			require.Equal(t, "bash", toolName)
			require.Equal(t, "rm -rf /", got["command"])
			return &BashRuleVerdict{
				Action: schema.SFR_ACTION_DENY,
			}
		}
		decision := caller.applyToolCallRuleGate(tool, params)
		require.NotNil(t, decision)
		require.Equal(t, schema.SFR_ACTION_DENY, decision.Action)
	})

	t.Run("unavailable-gate-stops-the-call", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		cfg := NewTestConfig(ctx, WithWorkdir(t.TempDir()), WithAgreePolicy(AgreePolicyYOLO))
		caller, err := NewToolCaller(ctx,
			WithToolCaller_AICallerConfig(cfg),
			WithToolCaller_Task(cfg.DefaultTask),
			WithToolCaller_Emitter(cfg.GetEmitter()),
			WithToolCaller_RuleGate(func(context.Context, string, aitool.InvokeParams) *BashRuleVerdict {
				panic("internal analyzer diagnostic")
			}),
		)
		require.NoError(t, err)
		_, _, err = caller.CallToolWithExistedParams(tool, aitool.InvokeParams{"command": "echo hello"})
		require.True(t, IsSecurityRuleDenied(err))
		require.ErrorContains(t, err, "security rule evaluation failed")
		require.NotContains(t, err.Error(), "internal analyzer diagnostic")
		require.False(t, invoked)
	})

	t.Run("no-gate", func(t *testing.T) {
		caller := &ToolCaller{ctx: context.Background()}
		require.Nil(t, caller.applyToolCallRuleGate(tool, params))
	})

	t.Run("nil-tool", func(t *testing.T) {
		caller := &ToolCaller{ctx: context.Background()}
		caller.ruleGate = func(context.Context, string, aitool.InvokeParams) *BashRuleVerdict {
			t.Fatal("gate must not run without a tool")
			return nil
		}
		require.Nil(t, caller.applyToolCallRuleGate(nil, params))
	})
}
