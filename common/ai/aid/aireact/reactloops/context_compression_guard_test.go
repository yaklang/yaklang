package reactloops

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon/mock"
)

// 压缩不可用时不能继续请求压缩：否则请求会立刻失败并形成重试死循环。
func TestContextCompressionDisabledFallsBackToNormalPrompt(t *testing.T) {
	cfg := aicommon.NewConfig(context.Background(),
		aicommon.WithDisableAutoSkills(true),
		aicommon.WithDisableCreateDBRuntime(true),
		aicommon.WithTimelineContentLimit(6000),
	)
	loop := makeSchemaStabilityTestLoop(cfg)
	loop.actions.Set(aicommon.ContextCompressionAction, loopAction_CompressContext)
	invoker := &compressionPromptInvoker{MockInvoker: mock.NewMockInvoker(context.Background()), timeline: cfg.Timeline}
	invoker.SetConfig(cfg)
	loop.invoker = invoker

	loop.disableContextCompression("test: compression keeps failing")
	require.True(t, loop.isContextCompressionDisabled())

	input := loop.captureLoopPromptBuildInput("disabled", "", strings.Repeat("TASK_CONTEXT ", 9000), nil, "", &LoopActionHandlerOperator{})
	result, err := loop.generateLoopPromptFromInput(input)
	require.NoError(t, err)
	require.Equal(t, aicommon.LoopPromptModeNormal, result.Mode,
		"a disabled compression guard must not request another compression turn")
}

// 上下文已经取消时，压缩请求注定失败，必须在组装阶段就放弃。
func TestContextCompressionSkipsWhenTaskContextCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	cfg := aicommon.NewConfig(ctx,
		aicommon.WithDisableAutoSkills(true),
		aicommon.WithDisableCreateDBRuntime(true),
		aicommon.WithTimelineContentLimit(6000),
	)
	loop := makeSchemaStabilityTestLoop(cfg)
	loop.actions.Set(aicommon.ContextCompressionAction, loopAction_CompressContext)
	invoker := &compressionPromptInvoker{MockInvoker: mock.NewMockInvoker(context.Background()), timeline: cfg.Timeline}
	invoker.SetConfig(cfg)
	loop.invoker = invoker

	input := loop.captureLoopPromptBuildInput("canceled", "", strings.Repeat("TASK_CONTEXT ", 9000), nil, "", &LoopActionHandlerOperator{})
	result, err := loop.generateLoopPromptFromInput(input)
	require.NoError(t, err)
	require.Equal(t, aicommon.LoopPromptModeNormal, result.Mode)
	require.True(t, loop.isContextCompressionDisabled(),
		"a canceled context must disable compression for the rest of the task")
}

// 连续失败达到预算后必须关闭压缩，而不是无限重试。
func TestContextCompressionFailureBudgetDisablesCompression(t *testing.T) {
	cfg := aicommon.NewConfig(context.Background(),
		aicommon.WithDisableAutoSkills(true),
		aicommon.WithDisableCreateDBRuntime(true),
	)
	loop := makeSchemaStabilityTestLoop(cfg)
	require.False(t, loop.isContextCompressionDisabled())

	for i := 0; i < recoverableFailureLimit; i++ {
		loop.recordContextCompressionFailure("test stage", fmt.Errorf("compress boom"))
	}
	require.True(t, loop.isContextCompressionDisabled(),
		"repeated compression failures must disable compression for this task")
}

// 取消错误应立即关闭压缩，不需要等满失败预算。
func TestContextCompressionCanceledErrorDisablesImmediately(t *testing.T) {
	cfg := aicommon.NewConfig(context.Background(),
		aicommon.WithDisableAutoSkills(true),
		aicommon.WithDisableCreateDBRuntime(true),
	)
	loop := makeSchemaStabilityTestLoop(cfg)

	loop.recordContextCompressionFailure("test stage", context.Canceled)
	require.True(t, loop.isContextCompressionDisabled())
}
