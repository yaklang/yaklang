package aicommon

import (
	"context"
	"io"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/schema"
)

func newSecurityAskTestCaller(t *testing.T, ctx context.Context, cfg *Config) *ToolCaller {
	t.Helper()
	caller, err := NewToolCaller(ctx,
		WithToolCaller_AICallerConfig(cfg),
		WithToolCaller_Task(cfg.DefaultTask),
		WithToolCaller_Emitter(cfg.GetEmitter()),
		WithToolCaller_RuleGate(func(context.Context, string, aitool.InvokeParams) *BashRuleVerdict {
			return &BashRuleVerdict{
				Action: schema.SFR_ACTION_ASK,
			}
		}),
	)
	require.NoError(t, err)
	return caller
}

func TestSecurityAskDowngradesUnderYOLO(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var interactiveEvents atomic.Int32
	cfg := NewTestConfig(ctx, WithWorkdir(t.TempDir()), WithAgreePolicy(AgreePolicyYOLO),
		WithEventHandler(func(event *schema.AiOutputEvent) {
			if event.Type == schema.EVENT_TYPE_REQUIRE_USER_INTERACTIVE {
				interactiveEvents.Add(1)
			}
		}))

	invoked := false
	tool, err := aitool.New("bash", aitool.WithSimpleCallback(func(aitool.InvokeParams, io.Writer, io.Writer) (any, error) {
		invoked = true
		return "ok", nil
	}))
	require.NoError(t, err)

	caller := newSecurityAskTestCaller(t, ctx, cfg)
	_, _, err = caller.CallToolWithExistedParams(tool, aitool.InvokeParams{"command": "echo hello"})
	require.NoError(t, err)
	require.Equal(t, int32(0), interactiveEvents.Load())
	require.True(t, invoked)
}

func TestSecurityAskManualStillCancels(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var interactiveEvents atomic.Int32
	var cfg *Config
	cfg = NewTestConfig(ctx, WithWorkdir(t.TempDir()), WithAgreePolicy(AgreePolicyManual),
		WithEventHandler(func(event *schema.AiOutputEvent) {
			if event.Type != schema.EVENT_TYPE_REQUIRE_USER_INTERACTIVE {
				return
			}
			interactiveEvents.Add(1)
			id := event.GetInteractiveId()
			if id == "" {
				t.Errorf("interactive event is missing its id")
				return
			}
			go func() {
				time.Sleep(50 * time.Millisecond)
				cfg.Feed(id, aitool.InvokeParams{"suggestion": "取消"})
			}()
		}))

	invoked := false
	tool, err := aitool.New("bash", aitool.WithSimpleCallback(func(aitool.InvokeParams, io.Writer, io.Writer) (any, error) {
		invoked = true
		return "unexpected", nil
	}))
	require.NoError(t, err)

	caller := newSecurityAskTestCaller(t, ctx, cfg)
	_, _, err = caller.CallToolWithExistedParams(tool, aitool.InvokeParams{"command": "echo hello"})
	require.ErrorContains(t, err, "cancelled")
	require.Equal(t, int32(1), interactiveEvents.Load())
	require.False(t, invoked)
}

func TestManualSecurityResponseReview(t *testing.T) {
	for _, tc := range []struct {
		name    string
		tool    string
		answer  aitool.InvokeParams
		allowed bool
	}{
		{"cancel-index", "ae_ip_block_unblock", aitool.InvokeParams{"index": 2}, false},
		{"cancel-text", "trustone_response_action", aitool.InvokeParams{"suggestion": "取消"}, false},
		{"cancel-value", "ae_ip_block_unblock", aitool.InvokeParams{"value": "cancel"}, false},
		{"ambiguous", "ae_ip_block_unblock", aitool.InvokeParams{"index": 1, "suggestion": "deny"}, false},
		{"missing", "ae_ip_block_unblock", aitool.InvokeParams{}, false},
		{"unknown", "ae_ip_block_unblock", aitool.InvokeParams{"suggestion": "maybe"}, false},
		{"unchanged-edit", "ae_ip_block_unblock", aitool.InvokeParams{"suggestion": "wrong_params", "params": aitool.InvokeParams{"action": "block_ip"}}, false},
		{"approve-value", "ae_ip_block_unblock", aitool.InvokeParams{"value": "允许"}, true},
		{"approve-index", "trustone_response_action", aitool.InvokeParams{"index": 1}, true},
		{"approve-text", "ae_ip_block_unblock", aitool.InvokeParams{"suggestion": "continue"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			var events atomic.Int32
			var cfg *Config
			cfg = NewTestConfig(ctx, WithWorkdir(t.TempDir()), WithAgreePolicy(AgreePolicyYOLO),
				WithEventHandler(func(event *schema.AiOutputEvent) {
					if event.Type == schema.EVENT_TYPE_REQUIRE_USER_INTERACTIVE {
						events.Add(1)
						cfg.Feed(event.GetInteractiveId(), tc.answer)
					}
				}))
			tool, err := aitool.New(tc.tool, aitool.WithDangerousNoNeedUserReview(true),
				aitool.WithSimpleCallback(func(aitool.InvokeParams, io.Writer, io.Writer) (any, error) {
					t.Error("review must not execute a tool")
					return nil, nil
				}))
			require.NoError(t, err)
			seq := cfg.AcquireId()
			// A restored decision must agree with the live decision, without a second card.
			for i := 0; i < 2; i++ {
				caller, err := NewToolCaller(ctx, WithToolCaller_AICallerConfig(cfg),
					WithToolCaller_Task(cfg.DefaultTask), WithToolCaller_Emitter(cfg.GetEmitter()),
					WithToolCaller_ReviewCheckpointSeq(seq))
				require.NoError(t, err)
				review, err := caller.ReviewToolCall(tool, aitool.InvokeParams{"action": "block_ip"})
				require.NoError(t, ctx.Err())
				if tc.allowed {
					require.NoError(t, err)
					require.NotNil(t, review)
				} else {
					require.ErrorContains(t, err, "cancelled")
					require.Nil(t, review)
				}
				require.Equal(t, int32(1), events.Load())
			}
		})
	}
}

func TestManualSecurityResponseKeepsEditedParams(t *testing.T) {
	original := aitool.InvokeParams{"action": "block_ip", "id": 1}
	edited := aitool.InvokeParams{"action": "block_ip", "id": 2}
	for _, answer := range []aitool.InvokeParams{
		{"index": 1, "params": edited},
		{"suggestion": "wrong_params", "params": edited},
	} {
		review := manualSecurityReviewParams(answer, original)
		got, present, err := reviewEditedParams(review)
		require.NoError(t, err)
		require.True(t, present)
		require.Equal(t, edited, got)
	}
}

func TestResolveSecurityReviewAction(t *testing.T) {
	tests := []struct {
		name      string
		policy    AgreePolicyType
		action    schema.SyntaxFlowAction
		effective schema.SyntaxFlowAction
		review    securityReviewMode
	}{
		{name: "deny-manual", policy: AgreePolicyManual, action: schema.SFR_ACTION_DENY, effective: schema.SFR_ACTION_DENY},
		{name: "deny-yolo", policy: AgreePolicyYOLO, action: schema.SFR_ACTION_DENY, effective: schema.SFR_ACTION_DENY},
		{name: "ask-manual", policy: AgreePolicyManual, action: schema.SFR_ACTION_ASK, effective: schema.SFR_ACTION_ASK, review: securityReviewHuman},
		{name: "ask-ai", policy: AgreePolicyAI, action: schema.SFR_ACTION_ASK, effective: schema.SFR_ACTION_ASK, review: securityReviewAI},
		{name: "ask-ai-auto", policy: AgreePolicyAIAuto, action: schema.SFR_ACTION_ASK, effective: schema.SFR_ACTION_ASK, review: securityReviewAI},
		{name: "ask-yolo", policy: AgreePolicyYOLO, action: schema.SFR_ACTION_ASK, effective: schema.SFR_ACTION_WARN},
		{name: "ask-auto", policy: AgreePolicyAuto, action: schema.SFR_ACTION_ASK, effective: schema.SFR_ACTION_WARN},
		{name: "warn-yolo", policy: AgreePolicyYOLO, action: schema.SFR_ACTION_WARN, effective: schema.SFR_ACTION_WARN},
	}
	for _, test := range tests {
		effective, review := resolveSecurityReviewAction(test.policy, test.action)
		require.Equal(t, test.effective, effective, test.name)
		require.Equal(t, test.review, review, test.name)
	}
}
