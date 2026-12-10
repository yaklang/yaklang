package reactloops

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"time"

	"encoding/json"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon/promptloader"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"io"
	"sort"
	"unicode"
)

// PreparedSubAgent 是阶段 1（准备构建）的产物：一个已装配好、随时可执行的子
// Agent 运行体。它持有子 invoker / 子 task / timeline 容器 / progress handle，
// 调用方在阶段 2 启动 loop，在阶段 3 释放资源。
//
// 子 invoker / 子 task 延迟到阶段 2 worker 拿到并发槽之后再构建（见
// executeSubAgents 内的 buildSubAgentRuntime 调用），使 job 的 wall-clock
// timeout 从"上槽"而非"prepare"起算——排队等待不烧预算。
type PreparedSubAgent struct {
	Job       SubAgentJob
	Invoker   aicommon.AITaskInvokeRuntime
	Task      aicommon.AIStatefulTask
	Timeline  *TimelineHandle
	Handle    *SubAgentHandle // 已注册到 ProgressRegistry；nil 表示跳过注册
	Release   func()          // 取消 jobCtx（幂等）；无 runtime 时为 no-op
	StartedAt time.Time
	// runtimeErr 记录 prepare 期 timeline 构建失败的原因；此时 Invoker/Task
	// 为 nil，阶段 2 直接按失败兜底，不再尝试构建 runtime。
	runtimeErr     error
	configOptions  []aicommon.ConfigOption // captured with the timeline, before queueing
	parentEmitter  *aicommon.Emitter
	notifyEvidence func(evidenceID string) error
}

// ExecutedSubAgent 是阶段 2（执行任务）的产物：一个已执行（或执行失败）的子
// Agent。它内嵌 PreparedSubAgent，使阶段 3 能读取身份与运行体信息。
type ExecutedSubAgent struct {
	*PreparedSubAgent
	SubLoop  *ReActLoop // loop 创建失败时为 nil
	ExecErr  error
	Duration time.Duration
}

// DispatchSubAgents 是下发子 Agent 的唯一公共入口，涵盖原 dispatch / fork /
// nested 三条路径。它内部完成 准备→执行→结果统一 三阶段。
//
// 调用方只需提供 jobs 和 options，拿到 []*SubAgentResult。父 loop 的
// ProgressRegistry 在此自动 ensure + 注册，不再需要调用方手动管理。
//
// 关键词: DispatchSubAgents, sub agent 统一入口, 三阶段流水线
func DispatchSubAgents(
	parentInvoker aicommon.AIInvokeRuntime,
	parentTask aicommon.AIStatefulTask,
	jobs []SubAgentJob,
	opts SubAgentOptions,
) []*SubAgentResult {
	if len(jobs) == 0 {
		return nil
	}
	if parentInvoker == nil {
		return nil
	}
	if parentTask == nil {
		return nil
	}

	// ── 阶段 1：准备构建 ──
	prepared := prepareSubAgents(parentInvoker, parentTask, jobs, opts)

	// ── 阶段 2：执行任务 ──
	executed := executeSubAgents(prepared, opts, parentInvoker, parentTask)

	// ── 阶段 3：结果统一 ──
	results := finalizeSubAgents(executed, opts)

	return results
}

// ─────────────────────────────────────────────────────────────────────
// 阶段 1：准备构建 (Prepare)
// ─────────────────────────────────────────────────────────────────────

// prepareSubAgents 为每个 job 构建 PreparedSubAgent。此阶段只创建 timeline 容器；
// 子 invoker / 子 task / progress handle 延迟到阶段 2 worker 上槽后构建，使 job
// timeout 从上槽起算，排队等待不烧预算。不做任何 LLM 调用，不启动 loop。
func prepareSubAgents(
	parentInvoker aicommon.AIInvokeRuntime,
	parentTask aicommon.AIStatefulTask,
	jobs []SubAgentJob,
	opts SubAgentOptions,
) []*PreparedSubAgent {
	parentCfg, ok := parentInvoker.GetConfig().(*aicommon.Config)
	if !ok || parentCfg == nil {
		log.Warnf("subagent: parent config is not *aicommon.Config, prepare failed; type=%T", parentInvoker.GetConfig())
		return nil
	}
	parentTimeline := parentCfg.GetTimeline()
	// Capture the notification callback on the owner thread. Evidence itself is
	// delivered by Timeline broadcast; this callback only wakes enclosing loops.
	var parentNotify func(evidenceID string) error
	if opts.ParentLoop != nil {
		parentNotify = opts.ParentLoop.notifyEvidence
	}
	notify := func(evidenceID string) error {
		if parentNotify != nil {
			return parentNotify(evidenceID)
		}
		return nil
	}

	prepared := make([]*PreparedSubAgent, 0, len(jobs))
	for _, job := range jobs {
		startedAt := time.Now()
		mode := opts.TimelineMode
		switch job.ContextMode {
		case "": // Existing internal callers keep their TimelineMode contract.
		case SubAgentContextFork:
			mode = SubAgentTimelineFork
		case SubAgentContextTaskOnly:
			mode = SubAgentTimelineClean
		default:
			prepared = append(prepared, &PreparedSubAgent{Job: job, StartedAt: startedAt, runtimeErr: utils.Errorf("invalid sub-agent context_mode %q", job.ContextMode)})
			continue
		}
		handle, err := buildTimelineHandle(
			parentCfg, parentTimeline,
			BuildForkTaskID(parentTask, job), subAgentTaskName(job),
			mode,
		)
		if err != nil {
			// timeline 容器构建失败：记录 runtimeErr，让阶段 2/3 兜底。
			log.Warnf("subagent: build timeline handle for %q failed: %v", job.Identifier, err)
			prepared = append(prepared, &PreparedSubAgent{
				Job: job, StartedAt: startedAt,
				Release:    func() {},
				runtimeErr: utils.Wrap(err, "build timeline handle"),
			})
			continue
		}

		prepared = append(prepared, &PreparedSubAgent{
			Job:            job,
			Timeline:       handle,
			Release:        func() {},
			StartedAt:      startedAt,
			configOptions:  snapshotSubAgentConfig(parentCfg, job.ContextMode),
			parentEmitter:  parentCfg.GetEmitter(),
			notifyEvidence: notify,
		})
	}
	return prepared
}

// armPreparedSubAgentRuntime 在 worker 拿到并发槽之后构建子运行体（invoker/task）
// 并注册 progress handle。返回 error 时调用方按失败兜底。
//
// 延迟到上槽构建的原因：buildSubAgentRuntime 内的 context.WithTimeout 从此刻
// 起算（上槽起算），排队等待不再消耗预算；同时 progress handle 也从上槽注册，
// 排队中的 job 不会被父 loop 的 stall heartbeat 误判为卡死。
func armPreparedSubAgentRuntime(
	p *PreparedSubAgent,
	parentInvoker aicommon.AIInvokeRuntime,
	parentTask aicommon.AIStatefulTask,
	opts SubAgentOptions,
	registry *ProgressRegistry,
) error {
	if p.Invoker != nil && p.Task != nil {
		return nil // 已构建（测试直接注入 runtime 的场景）。
	}
	if p.runtimeErr != nil {
		return p.runtimeErr
	}
	if p.Timeline == nil {
		return utils.Errorf("timeline handle is nil: %s", p.Job.Identifier)
	}

	opts.childConfigOptions = p.configOptions
	opts.parentEmitter = p.parentEmitter
	invoker, task, release, err := buildSubAgentRuntime(parentInvoker, parentTask, p.Job, p.Timeline, opts)
	if err != nil {
		p.Timeline.Release()
		p.runtimeErr = utils.Wrap(err, "build sub agent runtime")
		return p.runtimeErr
	}

	var progHandle *SubAgentHandle
	if registry != nil {
		progHandle = registerHandle(registry, task.GetId(), p.Job.Identifier, task, p.StartedAt)
	}

	p.Invoker = invoker
	p.Task = task
	p.Handle = progHandle
	p.Release = release
	return nil
}

// subAgentTaskName 从 job 推导面向用户展示的简短自然语言任务标题，
// 避免在模型省略 task_name 或误填 slug 时直接向界面暴露内部 identifier。
func subAgentTaskName(job SubAgentJob) string {
	taskName := normalizeSubAgentDisplayLine(job.TaskName)
	identifier := strings.TrimSpace(job.Identifier)
	goalTitle := deriveSubAgentTaskNameFromGoal(job.Goal)

	if taskName != "" {
		if goalTitle != "" {
			isEchoedID := identifier != "" && strings.EqualFold(taskName, identifier)
			isSlugWithVerboseGoal := looksLikeSubAgentIdentifier(taskName) && !looksLikeSubAgentIdentifier(goalTitle)
			if (isEchoedID || isSlugWithVerboseGoal) && !strings.EqualFold(goalTitle, identifier) {
				return goalTitle
			}
		}
		return truncateSubAgentDisplayName(taskName, 80, false)
	}
	if goalTitle != "" {
		return goalTitle
	}
	if identifier != "" {
		return identifier
	}
	return ""
}

func deriveSubAgentTaskNameFromGoal(goal string) string {
	line := normalizeSubAgentDisplayLine(goal)
	if line == "" {
		return ""
	}
	return truncateSubAgentDisplayName(line, 60, true)
}

func normalizeSubAgentDisplayLine(s string) string {
	for _, rawLine := range strings.Split(s, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			line = strings.TrimSpace(strings.TrimLeft(line, "#"))
		}
		if strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ") {
			line = strings.TrimSpace(line[2:])
		}
		line = strings.Join(strings.Fields(line), " ")
		if line != "" {
			return line
		}
	}
	return ""
}

func truncateSubAgentDisplayName(s string, maxRunes int, preferSentenceBreak bool) string {
	runes := []rune(s)
	if maxRunes <= 0 || len(runes) <= maxRunes {
		return s
	}
	if preferSentenceBreak {
		for i := 12; i < maxRunes; i++ {
			switch runes[i] {
			case '。', '！', '？', '；':
				if prefix := strings.TrimSpace(string(runes[:i])); prefix != "" {
					return prefix
				}
			case '.', '!', '?', ';':
				if i+1 == len(runes) || unicode.IsSpace(runes[i+1]) {
					if prefix := strings.TrimSpace(string(runes[:i])); prefix != "" {
						return prefix
					}
				}
			}
		}
	}
	cut := maxRunes
	if cut > 20 && runes[cut-1] < 128 && runes[cut] < 128 && !unicode.IsSpace(runes[cut-1]) && !unicode.IsSpace(runes[cut]) {
		minIdx := cut - 20
		for j := cut; j >= minIdx; j-- {
			if unicode.IsSpace(runes[j]) {
				cut = j
				break
			}
		}
	}
	trimmed := strings.TrimRight(string(runes[:cut]), " \t,.;:!?，。；：！？-_、")
	if trimmed == "" {
		trimmed = strings.TrimSpace(string(runes[:maxRunes]))
	}
	return trimmed + "..."
}

func looksLikeSubAgentIdentifier(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	hasSeparatorOrDigit := false
	for _, r := range s {
		if r > 127 || unicode.IsSpace(r) {
			return false
		}
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r == '.', r == ':', r == '/':
		case r >= '0' && r <= '9', r == '-', r == '_':
			hasSeparatorOrDigit = true
		default:
			return false
		}
	}
	return hasSeparatorOrDigit
}

// ─────────────────────────────────────────────────────────────────────
// 阶段 2：执行任务 (Execute)
// ─────────────────────────────────────────────────────────────────────

// executeSubAgents 通过 worker 池并发执行 prepared 子 Agent。每个 worker 内
// 串行完成 [上槽构建 runtime → 可选润色 → 构建 loop → 执行 loop]。
//
// runtime 构建放在拿到并发槽之后：job 的 wall-clock timeout 从上槽起算，
// 排队等待不烧预算（修复"排到队尾的任务上槽即死"）。
func executeSubAgents(
	prepared []*PreparedSubAgent,
	opts SubAgentOptions,
	parentInvoker aicommon.AIInvokeRuntime,
	parentTask aicommon.AIStatefulTask,
) []*ExecutedSubAgent {
	if len(prepared) == 0 {
		return nil
	}
	concurrency := normalizeSubAgentConcurrency(opts.ExecuteConcurrency, len(prepared))

	// 排队等槽期间父任务取消 → 排队 job 立即失败返回，而非继续傻等。
	ctx := context.Background()
	if parentTask != nil && parentTask.GetContext() != nil {
		ctx = parentTask.GetContext()
	}

	// ensure ProgressRegistry on parent loop（若提供），使 stall heartbeat /
	// verification watchdog 能观察子 Agent 活动。与 runtime 一起从上槽注册。
	var registry *ProgressRegistry
	if opts.ParentLoop != nil {
		registry = ensureSubAgentProgressRegistry(opts.ParentLoop)
	}

	runSingle := func(p *PreparedSubAgent) *ExecutedSubAgent {
		if armErr := armPreparedSubAgentRuntime(p, parentInvoker, parentTask, opts, registry); armErr != nil {
			log.Warnf("subagent: build runtime for %q failed: %v", p.Job.Identifier, armErr)
			return failedExecuted(p, "failed", armErr)
		}
		return runExecuteSingleWithRecover(p, opts)
	}

	executed := make([]*ExecutedSubAgent, 0, len(prepared))
	if concurrency <= 1 {
		for _, p := range prepared {
			executed = append(executed, runSingle(p))
		}
		return executed
	}

	swg := utils.NewSizedWaitGroup(concurrency)
	var mu sync.Mutex
	for _, p := range prepared {
		if err := swg.AddWithContext(ctx, 1); err != nil {
			mu.Lock()
			executed = append(executed, failedExecuted(p, "cancelled", err))
			mu.Unlock()
			continue
		}
		p := p
		go func() {
			defer swg.Done()
			res := runSingle(p)
			mu.Lock()
			executed = append(executed, res)
			mu.Unlock()
		}()
	}
	swg.Wait()
	return executed
}

// runExecuteSingleWithRecover 在 recover 中执行 executeSubAgent，把 panic 转写成
// 失败结果，避免单个 job 崩溃静默吞掉整批任务。返回 nil 时兜底成失败结果。
func runExecuteSingleWithRecover(p *PreparedSubAgent, opts SubAgentOptions) (result *ExecutedSubAgent) {
	if p == nil {
		return nil
	}
	defer func() {
		if rec := recover(); rec != nil {
			log.Errorf("subagent: executeSubAgent panic for job %q (order=%d): %v", p.Job.Identifier, p.Job.Order, rec)
			result = failedExecuted(p, "panic", utils.Errorf("subagent panic: %v", rec))
			return
		}
		if result == nil {
			log.Errorf("subagent: executeSubAgent returned nil for job %q (order=%d)", p.Job.Identifier, p.Job.Order)
			result = failedExecuted(p, "panic", utils.Error("executeSubAgent returned nil result"))
		}
	}()
	result = executeSubAgent(p, opts)
	return
}

// executeSubAgent 执行单个子 Agent：可选润色 → 构建 loop → 执行 loop。
// 润色与子 loop 共享同一 worker 槽位、同一并发度，不在单独的集中批次中执行。
// 调用前 runtime 必须已上槽构建（见 armPreparedSubAgentRuntime）。
func executeSubAgent(prepared *PreparedSubAgent, opts SubAgentOptions) *ExecutedSubAgent {
	// runtime 构建失败（或父任务在构建前已取消）时 Invoker 为 nil，直接返回失败。
	if prepared.Invoker == nil || prepared.Task == nil {
		err := prepared.runtimeErr
		if err == nil {
			err = utils.Errorf("subagent runtime not built: %s", prepared.Job.Identifier)
		}
		return failedExecuted(prepared, "failed", err)
	}

	// 在润色与 loop 执行之前就把子任务标记为 Processing，使 UI 在润色 LLM
	// 调用进行期间就显示"处理中"，而非仅在 loop 执行后翻转。
	prepared.Task.SetStatus(aicommon.AITaskState_Processing)

	// 2a. 可选润色 goal（单 job 内前置步骤）。
	if opts.ElaborateGoals {
		elaborator := opts.GoalElaborator
		if elaborator == nil {
			elaborator = defaultGoalElaborator{}
		}
		ctx := prepared.Task.GetContext()
		if ctx == nil {
			ctx = context.Background()
		}
		goal, contract, elabErr := elaborator.Elaborate(ctx, prepared)
		if elabErr != nil {
			log.Warnf("subagent: elaborate goal for %s failed, falling back to brief intent: %v", prepared.Task.GetId(), elabErr)
			goal = prepared.Job.Goal
			contract = ""
		}
		if contract == "" {
			contract = prepared.Job.ResultContract
		}
		prepared.Task.SetUserInput(buildUserInput(goal, contract))
	}

	// 2b. 构建 loop。
	builder := opts.LoopBuilder
	if builder == nil {
		builder = nameLoopBuilder{} // 默认：按 job.LoopName 走 CreateLoopByName
	}
	loop, buildErr := builder.Build(prepared)
	if buildErr != nil {
		return failedExecuted(prepared, "failed", utils.Wrap(buildErr, "build sub-loop"))
	}
	if prepared.Handle != nil {
		prepared.Handle.SetSubLoop(loop)
	}

	// 2c. 执行 loop。
	if opts.ConfigureLoop != nil {
		opts.ConfigureLoop(loop)
	}
	// 调用方追加的 loop 选项（如 fast_context 的 tool pool 限制）在执行前应用，
	// 与 ConfigureLoop 同时机。此前该参数从未被应用（静默失效）。
	for _, opt := range opts.ExtraLoopOpts {
		if opt != nil {
			opt(loop)
		}
	}
	// Custom builders are sub-agents too. Set identity and the parent channel
	// together so core actions use the same propagation rule in every child.
	if !loop.IsSubAgent() {
		loop.Set(SubAgentDepthLoopVar, 1)
	}
	loop.notifyEvidence = prepared.notifyEvidence
	if opts.notifyEvidence != nil {
		loop.notifyEvidence = opts.notifyEvidence
	}
	execErr := loop.ExecuteWithExistedTask(prepared.Task)

	return &ExecutedSubAgent{
		PreparedSubAgent: prepared,
		SubLoop:          loop,
		ExecErr:          execErr,
		Duration:         time.Since(prepared.StartedAt),
	}
}

// nameLoopBuilder 是默认 LoopBuilder，按 job.LoopName 走 CreateLoopByName。
type nameLoopBuilder struct{}

func (nameLoopBuilder) Build(prepared *PreparedSubAgent) (*ReActLoop, error) {
	loopName := strings.TrimSpace(prepared.Job.LoopName)
	if loopName == "" {
		return nil, utils.Error("subagent job loop_name is required when no LoopBuilder is provided")
	}
	// 统一追加子 Agent 默认选项（depth / 关闭 dispatch / plan / forge / loading）。
	opts := append([]ReActLoopOption{}, DefaultSubAgentLoopOptions()...)
	// 调用方额外的 loop 选项在此追加。
	return CreateLoopByName(loopName, prepared.Invoker, opts...)
}

// failedExecuted 构建一个失败的 ExecutedSubAgent，统一 cancelled / panic /
// build-failed 等失败场景。status 标识失败类别，err 为失败原因。
func failedExecuted(prepared *PreparedSubAgent, status string, err error) *ExecutedSubAgent {
	return &ExecutedSubAgent{
		PreparedSubAgent: prepared,
		SubLoop:          nil,
		ExecErr:          err,
		Duration:         time.Since(prepared.StartedAt),
	}
}

// ─────────────────────────────────────────────────────────────────────
// 阶段 3：结果统一 (Finalize)
// ─────────────────────────────────────────────────────────────────────

// finalizeSubAgents 统一构造 SubAgentResult，注销 handle，释放资源。
func finalizeSubAgents(executed []*ExecutedSubAgent, opts SubAgentOptions) []*SubAgentResult {
	results := make([]*SubAgentResult, 0, len(executed))
	for _, e := range executed {
		if e == nil {
			continue
		}
		// 如果子 Agent task 被用户取消，触发 CancelTask 注册的 asyncDeferCallback，
		// 发送取消确认消息。此时子 Agent loop 已经退出（或因构建失败从未启动），
		// 实现"取消完成再发返回消息"。统一在此处触发，覆盖所有退出路径
		// （正常退出 / failedExecuted / panic recover）。
		if e.Task != nil && e.Task.IsUserCancelled() {
			e.Task.CallAsyncDeferCallback(e.ExecErr)
		}

		results = append(results, BuildSubAgentResult(e, opts))
		// 注销 progress handle（幂等）。
		if e.Handle != nil && opts.ParentLoop != nil {
			if reg := opts.ParentLoop.GetSubAgentProgressRegistry(); reg != nil {
				reg.Unregister(e.Task.GetId(), e.ExecErr)
			}
		}
		// 释放 jobCtx / timeline 容器。
		if e.Release != nil {
			e.Release()
		}
		if e.Timeline != nil {
			e.Timeline.Release()
		}
	}
	sortSubAgentResultsByOrder(results)
	return results
}

// BuildSubAgentResult 是阶段 3 的唯一结果构造函数，覆盖所有路径。它从 executed
// 中读取子 task / 子 loop / timeline 容器 / 执行错误，统一填充 SubAgentResult
// 的所有字段——不再有"按路径取字段"的问题。
func BuildSubAgentResult(executed *ExecutedSubAgent, opts SubAgentOptions) *SubAgentResult {
	if executed == nil {
		return nil
	}
	job := executed.Job
	subTask := executed.Task
	subLoop := executed.SubLoop
	execErr := executed.ExecErr
	duration := executed.Duration
	if duration == 0 {
		duration = time.Since(executed.StartedAt)
	}

	record := TimelineRecord{
		SubAgentID: subTaskIDOr(subTask, job),
		Order:      job.Order,
		LoopName:   job.LoopName,
		Goal:       job.Goal,
		DurationMs: duration.Milliseconds(),
	}
	status := "completed"
	if execErr != nil {
		status = "failed"
		record.Error = execErr.Error()
	}
	if subTask != nil && subTask.IsUserCancelled() {
		status = "cancelled"
		record.Error = ""
	}
	record.Status = status

	// 结果文本：优先 task.GetResult，fallback subLoop 的 directly_answer_payload。
	resultText := ""
	if subTask != nil {
		resultText = strings.TrimSpace(subTask.GetResult())
	}
	if resultText == "" && subLoop != nil {
		resultText = strings.TrimSpace(subLoop.Get("directly_answer_payload"))
	}
	record.Result = utils.ShrinkTextBlock(resultText, 4000)

	// 统一落盘 reference：所有路径都享受，不再只有 dispatch 路径。
	if resultText != "" && opts.resultWriter != nil {
		ref, err := opts.resultWriter(record.SubAgentID, resultText)
		if err != nil {
			record.Status = "failed"
			record.Error = fmt.Sprintf("save sub-agent result: %v", err)
		} else {
			record.ResultReference = ref
			record.Result = utils.ShrinkTextBlock(resultText, 800)
		}
	} else if resultText != "" && opts.ParentLoop != nil {
		ref, preview := SaveContentReference(opts.ParentLoop, "sub_react_agent_"+record.SubAgentID, resultText, 800)
		if ref != "" {
			record.ResultReference = ref
			record.Result = preview
		}
	}

	// ProcessStats + TracePreview。
	branchDiffBytes := 0
	if executed.Timeline != nil {
		preview, bytes := executed.Timeline.DiffPreview()
		record.TracePreview = preview
		branchDiffBytes = bytes
	}
	// Fork 句柄仅取一次，stats 与结果共用（Fork() 是 nil-safe getter）。
	timelineFork := executed.Timeline.Fork()
	record.ProcessStats = CollectProcessStats(subLoop, timelineFork, branchDiffBytes)

	feedback := fmt.Sprintf("[%d] %s (%s): %s", job.Order, job.Identifier, record.Status, utils.ShrinkString(record.Result, 240))
	if record.Error != "" {
		feedback = fmt.Sprintf("[%d] %s (%s): %s", job.Order, job.Identifier, record.Status, record.Error)
	}

	return &SubAgentResult{
		SubAgentJob: job,
		SubTaskID:   record.SubAgentID,
		SubTask:     subTask,
		SubLoop:     subLoop,
		Fork:        timelineFork,
		ExecErr:     execErr,
		Duration:    duration,
		Record:      record,
		Feedback:    feedback,
	}
}

func subTaskIDOr(subTask aicommon.AIStatefulTask, job SubAgentJob) string {
	if subTask != nil && subTask.GetId() != "" {
		return subTask.GetId()
	}
	return job.Identifier
}

// ─────────────────────────────────────────────────────────────────────
// 默认 GoalElaborator
// ─────────────────────────────────────────────────────────────────────

// defaultGoalElaborator 封装现有 elaborateGoal（prompt 模板 +
// InvokeQualityPriorityLiteForge）。它是 SubAgentOptions.GoalElaborator 为 nil
// 时的默认实现。
type defaultGoalElaborator struct{}

func (defaultGoalElaborator) Elaborate(ctx context.Context, prepared *PreparedSubAgent) (goal, resultContract string, err error) {
	if prepared == nil || prepared.Invoker == nil || prepared.Task == nil {
		return "", "", utils.Error("prepared sub-agent is not ready for elaboration")
	}
	// Use the child's frozen context, never the concurrently advancing parent loop.
	return elaborateGoal(ctx, prepared.Invoker, prepared.Task.GetId(), prepared.Job)
}

const (
	// DispatchSubReactJobsLoopKey 在 loop vars 中存储 JSON 编码的 dispatch 任务。
	DispatchSubReactJobsLoopKey = "dispatch_sub_react_jobs"
)

// ProcessStats 汇总已完成子 Agent 的运行期活动数据。
type ProcessStats struct {
	Iterations      int    `json:"iterations"`
	Actions         int    `json:"actions"`
	ToolCalls       int    `json:"tool_calls"`
	TimelineItems   int    `json:"timeline_items"`
	BranchDiffBytes int    `json:"branch_diff_bytes"`
	FinalAction     string `json:"final_action,omitempty"`
}

// TimelineRecord 是写回父 timeline 的结构化结果。
type TimelineRecord struct {
	SubAgentID      string       `json:"sub_agent_id"`
	Order           int          `json:"order"`
	LoopName        string       `json:"loop_name"`
	Goal            string       `json:"goal"`
	Status          string       `json:"status"`
	Error           string       `json:"error,omitempty"`
	DurationMs      int64        `json:"duration_ms"`
	Result          string       `json:"result,omitempty"`
	ResultReference string       `json:"result_reference,omitempty"`
	ProcessStats    ProcessStats `json:"process_stats"`
	TracePreview    string       `json:"trace_preview,omitempty"`
}

// --- goal 润色 ---

var goalElaborationPrompt = promptloader.MustLoad("inline/ai/aid/aireact/reactloops/subagent_pipeline/goalElaborationPrompt.txt")

func elaborateGoal(
	ctx context.Context,
	childInvoker aicommon.AITaskInvokeRuntime,
	subTaskId string,
	job SubAgentJob,
) (goal, resultContract string, err error) {
	if childInvoker == nil {
		return "", "", utils.Error("child invoker is nil")
	}
	templateData := map[string]any{
		"CurrentTime": time.Now().Format(time.RFC3339),
		"OSArch":      fmt.Sprintf("%s/%s", runtime.GOOS, runtime.GOARCH),
	}
	// The child owns the frozen branch; never consult a concurrently advancing parent.
	if cfg, ok := childInvoker.GetConfig().(*aicommon.Config); ok {
		templateData["WorkingDir"] = cfg.Workdir
		if timeline := cfg.GetTimeline(); timeline != nil {
			templateData["Timeline"] = timeline.Dump()
		}
	}
	templateData["SubTaskName"] = strings.TrimSpace(job.TaskName)
	templateData["SubTaskIdentifier"] = strings.TrimSpace(job.Identifier)
	templateData["BriefGoal"] = strings.TrimSpace(job.Goal)
	templateData["ResultContract"] = job.ResultContract
	templateData["TaskOnly"] = job.ContextMode == SubAgentContextTaskOnly

	prompt, err := utils.RenderTemplate(goalElaborationPrompt, templateData)
	if err != nil {
		return "", "", utils.Wrap(err, "render sub react goal elaboration prompt failed")
	}

	action, err := childInvoker.InvokeQualityPriorityLiteForge(
		ctx,
		"sub_react_agent_goal_elaboration",
		prompt,
		[]aitool.ToolOption{
			aitool.WithStringParam("goal",
				aitool.WithParam_Required(true),
				aitool.WithParam_Description("补全后的子任务目标，包含独立执行所需的事实和约束。"),
			),
			aitool.WithStringParam("result_contract",
				aitool.WithParam_Description("子任务的交付、证据、验收标准和输出格式；无特殊要求可省略。"),
			),
		},
		// The prepared child snapshot is already in prompt. Never add a second
		// timeline restored by LiteForge from the parent's persistent session.
		aicommon.WithLiteForgeDisableTimeline(),
		aicommon.WithGeneralConfigStreamableFieldEmitterCallback(
			[]string{"goal"},
			func(key string, r io.Reader, emitter *aicommon.Emitter) {
				r = utils.JSONStringReader(r)
				if emitter == nil {
					io.Copy(io.Discard, r)
					return
				}
				emitter.EmitTextPlainTextStreamEvent("sub_react_agent_goal", r, subTaskId)
			},
		),
	)
	if err != nil {
		return "", "", err
	}
	if action == nil {
		return "", "", utils.Error("sub react goal elaboration returned nil action")
	}
	goal = strings.TrimSpace(action.GetString("goal"))
	resultContract = strings.TrimSpace(action.GetString("result_contract"))
	if goal == "" {
		return "", "", utils.Error("sub react goal elaboration returned empty goal")
	}
	return goal, resultContract, nil
}

// --- 解析 ---

// ParseDispatchJobs 从 AI action 的 "dispatches" 参数中提取 dispatch 任务。
// 单次 dispatch 的任务数硬上限为 aicommon.AbsoluteMaxSubAgentConcurrency。
func ParseDispatchJobs(action *aicommon.Action) ([]SubAgentJob, error) {
	raw, exists := action.LookupCanonicalParam("dispatches")
	if !exists {
		return nil, utils.Error("dispatches is required and must be a non-empty array")
	}
	// Preserve the legacy JSON-string representation without coercing arrays
	// through the streaming field cache, which loses per-job field boundaries.
	if encoded, ok := raw.(string); ok {
		if err := json.Unmarshal([]byte(encoded), &raw); err != nil {
			return nil, utils.Wrap(err, "dispatches must be a valid array")
		}
	}
	params, err := aicommon.DecodeStrictObjectArray(raw)
	if err != nil {
		return nil, utils.Wrap(err, "invalid dispatches")
	}
	if len(params) == 0 {
		return nil, utils.Error("dispatches must contain at least one sub agent job")
	}
	return parseDispatchJobsFromArray(params)
}

func parseDispatchJobsFromArray(raw []aitool.InvokeParams) ([]SubAgentJob, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	jobs := make([]SubAgentJob, 0, len(raw))
	for _, item := range raw {
		if item == nil {
			continue
		}
		if rawMode, exists := item["context_mode"]; exists {
			if mode, ok := rawMode.(string); !ok || (mode != SubAgentContextFork && mode != SubAgentContextTaskOnly) {
				return nil, utils.Error("context_mode must be a string: fork or task_only")
			}
		}
		jobs = append(jobs, SubAgentJob{
			Identifier:     strings.TrimSpace(item.GetString("identifier")),
			Goal:           strings.TrimSpace(item.GetString("goal")),
			ResultContract: strings.TrimSpace(item.GetString("result_contract")),
			TaskName:       strings.TrimSpace(item.GetString("task_name")),
			LoopName:       strings.TrimSpace(item.GetString("loop_name")),
			ContextMode:    item.GetString("context_mode"),
		})
	}
	return NormalizeDispatchJobs(jobs)
}

// NormalizeDispatchJobs 校验并规范化 dispatch 任务。
// 单次最多 AbsoluteMaxSubAgentConcurrency 个；同时运行数量由 MaxSubAgents / ResolveSubAgentConcurrency 控制。
func NormalizeDispatchJobs(jobs []SubAgentJob) ([]SubAgentJob, error) {
	maxJobs := int(aicommon.AbsoluteMaxSubAgentConcurrency)
	if len(jobs) == 0 {
		return nil, utils.Error("dispatches must contain at least one sub agent job")
	}
	if len(jobs) > maxJobs {
		return nil, utils.Errorf("dispatches supports at most %d sub agents per call", maxJobs)
	}

	for i := range jobs {
		if jobs[i].ContextMode == "" {
			jobs[i].ContextMode = SubAgentContextFork
		}
		if jobs[i].ContextMode != SubAgentContextFork && jobs[i].ContextMode != SubAgentContextTaskOnly {
			return nil, utils.Errorf("dispatches[%d].context_mode must be fork or task_only", i)
		}
		jobs[i].Order = i + 1
		jobs[i].Goal = strings.TrimSpace(jobs[i].Goal)
		if jobs[i].Goal == "" {
			return nil, utils.Errorf("dispatches[%d].goal is required", i)
		}
		jobs[i].LoopName = strings.TrimSpace(jobs[i].LoopName)
		if jobs[i].LoopName == "" {
			jobs[i].LoopName = schema.AI_REACT_LOOP_NAME_DEFAULT
		}
		if _, ok := GetLoopFactory(jobs[i].LoopName); !ok {
			return nil, utils.Errorf("dispatches[%d].loop_name %q is not registered", i, jobs[i].LoopName)
		}
		jobs[i].Identifier = strings.TrimSpace(jobs[i].Identifier)
		if jobs[i].Identifier == "" {
			jobs[i].Identifier = fmt.Sprintf("sub_agent_%d", jobs[i].Order)
		}
		jobs[i].TaskName = strings.TrimSpace(jobs[i].TaskName)
	}
	return jobs, nil
}

// ResolveSubAgentConcurrency 计算同时运行的子 Agent 数。
// maxSubAgents 通常来自 loop.GetMaxSubAgents()（UI「子 Agent 数量」）。
func ResolveSubAgentConcurrency(maxSubAgents, jobCount int) int {
	concurrency := maxSubAgents
	if concurrency <= 0 {
		concurrency = int(aicommon.DefaultMaxSubAgentConcurrency)
	}
	if concurrency > int(aicommon.AbsoluteMaxSubAgentConcurrency) {
		concurrency = int(aicommon.AbsoluteMaxSubAgentConcurrency)
	}
	if jobCount < concurrency {
		concurrency = jobCount
	}
	if concurrency < 1 {
		concurrency = 1
	}
	return concurrency
}

// SortJobResults 按 Order 升序原地排序 job 结果。
func SortJobResults(results []*SubAgentResult) {
	sortSubAgentResultsByOrder(results)
}

// --- 统计 ---

// CollectProcessStats 从子 loop 中收集 iteration / action / tool-call 统计数据。
func CollectProcessStats(subLoop *ReActLoop, fork *aicommon.TimelineFork, branchDiffBytes int) ProcessStats {
	stats := ProcessStats{
		BranchDiffBytes: branchDiffBytes,
		TimelineItems:   CountBranchTimelineItems(fork),
	}
	if subLoop == nil {
		return stats
	}

	stats.Iterations = subLoop.GetCurrentIterationIndex()
	records := subLoop.GetAllExistedActionRecord()
	stats.Actions = len(records)
	stats.ToolCalls = countToolCallsFromActionRecords(records)
	if last := subLoop.GetLastAction(); last != nil {
		stats.FinalAction = last.ActionType
	}
	return stats
}

func countToolCallsFromActionRecords(records []*ActionRecord) int {
	count := 0
	for _, record := range records {
		if record == nil {
			continue
		}
		switch record.ActionType {
		case schema.AI_REACT_LOOP_ACTION_REQUIRE_TOOL,
			schema.AI_REACT_LOOP_ACTION_DIRECTLY_CALL_TOOL:
			if record.ToolCallCount > 0 {
				count += record.ToolCallCount
			} else {
				count++
			}
		}
	}
	return count
}

// CountBranchTimelineItems 统计 fork 分支中新增的 timeline 条目数。
func CountBranchTimelineItems(fork *aicommon.TimelineFork) int {
	if fork == nil || fork.Branch == nil {
		return 0
	}
	count := 0
	for _, id := range fork.Branch.GetTimelineItemIDs() {
		if id > fork.BaseMaxID {
			count++
		}
	}
	return count
}

// SummarizeForkDiff 返回 fork diff 的截断预览和字节计数。
func SummarizeForkDiff(fork *aicommon.TimelineFork) (preview string, bytes int) {
	if fork == nil {
		return "", 0
	}
	diff, err := fork.Diff()
	if err != nil {
		return "", 0
	}
	diff = strings.TrimSpace(diff)
	if diff == "" {
		return "", 0
	}
	return utils.ShrinkTextBlock(diff, 1200), len(diff)
}

func buildUserInput(goal, resultContract string) string {
	goal = strings.TrimSpace(goal)
	var sb strings.Builder
	sb.WriteString(goal)
	if contract := strings.TrimSpace(resultContract); contract != "" {
		sb.WriteString("\n\n## 交付与验收要求\n\n")
		sb.WriteString(contract)
	}
	return sb.String()
}

// sortSubAgentResultsByOrder 按 Order 升序原地排序结果。
func sortSubAgentResultsByOrder(results []*SubAgentResult) {
	sort.Slice(results, func(i, j int) bool {
		return results[i].Order < results[j].Order
	})
}

const (
	defaultSubAgentConcurrency = 5
	maxSubAgentConcurrency     = int(aicommon.AbsoluteMaxSubAgentConcurrency)
)

// SubAgentTimelineMode 决定子 Agent 的 timeline 容器方式。
//
//   - SubAgentTimelineFork：从父 timeline 克隆一份快照作为子 timeline 起点，
//     子 Agent 在分支上运行，绝不 MergeBack。适合需要继承父上下文快照的子任务。
//   - SubAgentTimelineClean：新建一个全新的空 timeline，不继承父的任何条目。
//     子 Agent 完全从零开始，必要上下文通过 job.UserInput 显式传递。
//     适合"给个查询目标就行"的搜索式子任务（如 fast_context）。
//
// 不存在"in-place rollback"模式：子 Agent 永远在自己的 timeline 容器中运行，
// 绝不写回父 timeline。父只通过 SubAgentResult.Record 看到结果。
type SubAgentTimelineMode int

const (
	// SubAgentTimelineFork 是默认模式：fork 父 timeline 快照，分支隔离。
	SubAgentTimelineFork SubAgentTimelineMode = iota
	// SubAgentTimelineClean 新建空 timeline，彻底隔离，不继承父条目。
	SubAgentTimelineClean
)

// SubAgentOptions 是下发一组子 Agent 的统一选项，替代原 dispatch / fork /
// nested 三条路径各自的隐式默认值。零值是安全的（走默认）。
type SubAgentOptions struct {
	childConfigOptions []aicommon.ConfigOption
	parentEmitter      *aicommon.Emitter
	// Background workers use frozen scope and callbacks, never mutable parent loop state.
	runtimeContext context.Context
	taskReady      func(aicommon.AIStatefulTask)
	observeEvent   func(*schema.AiOutputEvent)
	resultWriter   func(id, content string) (string, error)
	notifyEvidence func(evidenceID string) error
	// TimelineMode 决定子 Agent 的 timeline 容器。默认 SubAgentTimelineFork。
	TimelineMode SubAgentTimelineMode

	// LoopBuilder 构建子 loop。nil 表示按 job.LoopName 走 CreateLoopByName。
	// 调用方可注入自定义实现（如 phase2 的 buildSingleCategoryScanLoop）。
	LoopBuilder LoopBuilder

	// ElaborateGoals 为 true 时，executeSubAgent 内部在构建 loop 之前先润色
	// goal。润色是单 job 内的可选前置步骤，与子 loop 共享同一 worker 槽位与
	// 同一并发度，不单独成批。默认 false。
	ElaborateGoals bool
	// GoalElaborator 注入自定义润色器。nil + ElaborateGoals=true 用默认实现
	// （defaultGoalElaborator，封装现有 elaborateGoal）。
	GoalElaborator GoalElaborator

	// ExecuteConcurrency 单 worker 内 [可选润色 → 子 loop 执行] 的并发度。
	// <=0 默认 5，上限为配置的绝对上限。润色与子 loop 共享此并发度。
	ExecuteConcurrency int

	// ConfigureLoop 在 loop 创建后、执行前配置 loop（设置 loop 变量等）。
	// 替代现有 configure func(*ReActLoop) 参数。
	ConfigureLoop func(*ReActLoop)

	// ExtraLoopOpts 追加到 loop 创建选项（如 tool pool 限制）。
	ExtraLoopOpts []ReActLoopOption

	// InheritEmitter 控制子 Agent 的 emitter 是否直接继承父任务的 emitter。
	//
	// 为 true 时：子 Agent 直接复用父任务的 emitter，共用父任务的
	// TaskId/TaskUUID，不打子任务 ID、不发 react_task_created 卡片。前端表现
	// 为父任务自身的流，用户不会看到额外的子任务卡片——适用于希望"子 Agent
	// 对用户不可见"的场景（如 fast_context：它只是父任务内部的一个搜索步骤，
	// 不应让用户以为是两个任务在跑）。
	//
	// 为 false 时（默认）：子 Agent 的事件经转发 emitter（BuildForwardingEmitterForTask）
	// 打上子 TaskId/TaskUUID，前端会显示子 Agent 卡片（react_task_created），
	// 用户看到的是一个独立子任务在运行——适用于需要 UI 区分父子任务的场景
	// （如 dispatch）。
	InheritEmitter bool

	// ParentLoop 是父 loop，用于挂载 ProgressRegistry 使 stall heartbeat /
	// verification watchdog 能观察子 Agent 活动。可为 nil（跳过注册，但会
	// 丧失 stall heartbeat 旁路保护）。
	ParentLoop *ReActLoop
}

// LoopBuilder 构建子 Agent 的 ReActLoop。默认实现按 job.LoopName 查注册表
// （CreateLoopByName）；调用方可注入自定义实现（如 phase2 的
// buildSingleCategoryScanLoop）。
type LoopBuilder interface {
	Build(prepared *PreparedSubAgent) (*ReActLoop, error)
}

// GoalElaborator 把一个 SubAgentJob 的 brief intent 润色成完整 goal +
// result_contract。它是 executeSubAgent 内部的可选前置步骤，由
// SubAgentOptions.ElaborateGoals 开启。
//
// 润色在 worker 内、子 loop 执行之前被调用（串行），不在单独的集中批次中
// 执行。因此润色与子 loop 共享 ExecuteConcurrency，无需独立并发度参数；润色
// 失败只回退该 job 的 goal，不影响其他 job。
type GoalElaborator interface {
	Elaborate(ctx context.Context, prepared *PreparedSubAgent) (goal, resultContract string, err error)
}

// DefaultSubAgentLoopOptions 返回子 Agent 强制应用的 loop 选项：记录 sub agent
// 深度、关闭 plan / forge / dispatch、隐藏 loading 状态尾、过滤掉 dispatch
// action。
func DefaultSubAgentLoopOptions() []ReActLoopOption {
	return []ReActLoopOption{
		WithVar(SubAgentDepthLoopVar, 1),
		WithNoEndLoadingStatus(true),
		WithAllowPlanAndExec(false),
		WithAllowAIForge(false),
		WithActionFilter(func(action *LoopAction) bool {
			return action.ActionType != "manage_workspace" && action.ActionType != schema.AI_REACT_LOOP_ACTION_DISPATCH_SUB_REACT_AGENTS && !IsSubAgentControlAction(action.ActionType)
		}),
	}
}

// normalizeSubAgentConcurrency 将并发数归一化到合法范围。原
func normalizeSubAgentConcurrency(concurrency, jobCount int) int {
	if concurrency <= 0 {
		concurrency = defaultSubAgentConcurrency
		if jobCount < concurrency {
			concurrency = jobCount
		}
	}
	if concurrency > maxSubAgentConcurrency {
		concurrency = maxSubAgentConcurrency
	}
	if concurrency > jobCount {
		concurrency = jobCount
	}
	return concurrency
}

// ─────────────────────────────────────────────────────────────────────
// 兼容别名（迁移期间临时保留，旧入口删除后一并移除）
// ─────────────────────────────────────────────────────────────────────

// ensureSubAgentProgressRegistry 返回父 loop 已有的 ProgressRegistry，若未设置
// 则创建并安装一个。使 stall heartbeat / verification watchdog 能观察子 Agent 活动。
func ensureSubAgentProgressRegistry(parentLoop *ReActLoop) *ProgressRegistry {
	if parentLoop == nil {
		return nil
	}
	parentLoop.subAgentMutex.Lock()
	defer parentLoop.subAgentMutex.Unlock()
	if parentLoop.subAgentProgressRegistry == nil {
		parentLoop.subAgentProgressRegistry = NewProgressRegistry()
	}
	return parentLoop.subAgentProgressRegistry
}

const (
	SubAgentContextFork     = "fork"
	SubAgentContextTaskOnly = "task_only"
)

// SubAgentJob 是子 Agent 运行的统一描述符。它涵盖了原先 DispatchJob /
// ForkJob / NestedJob 三种类型所携带的全部字段；不同的行为差异（fork 与
// in-place、AI 润色 goal 与原始 goal、loop-factory 与 loop-name）由调用方 /
// runner 选择，而非由类型区分。
type SubAgentJob struct {
	// ContextMode overrides timeline and conversation inheritance per job.
	// Empty preserves legacy internal TimelineMode behavior; model dispatch defaults to fork.
	ContextMode string `json:"context_mode,omitempty"`
	// Order 是 1 起的序号，用于结果排序 / 展示。
	Order int `json:"order"`
	// Identifier 是子 Agent 的稳定标签（如 "scan_host_a"）。
	Identifier string `json:"identifier"`
	// Goal 是简要意图；当 UserInput 为空时作为子任务的输入，或在 dispatch
	// 路径中传给 goal 润色步骤。
	Goal string `json:"goal"`
	// TaskName 是展示在 timeline / UI 中的人类可读任务名。
	TaskName string `json:"task_name"`
	// UserInput 非空时覆盖 Goal，作为子任务的用户输入。
	UserInput string `json:"user_input,omitempty"`
	// ResultContract 是可选的验收标准 / 输出格式提示，在 fork / dispatch 路径
	// 中追加到用户输入后面。
	ResultContract string `json:"result_contract,omitempty"`
	// LoopName 是已注册的 ReAct loop factory 名称。为空时在 dispatch / nested
	// 路径中默认取 schema.AI_REACT_LOOP_NAME_DEFAULT。
	LoopName string `json:"loop_name"`
	// Timeout 是该子 Agent 的 wall-clock 预算。>0 时用 context.WithTimeout
	// 包裹 jobCtx；超时后 cancel，释放并发槽。0 表示不限时（仅受父 context 约束）。
	Timeout time.Duration `json:"timeout,omitempty"`
}

// SubAgentResult 是子 Agent 运行的统一结果。它内嵌 SubAgentJob，使身份字段
// （Order / Identifier / ...）自动提升，且非泛型的 runJobsConcurrently 可以
// 把同一个切片既当作 job 载体又当作结果。结果字段的并集（SubLoop / SubTask /
// Record / Feedback / ...）覆盖了原先所有结果类型；未使用的字段保持零值即可。
type SubAgentResult struct {
	SubAgentJob

	// SubTaskID 是子 Agent 任务 ID（fork 路径设置）。
	SubTaskID string
	// SubTask 是子 Agent 的 stateful task（fork / nested-in-place 路径）。
	SubTask aicommon.AIStatefulTask
	// SubLoop 是执行完成的 ReActLoop；成功时必定设置，创建失败时可能为 nil。
	SubLoop *ReActLoop
	// Fork 是 timeline fork 句柄（仅 fork 路径）。
	Fork *aicommon.TimelineFork
	// ExecErr 是执行错误，成功时为 nil。
	ExecErr error
	// Duration 是运行时长。
	Duration time.Duration
	// Record 是结构化 timeline 记录（dispatch 路径）。
	Record TimelineRecord
	// Feedback 是简短的人类可读摘要（dispatch 路径）。
	Feedback string
}

// ForkInvokerCallback 在 fork 出的子 invoker 上执行任意逻辑，但不启动 ReAct
// loop。timeline 噪音留在分支上；父 timeline 不会被截断。
type ForkInvokerCallback func(childInvoker aicommon.AIInvokeRuntime, childTask aicommon.AIStatefulTask) error

// BuildForkTaskID 根据父任务和 job identifier 构建稳定的子 Agent 任务 ID。
func BuildForkTaskID(parentTask aicommon.AIStatefulTask, job SubAgentJob) string {
	parentID := "sub-agent"
	if parentTask != nil && parentTask.GetId() != "" {
		parentID = parentTask.GetId()
	}
	segment := SanitizeIDSegment(job.Identifier)
	if segment == "" {
		segment = fmt.Sprintf("job-%d", job.Order)
	}
	return fmt.Sprintf("%s-sub-%s-%s", parentID, segment, utils.RandStringBytes(12))
}

// SanitizeIDSegment 将 job identifier 规范化，使其可用于任务 ID。
func SanitizeIDSegment(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else if r == ' ' || r == '/' {
			b.WriteRune('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 24 {
		out = out[:24]
	}
	return out
}
