package aireact

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aiprojection"
	"github.com/yaklang/yaklang/common/ai/aid/aireact/reactloops"
	"github.com/yaklang/yaklang/common/ai/aid/interaction"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func newWorkspacePromptReAct(t *testing.T, opts ...aicommon.ConfigOption) *ReAct {
	t.Helper()
	db, err := gorm.Open("sqlite3", filepath.Join(t.TempDir(), "workspace.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, db.AutoMigrate(&schema.AISession{}, &schema.AIWorkSpace{}).Error)
	sessionID := uuid.NewString()
	require.NoError(t, db.Create(&schema.AISession{SessionID: sessionID}).Error)
	for _, item := range []struct {
		name string
		dirs []string
	}{
		{"WorkspaceA", []string{"/workspace-a"}},
		{"WorkspaceB", []string{"/workspace-b/main", "/workspace-b/docs"}},
		{"EmptyWorkspace", nil},
	} {
		w := &schema.AIWorkSpace{Name: item.name}
		w.SetDirectories(item.dirs)
		require.NoError(t, yakit.CreateAIWorkSpace(db, w))
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	provider := func() *gorm.DB { return db }
	r, err := NewTestReAct(append([]aicommon.ConfigOption{
		aicommon.WithContext(ctx), aicommon.WithPersistentSessionId(sessionID),
		aicommon.WithAIWorkSpaceMonitorDB(provider), aicommon.WithAIWorkSpaceSessionDB(provider),
		aicommon.WithDisableCreateDBRuntime(true), aicommon.WithWorkdir(t.TempDir()),
	}, opts...)...)
	require.NoError(t, err)
	t.Cleanup(func() { cancel(); r.WaitLifecycleStopped() })
	r.config.Timeline.SetTimelineBucketByteSize(-1)
	return r
}

// Exercise the real prompt renderer and the messages sent to the provider.
// A move must override the cached base immediately, even before the next freeze.
func TestWorkspaceStateInMainPrompt(t *testing.T) {
	for _, native := range []bool{false, true} {
		for _, light := range []bool{false, true} {
			t.Run(fmt.Sprintf("native=%t/light=%t", native, light), func(t *testing.T) {
				r := newWorkspacePromptReAct(t)
				cfg := r.config
				artifacts := cfg.GetConfiguredWorkDir()
				require.NotEmpty(t, artifacts)
				type view struct{ base, open, wire string }
				render := func() view {
					t.Helper()
					result, err := r.AssembleLoopPrompt(nil, &reactloops.LoopPromptAssemblyInput{
						Nonce: "workspace", FunctionCallMode: native, Lightweight: light,
						TaskInstruction: "Continue the current task.",
					})
					require.NoError(t, err)
					projected := aiprojection.ProjectAndObserve("test-model", result.Prompt)
					require.True(t, projected.IsHijacked)
					var messages []string
					for _, message := range projected.Messages {
						messages = append(messages, chatDetailContentString(message))
					}
					wire := strings.Join(messages, "\n")
					require.Contains(t, wire, "AI Artifacts dir: "+artifacts)
					return view{loopPromptSection(t, result.Prompt, "semi-dynamic-1"),
						optionalUserInputPromptSection(t, result.Prompt, "timeline-open"), wire}
				}

				before := render()
				require.Contains(t, before.wire, "未绑定 Workspace 或工作区目录为空时")
				require.NotContains(t, before.wire, "workspace: Workspace")
				require.NotContains(t, before.wire, "/workspace-")
				_, err := cfg.ManageAIWorkSpace("join", "WorkspaceA", nil)
				require.NoError(t, err)
				joined := render()
				require.Equal(t, before.base, joined.base)
				require.Contains(t, joined.open, "workspace: WorkspaceA (id: 1)")
				require.Contains(t, joined.wire, "primary directory: /workspace-a")
				require.NotContains(t, joined.wire, "/workspace-b")
				cfg.Timeline.FreezeAll()
				a := render()
				require.Contains(t, a.base, "workspace: WorkspaceA (id: 1)")
				require.NotContains(t, a.open, "/workspace-a")

				_, err = cfg.ManageAIWorkSpace("move", "WorkspaceB", nil)
				require.NoError(t, err)
				moved := render()
				require.Equal(t, a.base, moved.base, "the frozen prefix stays intact until freeze")
				require.Contains(t, moved.base, "in Timeline Open supersedes this base state")
				require.Contains(t, moved.open, "workspace: ai-workspace:1")
				require.Contains(t, moved.open, "[TOMBSTONE] 该工作区已从本会话上下文移除，旧目录不再适用")
				require.Contains(t, moved.open, "workspace: WorkspaceB (id: 2)")
				require.Contains(t, moved.open, "directories:\n- /workspace-b/main\n- /workspace-b/docs")
				require.NotContains(t, moved.open, "/workspace-a")
				require.Contains(t, moved.wire, "primary directory: /workspace-a")
				require.Less(t, strings.Index(moved.wire, "primary directory: /workspace-a"), strings.Index(moved.wire, "[TOMBSTONE]"))
				require.Less(t, strings.Index(moved.wire, "[TOMBSTONE]"), strings.Index(moved.wire, "primary directory: /workspace-b/main"))
				cfg.Timeline.FreezeAll()
				b := render()
				require.Contains(t, b.base, "workspace: WorkspaceB (id: 2)")
				require.Equal(t, 1, strings.Count(b.wire, "primary directory: /workspace-b/main"))
				require.NotContains(t, b.wire, "/workspace-a")
				require.NotContains(t, b.wire, "WorkspaceA")
				require.NotContains(t, b.wire, "[TOMBSTONE]")

				_, err = cfg.ManageAIWorkSpace("move", "EmptyWorkspace", nil)
				require.NoError(t, err)
				empty := render()
				require.Contains(t, empty.open, "workspace: EmptyWorkspace (id: 3)")
				require.Contains(t, empty.open, "primary directory: none\ndirectories: []")
				require.Contains(t, empty.open, "Workspace remains bound. Use the AI Artifacts dir")
				cfg.Timeline.FreezeAll()
				sealed := render()
				require.Contains(t, sealed.wire, "workspace: EmptyWorkspace (id: 3)")
				require.Contains(t, sealed.wire, "Workspace remains bound. Use the AI Artifacts dir")
				require.NotContains(t, sealed.wire, "/workspace-b")
			})
		}
	}
}

func TestWorkspaceGuidanceInSystemSkill(t *testing.T) {
	r := newWorkspacePromptReAct(t, aicommon.WithSkillsFS(GetBuiltinSkillsFS()))
	loop, err := reactloops.CreateLoopByName("default", r)
	require.NoError(t, err)
	defer loop.Release()
	require.NotContains(t, loop.GetPersistentInstruction(), "manage_workspace")
	mgr := loop.GetSkillsContextManager()
	require.NotNil(t, mgr)
	require.True(t, mgr.IsSkillLoaded("yaklang-system"))
	r.config.Timeline.FreezeAll()
	guide := mgr.RenderStable()
	require.Contains(t, guide, "manage_workspace")
	require.Contains(t, guide, "先省略目标获取候选")
	require.NotContains(t, guide, "ask_for_clarification")
	require.NotContains(t, guide, `"operation":"join"`)

	resource, err := mgr.LoadSkillResource("yaklang-system", "reference.md")
	require.NoError(t, err)
	require.False(t, resource.IsTruncated)
	r.config.Timeline.FreezeAll()
	details := mgr.RenderStable()
	for _, op := range []string{"get", "list", "join", "move", "create", "update"} {
		require.Contains(t, details, `"operation":"`+op+`"`)
	}
}

// Use deterministic model replies, but exercise the default loop, its actual
// request schemas and the blocking UI request/answer path.
func TestWorkspaceSelectionPromptAndContinuation(t *testing.T) {
	for _, native := range []bool{false, true} {
		for _, allow := range []bool{false, true} {
			t.Run(fmt.Sprintf("native=%t/allow=%t", native, allow), func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				questions := make(chan interaction.QuestionRequest, 1)
				var decisions atomic.Int32
				var independentDone atomic.Bool
				var summaries atomic.Int32
				r := newWorkspacePromptReAct(t,
					aicommon.WithSkillsFS(GetBuiltinSkillsFS()),
					aicommon.WithEnableFunctionCallMode(native),
					aicommon.WithAllowRequireForUserInteract(allow),
					aicommon.WithClientUI(`{"protocol":"memfit.ui/1","questions":true}`),
					aicommon.WithAIAutoRetry(1), aicommon.WithAITransactionAutoRetry(1),
					aicommon.WithEventHandler(func(e *schema.AiOutputEvent) {
						var q interaction.QuestionRequest
						if e.Type == "ui_question" && json.Unmarshal(e.Content, &q) == nil && q.State == "pending" {
							questions <- q
						}
					}),
					aicommon.WithAICallback(func(cfg aicommon.AICallerConfigIf, req *aicommon.AIRequest) (*aicommon.AIResponse, error) {
						prompt := req.GetPrompt()
						if req.GetCallerLabel() == "directly-answer" {
							turn := summaries.Add(1)
							require.Contains(t, prompt, "WorkspaceB")
							answer := "会话已移到 WorkspaceB。"
							if !allow && turn == 1 {
								require.Contains(t, prompt, "答复中列出候选名称和 ID")
								require.Contains(t, prompt, "归属未变")
								require.Contains(t, prompt, "EmptyWorkspace")
								require.NotContains(t, prompt, "primary directory: /workspace-b/main")
								answer = "独立任务已完成，会话仍在 WorkspaceA。请在下一轮指定 WorkspaceB（2）或 EmptyWorkspace（3）。"
							} else {
								require.NotContains(t, prompt, "答复中列出候选名称和 ID")
								require.Contains(t, prompt, "primary directory: /workspace-b/main")
							}
							return compressionActionResponse(t, cfg, req, "directly_answer", map[string]any{"answer_payload": answer}), nil
						}
						names := compressionRequestActionNames(t, req)
						step := decisions.Add(1)
						switch step {
						case 1:
							require.Contains(t, names, "manage_workspace")
							require.Contains(t, prompt, "workspace: WorkspaceA (id: 1)")
							require.NotContains(t, prompt, "WorkspaceB")
							require.Contains(t, prompt, "先省略目标获取候选")
							require.NotContains(t, prompt, "在当前任务内等待用户选择")
							require.NotContains(t, prompt, "等用户下一轮明确指定")
							if !allow {
								require.NotContains(t, prompt, "ask_for_clarification")
							}
							return compressionActionResponse(t, cfg, req, "manage_workspace", map[string]any{"operation": "move"}), nil
						case 2:
							require.Contains(t, prompt, "WorkspaceB")
							require.NotContains(t, prompt, "/workspace-b/main")
							if !allow {
								require.Contains(t, prompt, "先完成不依赖目标工作区的任务")
								require.Contains(t, prompt, "等用户下一轮明确指定")
								require.NotContains(t, prompt, "在当前任务内等待用户选择")
								require.NotContains(t, names, "ask_for_clarification")
								require.NotContains(t, names, "ask_for_clarification_async")
								require.Contains(t, names, "independent_work")
								return compressionActionResponse(t, cfg, req, "independent_work", map[string]any{}), nil
							}
							require.Contains(t, prompt, "在当前任务内等待用户选择")
							require.NotContains(t, prompt, "等用户下一轮明确指定")
							require.Contains(t, names, "ask_for_clarification")
							require.NotContains(t, names, "finish")
							require.NotContains(t, names, "ask_for_clarification_async")
							return compressionActionResponse(t, cfg, req, "ask_for_clarification", map[string]any{
								"questions": []interaction.Question{{ID: "target", Title: "工作区", Prompt: "移到哪个工作区？",
									Options: []interaction.Option{{ID: "2", Label: "WorkspaceB"}, {ID: "3", Label: "EmptyWorkspace"}}}},
							}), nil
						case 3:
							if !allow {
								require.True(t, independentDone.Load())
								require.Contains(t, prompt, "WorkspaceB", "the choices must still be available at delivery")
								require.NotContains(t, prompt, "primary directory: /workspace-b/main")
								return compressionActionResponse(t, cfg, req, "finish", map[string]any{}), nil
							}
							require.Contains(t, prompt, "对追问的回答")
							require.Contains(t, prompt, "WorkspaceB")
							require.Contains(t, prompt, "收到明确选择后继续执行")
							require.NotContains(t, prompt, "等用户下一轮明确指定")
							require.Contains(t, names, "manage_workspace")
							return compressionActionResponse(t, cfg, req, "manage_workspace", map[string]any{"operation": "move", "name": "WorkspaceB"}), nil
						case 4:
							if !allow {
								require.Contains(t, prompt, "移到 WorkspaceB")
								require.Contains(t, prompt, "workspace: WorkspaceA (id: 1)")
								require.Contains(t, names, "manage_workspace")
								require.NotContains(t, prompt, "先省略目标获取候选")
								require.NotContains(t, names, "ask_for_clarification")
								return compressionActionResponse(t, cfg, req, "manage_workspace", map[string]any{"operation": "move", "name": "WorkspaceB"}), nil
							}
							fallthrough
						case 5:
							require.Contains(t, prompt, "workspace: WorkspaceB (id: 2)")
							require.Contains(t, prompt, "primary directory: /workspace-b/main")
							return compressionActionResponse(t, cfg, req, "finish", map[string]any{}), nil
						default:
							return nil, fmt.Errorf("unexpected workspace decision %d", step)
						}
					}))
				_, err := r.config.ManageAIWorkSpace("join", "WorkspaceA", nil)
				require.NoError(t, err)
				r.config.Timeline.FreezeAll()
				loop, err := reactloops.CreateLoopByName("default", r, reactloops.WithFunctionCallMode(native),
					reactloops.WithDisablePeriodicVerification(true), reactloops.WithDisableLoopPerception(true), reactloops.WithMaxIterations(5),
					reactloops.WithRegisterLoopAction("independent_work", "Finish independent work", nil, nil,
						func(_ *reactloops.ReActLoop, _ *aicommon.Action, op *reactloops.LoopActionHandlerOperator) {
							independentDone.Store(true)
							op.Continue()
						}))
				require.NoError(t, err)
				taskID := uuid.NewString()
				if allow {
					go func() {
						select {
						case q := <-questions:
							if q.TaskID != taskID || q.Mode != "blocking" || decisions.Load() != 2 || r.config.GetAIWorkSpaceID() != 1 {
								t.Errorf("unexpected pending workspace question: %+v", q)
							}
							raw, _ := json.Marshal(interaction.Submission{ID: "reply", Source: "questionnaire", RequestID: q.ID,
								Answers: []interaction.Answer{{QuestionID: "target", Selected: []string{"2"}}}})
							if err := r.config.AcceptQuestionAnswer(&ypb.AIInputEvent{UserInteraction: string(raw)},
								func(string, string, *aicommon.Config) (string, error) { return taskID, nil }); err != nil {
								t.Errorf("failed to answer workspace question: %v", err)
								cancel()
							}
						case <-ctx.Done():
						}
					}()
				}
				query := "把当前会话移到其他工作区"
				if !allow {
					query += "，并完成独立任务"
				}
				require.NoError(t, loop.Execute(taskID, ctx, query))
				require.EqualValues(t, 1, summaries.Load())
				if allow {
					require.EqualValues(t, 4, decisions.Load())
				} else {
					require.Empty(t, questions)
					require.EqualValues(t, 3, decisions.Load())
					require.EqualValues(t, 1, r.config.GetAIWorkSpaceID())
					// An explicit follow-up must also work if the Skill was retired
					// from the Timeline between turns.
					require.True(t, loop.GetSkillsContextManager().UnloadSkill("yaklang-system"))
					r.config.Timeline.FreezeAll()
					next, err := reactloops.CreateLoopByName("default", r, reactloops.WithFunctionCallMode(native),
						reactloops.WithDisablePeriodicVerification(true), reactloops.WithDisableLoopPerception(true), reactloops.WithMaxIterations(3))
					require.NoError(t, err)
					require.NoError(t, next.Execute(uuid.NewString(), ctx, "移到 WorkspaceB"))
					require.EqualValues(t, 5, decisions.Load())
					require.EqualValues(t, 2, summaries.Load())
					require.Empty(t, questions)
				}
				require.EqualValues(t, 2, r.config.GetAIWorkSpaceID())
			})
		}
	}
}
