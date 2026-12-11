package aireact

import (
	"bytes"
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/schema"
)

func planGuardTestConfig(
	t *testing.T,
	ctx context.Context,
	dispatched *atomic.Int32,
	payloads chan<- string,
	answer string,
	finishAfterAnswer bool,
) []aicommon.ConfigOption {
	t.Helper()
	encodedAnswer, err := json.Marshal(answer)
	require.NoError(t, err)
	answerAction := `{"@action":"directly_answer","answer_payload":` + string(encodedAnswer) + `}`
	var answered atomic.Bool
	return []aicommon.ConfigOption{
		aicommon.WithContext(ctx),
		aicommon.WithEnablePlanAndExec(true),
		aicommon.WithForceManualPlanReview(true),
		aicommon.WithAgreePolicy(aicommon.AgreePolicyManual),
		aicommon.WithHijackPERequest(func(_ context.Context, planPayload string) error {
			dispatched.Add(1)
			payloads <- planPayload
			return nil
		}),
		aicommon.WithAICallback(func(i aicommon.AICallerConfigIf, _ *aicommon.AIRequest) (*aicommon.AIResponse, error) {
			rsp := i.NewAIResponse()
			if !finishAfterAnswer || !answered.Swap(true) {
				rsp.EmitOutputStream(bytes.NewBufferString(answerAction))
			} else {
				rsp.EmitOutputStream(bytes.NewBufferString(`{"@action":"finish"}`))
			}
			rsp.Close()
			return rsp, nil
		}),
	}
}

func TestPlanGuardSubmitsClaimedPlanToPlanningSystem(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var dispatched atomic.Int32
	payloads := make(chan string, 2)
	ins, err := NewTestReAct(planGuardTestConfig(t, ctx, &dispatched, payloads,
		"## 告警统计计划（待审批稿）\n计划已提交，等待批准。", false)...)
	require.NoError(t, err)

	task := aicommon.NewStatefulTaskBase("plan-claim",
		"仅基于虚构数据告警 12 条、高危 2 条拟一个简短的统计计划，先提交审批，未经批准不要执行；不要访问网络、文件或执行命令。",
		ctx, ins.Emitter)
	_, err = ins.ExecuteLoopTask(schema.AI_REACT_LOOP_NAME_DEFAULT, task)
	require.NoError(t, err)
	require.Equal(t, int32(1), dispatched.Load(), "the claimed plan must reach the planning system exactly once")
	require.Contains(t, <-payloads, "统计计划")
}

func TestPlanGuardSubmitsWhenUserRequestedApproval(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var dispatched atomic.Int32
	payloads := make(chan string, 2)
	ins, err := NewTestReAct(planGuardTestConfig(t, ctx, &dispatched, payloads,
		"## 告警统计计划\n1. 统计告警总数\n2. 计算高危占比", false)...)
	require.NoError(t, err)

	task := aicommon.NewStatefulTaskBase("plan-request",
		"仅基于虚构数据告警 12 条、高危 2 条拟一个简短的统计计划，先提交审批，未经批准不要执行；不要访问网络、文件或执行命令。",
		ctx, ins.Emitter)
	_, err = ins.ExecuteLoopTask(schema.AI_REACT_LOOP_NAME_DEFAULT, task)
	require.NoError(t, err)
	require.Equal(t, int32(1), dispatched.Load(), "an explicit approval request must produce a real plan review")
	require.Contains(t, <-payloads, "统计计划")
}

func TestPlanGuardLeavesOrdinaryAnswerAlone(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var dispatched atomic.Int32
	payloads := make(chan string, 2)
	ins, err := NewTestReAct(planGuardTestConfig(t, ctx, &dispatched, payloads,
		"当前环境的告警总数是 12 条，高危 2 条。", true)...)
	require.NoError(t, err)

	task := aicommon.NewStatefulTaskBase("plan-plain", "汇总当前环境的告警数量。", ctx, ins.Emitter)
	_, err = ins.ExecuteLoopTask(schema.AI_REACT_LOOP_NAME_DEFAULT, task)
	require.NoError(t, err)
	require.Equal(t, int32(0), dispatched.Load(), "ordinary plan-mode answers must not be forced into planning")
}
