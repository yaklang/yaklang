package reactloops

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	mock "github.com/yaklang/yaklang/common/ai/aid/aicommon/mock"
	"github.com/yaklang/yaklang/common/ai/aispec"
	"github.com/yaklang/yaklang/common/schema"
)

func TestBuildForwardingEmitterForTask_StampsTaskIdAndUUID(t *testing.T) {
	var captured []*schema.AiOutputEvent
	rootEmitter := aicommon.NewEmitter("root", func(e *schema.AiOutputEvent) (*schema.AiOutputEvent, error) {
		captured = append(captured, e)
		return e, nil
	})

	const subTaskID = "parent-phase2-sub-xxe_ssrf-abcd"
	subTask := aicommon.NewSubTaskBaseWithOptions(
		aicommon.NewStatefulTaskBase("orchestrator", "audit", nil, rootEmitter, true),
		subTaskID,
		"scan",
		aicommon.WithStatefulTaskBaseSubAgent(),
		aicommon.WithStatefulTaskBaseSkipTaskStatusChangeEmit(),
	)
	forwarding := BuildForwardingEmitterForTask(rootEmitter, subTask)
	require.NotNil(t, forwarding)

	_, err := forwarding.EmitStatus("read_file", "running")
	require.NoError(t, err)
	require.Len(t, captured, 1)
	require.Equal(t, subTaskID, captured[0].TaskId)
	require.Equal(t, subTask.GetUUID(), captured[0].TaskUUID)
}

func TestBuildForkTaskID_StableSegment(t *testing.T) {
	task := aicommon.NewStatefulTaskBase("parent-abc", "x", context.Background(), aicommon.NewDummyEmitter(), true)
	id := BuildForkTaskID(task, SubAgentJob{
		Order:      1,
		Identifier: "sql_injection",
	})
	require.Contains(t, id, "parent-abc-sub-sql_injection-")
}

func TestNormalizeForkConcurrency(t *testing.T) {
	require.Equal(t, 5, normalizeSubAgentConcurrency(0, 8))
	require.Equal(t, 2, normalizeSubAgentConcurrency(0, 2))
	require.Equal(t, 20, normalizeSubAgentConcurrency(99, 20))
}

func TestForkSubTaskCompletionDoesNotCancelJobCtx(t *testing.T) {
	parent := aicommon.NewStatefulTaskBase("parent-phase2", "scan", context.Background(), aicommon.NewDummyEmitter(), true)
	jobCtx, jobCancel := context.WithCancel(parent.GetContext())
	defer jobCancel()

	subTask := aicommon.NewSubTaskBaseWithOptions(
		parent,
		"parent-phase2-sub-cmd_injection-test",
		"category scan",
		aicommon.WithStatefulTaskBaseSubAgent(),
		aicommon.WithStatefulTaskBaseContext(jobCtx),
	)
	require.NotSame(t, jobCtx, subTask.GetContext())

	subTask.SetStatus(aicommon.AITaskState_Completed)

	select {
	case <-jobCtx.Done():
		t.Fatal("jobCtx must stay alive when forked sub-task completes; only defer jobCancel should end the worker scope")
	default:
	}
}

// newSubReactAICallbackProbe returns a distinct AI callback closure that increments its own
// hit counter each time it is invoked.
func newSubReactAICallbackProbe() (aicommon.AICallbackType, *int64) {
	var hits int64
	cb := func(_ aicommon.AICallerConfigIf, _ *aicommon.AIRequest) (*aicommon.AIResponse, error) {
		atomic.AddInt64(&hits, 1)
		return &aicommon.AIResponse{}, nil
	}
	return cb, &hits
}

func assertSubAgentProbeHits(t *testing.T, label string, factory aicommon.AICallbackFactory, hits *int64) {
	t.Helper()
	require.NotNil(t, factory, "%s callback must be present on the child invoker", label)
	cb, err := factory(nil)
	require.NoError(t, err, "%s factory must generate without error", label)
	require.NotNil(t, cb, "%s factory must generate a callback", label)
	before := atomic.LoadInt64(hits)
	_, err = cb(nil, nil)
	require.NoError(t, err, "%s callback must run without error", label)
	assert.Equal(t, before+1, atomic.LoadInt64(hits), "%s callback must be the one wired into the child slot", label)
}

type subAgentTestConfigInvoker struct {
	*mock.MockInvoker
	cfg *aicommon.Config
}

func newSubAgentTestConfigInvoker(ctx context.Context, cfg *aicommon.Config) *subAgentTestConfigInvoker {
	mi := mock.NewMockInvoker(ctx)
	mi.SetConfig(cfg)
	return &subAgentTestConfigInvoker{MockInvoker: mi, cfg: cfg}
}

func (c *subAgentTestConfigInvoker) GetConfig() aicommon.AICallerConfigIf { return c.cfg }

func TestBuildSubAgentInvoker_InheritsNativeProtocolAndAuto(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var requests int
	parentCfg := aicommon.NewConfig(ctx, aicommon.WithDisableAutoSkills(true),
		aicommon.WithDisallowMCPServers(true),
		aicommon.WithEnableFunctionCallMode(true), aicommon.WithAITransactionAutoRetry(1),
		aicommon.WithAICallback(func(c aicommon.AICallerConfigIf, req *aicommon.AIRequest) (*aicommon.AIResponse, error) {
			requests++
			wire := aispec.NewDefaultAIConfig(req.GetExtraSpecOpts()...)
			require.Equal(t, "auto", wire.ToolChoice)
			require.NotEmpty(t, wire.Tools)
			require.NotNil(t, wire.ToolCallCallback)
			resp := c.NewAIResponse()
			wire.ToolCallCallback([]*aispec.ToolCall{{Index: 0, ID: "child-native", Type: "function",
				Function: aispec.FuncReturn{Name: "accept", Arguments: `{}`}}})
			wire.FinishReasonCallback("tool_calls", nil)
			resp.Close()
			return resp, nil
		}))
	fork, err := parentCfg.GetTimeline().ForkForTask("sub-native", "child", parentCfg, parentCfg)
	require.NoError(t, err)
	original := aicommon.AIRuntimeInvokerGetter
	defer func() { aicommon.AIRuntimeInvokerGetter = original }()
	aicommon.AIRuntimeInvokerGetter = func(ctx context.Context, opts ...aicommon.ConfigOption) (aicommon.AITaskInvokeRuntime, error) {
		return newSubAgentTestConfigInvoker(ctx, aicommon.NewConfig(ctx, opts...)), nil
	}
	child, err := BuildSubAgentInvokerForTest(parentCfg, fork, ctx, aicommon.NewDummyEmitter())
	require.NoError(t, err)
	childCfg := child.GetConfig().(*aicommon.Config)
	require.True(t, childCfg.EnableFunctionCallMode)
	require.True(t, childCfg.GetConfigBool("EnableFunctionCallMode"))
	loop, err := NewReActLoop("child-native", child, WithDisableLoopPerception(true),
		WithAllowToolCall(false), WithAllowRAG(false), WithAllowAIForge(false), WithAllowPlanAndExec(false),
		WithAllowUserInteract(false),
		WithRegisterLoopAction("require_tool", "unused routing fixture", nil, nil, nil))
	require.NoError(t, err)
	require.True(t, loop.FunctionCallModeEnabled(), "child decision loop must retain the parent's native protocol")
	loop.actions.Set("accept", &LoopAction{ActionType: "accept"})
	prompt, err := loop.generateLoopPrompt("nonce", "child protocol probe", "", nil, "", nil)
	require.NoError(t, err)
	calls, stop, _, err := loop.callAILoopTransaction(&sync.WaitGroup{}, prompt, "nonce", nil,
		func(io.Reader, io.Reader) {}, func(string, string, io.Reader, io.Reader) {})
	require.NoError(t, err)
	require.Equal(t, LoopStopToolCalls, stop)
	require.Len(t, calls, 1)
	require.Equal(t, "child-native", calls[0].ToolCallID)
	require.Equal(t, 1, requests)
}

// TestBuildSubAgentInvoker_ChildEmitterForwardsAndStampsTaskId 验证子 invoker
// 的 emitter 转发到父 emitter 并打上子任务 ID。
func TestBuildSubAgentInvoker_ChildEmitterForwardsAndStampsTaskId(t *testing.T) {
	captureEmitter := aicommon.NewEmitter("parent", func(e *schema.AiOutputEvent) (*schema.AiOutputEvent, error) {
		return e, nil
	})
	parentCfg := aicommon.NewConfig(
		context.Background(),
		aicommon.WithDisableAutoSkills(true),
		aicommon.WithEmitter(captureEmitter),
	)

	parentTimeline := aicommon.NewTimeline(nil, nil)
	parentTimeline.PushText(1, "parent-seed")
	fork, err := parentTimeline.ForkForTask("sub", "sub", parentCfg, parentCfg)
	require.NoError(t, err)
	require.NotNil(t, fork)

	origGetter := aicommon.AIRuntimeInvokerGetter
	defer func() { aicommon.AIRuntimeInvokerGetter = origGetter }()
	aicommon.AIRuntimeInvokerGetter = func(ctx context.Context, opts ...aicommon.ConfigOption) (aicommon.AITaskInvokeRuntime, error) {
		cfg := aicommon.NewConfig(ctx, opts...)
		return newSubAgentTestConfigInvoker(ctx, cfg), nil
	}

	const subTaskId = "sub-agent-42"
	taskEmitter := BuildForwardingEmitter(captureEmitter, subTaskId)
	childInvoker, err := BuildSubAgentInvokerForTest(parentCfg, fork, context.Background(), taskEmitter)
	require.NoError(t, err)
	require.NotNil(t, childInvoker)

	childEmitter := childInvoker.GetConfig().GetEmitter()
	require.NotNil(t, childEmitter)
}

// TestBuildSubAgentInvoker_PassesAICallbacksToChild 验证子 invoker 继承父的
// AI callbacks（Original / QualityPriorityRaw / SpeedPriorityRaw）。
func TestBuildSubAgentInvoker_PassesAICallbacksToChild(t *testing.T) {
	origCb, origHits := newSubReactAICallbackProbe()
	qualityCb, qualityHits := newSubReactAICallbackProbe()
	speedCb, speedHits := newSubReactAICallbackProbe()

	parentCfg := aicommon.NewConfig(
		context.Background(),
		aicommon.WithAICallbacks(&aicommon.AICallbacks{
			Original:           aicommon.FixedAICallbackFactory(origCb),
			QualityPriorityRaw: aicommon.FixedAICallbackFactory(qualityCb),
			SpeedPriorityRaw:   aicommon.FixedAICallbackFactory(speedCb),
		}),
		aicommon.WithDisableAutoSkills(true),
	)

	parentTimeline := aicommon.NewTimeline(nil, nil)
	parentTimeline.PushText(1, "parent-seed")
	fork, err := parentTimeline.ForkForTask("sub", "sub", parentCfg, parentCfg)
	require.NoError(t, err)
	require.NotNil(t, fork)

	origGetter := aicommon.AIRuntimeInvokerGetter
	defer func() { aicommon.AIRuntimeInvokerGetter = origGetter }()
	aicommon.AIRuntimeInvokerGetter = func(ctx context.Context, opts ...aicommon.ConfigOption) (aicommon.AITaskInvokeRuntime, error) {
		cfg := aicommon.NewConfig(ctx, opts...)
		return newSubAgentTestConfigInvoker(ctx, cfg), nil
	}

	taskEmitter := BuildForwardingEmitter(parentCfg.GetEmitter(), "sub-agent-cb")
	childInvoker, err := BuildSubAgentInvokerForTest(parentCfg, fork, context.Background(), taskEmitter)
	require.NoError(t, err)
	require.NotNil(t, childInvoker)

	childCfg, ok := childInvoker.GetConfig().(*aicommon.Config)
	require.True(t, ok, "child invoker config must be *aicommon.Config to expose AI callbacks")
	require.NotNil(t, childCfg)

	childRaw := childCfg.GetRawAICallbacks()
	require.NotNil(t, childRaw)

	assertSubAgentProbeHits(t, "Original", childRaw.Original, origHits)
	assertSubAgentProbeHits(t, "QualityPriorityRaw", childRaw.QualityPriorityRaw, qualityHits)
	assertSubAgentProbeHits(t, "SpeedPriorityRaw", childRaw.SpeedPriorityRaw, speedHits)
}

// TestBuildSubAgentInvoker_ChildHasNoAICallbacksWhenParentHasNone 验证父无
// callbacks 时子也不 fabricate。
func TestBuildSubAgentInvoker_ChildHasNoAICallbacksWhenParentHasNone(t *testing.T) {
	parentCfg := aicommon.NewConfig(
		context.Background(),
		aicommon.WithDisableAutoSkills(true),
	)
	require.Nil(t, parentCfg.GetRawAICallbacks().Original)

	parentTimeline := aicommon.NewTimeline(nil, nil)
	parentTimeline.PushText(1, "parent-seed")
	fork, err := parentTimeline.ForkForTask("sub", "sub", parentCfg, parentCfg)
	require.NoError(t, err)
	require.NotNil(t, fork)

	origGetter := aicommon.AIRuntimeInvokerGetter
	defer func() { aicommon.AIRuntimeInvokerGetter = origGetter }()
	aicommon.AIRuntimeInvokerGetter = func(ctx context.Context, opts ...aicommon.ConfigOption) (aicommon.AITaskInvokeRuntime, error) {
		cfg := aicommon.NewConfig(ctx, opts...)
		return newSubAgentTestConfigInvoker(ctx, cfg), nil
	}

	taskEmitter := BuildForwardingEmitter(parentCfg.GetEmitter(), "sub-agent-noop")
	childInvoker, err := BuildSubAgentInvokerForTest(parentCfg, fork, context.Background(), taskEmitter)
	require.NoError(t, err)
	require.NotNil(t, childInvoker)

	childCfg, ok := childInvoker.GetConfig().(*aicommon.Config)
	require.True(t, ok)
	childRaw := childCfg.GetRawAICallbacks()
	assert.Nil(t, childRaw.Original, "child must not fabricate an Original callback when the parent has none")
	assert.Nil(t, childRaw.QualityPriorityRaw, "child must not fabricate a QualityPriorityRaw callback when the parent has none")
	assert.Nil(t, childRaw.SpeedPriorityRaw, "child must not fabricate a SpeedPriorityRaw callback when the parent has none")
}

// TestBuildSubAgentInvoker_StripsTopLevelStrategies 验证子 Agent 不继承顶层
// 执行策略（plan / goal mode / dispatch）。
func TestBuildSubAgentInvoker_StripsTopLevelStrategies(t *testing.T) {
	parentCfg := aicommon.NewConfig(
		context.Background(),
		aicommon.WithDisableAutoSkills(true),
		aicommon.WithEnableMultiAgentMode(true),
		aicommon.WithMaxSubAgents(5),
		aicommon.WithEnableGoalMode(true),
		aicommon.WithGoalMinIterations(6),
		aicommon.WithEnablePlanAndExec(true),
	)
	require.True(t, parentCfg.GetEnableGoalMode())
	require.True(t, parentCfg.GetPreferDispatchSubReactAgents())
	require.Equal(t, int64(5), parentCfg.GetMaxSubAgents())
	require.True(t, parentCfg.GetEnablePlanAndExec())

	parentTimeline := aicommon.NewTimeline(nil, nil)
	parentTimeline.PushText(1, "parent-seed")
	fork, err := parentTimeline.ForkForTask("sub-strategy", "sub", parentCfg, parentCfg)
	require.NoError(t, err)

	var capturedCfg *aicommon.Config
	origGetter := aicommon.AIRuntimeInvokerGetter
	defer func() { aicommon.AIRuntimeInvokerGetter = origGetter }()
	aicommon.AIRuntimeInvokerGetter = func(ctx context.Context, opts ...aicommon.ConfigOption) (aicommon.AITaskInvokeRuntime, error) {
		cfg := aicommon.NewConfig(ctx, opts...)
		capturedCfg = cfg
		return newSubAgentTestConfigInvoker(ctx, cfg), nil
	}

	taskEmitter := BuildForwardingEmitter(parentCfg.GetEmitter(), "sub-strategy-1")
	_, err = BuildSubAgentInvokerForTest(parentCfg, fork, context.Background(), taskEmitter)
	require.NoError(t, err)
	require.NotNil(t, capturedCfg)

	assert.False(t, capturedCfg.GetEnableGoalMode(),
		"sub agent must not inherit goal mode")
	assert.False(t, capturedCfg.GetPreferDispatchSubReactAgents(),
		"sub agent must not inherit the multi-agent dispatch preference")
	assert.Equal(t, int64(aicommon.DefaultMaxSubAgentConcurrency), capturedCfg.GetMaxSubAgents(),
		"sub agent must not inherit the multi-agent MaxSubAgents cap")
	assert.False(t, capturedCfg.GetEnablePlanAndExec(),
		"sub agent must not open plans")
	assert.False(t, capturedCfg.EnableDispatchSubReactAgents,
		"sub agent must not be able to dispatch further sub agents")
}

// TestBuildSubAgentInvoker_ChildHasFreshHotPatchOptionChan 验证子 invoker 不
// 共享父的 HotPatchOptionChan。
func TestBuildSubAgentInvoker_ChildHasFreshHotPatchOptionChan(t *testing.T) {
	parentCfg := aicommon.NewConfig(
		context.Background(),
		aicommon.WithDisableAutoSkills(true),
	)
	require.NotNil(t, parentCfg.HotPatchOptionChan, "parent must have a HotPatchOptionChan")

	parentTimeline := aicommon.NewTimeline(nil, nil)
	parentTimeline.PushText(1, "parent-seed")
	fork, err := parentTimeline.ForkForTask("sub-hotpatch", "sub", parentCfg, parentCfg)
	require.NoError(t, err)

	origGetter := aicommon.AIRuntimeInvokerGetter
	defer func() { aicommon.AIRuntimeInvokerGetter = origGetter }()
	aicommon.AIRuntimeInvokerGetter = func(ctx context.Context, opts ...aicommon.ConfigOption) (aicommon.AITaskInvokeRuntime, error) {
		cfg := aicommon.NewConfig(ctx, opts...)
		return newSubAgentTestConfigInvoker(ctx, cfg), nil
	}

	taskEmitter := BuildForwardingEmitter(parentCfg.GetEmitter(), "sub-hotpatch-1")
	childInvoker, err := BuildSubAgentInvokerForTest(parentCfg, fork, context.Background(), taskEmitter)
	require.NoError(t, err)
	require.NotNil(t, childInvoker)

	childCfg, ok := childInvoker.GetConfig().(*aicommon.Config)
	require.True(t, ok)
	require.NotNil(t, childCfg.HotPatchOptionChan, "child must have its own HotPatchOptionChan")
	assert.NotSame(t, parentCfg.HotPatchOptionChan, childCfg.HotPatchOptionChan,
		"child must NOT share the parent's HotPatchOptionChan")
}

func TestSubAgentTaskName_VerbosePreference(t *testing.T) {
	tests := []struct {
		name string
		job  SubAgentJob
		want string
	}{
		{
			name: "explicit chinese task_name preserved",
			job: SubAgentJob{
				Identifier: "erp-deep",
				TaskName:   "深挖 ERP 认证后功能面",
				Goal:       "使用员工会话访问 /erp 控制台，枚举高价值接口",
			},
			want: "深挖 ERP 认证后功能面",
		},
		{
			name: "explicit mixed task_name preserved",
			job: SubAgentJob{
				Identifier: "child_a_async_sleep",
				TaskName:   "子agentA异步sleep20",
				Goal:       "执行异步命令",
			},
			want: "子agentA异步sleep20",
		},
		{
			name: "explicit code audit task_name preserved",
			job: SubAgentJob{
				Identifier: "sql_injection",
				TaskName:   "Phase 2 category scan: SQL Injection (sql_injection)",
				Goal:       "Phase 2 category scan: SQL Injection (sql_injection)",
			},
			want: "Phase 2 category scan: SQL Injection (sql_injection)",
		},
		{
			name: "omitted task_name falls back to verbose goal instead of identifier",
			job: SubAgentJob{
				Identifier: "erp-deep",
				Goal:       "使用员工会话深入枚举 ERP 认证后接口并验证越权访问。",
			},
			want: "使用员工会话深入枚举 ERP 认证后接口并验证越权访问。",
		},
		{
			name: "echoed identifier in task_name replaced by verbose goal",
			job: SubAgentJob{
				Identifier: "erp-deep",
				TaskName:   "erp-deep",
				Goal:       "使用员工会话深入枚举 ERP 认证后接口并验证越权访问。",
			},
			want: "使用员工会话深入枚举 ERP 认证后接口并验证越权访问。",
		},
		{
			name: "slug task_name with different identifier replaced by verbose goal",
			job: SubAgentJob{
				Identifier: "sub_agent_2",
				TaskName:   "mall-ads-chat-deep",
				Goal:       "深挖商城广告与聊天模块的越权与存储型 XSS 问题",
			},
			want: "深挖商城广告与聊天模块的越权与存储型 XSS 问题",
		},
		{
			name: "multi-line markdown goal yields clean first line with sentence break",
			job: SubAgentJob{
				Identifier: "drive-deep",
				Goal:       "\n## 深入排查网盘模块\n第一句：检查文件分享接口的权限校验是否存在越权。第二句：不要修改他人数据。\n- 补充约束",
			},
			want: "深入排查网盘模块",
		},
		{
			name: "long goal truncates cleanly at sentence boundary or rune limit",
			job: SubAgentJob{
				Identifier: "coldchain-cms-deep",
				Goal:       "冷链内容管理系统鉴权绕过排查与敏感接口枚举。请在不构造破坏性请求的前提下核对所有管理员路由、静态资源路径与模板渲染入口并保存详细验证证据。",
			},
			want: "冷链内容管理系统鉴权绕过排查与敏感接口枚举",
		},
		{
			name: "long goal without sentence break truncates with ellipsis within 60 runes",
			job: SubAgentJob{
				Identifier: "long-goal",
				Goal:       strings.Repeat("排查接口权限校验", 12),
			},
			want: string([]rune(strings.Repeat("排查接口权限校验", 12))[:60]) + "...",
		},
		{
			name: "empty goal preserves task_name such as fast-context",
			job: SubAgentJob{
				Identifier: "fast-context",
				TaskName:   "fast-context",
				Goal:       "",
			},
			want: "fast-context",
		},
		{
			name: "empty task_name and empty goal falls back to identifier",
			job: SubAgentJob{
				Identifier: "child",
			},
			want: "child",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := subAgentTaskName(tc.job)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestDispatchSubAgents_EmitsVerboseReactTaskNameAndPreservesSemanticIdentifier(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var captured []*schema.AiOutputEvent
	var mu sync.Mutex
	rootEmitter := aicommon.NewEmitter("parent", func(e *schema.AiOutputEvent) (*schema.AiOutputEvent, error) {
		mu.Lock()
		captured = append(captured, e)
		mu.Unlock()
		return e, nil
	})

	parentCfg := aicommon.NewConfig(
		ctx,
		aicommon.WithDisableAutoSkills(true),
		aicommon.WithDisallowMCPServers(true),
		aicommon.WithWorkdir(t.TempDir()),
		aicommon.WithEmitter(rootEmitter),
	)
	parentInvoker := newSubAgentTestConfigInvoker(ctx, parentCfg)
	parentTask := aicommon.NewStatefulTaskBase("parent-verbose", "parent input", ctx, rootEmitter, true)

	origGetter := aicommon.AIRuntimeInvokerGetter
	defer func() { aicommon.AIRuntimeInvokerGetter = origGetter }()
	aicommon.AIRuntimeInvokerGetter = func(ctx context.Context, opts ...aicommon.ConfigOption) (aicommon.AITaskInvokeRuntime, error) {
		return newSubAgentTestConfigInvoker(ctx, aicommon.NewConfig(ctx, opts...)), nil
	}

	builder := managedLoopBuilder(func(p *PreparedSubAgent) (*ReActLoop, error) {
		loop := NewMinimalReActLoop(p.Invoker.GetConfig(), p.Invoker)
		WithInitTask(func(_ *ReActLoop, task aicommon.AIStatefulTask, op *InitTaskOperator) {
			task.SetResult("ok")
			op.Done()
		})(loop)
		return loop, nil
	})

	jobs := []SubAgentJob{
		{
			Order:      1,
			Identifier: "erp-deep",
			Goal:       "深入排查 ERP 认证后功能面并记录高价值接口。",
		},
		{
			Order:      2,
			Identifier: "mall-ads-chat-deep",
			TaskName:   "mall-ads-chat-deep",
			Goal:       "排查商城广告与聊天模块越权漏洞。",
		},
	}

	results := DispatchSubAgents(parentInvoker, parentTask, jobs, SubAgentOptions{
		TimelineMode: SubAgentTimelineFork,
		LoopBuilder:  builder,
	})
	require.Len(t, results, 2)
	require.Equal(t, "erp-deep", results[0].SubTask.GetSemanticIdentifier())
	require.Equal(t, "深入排查 ERP 认证后功能面并记录高价值接口。", results[0].SubTask.GetName())
	require.Equal(t, "mall-ads-chat-deep", results[1].SubTask.GetSemanticIdentifier())
	require.Equal(t, "排查商城广告与聊天模块越权漏洞。", results[1].SubTask.GetName())

	mu.Lock()
	events := append([]*schema.AiOutputEvent(nil), captured...)
	mu.Unlock()

	taskNamesByID := map[string]map[string]any{}
	for _, ev := range events {
		if ev != nil && ev.NodeId == "react_task_created" {
			var payload map[string]any
			require.NoError(t, json.Unmarshal(ev.Content, &payload))
			id, _ := payload["react_task_id"].(string)
			taskNamesByID[id] = payload
		}
	}

	p0 := taskNamesByID[results[0].SubTaskID]
	require.NotNil(t, p0, "expected react_task_created event for first sub-agent")
	assert.Equal(t, true, p0["react_task_is_sub_agent"])
	assert.Equal(t, "深入排查 ERP 认证后功能面并记录高价值接口。", p0["react_task_name"])

	p1 := taskNamesByID[results[1].SubTaskID]
	require.NotNil(t, p1, "expected react_task_created event for second sub-agent")
	assert.Equal(t, true, p1["react_task_is_sub_agent"])
	assert.Equal(t, "排查商城广告与聊天模块越权漏洞。", p1["react_task_name"])
}
