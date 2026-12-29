package aireact

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aireact/reactloops"
	"github.com/yaklang/yaklang/common/ai/aid/interaction"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestUIQuestionActionRegistrationHonorsSessionPolicy(t *testing.T) {
	for _, allow := range []bool{true, false} {
		t.Run(map[bool]string{true: "enabled", false: "disabled"}[allow], func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			t.Cleanup(cancel)
			react, err := NewTestReAct(aicommon.WithContext(ctx),
				aicommon.WithClientUI(`{"protocol":"memfit.ui/1","questions":true}`),
				aicommon.WithAllowRequireForUserInteract(allow),
				aicommon.WithAICallback(func(aicommon.AICallerConfigIf, *aicommon.AIRequest) (*aicommon.AIResponse, error) {
					t.Error("registering actions must not call a model")
					return nil, nil
				}))
			require.NoError(t, err)
			loop, err := reactloops.NewReActLoop(schema.AI_REACT_LOOP_NAME_DEFAULT, react)
			require.NoError(t, err)
			for _, name := range []string{"ask_for_clarification_async", "ask_for_clarification"} {
				_, err := loop.GetActionHandler(name)
				if allow {
					require.NoError(t, err, name)
				} else {
					require.Error(t, err, name)
				}
			}
		})
	}
}

func TestUIAnswersSteerRunningTaskAndQueueLateReplies(t *testing.T) {
	for _, active := range []bool{true, false} {
		t.Run(map[bool]string{true: "active", false: "late"}[active], func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			cfg := aicommon.NewConfig(ctx, aicommon.WithClientUI(`{"protocol":"memfit.ui/1","questions":true}`),
				aicommon.WithAICallback(func(aicommon.AICallerConfigIf, *aicommon.AIRequest) (*aicommon.AIResponse, error) { return nil, nil }))
			r := &ReAct{config: cfg, Emitter: cfg.Emitter, taskQueue: NewTaskQueue("ui-test")}
			task := aicommon.NewStatefulTaskBase("origin-task", "original input", ctx, cfg.Emitter)
			defer task.Cancel()
			if active {
				task.SetStatus(aicommon.AITaskState_Processing)
				r.AddRuntimeTask(task)
			}
			result, err := cfg.RequestQuestions(task.GetContext(), task.GetId(), []interaction.Question{{
				ID: "scope", Title: "范围", Prompt: "选择范围", AllowFreeText: true,
				Options: []interaction.Option{{ID: "a", Label: "只读"}, {ID: "b", Label: "修改"}},
			}}, false, 0)
			require.NoError(t, err)
			if !active {
				task.Cancel()
			}
			id := result.(map[string]any)["requestId"].(string)
			raw, _ := json.Marshal(interaction.Submission{ID: "submit", Source: "questionnaire", RequestID: id,
				Answers: []interaction.Answer{{QuestionID: "scope", Selected: []string{"a"}}}})
			wakes := 0
			cfg.InputEventManager.RegisterAfterInputEvent("test-wakeup", func(event *ypb.AIInputEvent) {
				if event.SyncType == aicommon.SYNC_TYPE_USER_INTERVENTION {
					wakes++
				}
			})
			for i := 0; i < 2; i++ {
				require.NoError(t, r.SendInputEventAndWaitAccepted(&ypb.AIInputEvent{IsFreeInput: true, UserInteraction: string(raw), FreeInput: "untrusted client text"}))
			}
			if active {
				require.Equal(t, 1, wakes)
				require.True(t, r.taskQueue.IsEmpty())
				require.Len(t, cfg.GetUserInputHistory(), 1)
				require.Contains(t, cfg.GetUserInputHistory()[0].UserInput, "只读")
				require.NotContains(t, cfg.GetUserInputHistory()[0].UserInput, "untrusted")
			} else {
				require.Zero(t, wakes)
				require.Equal(t, 1, r.taskQueue.GetQueueingCount())
				require.Empty(t, cfg.GetUserInputHistory(), "the queue persists ordinary user history at dequeue")
				require.Contains(t, r.taskQueue.PeekFirst().GetUserInput(), "只读")
			}
		})
	}
}

func TestClarificationGoalAndSubagentVisibility(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r, err := NewTestReAct(aicommon.WithContext(ctx), aicommon.WithEnableGoalMode(true), aicommon.WithClientUI(`{"protocol":"memfit.ui/1","questions":true}`))
	require.NoError(t, err)
	factory, ok := reactloops.GetLoopFactory(schema.AI_REACT_LOOP_NAME_DEFAULT)
	require.True(t, ok)
	loop, err := factory(r)
	require.NoError(t, err)
	require.Contains(t, loop.GetAllActionNames(), "ask_for_clarification_async")
	require.Contains(t, loop.GetPersistentInstruction(), "ask_for_clarification_async")
	require.NotContains(t, loop.GetAllActionNames(), "ask_for_clarification")
	require.NotContains(t, loop.GetAllActionNames(), "request_user_input")
	loop.Set(reactloops.SubAgentDepthLoopVar, 1)
	for _, name := range []string{"ask_for_clarification", "ask_for_clarification_async"} {
		require.NotContains(t, loop.GetAllActionNames(), name)
		_, err = loop.GetActionHandler(name)
		require.Error(t, err)
	}
	for _, prompt := range []string{loop.GetPersistentInstruction(), loop.GetOutputExample()} {
		require.NotContains(t, prompt, "ask_for_clarification")
		require.NotContains(t, prompt, "禁止直接向用户提问或等待回答")
	}
}

func TestLegacyClarificationUsesRichLifecycleWhenSupported(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	requests := make(chan interaction.QuestionRequest, 1)
	r, err := NewTestReAct(aicommon.WithContext(ctx), aicommon.WithClientUI(`{"protocol":"memfit.ui/1","questions":true}`), aicommon.WithEventHandler(func(e *schema.AiOutputEvent) {
		if e.Type == "ui_question" {
			var q interaction.QuestionRequest
			if json.Unmarshal(e.Content, &q) == nil && q.State == "pending" {
				requests <- q
			}
		}
	}))
	require.NoError(t, err)
	done := make(chan string, 1)
	go func() { done <- r.AskForClarification(ctx, "请选择范围", []string{"前端", "后端"}) }()
	var q interaction.QuestionRequest
	select {
	case q = <-requests:
	case <-time.After(3 * time.Second):
		t.Fatal("rich question was not emitted")
	}
	require.Equal(t, "blocking", q.Mode)
	raw, _ := json.Marshal(interaction.Submission{ID: "legacy-answer", Source: "questionnaire", RequestID: q.ID, Answers: []interaction.Answer{{QuestionID: "clarification", Selected: []string{"2"}}}})
	cfg := r.GetConfig().(*aicommon.Config)
	require.NoError(t, cfg.AcceptQuestionAnswer(&ypb.AIInputEvent{UserInteraction: string(raw)}, func(string, string, *aicommon.Config) (string, error) { return "", nil }))
	select {
	case answer := <-done:
		require.Contains(t, answer, "后端")
	case <-time.After(3 * time.Second):
		t.Fatal("blocking call did not resume")
	}
	require.ErrorContains(t, cfg.CheckClarificationAllowed("", false), "limit")
}

func TestClarificationPromptUsesSharedTaskBudget(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r, err := NewTestReAct(aicommon.WithContext(ctx), aicommon.WithClientUI(`{"protocol":"memfit.ui/1","questions":true}`))
	require.NoError(t, err)
	cfg := r.GetConfig().(*aicommon.Config)
	require.NoError(t, cfg.AcquireClarification("", false))
	_, info, err := r.GetBasicPromptInfo(nil)
	require.NoError(t, err)
	require.EqualValues(t, 1, info["AskForClarificationCurrentTime"])
	require.EqualValues(t, 1, info["AskForClarificationMaxTimes"])
	require.Equal(t, false, info["AllowAskForClarification"])
}

func TestClarificationDisabledRemovesDefaultInstructionsAndStaleHandlers(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r, err := NewTestReAct(aicommon.WithContext(ctx), aicommon.WithClientUI(`{"protocol":"memfit.ui/1","questions":true}`))
	require.NoError(t, err)
	factory, ok := reactloops.GetLoopFactory(schema.AI_REACT_LOOP_NAME_DEFAULT)
	require.True(t, ok)
	loop, err := factory(r)
	require.NoError(t, err)
	require.Contains(t, loop.GetPersistentInstruction(), "ask_for_clarification_async")
	cfg := r.GetConfig().(*aicommon.Config)
	require.NoError(t, aicommon.WithAllowRequireForUserInteract(false)(cfg))
	for _, text := range []string{loop.GetPersistentInstruction(), loop.GetOutputExample()} {
		require.NotContains(t, text, "ask_for_clarification")
		require.NotContains(t, text, "DisallowRequireForUserPrompt")
		require.NotContains(t, text, "向用户提问澄清")
	}
	for _, name := range []string{"ask_for_clarification", "ask_for_clarification_async"} {
		require.NotContains(t, loop.GetAllActionNames(), name)
		_, err = loop.GetActionHandler(name)
		require.Error(t, err)
	}
}

func TestAsyncClarificationManagerBlocksPrematureFinishUntilManaged(t *testing.T) {
	for _, mode := range []string{"wait_then_answer", "self_resolve", "defer_to_followup"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			questionIDs := make(chan string, 1)
			var lastQuestionState string
			var prompts []string
			var r *ReAct
			var err error

			submitAnswer := func(id string) {
				t.Helper()
				raw, marshalErr := json.Marshal(interaction.Submission{
					ID:        "ans-" + mode,
					Source:    "questionnaire",
					RequestID: id,
					Answers:   []interaction.Answer{{QuestionID: "workspace", Selected: []string{"ws6"}}},
				})
				require.NoError(t, marshalErr)
				require.NoError(t, r.SendInputEventAndWaitAccepted(&ypb.AIInputEvent{
					IsFreeInput:     true,
					UserInteraction: string(raw),
				}))
			}

			r, err = NewTestReAct(
				aicommon.WithContext(ctx),
				aicommon.WithWorkdir(t.TempDir()),
				aicommon.WithDisableCreateDBRuntime(true),
				aicommon.WithEnableFunctionCallMode(true),
				aicommon.WithClientUI(`{"protocol":"memfit.ui/1","questions":true}`),
				aicommon.WithEventHandler(func(e *schema.AiOutputEvent) {
					var q interaction.QuestionRequest
					if e.Type == "ui_question" && json.Unmarshal(e.Content, &q) == nil {
						lastQuestionState = q.State
						if q.State == "pending" {
							select {
							case questionIDs <- q.ID:
							default:
							}
						}
					}
				}),
				aicommon.WithAICallback(func(c aicommon.AICallerConfigIf, req *aicommon.AIRequest) (*aicommon.AIResponse, error) {
					prompts = append(prompts, req.GetPrompt())
					switch len(prompts) {
					case 1:
						return compressionActionResponse(t, c, req, "ask_for_clarification_async", map[string]any{
							"questions": []interaction.Question{{
								ID: "workspace", Title: "选择目标工作区", Prompt: "请选择要移动到的目标工作区",
								Options: []interaction.Option{{ID: "ws6", Label: "6 - 789"}, {ID: "ws3", Label: "保持现状"}},
							}},
						}), nil
					case 2:
						// Premature finish while async question is still pending must be blocked.
						return compressionActionResponse(t, c, req, "finish", map[string]any{}), nil
					case 3:
						require.Contains(t, req.GetPrompt(), "manage_clarification")
						switch mode {
						case "wait_then_answer":
							id := <-questionIDs
							go func() {
								time.Sleep(30 * time.Millisecond)
								submitAnswer(id)
							}()
							return compressionActionResponse(t, c, req, reactloops.ClarificationManageAction, map[string]any{
								"clarification_op": "wait",
								"timeout_ms":       5000,
							}), nil
						case "self_resolve":
							return compressionActionResponse(t, c, req, reactloops.ClarificationManageAction, map[string]any{
								"clarification_op": "resolve",
								"resolve_reason":   "已在当前会话配置中确认目标工作区",
							}), nil
						case "defer_to_followup":
							return compressionActionResponse(t, c, req, reactloops.ClarificationManageAction, map[string]any{
								"clarification_op": "defer",
								"resolve_reason":   "独立信息展示已完成，保留工作区选择供用户稍后触发",
							}), nil
						}
					}
					return compressionActionResponse(t, c, req, "finish", map[string]any{}), nil
				}),
			)
			require.NoError(t, err)

			task := aicommon.NewStatefulTaskBase("mgr-"+mode, "把会话移动到别的工作区", ctx, r.Emitter)
			loop, err := reactloops.NewReActLoop(
				"async-clarification-mgr",
				r,
				reactloops.WithFunctionCallMode(true),
				reactloops.WithMaxIterations(6),
				reactloops.WithDisablePeriodicVerification(true),
				reactloops.WithDisableLoopPerception(true),
			)
			require.NoError(t, err)
			require.NoError(t, loop.ExecuteWithExistedTask(task))
			require.Equal(t, 4, len(prompts))

			switch mode {
			case "wait_then_answer":
				require.Contains(t, prompts[3], "6 - 789")
				require.True(t, r.taskQueue.IsEmpty())
				require.Equal(t, "submitted", lastQuestionState)
			case "self_resolve":
				require.Equal(t, "cancelled", lastQuestionState)
				require.True(t, r.taskQueue.IsEmpty())
			case "defer_to_followup":
				require.Equal(t, "pending", lastQuestionState)
				id := <-questionIDs
				submitAnswer(id)
				require.Equal(t, 1, r.taskQueue.GetQueueingCount())
				require.Contains(t, r.taskQueue.PeekFirst().GetUserInput(), "6 - 789")
			}
		})
	}
}

func TestAsyncClarificationAtLoopExit(t *testing.T) {
	for _, timing := range []string{"finish", "native-finish", "directly_answer", "finalizing", "last-iteration"} {
		t.Run(timing, func(t *testing.T) {
			native := timing == "native-finish" || timing == "directly_answer"
			maxIterations := 5
			if timing == "last-iteration" {
				maxIterations = 2
			}
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			questions := make(chan string, 1)
			var r *ReAct
			submit := func() {
				t.Helper()
				select {
				case id := <-questions:
					raw, err := json.Marshal(interaction.Submission{
						ID:        "answer",
						Source:    "questionnaire",
						RequestID: id,
						Answers:   []interaction.Answer{{QuestionID: "workspace", Selected: []string{"a"}}},
					})
					require.NoError(t, err)
					for i := 0; i < 2; i++ {
						require.NoError(t, r.SendInputEventAndWaitAccepted(&ypb.AIInputEvent{
							IsFreeInput:     true,
							UserInteraction: string(raw),
						}))
					}
				case <-ctx.Done():
					t.Fatal("did not receive an async question")
				}
			}

			var prompts []string
			var err error
			r, err = NewTestReAct(
				aicommon.WithContext(ctx),
				aicommon.WithWorkdir(t.TempDir()),
				aicommon.WithDisableCreateDBRuntime(true),
				aicommon.WithEnableFunctionCallMode(native),
				aicommon.WithClientUI(`{"protocol":"memfit.ui/1","questions":true}`),
				aicommon.WithEventHandler(func(e *schema.AiOutputEvent) {
					var q interaction.QuestionRequest
					if e.Type == "ui_question" && json.Unmarshal(e.Content, &q) == nil && q.State == "pending" && q.Resolution == "" {
						select {
						case questions <- q.ID:
						default:
						}
					}
				}),
				aicommon.WithAICallback(func(c aicommon.AICallerConfigIf, req *aicommon.AIRequest) (*aicommon.AIResponse, error) {
					prompts = append(prompts, req.GetPrompt())
					switch len(prompts) {
					case 1:
						return compressionActionResponse(t, c, req, "ask_for_clarification_async", map[string]any{
							"questions": []interaction.Question{{
								ID: "workspace", Title: "目标", Prompt: "选择工作区",
								Options: []interaction.Option{{ID: "a", Label: "yaklang-yakit"}, {ID: "b", Label: "other"}},
							}},
						}), nil
					case 2:
						if timing == "finalizing" {
							// Defer so the loop can legitimately enter finalization while the card stays pending.
							return compressionActionResponse(t, c, req, reactloops.ClarificationManageAction, map[string]any{
								"clarification_op": "defer",
								"resolve_reason":   "交由后续轮次处理",
							}), nil
						}
						// Simulate user answering while the model is mid-flight attempting to exit (or on last iteration).
						submit()
					}
					if timing == "directly_answer" {
						answer := "请选择工作区"
						if len(prompts) > 2 {
							answer = "收到选择"
						}
						return compressionActionResponse(t, c, req, "directly_answer", map[string]any{"answer_payload": answer}), nil
					}
					return compressionActionResponse(t, c, req, "finish", map[string]any{}), nil
				}),
			)
			require.NoError(t, err)
			task := aicommon.NewStatefulTaskBase("origin", "选择工作区", ctx, r.Emitter)
			loop, err := reactloops.NewReActLoop(
				"async-clarification",
				r,
				reactloops.WithFunctionCallMode(native),
				reactloops.WithMaxIterations(maxIterations),
				reactloops.WithDisablePeriodicVerification(true),
				reactloops.WithDisableLoopPerception(true),
				reactloops.WithOnPostIteraction(func(_ *reactloops.ReActLoop, _ int, task aicommon.AIStatefulTask, done bool, _ any, _ *reactloops.OnPostIterationOperator) {
					if done && timing == "finalizing" {
						require.NoError(t, task.GetContext().Err())
						submit()
					}
				}),
			)
			require.NoError(t, err)
			if timing == "directly_answer" {
				loop.Set("intent_hint", "simple_query")
			}
			require.NoError(t, loop.ExecuteWithExistedTask(task))
			if timing == "finish" || native {
				require.Len(t, r.config.GetUserInputHistory(), 1)
				require.True(t, r.taskQueue.IsEmpty())
				require.Equal(t, 3, len(prompts), "a stale finish must not swallow an in-flight reply")
				require.NotContains(t, prompts[1], "对追问的回答：")
				require.Contains(t, prompts[2], "选择工作区）：yaklang-yakit")
				if timing == "directly_answer" {
					require.Equal(t, "收到选择", loop.Get("directly_answer_payload"))
				}
			} else {
				expectedPrompts := 2
				if timing == "finalizing" {
					expectedPrompts = 3
				}
				require.Equal(t, expectedPrompts, len(prompts))
				require.Equal(t, 1, r.taskQueue.GetQueueingCount(), "a reply with no remaining turn must start a new task")
				require.Contains(t, r.taskQueue.PeekFirst().GetUserInput(), "选择工作区）：yaklang-yakit")
				require.Empty(t, r.config.GetUserInputHistory())
			}
		})
	}
}

func TestUserInputRevisionAcrossRetry(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var prompts []string
	var r *ReAct
	var err error
	r, err = NewTestReAct(
		aicommon.WithContext(ctx),
		aicommon.WithWorkdir(t.TempDir()),
		aicommon.WithDisableCreateDBRuntime(true),
		aicommon.WithEnableFunctionCallMode(false),
		aicommon.WithAIAutoRetry(2),
		aicommon.WithAICallback(func(c aicommon.AICallerConfigIf, req *aicommon.AIRequest) (*aicommon.AIResponse, error) {
			prompts = append(prompts, req.GetPrompt())
			switch len(prompts) {
			case 1:
				require.NoError(t, r.config.HandleSyncUserIntervention(&ypb.AIInputEvent{SyncJsonInput: `{"content":"revision-alpha"}`}))
			case 2:
				require.NoError(t, r.config.HandleSyncUserIntervention(&ypb.AIInputEvent{SyncJsonInput: `{"content":"revision-beta"}`}))
				return nil, errors.New("temporary failure")
			}
			return compressionActionResponse(t, c, req, "finish", map[string]any{}), nil
		}),
	)
	require.NoError(t, err)
	task := aicommon.NewStatefulTaskBase("intervention", "update workspace", ctx, r.Emitter)
	loop, err := reactloops.NewReActLoop(
		"input-revision",
		r,
		reactloops.WithFunctionCallMode(false),
		reactloops.WithMaxIterations(5),
		reactloops.WithDisablePeriodicVerification(true),
		reactloops.WithDisableLoopPerception(true),
	)
	require.NoError(t, err)
	require.NoError(t, loop.ExecuteWithExistedTask(task))
	require.Len(t, prompts, 4)
	require.NotContains(t, prompts[0], "revision-alpha")
	require.Contains(t, prompts[1], "revision-alpha")
	require.NotContains(t, prompts[2], "revision-beta")
	require.Contains(t, prompts[3], "revision-beta")
}
