package aireact

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/schema"
)

func TestSecurityRuleGate(t *testing.T) {
	ctx := context.Background()

	t.Run("bash-safe-allowed", func(t *testing.T) {
		decision := securityRuleGate(ctx, "bash", aitool.InvokeParams{
			"command": "echo hello",
		})
		require.Nil(t, decision)
	})

	t.Run("bash-dangerous-denied", func(t *testing.T) {
		decision := securityRuleGate(ctx, "bash", aitool.InvokeParams{
			"command": "rm -rf /",
		})
		require.NotNil(t, decision)
		require.Equal(t, schema.SFR_ACTION_DENY, decision.Action)
	})

	t.Run("bash-tool-ignores-shell-param", func(t *testing.T) {
		decision := securityRuleGate(ctx, "bash", aitool.InvokeParams{
			"command": "rm -rf /",
			"shell":   "powershell",
		})
		require.NotNil(t, decision)
		require.Equal(t, schema.SFR_ACTION_DENY, decision.Action)
	})

	t.Run("master-switch-disables-gate", func(t *testing.T) {
		require.Nil(t, toolCallRuleGate(&aicommon.Config{DisableBuiltinSyntaxFlowRules: true}))
	})

	t.Run("other-tool-ignored", func(t *testing.T) {
		decision := securityRuleGate(ctx, "write_file", aitool.InvokeParams{
			"command": "rm -rf /",
		})
		require.Nil(t, decision)
	})
}

func TestToolRuleGateConcurrentHotpatch(t *testing.T) {
	cfg := &aicommon.Config{}
	start := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-start
		for i := 0; i < 256; i++ {
			gate := toolCallRuleGate(cfg)
			if gate != nil && gate(context.Background(), "unrelated", nil) != nil {
				t.Error("rule gate returned a decision for an unrelated tool")
			}
		}
	}()
	close(start)
	for i := 0; i < 256; i++ {
		require.NoError(t, aicommon.WithDisableBuiltinSyntaxFlowRules(i%2 == 0)(cfg))
	}
	<-done
	require.NotNil(t, toolCallRuleGate(cfg))
}
