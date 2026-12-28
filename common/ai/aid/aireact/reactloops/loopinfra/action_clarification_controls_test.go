package loopinfra

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon/mock"
	"github.com/yaklang/yaklang/common/ai/aid/aireact/reactloops"
	"github.com/yaklang/yaklang/common/schema"
)

func TestManageClarificationActionValidation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cfg := aicommon.NewConfig(
		ctx,
		aicommon.WithDisableAutoSkills(true),
		aicommon.WithDisableCreateDBRuntime(true),
		aicommon.WithDisallowMCPServers(true),
		aicommon.WithClientUI(`{"protocol":"memfit.ui/1","questions":true}`),
	)
	inv := mock.NewMockInvoker(ctx)
	inv.SetConfig(cfg)
	loop, err := reactloops.NewReActLoop(
		schema.AI_REACT_LOOP_NAME_DEFAULT,
		inv,
		reactloops.WithDisableLoopPerception(true),
		reactloops.WithAllowRAG(false),
		reactloops.WithAllowAIForge(false),
		reactloops.WithAllowPlanAndExec(false),
	)
	require.NoError(t, err)
	defer loop.Release()

	require.Contains(t, loop.GetAllActionNames(), reactloops.ClarificationManageAction)

	extract := func(payload string) *aicommon.Action {
		t.Helper()
		act, extractErr := aicommon.ExtractAction(payload, reactloops.ClarificationManageAction)
		require.NoError(t, extractErr)
		return act
	}

	for _, bad := range []string{
		`{"@action":"manage_clarification"}`,
		`{"@action":"manage_clarification","clarification_op":"unknown"}`,
		`{"@action":"manage_clarification","clarification_op":"list","request_ids":"not-an-array"}`,
		`{"@action":"manage_clarification","clarification_op":"list","request_ids":[""]}`,
		`{"@action":"manage_clarification","clarification_op":"wait","timeout_ms":-1}`,
		`{"@action":"manage_clarification","clarification_op":"wait","timeout_ms":9999999}`,
		`{"@action":"manage_clarification","clarification_op":"resolve"}`,
		`{"@action":"manage_clarification","clarification_op":"defer","resolve_reason":"   "}`,
	} {
		require.Error(t, manageClarificationAction.ActionVerifier(loop, extract(bad)), bad)
	}

	for _, good := range []string{
		`{"@action":"manage_clarification","clarification_op":"list"}`,
		`{"@action":"manage_clarification","clarification_op":"wait","timeout_ms":1000}`,
		`{"@action":"manage_clarification","clarification_op":"resolve","request_ids":["req-1"],"resolve_reason":"resolved from context"}`,
		`{"@action":"manage_clarification","clarification_op":"defer","resolve_reason":"optional follow-up"}`,
	} {
		require.NoError(t, manageClarificationAction.ActionVerifier(loop, extract(good)), good)
	}

	// Exhausting new-question budget must NOT hide manage_clarification for existing questions.
	for i := 0; i < 5; i++ {
		_ = cfg.AcquireClarification("", false)
	}
	require.NotContains(t, loop.GetAllActionNames(), reactloops.ClarificationAsyncAction)
	require.Contains(t, loop.GetAllActionNames(), reactloops.ClarificationManageAction)

	// Goal mode disables blocking waits: list/resolve/defer stay valid, wait is rejected.
	require.NoError(t, aicommon.WithEnableGoalMode(true)(cfg))
	require.ErrorContains(t, manageClarificationAction.ActionVerifier(loop, extract(`{"@action":"manage_clarification","clarification_op":"wait"}`)), "disabled")
	require.NoError(t, manageClarificationAction.ActionVerifier(loop, extract(`{"@action":"manage_clarification","clarification_op":"defer","resolve_reason":"unattended goal mode"}`)))
	require.NoError(t, aicommon.WithEnableGoalMode(false)(cfg))

	// Sub-agents must never manage or see user clarifications.
	loop.Set(reactloops.SubAgentDepthLoopVar, 1)
	require.NotContains(t, loop.GetAllActionNames(), reactloops.ClarificationManageAction)
	require.Error(t, manageClarificationAction.ActionVerifier(loop, extract(`{"@action":"manage_clarification","clarification_op":"list"}`)))
}
