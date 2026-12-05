package reactloops

import (
	"bytes"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yaklang/yaklang/common/log"

	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon/aiskillloader"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/ai/aispec"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/omap"
)

type ReActLoopCoreGenerateCode func(
	userInput string,
	contextResult string,
	contextFeedback string,
) (string, error)

type ReActLoopOption func(r *ReActLoop)

type ContextProviderFunc func(loop *ReActLoop, nonce string) (string, error)
type FeedbackProviderFunc func(loop *ReActLoop, feedback *bytes.Buffer, nonce string) (string, error)

// SatisfactionRecord records the read-only verification result.
type SatisfactionRecord struct {
	Satisfactory       bool                         `json:"satisfactory"`
	Reason             string                       `json:"reason"`
	CompletedTaskIndex string                       `json:"completed_task_index"`
	Evidence           string                       `json:"evidence"`
	EvidenceOps        []aicommon.EvidenceOperation `json:"evidence_ops"`
}

// ActionRecord 记录每次迭代执行的 Action 信息。
type ActionRecord struct {
	ActionType     string                 `json:"action_type"`
	ActionName     string                 `json:"action_name"`
	ActionParams   map[string]interface{} `json:"action_params"`
	IterationIndex int                    `json:"iteration_index"`

	// ToolName 是该 action 声明的第一个工具名，供价值反馈和执行历史使用。
	// 批量工具调用时保留第一项，兼容只识别单工具的旧消费者。它不表示
	// callback 已经实际执行；实际执行事实见 ExecutedToolCallCount。
	ToolName string `json:"tool_name,omitempty"`
	// ToolNames 按模型输出顺序记录该 action 中的全部工具调用。
	ToolNames []string `json:"tool_names,omitempty"`
	// ToolCallCount 是本 action 实际声明的工具调用数。旧记录为 0 时按
	// ToolName 是否存在回退到 0/1。
	ToolCallCount int `json:"tool_call_count,omitempty"`
	// ExecutedToolCallCount 是 handler 实际拿到 settled ToolResult 的 callback
	// 数量。成功和工具自身返回失败都计数；审批 direct_answer/cancel、批量准入
	// 失败以及其它 nil-result 的 pre-invoke 失败不计数。
	ExecutedToolCallCount int `json:"executed_tool_call_count,omitempty"`

	hasCausalBaseline bool
	clarificationRev  aicommon.ClarificationRevision
	subAgentRev       uint64
	rejected          bool
}

type ReActLoop struct {
	actionRegistrationErr error

	// planStatusProvider reads owner-managed PLAN state for Timeline Open.
	planStatusProvider func() string
	invoker            aicommon.AIInvokeRuntime
	config             aicommon.AICallerConfigIf
	emitter            *aicommon.Emitter

	maxIterations                 int
	disableIncreaseIterationCount bool

	loopName string

	persistentInstructionProvider   ContextProviderFunc
	functionCallInstructionProvider ContextProviderFunc
	lastLoopSchema                  string
	lastNativeActionNames           []string // nil until a native prompt is built; empty means no advertised actions
	lastNativeTools                 []aispec.Tool
	outputExampleProvider           ContextProviderFunc
	reactiveDataBuilder             FeedbackProviderFunc
	todoCheckpointMu                sync.Mutex
	finishTodoCheckpointScope       string
	currentTodoProgress             map[string]*currentTodoProgress
	emptyTodoAdjustmentCount        int

	allowAIForge       func() bool
	allowPlanAndExec   func() bool
	planExecActionType string
	allowToolCall      func() bool
	allowUserInteract  func() bool

	// allowSkill... are the internal getter for the skills context manager
	// don't use them directly, use GetSkillsContextManager() instead
	allowSkillLoading    func() bool
	allowSkillViewOffset func() bool
	actionFilters        []func(action *LoopAction) bool

	toolsGetter func() []*aitool.Tool

	// store variable
	vars *omap.OrderedMap[string, any]

	// ai loop once
	actions      *omap.OrderedMap[string, *LoopAction]
	loopActions  *omap.OrderedMap[string, LoopActionFactory]
	streamFields *omap.OrderedMap[string, *LoopStreamField]
	aiTagFields  *omap.OrderedMap[string, *LoopAITagField]

	// execution state
	taskMutex   *sync.Mutex
	currentTask aicommon.AIStatefulTask
	// attachedResourcesMu guards attachedResources: task execution prepares it
	// once per task while session snapshot emission may read it from the
	// debounce timer or the perception goroutine.
	attachedResourcesMu sync.RWMutex
	attachedResources   []aicommon.AttachedResourceData
	// promptMode is the prompt mode of the current iteration. It is set when the
	// prompt is built and stays until the next prompt replaces it.
	promptMode               aicommon.LoopPromptMode
	requestTimelineThroughID *int64
	requestTimelineItemIDs   []int64
	imagePrompt              *imagePromptSnapshot
	imageRejectedModel       string
	// requestAIBinding pins the main-model routing of this iteration. Its
	// ModelConfig is the prompt-budget snapshot; Callback/Quality were generated
	// from that same snapshot at capture time. Retries, prompt rebuilds and
	// compression reuse it, so a hot-patch between prompt assembly and the
	// request cannot desynchronize the token budget and the actual routing.
	// Auxiliary loops leave it nil and fall back to Config.CallAI variants.
	requestAIBinding *aicommon.PrimaryAICallbackBinding
	// lastFittingTimelineThroughID is the boundary of the latest prompt the
	// provider accepted. Overflow compression rebuilds only through this ID.
	lastFittingTimelineThroughID *int64

	// Task-local model projection. Never persist full UI definitions in history.
	uiComponentsMu sync.Mutex
	uiComponents   *uiComponentView

	// memory management
	memorySizeLimit        int
	currentMemories        *omap.OrderedMap[string, *aicommon.MemoryEntity]
	memoryTriage           aicommon.MemoryTriage
	memoryUpdateMu         sync.Mutex
	intentMemoryGeneration uint64
	intentMemoryKey        string
	intentMemoryActive     bool
	intentMemorySnapshot   string

	// task status control
	onTaskCreated         func(task aicommon.AIStatefulTask)
	onAsyncTaskFinished   func(task aicommon.AIStatefulTask)
	onAsyncTaskTrigger    func(ins *LoopAction, task aicommon.AIStatefulTask)
	onPostIteration       []func(loop *ReActLoop, iteration int, task aicommon.AIStatefulTask, isDone bool, reason any, operator *OnPostIterationOperator)
	onLoopInstanceCreated func(loop *ReActLoop)

	// onRelease 在 loop 任务执行结束时（无论成功失败）按注册顺序调用，
	// 用于回收 caller / engine / 文件句柄等资源
	onReleaseMutex sync.Mutex
	onRelease      []func()
	released       bool

	// 启动这个 loop 的时候马上要执行的事情
	// operator 用于控制 init 后的行为：Done/Failed/Continue/NextAction/RemoveNextAction
	initHandler func(loop *ReActLoop, task aicommon.AIStatefulTask, operator *InitTaskOperator)

	// use speed priority AI callback for main AI calls in the loop
	useSpeedPriorityAI bool

	// 记录历史 satisfaction 状态
	historySatisfactionReasons []*SatisfactionRecord

	// action history tracking
	actionHistory      []*ActionRecord
	actionHistoryMutex *sync.Mutex

	// Invocation-local verifier results belong to the loop, never Action data.
	actionExecutionMu     sync.Mutex
	actionExecutionValues map[*aicommon.Action]map[string]any

	// recoverableFailureMu 保护模型输出错误或 Action 执行错误的自愈预算。
	recoverableFailureMu sync.Mutex
	recoverableFailures  map[string]int

	// compressionGuardMu 保护「本任务是否已放弃自动上下文压缩」的标记。
	// 压缩本身是一次模型调用，上下文取消或连续失败后继续重试只会形成死循环。
	compressionGuardMu          sync.Mutex
	contextCompressionDisabled  bool

	// modelThinkingBuf holds reason-stream deltas for the in-flight AI transaction;
	// flushed into the timeline iteration line above the action summary.
	modelThinkingBuf   bytes.Buffer
	modelThinkingMutex sync.Mutex

	// verificationRuntimeSnapshot stores the last verification gate baseline so
	// generic auto-verification can compare the current loop state against the
	// previous accepted checkpoint.
	periodicVerificationInterval int // when == 0 , trigger every iteration;
	DisablePeriodicVerification  bool
	verificationRuntimeSnapshot  *VerificationRuntimeSnapshot
	verificationMutex            *sync.Mutex
	verificationWatchdogTimer    *time.Timer
	// verificationWatchdogToolSuppressionDepth counts nested synchronous tool calls
	// that block the ReAct thread; while >0 the verification watchdog must not fire
	// or reschedule (see verification_gate.go).
	verificationWatchdogToolSuppressionDepth int

	// timeline differ for tracking changes during task execution
	timelineDiffer        *aicommon.TimelineDiffer
	currentIterationIndex int

	// effectiveIterationCount 记录"有效推进轮数"。与 currentIterationIndex
	// (原始循环圈数) 不同, 它仅在以下情况 +1:
	//   1. 本轮的 todo_delta 有实际变更 (add/update/close/current), 或
	//   2. 当前 scope 没有活跃 TODO (尚处于规划/侦察阶段, 无 TODO 可推).
	// 当 scope 有活跃 TODO 但本轮 todo_delta 为空/无变化 (空转轮) 时不计入.
	// 迭代上限判断基于此值, 避免空转轮耗光预算.
	// 关键词: 有效迭代, todo 推进, 迭代上限重定义
	effectiveIterationCount int

	// lastIterationTickAt 记录主循环最近一次推进 (iterationCount++) 的
	// 单调时间戳, 单位 unix nanoseconds. 仅由主循环线程写, stall heartbeat
	// goroutine 与外部观察方原子读, 故用 atomic.Int64 即可. 心跳协程依此
	// 判断"我还在动吗?", 90s 无变更则 emit [LOOP_STALL_DETECTED] timeline
	// + dump goroutine stack 用于事后分析, 但绝不主动中止主循环 — 这是
	// 兜底观察而非抢断.
	// 关键词: lastIterationTickAt, 主循环心跳, [LOOP_STALL_DETECTED]
	lastIterationTickAt atomic.Int64

	// lastActivityAt 记录最近一次"非 iteration 推进"的活动 (工具开始执行等).
	// 与 lastIterationTickAt 分开: 长工具调用不会推进 iteration, 但必须算作
	// 有进度, 否则 stall heartbeat 会把全仓 grep 误判成死锁并 hard abort.
	// 关键词: lastActivityAt, 工具 in-flight, stall 旁路
	lastActivityAt atomic.Int64

	// toolActivityInflight 是正在执行的工具调用深度. >0 时 stall heartbeat
	// 跳过报警和硬抢断 (工具还在跑 ≠ 主循环死锁).
	// 关键词: toolActivityInflight, 长工具调用不误杀
	toolActivityInflight atomic.Int32

	// verificationInFlight 标记 verification AI 调用是否正在飞行中, 用于
	// 让 watchdog 在不持锁的情况下感知 "上一次还没回来". 与 verificationMutex
	// 解耦后, watchdog 即便正赶上 verification 卡死也能立刻拿到这个原子
	// 状态, 写一条 [ASYNC_VERIFICATION_WATCHDOG_BUSY] 痕迹后返回, 而不会
	// 跟着一起阻塞.
	// 关键词: verificationInFlight, watchdog 解锁, atomic.Bool
	verificationInFlight atomic.Bool

	// observationInflight 跟踪异步 prompt observation 构建 goroutine 数量,
	// 供测试 best-effort 等待 (WaitForInflightObservation). 生产路径不会主动
	// 等待 (fire-and-forget).
	// 关键词: 异步 observation inflight 跟踪, 测试可观测
	observationInflight sync.WaitGroup

	// Init handler action constraints
	// These remain active through rendering, retries and compression until a business action is dispatched.
	initActionMustUse  []string // Actions that MUST be used (set by init)
	initActionDisabled []string // Actions that are DISABLED (set by init)
	initActionApplied  bool     // Whether the init constraints have been applied

	// Skills context manager for on-demand skill loading
	skillsContextManager *aiskillloader.SkillsContextManager

	// Extra capabilities discovered via intent recognition
	// Rendered as a dedicated prompt section, separate from core tools
	extraCapabilities *ExtraCapabilitiesManager

	noEndLoadingStatus bool

	// disableTodoSnapshot 为 true 时, loop prompt 的 timeline-open 段不注入
	// TodoSnapshot 数据块 (plan / intent 等轻量子循环使用).
	disableTodoSnapshot bool

	// scenarioToolWhitelist 是这个 loop 对 "VisibilityScenario 工具" 的拉回
	// 名单, 由 focus mode 的 __SCENARIO_TOOLS__ dunder 或代码侧 WithScenarioToolWhitelist
	// 显式声明. 默认 nil/空, 即不把任何 scenario 工具拉回 Tool Inventory.
	//
	// 仅影响默认 Tool Inventory 段的 visibility 过滤 (aicommon.FilterToolsByVisibility);
	// 不影响 search_capabilities / require_tool / load_capability 等其他链路.
	//
	// 关键词: scenario tool whitelist, focus mode pull back scenario,
	//        VisibilityScenario, Tool Inventory render-time only
	scenarioToolWhitelist []string

	toolInvokeGuards         []ToolInvokeGuard
	toolInvokeParamsMutators []ToolInvokeParamsMutator

	// Perception layer: continuous awareness of what the user is doing,
	// producing Topics/Keywords/Summary that dynamically adjust the
	// possibility space throughout the loop lifecycle.
	perception *perceptionController

	// subAgentProgressRegistry 跟踪当前由 dispatch_sub_react_agents 下发
	// 的活跃子 Agent, 供 stall heartbeat / verification watchdog 读取子 Agent
	// 进度, 避免主循环在等待子 Agent 时被误判为卡死. 该字段由 dispatch
	// action handler 在下发子 Agent 时创建和注册, 在子 Agent 结束时注销.
	// 指针本身只在 dispatch handler 入口赋值一次 (主循环线程, 同步), 之后不再
	// 变更; registry 内部并发安全 (自带 mutex).
	// 关键词: subAgentProgressRegistry, 子 Agent 进度追踪, stall heartbeat 旁路
	subAgentProgressRegistry *ProgressRegistry
	subAgentMutex            sync.Mutex
	subAgentManager          *SubAgentManager
	subAgentClosing          bool
	subAgentShutdown         sync.Once
	// Parent-loop-thread-only delivery/decision cursors.
	subAgentModelSeen         uint64
	subAgentEvidenceSeen      uint64
	subAgentCommitted         uint64
	subAgentAnswerSeen        uint64
	subAgentControlRounds     int
	subAgentControlIterations int
	subAgentControlRevision   uint64

	clarificationManager           *aicommon.ClarificationManager
	requestClarificationRev        aicommon.ClarificationRevision
	modelSeenClarificationRev      aicommon.ClarificationRevision
	clarificationControlRounds     int
	clarificationControlRev        uint64
	clarificationControlIterations int
	// Explicit evidence broadcast invokes this callback after the current
	// Timeline changes. It carries only the evidence ID and never copies data.
	notifyEvidence func(evidenceID string) error

	// functionCallMode selects per-action function-call schema tags when
	// generateLoopPrompt assembles the prompt. Provider projection and response
	// handling are separate from this prompt-building step.
	functionCallMode              bool
	useFunctionCallActionVariants bool
}

// GetScenarioToolWhitelist 返回当前 loop 声明的 scenario 工具拉回名单.
// nil-safe: receiver 为 nil 时返回 nil, 让 prompt 渲染入口可以无条件调用.
// 返回值是只读副本式的 nil 或原 slice, 调用方不应修改.
//
// 关键词: GetScenarioToolWhitelist, nil-safe, render entry use
func (r *ReActLoop) GetScenarioToolWhitelist() []string {
	if r == nil {
		return nil
	}
	return r.scenarioToolWhitelist
}

// GetPromptCandidateTools 返回 loop 的 toolsGetter 原始结果.
// toolsGetter 由 WithToolsGetter 在 NewReActLoop 时注入; 当前生产 loop 均未设置,
// 默认 nil. 为空时由 ResolveLoopPromptCandidateTools fallback 到 GetEnableTools,
// 与 generateLoopPrompt 行为一致.
func (r *ReActLoop) GetPromptCandidateTools() []*aitool.Tool {
	if r == nil || r.toolsGetter == nil {
		return nil
	}
	return r.toolsGetter()
}

// AddOnReleaseHook 添加 loop 释放阶段的清理回调。多次调用按注册顺序执行。
// 关键词: loop release hook, cleanup callback
func (r *ReActLoop) AddOnReleaseHook(fn func()) {
	if fn == nil {
		return
	}
	r.onReleaseMutex.Lock()
	defer r.onReleaseMutex.Unlock()
	r.onRelease = append(r.onRelease, fn)
}

// Release 触发所有 onRelease 回调，仅生效一次。后续重复调用是 no-op。
// 关键词: loop release execution
func (r *ReActLoop) Release() {
	if r == nil {
		return
	}
	r.clearUIComponents()
	r.shutdownSubAgents()
	r.onReleaseMutex.Lock()
	if r.released {
		r.onReleaseMutex.Unlock()
		return
	}
	r.released = true
	hooks := append([]func(){}, r.onRelease...)
	r.onReleaseMutex.Unlock()
	defer func() {
		r.actionExecutionMu.Lock()
		defer r.actionExecutionMu.Unlock()
		r.actionExecutionValues = nil
	}()

	for _, h := range hooks {
		func() {
			defer func() {
				if rec := recover(); rec != nil {
					log.Errorf("react loop[%v] on-release hook panic: %v", r.loopName, rec)
				}
			}()
			h()
		}()
	}
}

// WaitForInflightObservation 等待所有异步 prompt observation 构建 goroutine
// 完成. 主循环不应调用 (会破坏 fire-and-forget 语义); 仅用于测试在
// publishPromptObservation 提交后断言 observation 字段.
// 关键词: 异步 observation join, 测试可观测
func (r *ReActLoop) WaitForInflightObservation() {
	if r == nil {
		return
	}
	r.observationInflight.Wait()
}

func (r *ReActLoop) PushSatisfactionRecord(satisfactory bool, reason string) {
	r.historySatisfactionReasons = append(r.historySatisfactionReasons, &SatisfactionRecord{
		Satisfactory: satisfactory,
		Reason:       reason,
	})
}

// PushSatisfactionRecordWithCompletedTaskIndex records verification output;
// TODO maintenance remains exclusively in normal ReAct action todo_delta.
func (r *ReActLoop) PushSatisfactionRecordWithCompletedTaskIndex(satisfactory bool, reason string, completedTaskIndex string, evidence string, evidenceOps ...[]aicommon.EvidenceOperation) {
	record := &SatisfactionRecord{
		Satisfactory:       satisfactory,
		Reason:             reason,
		CompletedTaskIndex: completedTaskIndex,
		Evidence:           evidence,
	}
	if len(evidenceOps) > 0 {
		record.EvidenceOps = evidenceOps[0]
	}
	r.historySatisfactionReasons = append(r.historySatisfactionReasons, record)
}

func (r *ReActLoop) GetLastSatisfactionRecord() (bool, string) {
	if len(r.historySatisfactionReasons) == 0 {
		return false, ""
	}
	lastRecord := r.historySatisfactionReasons[len(r.historySatisfactionReasons)-1]
	return lastRecord.Satisfactory, lastRecord.Reason
}

// GetLastSatisfactionRecordFull 获取最后一次满意度记录的完整结构，包括已完成的任务索引和下一步行动计划
// 返回 nil 表示没有记录
func (r *ReActLoop) GetLastSatisfactionRecordFull() *SatisfactionRecord {
	if len(r.historySatisfactionReasons) == 0 {
		return nil
	}
	return r.historySatisfactionReasons[len(r.historySatisfactionReasons)-1]
}

func (r *ReActLoop) GetMaxIterations() int {
	return r.maxIterations
}

func (r *ReActLoop) GetPeriodicVerificationInterval() int {
	return r.periodicVerificationInterval
}

func (r *ReActLoop) AllowPlanAndExec() func() bool {
	if r == nil {
		return nil
	}
	return r.allowPlanAndExec
}

func (r *ReActLoop) AllowToolCall() func() bool {
	if r == nil {
		return nil
	}
	return r.allowToolCall
}

func (r *ReActLoop) Actions() *omap.OrderedMap[string, *LoopAction] {
	if r == nil {
		return nil
	}
	return r.actions
}

func (r *ReActLoop) getRenderValues() (string, map[string]any, error) {
	var tools []*aitool.Tool
	if r.toolsGetter == nil {
		tools = []*aitool.Tool{}
	} else {
		tools = r.toolsGetter()
	}
	temp, info, err := r.invoker.GetBasicPromptInfo(tools)
	if err != nil {
		return "", nil, err
	}
	info["AllowAskForClarification"] = r.CheckClarificationAllowed(false) == nil
	info["AllowBlockingClarification"] = r.CheckClarificationAllowed(true) == nil
	if cfg, ok := r.GetConfig().(*aicommon.Config); ok {
		info["StructuredQuestions"] = cfg.UIQuestionsEnabled()
		info["UIQuestionsEnabled"] = cfg.UIQuestionsEnabled()
		info["AllowAskForClarification"] = r.CheckClarificationAllowed(true) == nil || (cfg.UIQuestionsEnabled() && r.CheckClarificationAllowed(false) == nil)
		info["AskForClarificationCurrentTime"], info["AskForClarificationMaxTimes"] = cfg.ClarificationUsage(r.clarificationTaskID())
		if catalog := cfg.UICatalog(); len(catalog.Components) > 0 {
			info["UIComponentIndex"] = catalog.PromptIndex()
		}
	}

	allowPlanRaw, ok := info["AllowPlan"]
	if ok && utils.InterfaceToBoolean(allowPlanRaw) {
		if r.allowPlanAndExec != nil {
			allowPE := r.allowPlanAndExec()
			if allowPE && r.GetCurrentTask() != nil && r.GetCurrentTask().IsAsyncMode() {
				allowPE = false
				info["PlanInProgress"] = true
			}
			info["AllowPlan"] = allowPE
		}
	}

	info["AllowKnowledgeEnhanceAnswer"] = true // Legacy template key; retrieval uses Skill-guided tools.

	if r.allowToolCall != nil && !r.allowToolCall() { // default allow tool call
		info["AllowToolCall"] = false
	} else {
		info["AllowToolCall"] = true
	}

	if r.actions != nil {
		_, hasLoadCap := r.actions.Get(schema.AI_REACT_LOOP_ACTION_LOAD_CAPABILITY)
		info["HasLoadCapability"] = hasLoadCap
	}

	return temp, info, nil
}

func (r *ReActLoop) DisallowAskForClarification() {
	r.allowUserInteract = func() bool {
		return false
	}
}

func (r *ReActLoop) ensureTaskMutex() {
	if r == nil {
		return
	}
	if r.taskMutex == nil {
		r.taskMutex = new(sync.Mutex)
	}
}

func (r *ReActLoop) GetCurrentTask() aicommon.AIStatefulTask {
	if r == nil {
		return nil
	}
	r.ensureTaskMutex()
	r.taskMutex.Lock()
	defer r.taskMutex.Unlock()
	return r.currentTask
}

func (r *ReActLoop) SetCurrentTask(t aicommon.AIStatefulTask) {
	if r == nil || t == nil {
		return
	}
	r.ensureTaskMutex()
	r.taskMutex.Lock()
	defer r.taskMutex.Unlock()
	if r.currentTask == nil || r.currentTask.GetId() != t.GetId() {
		r.clearUIComponents()
	}
	r.currentTask = t
	t.SetReActLoop(r)
	// Also set on invoker to keep task state centralized
	if r.invoker != nil {
		r.invoker.SetCurrentTask(t)
	}
}

func (r *ReActLoop) GetInvoker() aicommon.AIInvokeRuntime {
	return r.invoker
}

func (r *ReActLoop) GetEmitter() *aicommon.Emitter {
	return r.emitter
}

func (r *ReActLoop) GetLoopName() string {
	if r == nil {
		return ""
	}
	return r.loopName
}

func (r *ReActLoop) GetConfig() aicommon.AICallerConfigIf {
	return r.config
}

// GetAttachedResources returns the parsed resources prepared for the current
// task. Parsing and binding happen once in ExecuteWithExistedTask before any
// loop-specific init handler runs. Snapshot emission reads this from another
// goroutine, so the value is copied out under the lock.
func (r *ReActLoop) GetAttachedResources() []aicommon.AttachedResourceData {
	if r == nil {
		return nil
	}
	r.attachedResourcesMu.RLock()
	defer r.attachedResourcesMu.RUnlock()
	if len(r.attachedResources) == 0 {
		return nil
	}
	return append([]aicommon.AttachedResourceData(nil), r.attachedResources...)
}

func (r *ReActLoop) prepareTaskAttachedResources(task aicommon.AIStatefulTask) {
	if r == nil || task == nil {
		return
	}
	// Render and bind outside the lock: those steps write the timeline and can
	// read attached files, so snapshot emission must never wait on them.
	resources := RunAttachedExtraResourcesInit(r.invoker, r, task.GetAttachedDatas())
	r.attachedResourcesMu.Lock()
	r.attachedResources = resources
	r.attachedResourcesMu.Unlock()
}

// GetSubAgentProgressRegistry returns the sub-agent progress registry.
// nil if no sub-agents have been dispatched.
func (r *ReActLoop) GetSubAgentProgressRegistry() *ProgressRegistry {
	if r == nil {
		return nil
	}
	r.subAgentMutex.Lock()
	defer r.subAgentMutex.Unlock()
	return r.subAgentProgressRegistry
}

// FunctionCallModeEnabled reports whether native functioncall mode is enabled.
func (r *ReActLoop) FunctionCallModeEnabled() bool {
	if r == nil {
		return false
	}
	return r.functionCallMode
}

// SetSubAgentProgressRegistry sets the sub-agent progress registry.
func (r *ReActLoop) SetSubAgentProgressRegistry(reg *ProgressRegistry) {
	if r == nil || reg == nil {
		return
	}
	r.subAgentMutex.Lock()
	defer r.subAgentMutex.Unlock()
	r.subAgentProgressRegistry = reg
}

func (r *ReActLoop) GetMemoryTriage() aicommon.MemoryTriage {
	return r.memoryTriage
}

// GetSkillsContextManager returns the skills context manager, or nil if not configured.
func (r *ReActLoop) GetSkillsContextManager() *aiskillloader.SkillsContextManager {
	return r.skillsContextManager
}

// GetExtraCapabilities returns the extra capabilities manager for dynamically discovered capabilities.
func (r *ReActLoop) GetExtraCapabilities() *ExtraCapabilitiesManager {
	return r.extraCapabilities
}

// GetBaseFrameContext returns foundational context (time, OS, working directory, timeline)
// for use in prompt templates that need environmental awareness.
func (r *ReActLoop) GetBaseFrameContext() map[string]any {
	result := map[string]any{
		"CurrentTime": time.Now().Format("2006-01-02 15:04:05"),
		"OSArch":      fmt.Sprintf("%s/%s", runtime.GOOS, runtime.GOARCH),
	}
	cfg := r.GetConfig()
	if cfg == nil {
		return result
	}
	if configImpl, ok := cfg.(*aicommon.Config); ok {
		if configImpl.Workdir != "" {
			result["WorkingDir"] = configImpl.Workdir
		}
		if t := configImpl.GetTimeline(); t != nil {
			result["Timeline"] = t.Dump()
		}
	}
	return result
}

// NewMinimalReActLoop creates a lightweight ReActLoop for unit testing action handlers.
// It sets up config, invoker, and emitter but skips full action registration.
func NewMinimalReActLoop(cfg aicommon.AICallerConfigIf, invoker aicommon.AIInvokeRuntime) *ReActLoop {
	return &ReActLoop{
		config:                       cfg,
		invoker:                      invoker,
		emitter:                      cfg.GetEmitter(),
		periodicVerificationInterval: 0, // 测试默认: 禁用节流, 每次 iter 都 fire
		verificationMutex:            new(sync.Mutex),
		vars:                         omap.NewEmptyOrderedMap[string, any](),
		taskMutex:                    new(sync.Mutex),
		historySatisfactionReasons:   make([]*SatisfactionRecord, 0),
		actionHistory:                make([]*ActionRecord, 0),
		actionHistoryMutex:           new(sync.Mutex),
	}
}

func registeredLoopActionResolutionError(actionType, enabledBy, reason string) error {
	return utils.Errorf(
		"loop action registration resolution failed: requested=%q; enabled_by=%q; registered_actions=%v; reason=%s",
		actionType,
		enabledBy,
		GetRegisteredActionNames(),
		reason,
	)
}

func requireRegisteredLoopAction(actionType, enabledBy string) (*LoopAction, error) {
	action, ok := GetLoopAction(actionType)
	if !ok || action == nil {
		return nil, registeredLoopActionResolutionError(actionType, enabledBy, "no action is registered under the requested key")
	}
	if action.ActionType != actionType {
		return nil, registeredLoopActionResolutionError(
			actionType,
			enabledBy,
			fmt.Sprintf("registry returned action type %q instead of the requested type", action.ActionType),
		)
	}
	return action, nil
}

func optionalRegisteredLoopAction(actionType, enabledBy string) *LoopAction {
	action, err := requireRegisteredLoopAction(actionType, enabledBy)
	if err != nil {
		log.Warnf("optional %v", err)
		return nil
	}
	return action
}

func NewReActLoop(name string, invoker aicommon.AIInvokeRuntime, options ...ReActLoopOption) (*ReActLoop, error) {
	if utils.IsNil(invoker) {
		return nil, utils.Error("invoker is nil in ReActLoop")
	}

	config := invoker.GetConfig()

	r := &ReActLoop{
		useFunctionCallActionVariants: true,

		invoker:                      invoker,
		loopName:                     name,
		config:                       config,
		emitter:                      config.GetEmitter(),
		maxIterations:                100,
		periodicVerificationInterval: 0,
		verificationMutex:            new(sync.Mutex),
		actions:                      omap.NewEmptyOrderedMap[string, *LoopAction](),
		loopActions:                  omap.NewEmptyOrderedMap[string, LoopActionFactory](),
		streamFields:                 omap.NewEmptyOrderedMap[string, *LoopStreamField](),
		aiTagFields:                  omap.NewEmptyOrderedMap[string, *LoopAITagField](),
		vars:                         omap.NewEmptyOrderedMap[string, any](),
		taskMutex:                    new(sync.Mutex),
		currentMemories:              omap.NewEmptyOrderedMap[string, *aicommon.MemoryEntity](),
		memorySizeLimit:              10 * 1024,
		historySatisfactionReasons:   make([]*SatisfactionRecord, 0),
		actionHistory:                make([]*ActionRecord, 0),
		actionHistoryMutex:           new(sync.Mutex),
		currentIterationIndex:        0,
		effectiveIterationCount:      0,
		currentTodoProgress:          make(map[string]*currentTodoProgress),
		extraCapabilities:            NewExtraCapabilitiesManager(),
		perception:                   newPerceptionController(perceptionDefaultIterationInterval),
	}

	for _, action := range []*LoopAction{
		loopAction_DirectlyAnswer,
		loopAction_Finish,
		loopAction_SaveEvidence,
		loopAction_CompressContext,
		loopAction_ManageAsyncExecutionRuntime,
		loopAction_InspectImage,
		loopAction_AnalyzeImage,
		loopAction_ListImages,
	} {
		if (action == loopAction_InspectImage || action == loopAction_AnalyzeImage || action == loopAction_ListImages) && aicommon.ImageConfigFrom(config) == nil {
			continue
		}
		r.actions.Set(action.ActionType, withNativeActionDescription(action))
	}

	for _, streamField := range []*LoopStreamField{
		{
			FieldName: "human_readable_thought",
			AINodeId:  "re-act-loop-thought",
		},
	} {
		r.streamFields.Set(streamField.FieldName, streamField)
	}

	// The config supplies the default; an explicit loop option must be able to
	// override it, including WithFunctionCallMode(false).
	if config.GetConfigBool("EnableFunctionCallMode") {
		r.functionCallMode = true
	}

	for _, opt := range options {
		opt(r)
	}
	if r.actionRegistrationErr != nil {
		return nil, r.actionRegistrationErr
	}
	if r.functionCallMode {
		if r.actions.Have(nativeAdjustTodolistActionName) || r.loopActions.Have(nativeAdjustTodolistActionName) {
			return nil, utils.Errorf("native action %q conflicts with an existing loop action", nativeAdjustTodolistActionName)
		}
		r.actions.Set(nativeAdjustTodolistActionName, loopAction_AdjustTodolistNative)
	}

	// Config-level perception disable (e.g. test environments via WithDisablePerception)
	if config.GetConfigBool("DisablePerception") {
		r.perception = nil
	}

	// Auto-register perception context provider (nil-safe, skips if perception disabled)
	r.RegisterPerceptionContextProvider()

	// Options 提供的 manager 先绑定, 再由初始化入口明确执行默认加载。
	if r.skillsContextManager != nil {
		if realConfig, ok := config.(*aicommon.Config); ok {
			bindSkillsManagerToTimeline(r.skillsContextManager, realConfig)
			if !realConfig.InitStatus.IsPersistentSessionRestored() {
				r.skillsContextManager.LoadDefaultSkills()
			}
		}
	}

	// Auto-apply skillLoader from config if not already set via options
	// This allows users to configure skills via aicommon.WithSkillsLocalDir etc.
	if r.skillsContextManager == nil && config != nil {
		if realConfig, ok := config.(*aicommon.Config); ok {
			if loader := realConfig.GetSkillLoader(); loader != nil {
				mgr := aiskillloader.NewSkillsContextManager(loader)
				r.skillsContextManager = mgr
				r.allowSkillLoading = func() bool {
					return mgr.HasRegisteredSkills()
				}
				r.allowSkillViewOffset = func() bool {
					return mgr.HasTruncatedViews()
				}
				// 绑定只接入当前 Timeline; 默认加载是独立的初始化操作。
				bindSkillsManagerToTimeline(mgr, realConfig)
				if !realConfig.InitStatus.IsPersistentSessionRestored() {
					mgr.LoadDefaultSkills()
				}

				// Restore previously loaded skills from persistent session
				if realConfig.InitStatus.IsPersistentSessionRestored() {
					if names := realConfig.GetRestoredSkillNames(); len(names) > 0 {
						loadConfiguredSkills(mgr, names, "persistent session")
					}
				}

				// Load user-specified skills from EnabledCapabilities (AIStartParams).
				// 这些是用户主动指定的, 只把加载来源标记为 user-forced;
				// 展示位置与其它来源一致 (冻结后进入同一个技能块).
				if names := realConfig.GetEnabledSkillNames(); len(names) > 0 {
					loadConfiguredForcedSkills(mgr, names, "enabled capabilities")
				}
			}
		}
	}

	if config != nil {
		if realConfig, ok := config.(*aicommon.Config); ok {
			if names := realConfig.GetEnabledForgeNames(); len(names) > 0 {
				LoadEnabledForges(realConfig, r, names)
			}
			if realConfig.EnableDispatchSubReactAgents {
				dispatchSubReactAgents, err := requireRegisteredLoopAction(
					schema.AI_REACT_LOOP_ACTION_DISPATCH_SUB_REACT_AGENTS,
					"EnableDispatchSubReactAgents=true",
				)
				if err != nil {
					return nil, err
				}
				r.actions.Set(dispatchSubReactAgents.ActionType, dispatchSubReactAgents)
				for _, name := range []string{SubAgentInspectAction, SubAgentWaitAction, SubAgentCancelAction} {
					action, err := requireRegisteredLoopAction(name, "background sub-agent control")
					if err != nil {
						return nil, err
					}
					r.actions.Set(name, action)
				}
			}
		}
	}

	if _, ok := r.actions.Get(schema.AI_REACT_LOOP_ACTION_REQUIRE_TOOL); !ok {
		toolcall, err := requireRegisteredLoopAction(schema.AI_REACT_LOOP_ACTION_REQUIRE_TOOL, "required default tool routing")
		if err != nil {
			return nil, err
		}
		r.actions.Set(toolcall.ActionType, toolcall)
	}

	if _, ok := r.actions.Get(schema.AI_REACT_LOOP_ACTION_DIRECTLY_CALL_TOOL); !ok {
		if directCall := optionalRegisteredLoopAction(schema.AI_REACT_LOOP_ACTION_DIRECTLY_CALL_TOOL, "optional direct tool routing"); directCall != nil {
			r.actions.Set(directCall.ActionType, directCall)
		}
	}

	if _, ok := r.actions.Get(schema.AI_REACT_LOOP_ACTION_SEARCH_CAPABILITIES); !ok {
		if searchCap := optionalRegisteredLoopAction(schema.AI_REACT_LOOP_ACTION_SEARCH_CAPABILITIES, "optional capability discovery"); searchCap != nil {
			r.actions.Set(searchCap.ActionType, searchCap)
		}
	}

	if _, ok := r.actions.Get(schema.AI_REACT_LOOP_ACTION_LOAD_CAPABILITY); !ok {
		if loadCap := optionalRegisteredLoopAction(schema.AI_REACT_LOOP_ACTION_LOAD_CAPABILITY, "optional capability discovery"); loadCap != nil {
			r.actions.Set(loadCap.ActionType, loadCap)
		}
	}

	if cfg, ok := r.GetConfig().(*aicommon.Config); ok && !cfg.HasFrozenCodingWorkspace() && strings.TrimSpace(cfg.PersistentSessionId) != "" {
		if action := optionalRegisteredLoopAction("manage_workspace", "persistent session workspace management"); action != nil {
			r.actions.Set(action.ActionType, action)
		}
	}

	if r.allowAIForge == nil || r.allowAIForge() {
		aiforge, err := requireRegisteredLoopAction(schema.AI_REACT_LOOP_ACTION_REQUIRE_AI_BLUEPRINT, "AI Forge enabled")
		if err != nil {
			return nil, err
		}
		r.actions.Set(aiforge.ActionType, aiforge)
	}

	if r.allowPlanAndExec == nil || r.allowPlanAndExec() {
		planActionType := schema.AI_REACT_LOOP_ACTION_REQUEST_PLAN_EXECUTION
		if r.planExecActionType != "" {
			planActionType = r.planExecActionType
		}
		planAction, err := requireRegisteredLoopAction(planActionType, "plan-and-execution enabled")
		if err != nil {
			return nil, err
		}
		r.actions.Set(planAction.ActionType, planAction)
	}

	if r.allowUserInteract == nil || r.allowUserInteract() {
		ac, err := requireRegisteredLoopAction(schema.AI_REACT_LOOP_ACTION_ASK_FOR_CLARIFICATION, "user interaction enabled")
		if err != nil {
			return nil, err
		}
		if cfg, ok := r.GetConfig().(*aicommon.Config); ok && cfg.UIQuestionsEnabled() {
			if ac.ClientQuestionsAction != nil {
				ac = ac.ClientQuestionsAction
			}
			async, err := requireRegisteredLoopAction(ClarificationAsyncAction, "structured user interaction enabled")
			if err != nil {
				return nil, err
			}
			r.actions.Set(async.ActionType, async)
			manageClarification, err := requireRegisteredLoopAction(ClarificationManageAction, "structured user interaction enabled")
			if err != nil {
				return nil, err
			}
			r.actions.Set(manageClarification.ActionType, manageClarification)
		}
		r.actions.Set(ac.ActionType, ac)
	}

	// UI schemas are loaded on demand; the complete catalog remains in Config.
	if cfg, ok := r.GetConfig().(*aicommon.Config); ok && len(cfg.UICatalog().Components) > 0 {
		for _, name := range []string{"load_ui_components", "search_ui_components", "render_ui"} {
			action, err := requireRegisteredLoopAction(name, "client UI catalog available")
			if err != nil {
				return nil, err
			}
			r.actions.Set(action.ActionType, action)
		}
	}

	if r.skillsContextManager != nil {
		if r.allowSkillLoading == nil || r.allowSkillLoading() {
			loadSkill, err := requireRegisteredLoopAction(schema.AI_REACT_LOOP_ACTION_LOADING_SKILLS, "registered skills are available")
			if err != nil {
				return nil, err
			}
			r.actions.Set(loadSkill.ActionType, loadSkill)
			loadRes, err := requireRegisteredLoopAction(schema.AI_REACT_LOOP_ACTION_LOAD_SKILL_RESOURCES, "registered skills are available")
			if err != nil {
				return nil, err
			}
			r.actions.Set(loadRes.ActionType, loadRes)
		}
		if r.allowSkillViewOffset == nil || r.allowSkillViewOffset() {
			changeOffset, err := requireRegisteredLoopAction(schema.AI_REACT_LOOP_ACTION_CHANGE_SKILL_VIEW_OFFSET, "truncated skill views are available")
			if err != nil {
				return nil, err
			}
			r.actions.Set(changeOffset.ActionType, changeOffset)
		}
	}

	// MCP discovery and management use require_tool and embedded Yak tools.

	if r.emitter == nil {
		return nil, utils.Error("loop's emitter is nil in ReActLoop")
	}

	return r, nil
}

// bindSkillsManagerToTimeline 把 SkillsContextManager 绑定到 config 的 Timeline。
// 只切换绑定, 不向目标 Timeline 导入 manager 的本地缓存。
func bindSkillsManagerToTimeline(mgr *aiskillloader.SkillsContextManager, config *aicommon.Config) {
	if mgr == nil || config == nil || config.GetTimeline() == nil {
		return
	}
	if sink := aicommon.NewSkillContentTimelineAdapter(config.GetTimeline(), config.AcquireId); sink != nil {
		mgr.BindTimelineSink(sink)
	}
}

func (r *ReActLoop) Delete(key string) {
	r.vars.Delete(key)
}

func (r *ReActLoop) Set(i string, result any) {
	r.vars.Set(i, result)
}

func (r *ReActLoop) Get(i string) string {
	result, ok := r.vars.Get(i)
	if ok {
		return utils.InterfaceToString(result)
	}
	return ""
}

func (r *ReActLoop) GetVariable(i string) any {
	result, ok := r.vars.Get(i)
	if ok {
		return result
	}
	return nil
}

func (r *ReActLoop) GetStringSlice(i string) []string {
	resultRaw := r.GetVariable(i)
	result := utils.IsNil(resultRaw)
	if !result {
		return utils.InterfaceToStringSlice(resultRaw)
	}
	return []string{}
}

func (r *ReActLoop) GetInt(k string) int {
	resultRaw := r.GetVariable(k)
	result := utils.IsNil(resultRaw)
	if !result {
		return utils.InterfaceToInt(resultRaw)
	}
	return 0
}

// Keep unresolved choices available through independent work and the final
// answer. They are task-local feedback, never a workspace snapshot.
const pendingWorkspaceSelection = "workspace_selection_pending:"

func (r *ReActLoop) SetPendingWorkspaceSelection(task aicommon.AIStatefulTask, choices string) {
	if task != nil {
		r.Set(pendingWorkspaceSelection+task.GetUUID(), choices)
	}
}

func (r *ReActLoop) PendingWorkspaceSelection(task aicommon.AIStatefulTask) string {
	if task == nil {
		return ""
	}
	return r.Get(pendingWorkspaceSelection + task.GetUUID())
}

// SubAgentDepthLoopVar is the loop variable recording how deep the current
// ReAct loop is in the sub-agent dispatch tree. The top-level loop leaves it
// unset (depth 0); the common child pipeline sets it even for custom builders.
// It is read by IsSubAgent, evidence publication and the
// goal-mode gate to ensure top-level-only strategies never apply to sub agents.
const SubAgentDepthLoopVar = "sub_agent_depth"

// IsSubAgent reports whether this loop is a forked sub ReAct agent (depth > 0)
// rather than the top-level loop.
func (r *ReActLoop) IsSubAgent() bool {
	return r != nil && r.GetInt(SubAgentDepthLoopVar) > 0
}

func (r *ReActLoop) RemoveAction(actionType string) {
	r.actions.Delete(actionType)
	r.loopActions.Delete(actionType)
}

func (r *ReActLoop) OnTaskCreated(f func(task aicommon.AIStatefulTask)) {
	r.onTaskCreated = f
}

func (r *ReActLoop) OnAsyncTaskTrigger(f func(ins *LoopAction, task aicommon.AIStatefulTask)) {
	r.onAsyncTaskTrigger = f
}

func (r *ReActLoop) OnAsyncTaskFinished(f func(task aicommon.AIStatefulTask)) {
	r.onAsyncTaskFinished = f
}

func (r *ReActLoop) FinishAsyncTask(t aicommon.AIStatefulTask, err error) {
	if utils.IsNil(t) {
		log.Error("FinishAsyncTask: task is nil")
		return
	}
	if !t.IsAsyncMode() {
		return
	}
	t.Finish(err)
	if t.IsFinished() {
		r.stopVerificationWatchdogForTask(t)
	}
	if r.onAsyncTaskFinished != nil {
		r.onAsyncTaskFinished(t)
	}
}

func (r *ReActLoop) GetActionHandler(actionName string) (*LoopAction, error) {
	if !r.actionAllowed(actionName) {
		return nil, utils.Errorf("action[%s] denied by runtime policy", actionName)
	}
	ac, ok := r.actions.Get(actionName)
	if ok {
		return r.actionForProtocol(ac), nil
	}
	fac, ok := r.loopActions.Get(actionName)
	if ok {
		ac, err := fac(r.GetInvoker())
		if err != nil {
			return nil, utils.Errorf("cannot create loop action[%s] instance: %v", r.loopName, err)
		}
		return r.actionForProtocol(ac), nil
	}
	return nil, utils.Errorf("loop handler[%s] action[%s] not found in loop or actions", r.loopName, actionName)
}

func (r *ReActLoop) GetAllActionNames() []string {
	var actionNames []string
	for _, name := range r.actions.Keys() {
		if r.actionAllowed(name) {
			actionNames = append(actionNames, name)
		}
	}
	for _, actionName := range r.loopActions.Keys() {
		if !r.actions.Have(actionName) && r.actionAllowed(actionName) {
			actionNames = append(actionNames, actionName)
		}
	}
	return actionNames
}

func (r *ReActLoop) NoActions() bool {
	return len(r.GetAllActionNames()) == 0
}

func (r *ReActLoop) GetAllActions() []*LoopAction {
	var actions []*LoopAction
	for _, action := range r.actions.Values() {
		if r.actionAllowed(action.ActionType) {
			actions = append(actions, r.actionForProtocol(action))
		}
	}
	for _, actionName := range r.loopActions.Keys() {
		if r.actions.Have(actionName) || !r.actionAllowed(actionName) {
			continue
		}
		actionFac, ok := r.loopActions.Get(actionName)
		if !ok {
			log.Errorf("loopAction factory[%s] not found when getting all actions", actionName)
			continue
		}
		actionInstance, err := actionFac(r.GetInvoker())
		if err != nil {
			log.Errorf("create loopAction[%s] instance failed when getting all actions: %v", actionName, err)
			continue
		}
		actions = append(actions, r.actionForProtocol(actionInstance))
	}
	return actions
}

// GetLastAction 获取上一次执行的 Action 记录
func (r *ReActLoop) GetLastAction() *ActionRecord {
	r.actionHistoryMutex.Lock()
	defer r.actionHistoryMutex.Unlock()

	if len(r.actionHistory) == 0 {
		return nil
	}
	return r.actionHistory[len(r.actionHistory)-1]
}

// GetLastValidAction 获取最近一次有效 Action 记录，排除 finish
func (r *ReActLoop) GetLastValidAction() *ActionRecord {
	r.actionHistoryMutex.Lock()
	defer r.actionHistoryMutex.Unlock()

	for i := len(r.actionHistory) - 1; i >= 0; i-- {
		record := r.actionHistory[i]
		if record == nil || record.ActionType == loopAction_Finish.ActionType {
			continue
		}
		return record
	}
	return nil
}

func lookupActionRecordParamString(params map[string]interface{}, key string) string {
	if len(params) == 0 || strings.TrimSpace(key) == "" {
		return ""
	}
	if v, ok := params[key].(string); ok {
		return strings.TrimSpace(v)
	}
	switch next := params["next_action"].(type) {
	case map[string]interface{}:
		if v, ok := next[key].(string); ok {
			return strings.TrimSpace(v)
		}
	case aitool.InvokeParams:
		if v, ok := next[key].(string); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func isExitBookkeepingActionRecord(record *ActionRecord) bool {
	if record == nil {
		return true
	}
	switch record.ActionType {
	case loopAction_Finish.ActionType,
		nativeAdjustTodolistActionName,
		aicommon.ContextCompressionAction:
		return true
	case ClarificationManageAction:
		switch lookupActionRecordParamString(record.ActionParams, "clarification_op") {
		case "resolve", "defer", "list":
			return true
		}
	}
	return false
}

// GetLastSubstantiveAction returns the latest non-rejected action record after
// skipping trailing exit/state bookkeeping actions (finish, adjust_todolist,
// compress_context, and non-blocking manage_clarification list/resolve/defer).
func (r *ReActLoop) GetLastSubstantiveAction() *ActionRecord {
	if r == nil {
		return nil
	}
	r.actionHistoryMutex.Lock()
	defer r.actionHistoryMutex.Unlock()

	for i := len(r.actionHistory) - 1; i >= 0; i-- {
		record := r.actionHistory[i]
		if record == nil || record.rejected || isExitBookkeepingActionRecord(record) {
			continue
		}
		return record
	}
	return nil
}

// HasDeliveredFinalDirectlyAnswer reports whether the loop has already emitted
// a directly_answer that remains current at loop completion—meaning only
// internal exit-gating/bookkeeping actions occurred afterwards, no new user
// input or steered clarification reply arrived since the prompt seen by that
// answer, no new sub-agent result landed afterwards, and the loop was not cut
// short by max-iteration soft interruption.
func (r *ReActLoop) HasDeliveredFinalDirectlyAnswer() bool {
	if r == nil || r.IsMaxIterationInterrupted() {
		return false
	}
	last := r.GetLastSubstantiveAction()
	if last == nil || last.ActionType != loopAction_DirectlyAnswer.ActionType {
		return false
	}
	if last.hasCausalBaseline {
		if cfg, ok := r.config.(*aicommon.Config); ok && cfg != nil {
			currentRev := cfg.CurrentClarificationRevision(r.clarificationManager)
			if currentRev.NewerThan(last.clarificationRev) {
				return false
			}
		}
		if r.subAgentModelSeen > last.subAgentRev || r.subAgentCommitted > last.subAgentRev {
			return false
		}
	}
	return true
}

// GetLastNAction 获取最近 N 次的 Action 记录
func (r *ReActLoop) GetLastNAction(n int) []*ActionRecord {
	r.actionHistoryMutex.Lock()
	defer r.actionHistoryMutex.Unlock()

	if n <= 0 {
		return []*ActionRecord{}
	}

	historyLen := len(r.actionHistory)
	if historyLen == 0 {
		return []*ActionRecord{}
	}

	start := historyLen - n
	if start < 0 {
		start = 0
	}

	// 返回从 start 到末尾的所有记录（最近 N 条）
	result := make([]*ActionRecord, historyLen-start)
	copy(result, r.actionHistory[start:])
	return result
}

// GetCurrentIterationIndex 获取当前迭代索引
func (r *ReActLoop) GetCurrentIterationIndex() int {
	r.actionHistoryMutex.Lock()
	defer r.actionHistoryMutex.Unlock()
	return r.currentIterationIndex
}

// GetAllExistedActionRecord 获取所有已存在的 Action 记录
func (r *ReActLoop) GetAllExistedActionRecord() []*ActionRecord {
	r.actionHistoryMutex.Lock()
	defer r.actionHistoryMutex.Unlock()

	if len(r.actionHistory) == 0 {
		return []*ActionRecord{}
	}

	// 返回副本，避免外部修改
	result := make([]*ActionRecord, len(r.actionHistory))
	copy(result, r.actionHistory)
	return result
}

// GetTimelineDiff calculates and returns the timeline diff from baseline to current state
// This captures all changes made during the task execution in this ReactLoop
func (r *ReActLoop) GetTimelineDiff() (string, error) {
	if r.timelineDiffer == nil {
		return "", nil
	}
	return r.timelineDiffer.Diff()
}

// GetTimelineDiffWithoutUpdate gets the timeline diff without updating the baseline
// Useful for peeking at the diff without affecting future diff calculations
func (r *ReActLoop) GetTimelineDiffWithoutUpdate() string {
	if r.timelineDiffer == nil {
		return ""
	}
	baseline := r.timelineDiffer.GetLastDump()
	current := r.timelineDiffer.GetCurrentDump()
	if baseline == current {
		return ""
	}
	// Return current content as diff representation since we don't want to update baseline
	return current
}

func loadConfiguredSkills(mgr *aiskillloader.SkillsContextManager, names []string, source string) {
	if mgr == nil || len(names) == 0 {
		return
	}
	// 持久会话恢复的是一份技能名单, 不是正文。若本 Timeline 已经记录过该技能
	// (例如正文已被显式移除), 不能按旧名单把它重新完整展开; 只有真正没有
	// 历史记录的技能才允许导入。
	if source == "persistent session" {
		filtered := make([]string, 0, len(names))
		for _, name := range names {
			if mgr.HasSkillContentHistory(name) {
				continue
			}
			filtered = append(filtered, name)
		}
		names = filtered
		if len(names) == 0 {
			return
		}
	}
	results := mgr.LoadSkills(names)
	var loaded, failed []string
	for name, err := range results {
		if err != nil {
			failed = append(failed, name)
			log.Warnf("failed to load skill %q from %s: %v", name, source, err)
		} else {
			loaded = append(loaded, name)
		}
	}
	if len(loaded) > 0 {
		log.Infof("loaded %d skills from %s: %v", len(loaded), source, loaded)
	}
	if len(failed) > 0 {
		log.Warnf("failed to load %d skills from %s: %v", len(failed), source, failed)
	}
}

// loadConfiguredForcedSkills 把用户 EnabledCapabilities 来源的 skill 走
// LoadForcedSkill, 只把加载来源标记为 user-forced (供压缩提示与观测使用);
// 正文展示位置与其它来源一致, 冻结后进入同一个技能块.
//
// 关键词: loadConfiguredForcedSkills, EnabledCapabilities → user-forced 来源
func loadConfiguredForcedSkills(mgr *aiskillloader.SkillsContextManager, names []string, source string) {
	if mgr == nil || len(names) == 0 {
		return
	}
	var loaded, already, failed []string
	for _, name := range names {
		added, err := mgr.LoadForcedSkill(name)
		if err != nil {
			failed = append(failed, name)
			log.Warnf("failed to force-load skill %q from %s: %v", name, source, err)
			continue
		}
		if !added {
			already = append(already, name)
			continue
		}
		loaded = append(loaded, name)
	}
	if len(loaded) > 0 {
		log.Infof("force-loaded %d skills from %s: %v", len(loaded), source, loaded)
	}
	if len(failed) > 0 {
		log.Warnf("failed to force-load %d skills from %s: %v", len(failed), source, failed)
	}
}

func LoadEnabledForges(cfg *aicommon.Config, loop *ReActLoop, names []string) {
	if cfg == nil || loop == nil || len(names) == 0 {
		return
	}
	forgeMgr := cfg.GetAIForgeManager()
	if forgeMgr == nil {
		log.Warnf("enabled forge capabilities skipped: ai forge manager is nil")
		return
	}
	ecm := loop.GetExtraCapabilities()
	if ecm == nil {
		log.Warnf("enabled forge capabilities skipped: extra capabilities manager is nil")
		return
	}
	var loaded []string
	for _, name := range names {
		forge, err := forgeMgr.GetAIForge(name)
		if err != nil {
			log.Warnf("enabled capability forge %q load failed: %v", name, err)
			continue
		}
		ecm.AddForges(ExtraForgeInfo{
			Name:        forge.ForgeName,
			VerboseName: forge.ForgeVerboseName,
			Description: forge.Description,
		})
		loaded = append(loaded, forge.ForgeName)
	}
	if len(loaded) > 0 {
		log.Infof("loaded %d forges from enabled capabilities: %v", len(loaded), loaded)
	}
}

// GetPersistentInstruction returns the persistent instruction content
// from the loop's persistentInstructionProvider. This allows sub-role
// prompt generators (e.g. tool-params) to reuse the main loop's instruction
// for semi-dynamic-2 prefix cache alignment.
func (r *ReActLoop) GetPersistentInstruction() string {
	if r == nil || r.persistentInstructionProvider == nil {
		return ""
	}
	s, err := r.persistentInstructionProvider(r, "")
	if err != nil {
		return ""
	}
	return s
}

// GetOutputExample returns the output example content from the loop's
// outputExampleProvider. Same purpose as GetPersistentInstruction.
func (r *ReActLoop) GetOutputExample() string {
	if r == nil || r.outputExampleProvider == nil {
		return ""
	}
	s, err := r.outputExampleProvider(r, "")
	if err != nil {
		return ""
	}
	return s
}

// GetLastLoopSchema returns the schema string from the most recent main loop
// prompt generation. This allows sub-role prompt generators (e.g. tool-params)
// to reuse the main loop's schema for semi-dynamic-2 prefix cache alignment.
func (r *ReActLoop) GetLastLoopSchema() string {
	if r == nil {
		return ""
	}
	return r.lastLoopSchema
}
