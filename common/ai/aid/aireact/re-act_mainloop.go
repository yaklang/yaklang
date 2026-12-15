package aireact

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/yaklang/yaklang/common/ai/aid/aimem"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"

	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aireact/reactloops"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
)

func (r *ReAct) persistTaskUserInput(task aicommon.AIStatefulTask) {
	if task == nil {
		return
	}
	// Approval/recovery queue entries are internal execution commands. Their
	// display labels must not become another user instruction in the timeline.
	if task.GetTaskKind() == aicommon.AITaskKind_Recovery {
		return
	}
	userInput := task.GetUserInput()
	if strings.TrimSpace(userInput) == "" {
		return
	}

	quotedHistory, err := r.config.AppendUserInputHistory(userInput, task.GetCreatedAt())
	if err != nil {
		log.Warnf("ReAct: failed to build user input history payload: %v", err)
		return
	}

	if r.config.PersistentSessionId != "" && r.config.GetDB() != nil {
		if err := yakit.UpdateAIAgentRuntimeUserInput(
			r.config.GetDB(), r.config.GetRuntimeId(), quotedHistory); err != nil {
			log.Warnf("ReAct: failed to persist user input to DB: %v", err)
		}
	}
}

const (
	sessionTitleGeneratedKey = "session_title_generated"
	sessionTitleDisableKey   = "disable_session_title_generation"
)

// updateRuntimeTasks 更新 runtime tasks
func (r *ReAct) updateRuntimeTasks() {
	r.UpdateRuntimeTaskMutex.Lock()
	newRuntimeTasks := make([]aicommon.AIStatefulTask, 0)

	for _, task := range r.RuntimeTasks {
		if task.IsFinished() {
			continue
		}
		newRuntimeTasks = append(newRuntimeTasks, task)
	}
	becameIdle := len(r.RuntimeTasks) > 0 && len(newRuntimeTasks) == 0
	r.RuntimeTasks = newRuntimeTasks
	r.UpdateRuntimeTaskMutex.Unlock()

	// Only notify when cleanup drains the runtime list, not on every idle poll.
	if becameIdle && r.Emitter != nil {
		_, _ = r.EmitStatusI18n(
			reactloops.ReActLoadingStatusKey,
			"本轮任务已结束，等待新指令",
			"Task ended. Ready for your next instruction.",
			aicommon.WithStatusState(aicommon.StatusStateWaiting),
		)
	}
}

// getProcessingRuntimeTask returns the queue-owned root task. ReAct sub-loops
// temporarily publish their own task through SetCurrentTask, so GetCurrentTask
// may point at an intent or other nested task while a user presses Stop. The
// runtime task list is the stable owner of the queued root task. It also holds
// sub-agent tasks, which must be ignored because cancelling a child does not
// cancel the queue-owned root context.
func (r *ReAct) getProcessingRuntimeTask() aicommon.AIStatefulTask {
	r.UpdateRuntimeTaskMutex.Lock()
	defer r.UpdateRuntimeTaskMutex.Unlock()

	for index := len(r.RuntimeTasks) - 1; index >= 0; index-- {
		task := r.RuntimeTasks[index]
		if task != nil && !task.IsSubAgent() && task.GetStatus() == aicommon.AITaskState_Processing {
			return task
		}
	}
	return nil
}

// processReActFromQueue 处理队列中的下一个任务
func (r *ReAct) processReActFromQueue() {
	if r.taskQueue.IsEmpty() {
		return
	}

	// 如果正在处理任务，直接返回
	if r.IsProcessingReAct() {
		return
	}

	// 从队列获取下一个任务
	log.Infof("start to get first task from queue for ReAct instance: %s", r.config.Id)
	finishHandoff := r.beginTaskQueueHandoff()
	defer finishHandoff()
	nextTask := r.taskQueue.GetFirst()
	if nextTask == nil {
		finishHandoff()
		return
	}

	r.AddRuntimeTask(nextTask)
	r.setCurrentTask(nextTask)
	r.persistTaskUserInput(nextTask)
	nextTask.SetStatus(aicommon.AITaskState_Processing)
	finishHandoff()
	if r.config.DebugEvent {
		log.Infof("Processing task from queue: %s", nextTask.GetId())
	}
	// 异步处理任务
	r.processReActTask(nextTask)
}

// processReActTask 处理单个 Task
func (r *ReAct) processReActTask(task aicommon.AIStatefulTask) {
	defer r.collectTerminalTrajectory(task)
	releaseCompletion := r.beginUserTaskMemory(task)
	defer r.memoryContinuations.Delete(task.GetId())
	defer releaseCompletion()
	// Recovery tasks have a different execution path: they skip the ReAct loop
	// and directly invoke plan-and-execute with the recovery parameters.
	if task.GetTaskKind() == aicommon.AITaskKind_Recovery {
		r.beginGoalTimeForTask(task, false)
		defer r.config.EndGoalTimeForTask(task)
		r.processRecoveryTask(task)
		return
	}
	restoreExecutionPolicy := r.applyTaskExecutionPolicy(task)
	defer restoreExecutionPolicy()

	// A new top-level task owns its own goal time window: create it from
	// GoalDurationSeconds so a previous task's deadline never leaks into this
	// one. Sub-agents stay outside goal mode and never create a window.
	r.beginGoalTimeForTask(task, true)
	defer r.config.EndGoalTimeForTask(task)

	skipStatusFallback := utils.NewAtomicBool()
	defer func() {
		r.SaveTimeline()
		r.setCurrentTask(nil) // 处理完成后清除当前任务
		if err := recover(); err != nil {
			log.Errorf("ReAct task processing panic: %v", err)
			utils.PrintCurrentGoroutineRuntimeStack()
			task.SetStatus(aicommon.AITaskState_Aborted)
			r.AddToTimeline("error", fmt.Sprintf("Task processing panic: %v", err))
		} else {
			if r.config.DebugEvent {
				log.Infof("Finished processing task: %s", task.GetId())
			}
			if !skipStatusFallback.IsSet() {
				task.SetStatus(aicommon.AITaskState_Completed)
			}
		}
	}()

	// 任务状态应该已经在调用前被设置为处理中，这里不需要重复设置

	// 从任务中提取用户输入
	userInput := task.GetUserInput()

	log.Info("start to handle ensure work directory and session title for ReAct task")
	r.ensureWorkDirectory(userInput) // must be first: creates artifact dir + session title
	r.ensureSessionTitle(userInput)  // will skip if already done by ensureWorkDirectory

	r.currentIteration = 0
	skipStatus, err := r.executeMainLoop(task)
	if err != nil {
		if task.IsUserCancelled() {
			log.Infof("Task cancelled by user: %s", task.GetId())
			task.SetStatus(aicommon.AITaskState_Skipped)
			r.AddToTimeline("cancelled", "Task cancelled by user")
			return
		}
		log.Errorf("Task execution failed: %v", err)
		task.SetStatus(aicommon.AITaskState_Aborted)
		r.AddToTimeline("error", fmt.Sprintf("Task execution failed: %v", err))
		return
	}
	if !skipStatus {
		task.SetStatus(aicommon.AITaskState_Completed)
	}
	skipStatusFallback.SetTo(skipStatus)
	if !skipStatus {
		r.completeUserTaskMemory(task)
	}
}

// beginGoalTimeForTask registers the task-owned goal time window. The deadline
// lives on the task; Config only routes commands and exposes the main task to
// snapshots. Sub-agents never own a window.
func (r *ReAct) beginGoalTimeForTask(task aicommon.AIStatefulTask, main bool) {
	if r == nil || r.config == nil || task == nil {
		return
	}
	if task.IsSubAgent() {
		return
	}
	if r.config.BeginGoalTimeForTask(task, main) && r.config.DebugEvent {
		deadline := time.Time{}
		if carrier, ok := task.(aicommon.GoalTimeWindowCarrier); ok {
			if window := carrier.GetGoalTimeWindow(); window != nil {
				deadline = window.Deadline()
			}
		}
		log.Infof("goal time window started for task %s (main=%v): duration=%ds deadline=%v",
			task.GetId(), main, r.config.GetGoalDurationSeconds(), deadline)
	}
}

// applyTaskExecutionPolicy keeps unattended policy scoped to the scheduled
// task even when it is delivered into an already-open interactive ReAct
// session. The original chat settings are restored before its next turn.
func (r *ReAct) applyTaskExecutionPolicy(task aicommon.AIStatefulTask) func() {
	if r == nil || r.config == nil || task == nil || task.GetInputSource() != aicommon.USER_INPUT_SOURCE_SCHEDULE {
		return func() {}
	}
	previousAgreePolicy := r.config.AgreePolicy
	previousAllowRequire := r.config.AllowRequireForUserInteract
	previousAllowPlanInteract := r.config.AllowPlanUserInteract
	r.config.AgreePolicy = aicommon.AgreePolicyYOLO
	r.config.AllowRequireForUserInteract = false
	r.config.AllowPlanUserInteract = false
	return func() {
		r.config.AgreePolicy = previousAgreePolicy
		r.config.AllowRequireForUserInteract = previousAllowRequire
		r.config.AllowPlanUserInteract = previousAllowPlanInteract
	}
}

func (r *ReAct) executeMainLoop(task aicommon.AIStatefulTask) (bool, error) {
	parsedQuery, focus, loopOptions := r.selectLoopForTask(task)
	if task.GetInputSource() == aicommon.USER_INPUT_SOURCE_SCHEDULE {
		parsedQuery = fmt.Sprintf(`<scheduled_task_context>
This turn was triggered unattended by scheduled task %q (uuid=%s, scheduled_at=%s, trigger=%s).
Execute the durable task now. Do not ask the user for approval or clarification; make the safest reasonable unattended decision within existing permissions.
</scheduled_task_context>

%s`, task.GetScheduleName(), task.GetScheduleUUID(), task.GetScheduledAt(), task.GetScheduleTrigger(), parsedQuery)
	}
	task.SetUserInput(parsedQuery)
	return r.ExecuteLoopTask(focus, task, loopOptions...)
}

// processRecoveryTask handles a recovery task that was enqueued from a sync
// event handler (recovery_plan_and_exec or execute_detached_plan).  Unlike
// normal tasks, it does not enter the ReAct loop; instead it directly calls
// invokePlanAndExecute with the recovery-specific parameters stored in the
// task's RecoveryData.
func (r *ReAct) processRecoveryTask(task aicommon.AIStatefulTask) {
	defer func() {
		r.SaveTimeline()
		r.setCurrentTask(nil)
		if err := recover(); err != nil {
			log.Errorf("recovery task panic: %v", err)
			utils.PrintCurrentGoroutineRuntimeStack()
			task.SetStatus(aicommon.AITaskState_Aborted)
			r.AddToTimeline("error", fmt.Sprintf("recovery task panic: %v", err))
		}
	}()
	data := task.GetRecoveryData()
	if data == nil {
		log.Errorf("recovery task %s has no recovery data", task.GetId())
		task.SetStatus(aicommon.AITaskState_Aborted)
		r.AddToTimeline("error", "recovery task has no recovery data")
		return
	}

	log.Infof("start to execute recovery task: %s (coordinator=%s)", task.GetId(), data.CoordinatorID)

	err := r.executeRecovery(task, data)
	if err != nil {
		log.Errorf("recovery task execution failed: %v", err)
		task.SetStatus(aicommon.AITaskState_Aborted)
		r.AddToTimeline("error", fmt.Sprintf("recovery task execution failed: %v", err))
		return
	}
	task.SetStatus(aicommon.AITaskState_Completed)
	r.AddToTimeline("success", "recovery task execution succeeded")
	r.AddToTimeline("plan_executeion", fmt.Sprintf("plan recovery: %v is finished", utils.ShrinkString(data.CoordinatorID, 128)))
	r.emitArtifactsSummaryToTimeline()
	r.completeUserTaskMemory(task)
}

func (r *ReAct) selectLoopForTask(task aicommon.AIStatefulTask) (string, string, []reactloops.ReActLoopOption) {
	defaultFocus := r.config.Focus
	userQuery := task.GetUserInput()
	parsedQuery, focus, loopOptions := r.parseLoopDirectives(userQuery, defaultFocus) // 遗留的输入指令解析
	if task.GetFocusMode() != "" {
		focus = task.GetFocusMode() // 任务级别的 focus 模式覆盖
	}
	if focus == "" {
		focus = schema.AI_REACT_LOOP_NAME_DEFAULT
	}

	return parsedQuery, focus, loopOptions
}

func (r *ReAct) parseLoopDirectives(userQuery string, defaultFocus string) (string, string, []reactloops.ReActLoopOption) {
	query := userQuery
	focus := defaultFocus
	var loopOptions []reactloops.ReActLoopOption

	const loopConfigPrefix = "@__LOOP_CONFIG__"
	if token, updatedQuery, ok := extractDirectiveToken(query, loopConfigPrefix); ok {
		query = updatedQuery
		if hasLoopConfigFlag(token, "enable_debug") {
			loopOptions = append(loopOptions, reactloops.WithVar("debug_mode", true))
		}
	}

	const focusPrefix = "@__FOCUS__"
	if token, updatedQuery, ok := extractDirectiveToken(query, focusPrefix); ok {
		query = updatedQuery
		if token != "" && focus == "" {
			focus = token
		}
	}

	return strings.TrimSpace(query), focus, loopOptions
}

func extractDirectiveToken(query string, prefix string) (string, string, bool) {
	idx := strings.Index(query, prefix)
	if idx == -1 {
		// Rich-text clients can escape underscores when serializing Markdown.
		// Normalize only the directive marker, preserving all user content.
		prefix = strings.ReplaceAll(prefix, "_", `\_`)
		idx = strings.Index(query, prefix)
	}
	if idx == -1 {
		return "", query, false
	}
	remaining := query[idx+len(prefix):]
	if remaining == "" {
		return "", strings.TrimSpace(query[:idx]), true
	}
	spaceIdx := strings.IndexFunc(remaining, unicode.IsSpace)
	if spaceIdx == -1 {
		return remaining, strings.TrimSpace(query[:idx]), true
	}
	return remaining[:spaceIdx], strings.TrimSpace(query[:idx] + strings.TrimLeftFunc(remaining[spaceIdx:], unicode.IsSpace)), true
}

func hasLoopConfigFlag(token string, flag string) bool {
	parts := strings.FieldsFunc(token, func(r rune) bool {
		return r == ',' || r == ';' || r == '|'
	})
	for _, part := range parts {
		if part == flag {
			return true
		}
	}
	return false
}

func (r *ReAct) ExecuteLoopTaskIF(taskTypeName string, task aicommon.AIStatefulTask, options ...any) (bool, error) {
	loopOptions := []reactloops.ReActLoopOption{
		reactloops.WithNoEndLoadingStatus(true),
	}
	for _, option := range options {
		opt, ok := option.(reactloops.ReActLoopOption)
		if ok {
			loopOptions = append(loopOptions, opt)
		}
	}
	return r.ExecuteLoopTask(taskTypeName, task, loopOptions...)
}

func (r *ReAct) ExecuteLoopTask(taskTypeName string, task aicommon.AIStatefulTask, options ...reactloops.ReActLoopOption) (bool, error) {
	// Cached frontend focus names are upgraded at the outer boundary. They
	// must never instantiate the retired legacy planner.
	if taskTypeName == "plan" || taskTypeName == "coordinator_legacy" {
		taskTypeName = "coordinator"
	}
	if taskTypeName == "coordinator" {
		return false, r.invokeCoordinatorChannel(taskTypeName, make(chan struct{}), task.GetContext(), withCoordinatorInputTask(task))
	}
	defaultOptions := reactloops.BasicAICommonConfigOption(r.config)
	defaultOptions = append(defaultOptions,
		reactloops.WithOnAsyncTaskTrigger(func(i *reactloops.LoopAction, task aicommon.AIStatefulTask) {
			// Async handoffs are independently patchable: register them as
			// secondary windows without touching the main task's deadline.
			r.beginGoalTimeForTask(task, false)
			r.SetCurrentPlanExecutionTask(task)
		}),
		reactloops.WithOnAsyncTaskFinished(func(task aicommon.AIStatefulTask) {
			r.config.EndGoalTimeForTaskIfSecondary(task)
			r.SetCurrentPlanExecutionTask(nil)
		}),
		reactloops.WithOnPostIteraction(func(loop *reactloops.ReActLoop, iteration int, task aicommon.AIStatefulTask, isDone bool, reason any, operator *reactloops.OnPostIterationOperator) {
			// Defer the emit decision to after ALL callbacks have completed.
			// This ensures that IgnoreError() calls from loop-specific callbacks
			// (e.g. loop_intent, loop_knowledge_enhance) are respected regardless
			// of callback registration order. Without deferral, this callback might
			// check ShouldIgnoreError() before a later callback has called IgnoreError().
			operator.DeferAfterCallbacks(func() {
				if task.IsUserCancelled() {
					// Cancellation has its own acknowledgement and skipped status.
					// Yakit also cancels planning before detached approval; emitting
					// fail here paints that normal handoff as an execution failure.
					return
				}
				// 收尾表态统一交给纯决策函数 ClassifyLoopFinishEmission (便于单测):
				//   - IgnoreError -> 静默 (隐藏/内部 loop 自管收尾, 不污染 UI);
				//   - 迭代上限软中断 -> "自然结束"(success), 与具体 loop / 专注模式无关.
				//     迭代上限不是错误 (只是本轮步数用尽), 所以即便 reason 里带着
				//     maxIterErr 也按成功上报, 与硬中断报错形成对比. 退出原因 / 未完成
				//     TODO / 下一步建议由各 loop 已有的 finalize 收尾总结承载 —— 框架已把
				//     这些上下文落在 timeline 与 interrupt store 里 (见 applyMaxIterationSoftInterrupt),
				//     finalize 总结会读取并因地制宜地 AI 生成, 框架层不再额外发一次 AI 请求;
				//   - 已结束且带错误 -> 硬失败 fail (携带错误信息, 与软中断形成对比);
				//   - 其余 -> 成功.
				// 关键词: max iteration 软中断 自然结束, 框架统一收尾, 不额外发 AI 请求
				maxIterInterrupt := loop != nil && loop.IsMaxIterationInterrupted()
				switch reactloops.ClassifyLoopFinishEmission(isDone, reason, operator.ShouldIgnoreError(), maxIterInterrupt) {
				case reactloops.LoopFinishSilent:
					return
				case reactloops.LoopFinishFail:
					r.Emitter.EmitReActFail(fmt.Sprintf("ReAct task execution failed: %v", utils.InterfaceToString(reason)))
				default:
					r.Emitter.EmitReActSuccess("ReAct task execution success")
				}
			})

		}),
		reactloops.WithAllowAIForge(r.config.EnablePlanAndExec),
		reactloops.WithAllowPlanAndExec(r.config.EnablePlanAndExec),
	)

	defaultOptions = append(defaultOptions, options...)

	mainloop, err := reactloops.CreateLoopByName(
		taskTypeName, r,
		defaultOptions...,
	)
	if err != nil {
		return false, utils.Errorf("failed to create main loop runtime instance: %v", err)
	}

	if r.GetCurrentPlanExecutionTask() != nil {
		// have async plan execution task running, disable plan and exec in main loop
		mainloop.RemoveAction(schema.AI_REACT_LOOP_ACTION_REQUEST_PLAN)
		mainloop.RemoveAction(schema.AI_REACT_LOOP_ACTION_REQUEST_PLAN_EXECUTION)
		mainloop.RemoveAction(schema.AI_REACT_LOOP_ACTION_REQUIRE_AI_BLUEPRINT)
	}
	aicommon.BeginSessionSnapshotExecutionForTask(r.config, task, time.Now())
	err = mainloop.ExecuteWithExistedTask(task)
	snapshotStatus := aicommon.SessionSnapshotStatusFromTask(task)
	if snapshotStatus == "processing" {
		if err != nil {
			snapshotStatus = "aborted"
		} else if !task.IsAsyncMode() {
			snapshotStatus = "completed"
		}
	}
	r.config.FinalizeSessionSnapshotExecution(snapshotStatus, time.Now())
	reactloops.EmitSessionSnapshot(r.config, mainloop, task)
	if err != nil {
		return false, err
	}
	return task.IsAsyncMode(), nil
}

func init() {
	aicommon.RegisterDefaultAIRuntimeInvoker(BuildReActInvoker)
}

const (
	workDirCreatedKey = "work_dir_created"
)

// sanitizeFolderName cleans a string for use as a filesystem folder name.
// Keeps ASCII letters, digits, underscores, hyphens. Replaces everything else with underscore.
// Converts to lowercase. Truncates to maxLen characters.
func sanitizeFolderName(name string, maxLen int) string {
	var result []rune
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			result = append(result, r)
		} else if r == ' ' || r == '/' || r == '\\' {
			result = append(result, '_')
		} else if unicode.Is(unicode.Han, r) {
			// keep Chinese characters for readability
			result = append(result, r)
		}
		// skip other characters
	}
	s := string(result)
	// collapse multiple underscores
	for strings.Contains(s, "__") {
		s = strings.ReplaceAll(s, "__", "_")
	}
	s = strings.Trim(s, "_")
	if len(s) > maxLen {
		s = s[:maxLen]
	}
	if s == "" {
		return "session"
	}
	return s
}

// ensureWorkDirectory lazily creates the artifact working directory with a semantic name.
// This is called at the start of processReActTask, after user input is available.
// Synchronous enrichment may use LiteForge for the folder name and session title.
// Otherwise create a stable generic directory immediately; ensureSessionTitle
// generates the display title asynchronously without delaying the first answer.
func (r *ReAct) ensureWorkDirectory(userInput string) {
	cfg := r.config
	if cfg == nil {
		return
	}

	if cfg.IsWorkDirReady() {
		// WorkDir was restored from persistent session or set by parent config.
		// Still need to: update the new runtime's DB record with the restored WorkDir,
		// and initialize the artifacts filesystem for this ReAct instance.
		dirPath := cfg.GetOrCreateWorkDir()
		r.artifacts = filesys.NewRelLocalFs(dirPath)
		yakit.UpdateAIAgentRuntimeWorkDir(cfg.GetDB(), cfg.GetRuntimeId(), dirPath, "")
		return
	}

	if cfg.GetConfigBool(workDirCreatedKey) {
		return
	}
	cfg.SetConfig(workDirCreatedKey, true)

	trimmedInput := strings.TrimSpace(userInput)

	dateStr := time.Now().Format("2006-01-02")

	var folderName string
	var sessionTitle string

	shouldTrySessionTitle := true
	if r.config.PersistentSessionId != "" && cfg.GetDB() != nil {
		initialized, err := yakit.IsAISessionTitleInitialized(cfg.GetDB(), r.config.PersistentSessionId)
		if err == nil && initialized {
			shouldTrySessionTitle = false
		}
	}

	// Naming is optional enrichment too. The default first-response path must
	// not spend a provider round trip here before it can enter the main loop.
	if cfg.GetConfigBool("AllowSyncInitContext") && trimmedInput != "" && !cfg.GetConfigBool(sessionTitleDisableKey) && cfg.GetOriginalAICallback() != nil {
		func() {
			defer func() {
				if err := recover(); err != nil {
					log.Warnf("generate semantic folder name panic: %v", err)
				}
			}()

			// use a timeout context to avoid blocking the main flow
			liteForgeCtx, cancel := context.WithTimeout(cfg.GetContext(), 10*time.Second)
			defer cancel()

			toolOptions := []aitool.ToolOption{
				aitool.WithStringParam("folder_name", aitool.WithParam_Description("Short filesystem-safe folder name in snake_case English, describing the task purpose, e.g. sql_injection_scan, http_flow_analysis"), aitool.WithParam_MaxLength(30), aitool.WithParam_Required(true)),
			}
			if shouldTrySessionTitle {
				toolOptions = append(toolOptions, aitool.WithStringParam("session_title", aitool.WithParam_Description("Concise session title for display"), aitool.WithParam_MaxLength(50), aitool.WithParam_Required(true)))
			}
			cfg.ScheduleAuxiliaryTask(liteForgeCtx,
				aicommon.CallerLabelSessionInitGenerator,
				func() string {
					prompt, err := r.promptManager.GenerateRequireConversationTitlePrompt(r.DumpTimeline(), trimmedInput)
					if err != nil {
						log.Warnf("generate semantic folder name prompt failed: %v", err)
						return ""
					}
					return prompt
				},
				func(action *aicommon.Action) {
					if fn := strings.TrimSpace(action.GetString("folder_name")); fn != "" {
						folderName = sanitizeFolderName(fn, 30)
					}
					if shouldTrySessionTitle {
						if st := strings.TrimSpace(action.GetString("session_title")); st != "" {
							sessionTitle = st
						}
					}
				},
				aicommon.WithAuxiliaryOnError(func(err error) { log.Warnf("generate semantic folder name failed: %v", err) }),
				aicommon.WithAuxiliaryOutputs(toolOptions...),
			)
		}()
	}

	// load existing title for restored session so UI gets it even when generation is skipped.
	if !cfg.GetConfigBool(sessionTitleGeneratedKey) && r.config.PersistentSessionId != "" && cfg.GetDB() != nil {
		if meta, err := yakit.GetAISessionMetaBySessionID(cfg.GetDB(), r.config.PersistentSessionId); err == nil {
			r.restoreInitializedSessionTitle(meta)
		}
	}

	// Each session gets its own directory beneath the date bucket. Existing
	// sessions reuse their persisted path, including the older flat layout.
	if folderName == "" {
		folderName = "session"
	}
	dirName := fmt.Sprintf("%d_%s_%s",
		cfg.DatabaseRecordID,
		folderName,
		uuid.NewString(),
	)

	// create the directory
	dirPath := consts.TempAIDir(dateStr, dirName)
	cfg.SetWorkDir(dirPath)
	// Also set Workdir (capital W) so ConvertConfigToOptions can propagate it
	// to child configs (Coordinator, P&E sub-invokers, forge executions).
	// Without this, child configs created via ConvertConfigToOptions would not
	// inherit the semantic work directory and would create their own fallback dirs.
	cfg.Workdir = dirPath

	// initialize artifacts filesystem
	r.artifacts = filesys.NewRelLocalFs(dirPath)

	// emit pin directory - at this point the name is final and meaningful
	r.Emitter.EmitPinDirectory(dirPath)

	// update DB record with work dir and semantic label
	yakit.UpdateAIAgentRuntimeWorkDir(cfg.GetDB(), cfg.GetRuntimeId(), dirPath, folderName)

	// if we got a session title from LiteForge, persist title only when not initialized.
	if !yakit.IsDefaultAISessionTitle(sessionTitle) && r.config.PersistentSessionId != "" && cfg.GetDB() != nil {
		updated, err := yakit.InitAISessionTitleIfNeeded(cfg.GetDB(), r.config.PersistentSessionId, sessionTitle)
		if err != nil {
			log.Warnf("init ai session title failed: %v", err)
		}
		if updated {
			cfg.SetConfig("session_title", sessionTitle)
			cfg.SetSessionTitle(sessionTitle)
			cfg.SetConfig(sessionTitleGeneratedKey, true)
			if r.Emitter != nil {
				r.Emitter.EmitSessionTitle(sessionTitle)
			}
		}
	} else if !yakit.IsDefaultAISessionTitle(sessionTitle) {
		cfg.SetConfig("session_title", sessionTitle)
		cfg.SetSessionTitle(sessionTitle)
		cfg.SetConfig(sessionTitleGeneratedKey, true)
		if r.Emitter != nil {
			r.Emitter.EmitSessionTitle(sessionTitle)
		}
	}

	log.Infof("work directory created: %s (semantic: %s)", dirPath, folderName)
}

func (r *ReAct) ensureFallbackSessionTitle(userInput string, emit bool) string {
	cfg := r.GetConfig()
	if cfg == nil {
		return ""
	}
	fallbackTitle := yakit.FormatFallbackAISessionTitle(userInput)
	if fallbackTitle == "" {
		return ""
	}

	if r.config.PersistentSessionId != "" && cfg.GetDB() != nil {
		title, updated, err := yakit.InitAISessionFallbackTitleIfNeeded(cfg.GetDB(), r.config.PersistentSessionId, fallbackTitle)
		if err != nil {
			log.Warnf("init ai session fallback title failed: %v", err)
			return ""
		}
		if updated {
			cfg.SetConfig("session_title", title)
			r.config.SetSessionTitle(title)
			if emit && r.Emitter != nil && r.sessionTitleFallbackEmitted.CompareAndSwap(false, true) {
				r.Emitter.EmitSessionTitle(title)
			}
			return title
		}
		// Keep the first user input (or already-initialized title) intact.
		if meta, err := yakit.GetAISessionMetaBySessionID(cfg.GetDB(), r.config.PersistentSessionId); err == nil && meta != nil {
			existing := strings.TrimSpace(meta.Title)
			if !yakit.IsDefaultAISessionTitle(existing) {
				if cfg.GetConfigString("session_title", "") == "" {
					cfg.SetConfig("session_title", existing)
					r.config.SetSessionTitle(existing)
				}
				return existing
			}
		}
		return ""
	}

	if existing := strings.TrimSpace(cfg.GetConfigString("session_title", "")); !yakit.IsDefaultAISessionTitle(existing) {
		return existing
	}
	cfg.SetConfig("session_title", fallbackTitle)
	r.config.SetSessionTitle(fallbackTitle)
	if emit && r.Emitter != nil && r.sessionTitleFallbackEmitted.CompareAndSwap(false, true) {
		r.Emitter.EmitSessionTitle(fallbackTitle)
	}
	return fallbackTitle
}

func (r *ReAct) ensureSessionTitle(userInput string) {
	cfg := r.GetConfig()
	if cfg == nil {
		return
	}

	if r.config.PersistentSessionId != "" && cfg.GetDB() != nil {
		initialized, err := yakit.IsAISessionTitleInitialized(cfg.GetDB(), r.config.PersistentSessionId)
		if err == nil && initialized {
			return
		}
	}

	if cfg.GetConfigBool(sessionTitleGeneratedKey) {
		return
	}

	trimmedInput := strings.TrimSpace(userInput)
	if trimmedInput == "" {
		return
	}

	canGenerateByAI := !cfg.GetConfigBool(sessionTitleDisableKey) &&
		cfg.ResolveAuxiliaryTask(aicommon.CallerLabelSessionTitleGenerator).ShouldRun()
	if !canGenerateByAI {
		r.ensureFallbackSessionTitle(trimmedInput, true)
		return
	}

	// Persist a provisional title from the first user input immediately (with
	// title_initialized=false) so sessions never stay "<未命名>" while async AI
	// summarization is in flight or if it fails.
	fallbackTitle := r.ensureFallbackSessionTitle(trimmedInput, false)

	if !r.sessionTitleGenerating.CompareAndSwap(false, true) {
		return
	}

	go func() {
		aiSucceeded := false
		defer func() {
			if err := recover(); err != nil {
				log.Warnf("generate session title panic: %v", err)
			}
			r.sessionTitleGenerating.Store(false)
			if !aiSucceeded && fallbackTitle != "" {
				if r.config.PersistentSessionId != "" && cfg.GetDB() != nil {
					if initialized, err := yakit.IsAISessionTitleInitialized(cfg.GetDB(), r.config.PersistentSessionId); err == nil && initialized {
						return
					}
				}
				if r.sessionTitleFallbackEmitted.CompareAndSwap(false, true) && r.Emitter != nil {
					r.Emitter.EmitSessionTitle(fallbackTitle)
				}
			}
		}()

		cfg.ScheduleAuxiliaryTask(cfg.GetContext(),
			aicommon.CallerLabelSessionTitleGenerator,
			func() string {
				prompt, err := r.promptManager.GenerateRequireConversationTitlePrompt(r.DumpTimeline(), trimmedInput)
				if err != nil {
					log.Errorf("generate session title prompt failed: %v", err)
					return ""
				}
				return prompt
			},
			func(action *aicommon.Action) {
				sessionTitle := strings.TrimSpace(action.GetString("session_title"))
				if yakit.IsDefaultAISessionTitle(sessionTitle) {
					return
				}

				if r.config.PersistentSessionId != "" && cfg.GetDB() != nil {
					updated, err := yakit.InitAISessionTitleIfNeeded(cfg.GetDB(), r.config.PersistentSessionId, sessionTitle)
					if err != nil {
						log.Warnf("init ai session title failed: %v", err)
						return
					}
					if !updated {
						cfg.SetConfig(sessionTitleGeneratedKey, true)
						return
					}
				}
				aiSucceeded = true
				cfg.SetConfig("session_title", sessionTitle)
				r.config.SetSessionTitle(sessionTitle)
				cfg.SetConfig(sessionTitleGeneratedKey, true)
				if r.Emitter != nil {
					r.Emitter.EmitSessionTitle(sessionTitle)
				}
			},
			aicommon.WithAuxiliaryOnError(func(err error) { log.Warnf("generate session title failed: %v", err) }),
			aicommon.WithAuxiliaryOutputs(
				aitool.WithStringParam("session_title", aitool.WithParam_Description("Concise session title"), aitool.WithParam_MaxLength(50), aitool.WithParam_Required(true)),
			),
		)
	}()
}

func BuildReActInvoker(ctx context.Context, options ...aicommon.ConfigOption) (aicommon.AITaskInvokeRuntime, error) {
	cfg := aicommon.NewConfig(ctx, options...)
	// artifacts directory is lazily created when user input arrives (ensureWorkDirectory)
	invoker := &ReAct{
		config:               cfg,
		Emitter:              cfg.Emitter, // Use the emitter from config
		taskQueue:            NewTaskQueue(MainTaskQueueName),
		mirrorOfAIInputEvent: make(map[string]func(*ypb.AIInputEvent)),
		saveTimelineThrottle: utils.NewThrottleEx(3, true, true),
		artifacts:            nil, // lazy: created in ensureWorkDirectory
		wg:                   new(sync.WaitGroup),
		lifecycleWG:          new(sync.WaitGroup),
		pureInvokerMode:      true,
	}
	// Inherit parent tracker when passed via ConvertConfigToOptions; otherwise
	// register this invoker so standalone child runtimes still hook browser.Open.
	if cfg.GetBrowserSessionTracker() == nil {
		invoker.browserSessionIDs = make(map[string]struct{})
		cfg.SetBrowserSessionTracker(invoker)
	}

	if cfg.DisableMemoryTriage {
		invoker.memoryTriage = aicommon.NewNoOpMemoryTriage()
		invoker.config.MemoryTriage = invoker.memoryTriage
		log.Infof("memory triage disabled (no-op) for invoker instance")
	} else if cfg.MemoryTriage != nil {
		invoker.memoryTriage = cfg.MemoryTriage
	} else {
		memoryTriageId := cfg.MemoryTriageId
		if memoryTriageId == "" {
			memoryTriageId = "default"
		}
		invoker.memoryTriage = aimem.NewAsyncAIMemory(cfg.GetContext(), memoryTriageId, aimem.WithInvoker(invoker))
		invoker.config.MemoryTriage = invoker.memoryTriage
	}

	log.Infof("memory triage id: %s", invoker.memoryTriage.GetSessionID())
	if cfg.Timeline == nil {
		if err := cfg.SetTimeline(aicommon.NewTimeline(cfg, nil)); err != nil {
			return nil, err
		}
	}
	aimem.RegisterTimelineMemoryPersistence(cfg.Timeline, invoker.memoryTriage, cfg.GetContext())
	cfg.EnhanceKnowledgeManager.SetEmitter(cfg.Emitter)
	// Initialize prompt manager (workdir does not depend on artifacts, which is lazy)
	workdir := cfg.Workdir
	if workdir == "" {
		workdir = filepath.Join(consts.GetDefaultYakitBaseDir(), "code")
		if utils.GetFirstExistedFile(workdir) == "" {
			os.MkdirAll(workdir, os.ModePerm)
		}
	}
	invoker.promptManager = NewPromptManager(invoker, workdir)

	cfg.SetHotpatchCurrentTaskIdResolver(func() string {
		return invoker.GetCurrentTaskId()
	})

	cfg.SetCapabilityHotpatchHandler(func(enable bool, caps []aicommon.EnabledCapability) {
		loop := invoker.GetCurrentLoop()
		if loop == nil {
			return
		}
		ecm := loop.GetExtraCapabilities()
		if ecm == nil {
			return
		}
		toolMgr := invoker.config.GetAiToolManager()

		for _, cap := range caps {
			switch cap.Type {
			case aicommon.EnabledCapabilityTypeTool, aicommon.EnabledCapabilityTypePlugin, aicommon.EnabledCapabilityTypeMCPTool:
				if toolMgr == nil {
					continue
				}
				if enable {
					if tool, err := toolMgr.GetToolByName(cap.Name); err == nil && tool != nil {
						ecm.AddTools(tool)
					}
				} else {
					ecm.RemoveToolByName(cap.Name)
				}
			case aicommon.EnabledCapabilityTypeForge:
				if enable {
					reactloops.LoadEnabledForges(invoker.config, loop, []string{cap.Name})
				} else {
					ecm.RemoveForgeByName(cap.Name)
				}
			case aicommon.EnabledCapabilityTypeSkill:
				if enable {
					ecm.AddSkills(reactloops.ExtraSkillInfo{Name: cap.Name})
				} else {
					ecm.RemoveSkillByName(cap.Name)
				}
			}
		}
	})

	// Register pending context providers
	invoker.promptManager.cpm = cfg.ContextProviderManager

	cfg.SetSkillHotloadHandler(func(skillNames []string) {
		if len(skillNames) == 0 {
			return
		}
		if mgr := invoker.skillManagerForSessionInput(); mgr != nil {
			for _, name := range skillNames {
				added, err := mgr.LoadForcedSkill(name)
				if err != nil {
					log.Warnf("hotload skill %q failed: %v", name, err)
					continue
				}
				if added {
					// 用户强制加载: timeline 明确记录 + 命中反馈.
					invoker.AddToTimeline("user_loaded_skill", fmt.Sprintf("User forced load: %s", name))
					aicommon.SubmitSkillHit(invoker.config, name, aicommon.StatsSourceSkillUserForce)
				}
			}
		}
	})

	cfg.SetForgeHotloadHandler(func(forgeNames []string) {
		if len(forgeNames) == 0 {
			return
		}
		if loop := invoker.GetCurrentLoop(); loop != nil {
			reactloops.LoadEnabledForges(invoker.config, loop, forgeNames)
		}
	})

	cfg.SetSkillUnloadHandler(func(skillNames []string) {
		if len(skillNames) == 0 {
			return
		}
		if mgr := invoker.skillManagerForSessionInput(); mgr != nil {
			for _, name := range skillNames {
				if mgr.UnloadSkill(name) {
					log.Infof("hot-unload skill %q from context", name)
				}
			}
		}
	})

	cfg.SetForgeUnloadHandler(func(forgeNames []string) {
		if len(forgeNames) == 0 {
			return
		}
		if loop := invoker.GetCurrentLoop(); loop != nil {
			if ecm := loop.GetExtraCapabilities(); ecm != nil {
				for _, name := range forgeNames {
					if ecm.RemoveForgeByName(name) {
						log.Infof("hot-unload forge %q from extra capabilities", name)
					}
				}
			}
		}
	})

	// Register capability inventory emit handler using this invoker's own loop,
	// so child invokers do not inherit the parent's react reference.
	cfg.SetSessionSnapshotEmitHandler(func() {
		reactloops.EmitSessionSnapshot(invoker.config, invoker.GetCurrentLoop(), invoker.GetCurrentTask())
	})

	// EmitPinDirectory is deferred to ensureWorkDirectory when user input arrives

	// Start the event loop in background
	mainloopDone := make(chan struct{})
	invoker.startEventLoop(cfg.Ctx, mainloopDone)
	select {
	case <-cfg.Ctx.Done():
		return nil, utils.Errorf("context canceled before ReAct invoker started")
	case <-mainloopDone:
	}
	return invoker, nil
}
