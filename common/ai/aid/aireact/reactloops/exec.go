package reactloops

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/yaklang/yaklang/common/ai/aid/aiprojection"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
)

// synchronizedResponseCapture is a bytes.Buffer with snapshot reads. Action
// parsing is asynchronous after ExtractActionFromStream returns: the mirror
// goroutine may still be driving the tee while the transaction post-handler is
// validating fields. Keeping synchronization at the diagnostic capture avoids
// racing buf.String against Write without changing Action's per-field streaming
// API.
type synchronizedResponseCapture struct {
	mu  sync.RWMutex
	buf bytes.Buffer
}

func (c *synchronizedResponseCapture) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buf.Write(p)
}

func (c *synchronizedResponseCapture) String() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.buf.String()
}

// isJSONEmbeddedAITagPrefix 判断字段流的首批 peek 字节是否以 `<|TagName_` 开头,
// 兼容 JSON 字段流推过来的 raw bytes 通常带外层 `"` 与零宽空白. 命中即视为 AI 把
// AITag 块塞进了 JSON 字符串值, 触发 JSON / AITag 双 emit 重复, 让调用方静默
// drain 该路径以让 AITag 流单独负责干净 emit.
//
// 关键词: JSON-embedded AITag prefix detect, peek 跳过 quote/whitespace, 字段流去重
func isJSONEmbeddedAITagPrefix(peeked []byte, wrapperToken string) bool {
	if len(peeked) == 0 || wrapperToken == "" {
		return false
	}
	// 跳过 JSON 字符串外层可能的 leading `"` 与若干空白 (包含全角 BOM 安全裕度).
	i := 0
	for i < len(peeked) {
		switch peeked[i] {
		case '"', ' ', '\t', '\r', '\n':
			i++
			continue
		}
		break
	}
	return bytes.HasPrefix(peeked[i:], []byte(wrapperToken))
}

// waitReadableStream blocks until the stream yields at least one byte or closes.
// It lets callers avoid creating frontend stream cards for empty streams while
// still preserving the first byte for later emit.
func waitReadableStream(reader io.Reader) (*utils.BufferedUTF8PeekableReader, bool, error) {
	peekedReader := utils.NewUTF8PeekableReader(reader)
	firstByte, err := peekedReader.Peek(1)
	if err != nil && len(firstByte) == 0 {
		if errors.Is(err, io.EOF) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return peekedReader, true, nil
}

func (r *ReActLoop) buildActionTagOption(emitter *aicommon.Emitter, streamWG *sync.WaitGroup, taskIndex string, nonce string) []aicommon.ActionMakerOption {
	tagFields := r.aiTagFields.Copy()
	for _, i := range r.GetAllActions() {
		for _, field := range i.AITagStreamFields {
			tagFields.Set(field.TagName, field)
		}
	}
	var actionOptions []aicommon.ActionMakerOption
	actionOptions = append(actionOptions, aicommon.WithActionNonce(nonce))

	waitStream := utils.NewOnce()

	for _, _tagInstance := range tagFields.Values() {
		waitStream.Do(func() {
			streamWG.Add(1)
			actionOptions = append(actionOptions, aicommon.WithActionOnReaderFinished(func() {
				streamWG.Done()
			}))
		})

		v := _tagInstance

		// 字段级双注册: 默认走 turn nonce; 同时无条件追加
		// aicommon.LiteralCurrentNoncePlaceholder ("CURRENT_NONCE") 作为兜底
		// nonce 候选. 如果 LoopAITagField.ExtraNonces 还显式声明了其他候选
		// (例如 [current-nonce]), 也会一并注册.
		//
		// 兜底 CURRENT_NONCE 的原因: 各 loop 的 persistent_instruction /
		// output_example 等示例 prompt 普遍写成 `<|CONTENT_CURRENT_NONCE|>` /
		// `<|FINAL_ANSWER_CURRENT_NONCE|>` 等占位符形式, 设计本意是让 AI 替换
		// 为本 turn 实际 nonce. 但实测部分模型会把 CURRENT_NONCE 当作字面量
		// 直接照抄输出, 此时只用 turn nonce 注册 callback 会匹配失败, 内容
		// 丢失并触发 verifier 重试。双注册让两种输出格式都能命中。
		//
		// 用例: CACHE_TOOL_CALL 块内 TOOL_PARAM_xxx 在 prompt 中用占位符字面量
		// nonce "[current-nonce]" 渲染保持字节稳定; LLM 既可能照抄字面量,
		// 也可能识破替换为 turn nonce. 显式 ExtraNonces 兼容这种行为.
		//
		// 关键词: buildActionTagOption, ExtraNonces 双注册, CURRENT_NONCE 兜底,
		//
		//	AI 占位符照抄, [current-nonce]
		extraNonceCandidates := []string{aicommon.LiteralCurrentNoncePlaceholder}
		extraNonceCandidates = append(extraNonceCandidates, v.ExtraNonces...)
		actionOptions = append(actionOptions,
			aicommon.WithActionTagToKeyAndExtraNonces(v.TagName, v.VariableName, extraNonceCandidates...),
		)
		actionOptions = append(actionOptions,
			aicommon.WithActionFieldStreamHandler([]string{v.VariableName}, func(key string, fieldReader io.Reader) {
				nodeId := v.AINodeId
				contentType := v.ContentType
				if nodeId == "" {
					nodeId = "re-act-loop-answer-payload"
				}

				if contentType == "" {
					contentType = "text/plain"
				}

				// check empty tag
				peekedReader, readable, err := waitReadableStream(fieldReader)
				if err != nil {
					log.Warnf("field stream handler[%s]: failed waiting first byte before emit: %v", v.TagName, err)
					r.Set(v.VariableName, "")
					return
				}
				if !readable {
					log.Debugf("field stream handler[%s]: stream closed before first byte, skipping empty emit", v.TagName)
					r.Set(v.VariableName, "")
					return
				}

				// AITag 包裹出现在 JSON 字段中时，两条流路径可能重复输出同一内容。
				// 跳过引号和空白后检测起始标签，丢弃 JSON 路径的重复流；
				// AITag 路径仍输出干净的内层内容。
				wrapperToken := "<|" + v.TagName + "_"
				const peekWindow = 32
				peeked, _ := peekedReader.Peek(peekWindow)
				if isJSONEmbeddedAITagPrefix(peeked, wrapperToken) {
					drained, _ := io.Copy(io.Discard, peekedReader)
					log.Debugf("field stream handler[%s]: detected JSON-embedded AITag wrapper "+
						"(token %q in peek %q), dropped duplicate stream (%d bytes drained); "+
						"AITag stream path will emit the clean inner content",
						v.TagName, wrapperToken, string(peeked), drained)
					return
				}

				callbackStart := time.Now()
				var result bytes.Buffer
				teedReader := io.TeeReader(peekedReader, &result)
				wg := sync.WaitGroup{}
				wg.Add(1)
				_, eventErr := emitter.EmitStreamEventWithContentType(
					nodeId, teedReader, taskIndex, contentType,
					func() {
						defer wg.Done()
						// Use parseStart instead of callbackStart to measure the whole streaming process
						r.Set(v.VariableName, result.String())
						totalCost := time.Since(callbackStart)
						contentLength := len(result.String())
						log.Debugf("tag[%s] callback finished, content length: %d chars, total stream cost: %v",
							v.TagName, contentLength, totalCost)

						// Buffered responses can drain immediately; latency is not a
						// validity check. Parsing and action validation report failures.
					},
				)
				if eventErr != nil {
					wg.Done()
					r.Set(v.VariableName, result.String())
					log.Errorf("tag[%s] EmitStreamEventWithContentType failed: %v", v.TagName, eventErr)
					return
				}
				wg.Wait()
			}),
		)
	}
	return actionOptions
}

func inferActionTypeFromPayload(action *aicommon.Action, finalAnswer string) string {
	if action == nil {
		return ""
	}

	if candidate := strings.TrimSpace(action.ActionType()); candidate != "" && candidate != "object" {
		return candidate
	}
	// GetString also exposes flattened nested keys for legacy field consumers.
	// A tool parameter such as params.type="A" is not an action discriminator.
	params := action.GetParams()
	nextAction := params.GetObject("next_action")
	candidates := []string{
		strings.TrimSpace(nextAction.GetString("type")),
		strings.TrimSpace(params.GetString("type")),
	}
	for _, candidate := range candidates {
		if candidate != "" && candidate != "object" {
			return candidate
		}
	}

	hasField := func(key string) bool {
		if strings.TrimSpace(params.GetString(key)) != "" {
			return true
		}
		if strings.TrimSpace(nextAction.GetString(key)) != "" {
			return true
		}
		return false
	}
	hasCanonicalField := func(key string) bool {
		if _, ok := params[key]; ok {
			return true
		}
		if nextAction != nil {
			_, ok := nextAction[key]
			return ok
		}
		return false
	}

	if strings.TrimSpace(finalAnswer) != "" || hasField("answer_payload") {
		return "directly_answer"
	}
	if hasField("tool_require_payload") || hasCanonicalField("require_tool_payload") {
		return "require_tool"
	}
	if hasField("directly_call_tool_name") || hasField("directly_call_identifier") || hasCanonicalField("directly_call_tool_params_group") {
		return "directly_call_tool"
	}
	if hasField("capability_identifier") {
		return "load_capability"
	}
	if hasField("blueprint_payload") {
		return "require_ai_blueprint"
	}
	if hasField("plan_request_payload") {
		return "request_plan_and_execution"
	}
	if hasField("skill_name") || hasField("skill_names") {
		return "loading_skills"
	}
	if hasField("resource_path") || hasField("pattern") {
		return "load_skill_resources"
	}
	return ""
}

func actionTypeResolutionError(requested string, availableActions []string, reason string) error {
	requested = strings.TrimSpace(requested)
	if requested == "" {
		requested = "<missing>"
	}
	return aicommon.NewRecoverableError(utils.Errorf(
		"action resolution failed: requested=%q; matcher=exact registered action or alias; available_actions=%v; reason=%s",
		requested,
		availableActions,
		reason,
	))
}

func (r *ReActLoop) Execute(taskId string, ctx context.Context, userInput string) error {
	task := aicommon.NewStatefulTaskBase(
		taskId,
		userInput,
		ctx,
		r.GetEmitter(),
	)

	if r.onTaskCreated != nil {
		r.onTaskCreated(task)
	}

	utils.Debug(func() {
		fmt.Println("---------------------------------------------")
		fmt.Println("start to handle userInput \n" + utils.PrefixLines(userInput, "> "))
		fmt.Println("---------------------------------------------")
	})
	defer func() {
		utils.Debug(func() {
			fmt.Println("---------------------------------------------")
			fmt.Println("end to handle userInput \n" + utils.PrefixLines(userInput, "> "))
			fmt.Println("---------------------------------------------")
		})
	}()
	err := r.ExecuteWithExistedTask(task)
	if task.IsAsyncMode() {
		return err
	}
	task.Finish(err)
	return err
}

const ReActLoadingStatusKey = "re-act-loading-status-key"

func (r *ReActLoop) loadingStatus(i string) {
	if r.emitter == nil {
		return
	}
	log.Infof("re-act-loop loading status updated: %v", i)
	zh, en := aicommon.SplitLegacyStatusI18n(i)
	_, _ = r.emitter.EmitStatusI18n(ReActLoadingStatusKey, zh, en)
}

// UserStatus emits a product-facing status with a Chinese-compatible legacy
// value and optional structured metadata for newer clients.
func (r *ReActLoop) UserStatus(zh, en string, options ...aicommon.StatusOption) {
	if utils.IsNil(r) || r.emitter == nil {
		return
	}
	log.Infof("re-act-loop user status updated: %v", zh)
	_, _ = r.emitter.EmitStatusI18n(ReActLoadingStatusKey, zh, en, options...)
}

func (r *ReActLoop) LoadingStatus(i string) {
	if utils.IsNil(r) {
		return
	}
	r.loadingStatus(i)
}

func (r *ReActLoop) ExecuteWithExistedTask(task aicommon.AIStatefulTask) (finalError error) {
	r.UserStatus(
		"正在准备这次任务",
		"Preparing this task",
		aicommon.WithStatusCode("task.preparing"),
	)
	if !r.noEndLoadingStatus {
		defer func() {
			if finalError != nil {
				r.UserStatus(
					"这次任务已结束，但还有问题没有解决",
					"This task has ended with unresolved issues",
					aicommon.WithStatusCode("task.failed"),
					aicommon.WithStatusState(aicommon.StatusStateError),
				)
				return
			}
			r.UserStatus(
				"这次任务已经处理完成",
				"This task has been completed",
				aicommon.WithStatusCode("task.completed"),
				aicommon.WithStatusState(aicommon.StatusStateSuccess),
			)
		}()
	}
	defer r.Release()
	defer r.shutdownSubAgents()

	if utils.IsNil(task) {
		return errors.New("re-act loop task is nil")
	}

	if r == nil {
		return errors.New("re-act loop is nil")
	}
	if r.taskMutex == nil {
		return errors.New("re-act loop taskMutex is nil")
	}
	if taskEmitter := task.GetEmitter(); taskEmitter != nil {
		loopEmitter := r.emitter
		if loopEmitter != nil && loopEmitter != taskEmitter {
			r.emitter = taskEmitter.PushEventProcessersFrom(loopEmitter)
		} else {
			r.emitter = taskEmitter
		}
		defer func() {
			r.emitter = loopEmitter
		}()
	}

	select {
	case <-task.GetContext().Done():
		return utils.Errorf("task context done before execute ReActLoop: %v", task.GetContext().Err())
	default:
	}

	r.SetCurrentTask(task)
	cfg, _ := r.config.(*aicommon.Config)
	if cfg != nil {
		defer cfg.CloseAsyncClarifications(task.GetId())
		// Only new input during this execution can invalidate its decisions.
		r.modelSeenUserRevision, _ = cfg.GetTimeline().UserInputRevision()
		r.requestUserRevision = r.modelSeenUserRevision
	}
	r.promptMode = aicommon.LoopPromptModeNormal
	r.resetIntentMemory()
	r.ensureLoopDirectory(task)

	// Emit loop-enter lifecycle marker. This records the loop name, the task it
	// is executing on, and the parent task (if known) so that viz can reconstruct
	// the real execution stack without inferring relationships from task id strings.
	parentTaskID := ""
	if inv := r.GetInvoker(); inv != nil {
		if parentTask := inv.GetCurrentTask(); parentTask != nil && parentTask.GetId() != task.GetId() {
			parentTaskID = parentTask.GetId()
		}
	}
	if emitter := r.GetEmitter(); emitter != nil {
		_, _ = emitter.EmitStructured("loop_marker", map[string]any{
			"loop_kind":      "loop",
			"loop_name":      r.GetLoopName(),
			"task_id":        task.GetId(),
			"task_name":      task.GetName(),
			"parent_task_id": parentTaskID,
			"marker":         "enter",
		})
	}

	r.prepareTaskAttachedResources(task)

	// Initialize action constraints from init handler
	var initOperator *InitTaskOperator

	if r.initHandler != nil {
		r.UserStatus(
			"正在了解任务背景",
			"Reviewing the task context",
			aicommon.WithStatusCode("task.context"),
		)
		utils.Debug(func() {
			fmt.Println("================================================")
			fmt.Printf("re-act loop [%v] task init handler start to execute\n", r.loopName)
			fmt.Println("================================================")
		})

		// Save current task before initHandler, as it may execute sub-loops
		// (e.g. intent recognition) that will call SetCurrentTask with different tasks
		savedTask := r.GetCurrentTask()
		initOperator = newInitTaskOperator()
		r.initHandler(r, task, initOperator)
		// Restore the original task after initHandler
		if savedTask != nil {
			r.SetCurrentTask(savedTask)
		}

		// Check operator status
		if initOperator.IsDone() {
			// Init handler completed the task, exit immediately (early routing)
			log.Infof("ReactLoop[%v] init handler signaled Done, exiting early", r.loopName)
			return nil
		}

		if failed, failErr := initOperator.IsFailed(); failed {
			r.UserStatus(
				"准备任务时遇到问题",
				"A problem occurred while preparing the task",
				aicommon.WithStatusCode("task.prepare_failed"),
				aicommon.WithStatusState(aicommon.StatusStateError),
			)
			inv := r.GetInvoker()
			r.recordRecoverableTurnError(0, "init", "<init-handler>", failErr)
			query := "Task initialization failed: " + failErr.Error() + "\n\n Origin INPUT: " + task.GetUserInput() + "\n\n Please give some practical advice for fix this issue or help user"
			ctx := inv.GetConfig().GetContext()
			if !utils.IsNil(task.GetContext()) {
				ctx = task.GetContext()
			}
			result, err := inv.DirectlyAnswer(ctx, query, nil)
			if err != nil {
				r.emitRecoveryWarning(fmt.Sprintf(
					"ReActLoop[%v] init failure advice could not be generated; continuing with initialized state: %v",
					r.loopName,
					err,
				))
			} else {
				inv.EmitFileArtifactWithExt("init_error_advice.txt", ".md", result)
			}
		}

		// Continue with normal execution
		// Apply action constraints from init handler
		if initOperator.HasActionConstraints() {
			r.initActionMustUse = initOperator.GetNextActionMustUse()
			r.initActionDisabled = initOperator.GetNextActionDisabled()
			r.initActionApplied = false // Will be applied in first iteration
			log.Infof("ReactLoop[%v] init set action constraints: must_use=%v, disabled=%v",
				r.loopName, r.initActionMustUse, r.initActionDisabled)
		}
	}

	// 工具 in-flight 必须始终挂到 config hook 上, 即使本 loop 关闭了
	// periodic verification: stall heartbeat 靠它判断"长 grep 还在跑",
	// 不能跟 verification watchdog 绑死.
	var clearWatchdogToolHooks func()
	if inv := r.GetInvoker(); inv != nil {
		if cfg, ok := inv.GetConfig().(*aicommon.Config); ok {
			cfg.SetVerificationWatchdogToolBlockingHooks(
				func() {
					r.BeginToolActivity()
					if !r.DisablePeriodicVerification {
						r.BeginVerificationWatchdogToolSuppression()
					}
				},
				func() {
					if !r.DisablePeriodicVerification {
						r.EndVerificationWatchdogToolSuppression()
					}
					r.EndToolActivity()
				},
			)
			clearWatchdogToolHooks = func() {
				cfg.SetVerificationWatchdogToolBlockingHooks(nil, nil)
			}
		}
	}
	if !r.DisablePeriodicVerification {
		r.startVerificationWatchdog(task)
	}
	defer func() {
		if clearWatchdogToolHooks != nil {
			clearWatchdogToolHooks()
		}
		r.stopVerificationWatchdogForTask(task)
	}()

	done := utils.NewOnce()
	abort := func(err error) {
		r.shutdownSubAgents()
		done.Do(func() {
			// 用户通过 sync 事件主动取消/跳过时，不覆盖已设的终止状态，
			// 也不追加 [Error] 到 result，避免污染用户可见的取消语义。
			if task.IsUserCancelled() || testIsFinished(task) {
				return
			}
			result := task.GetResult()
			result += "\n\n[Error]: " + err.Error()
			task.SetResult(result)
			task.SetStatus(aicommon.AITaskState_Aborted)
		})
	}
	complete := func(err any) {
		r.shutdownSubAgents()
		if !utils.IsNil(err) {
			result := task.GetResult()
			result += "\n\n[Reason]: " + utils.InterfaceToString(err)
			task.SetResult(result)
		}
		done.Do(func() {
			if task.GetStatus() == aicommon.AITaskState_Skipped {
				log.Infof("re-act loop [%v] task[%v] skipped", r.loopName, task.GetId())
			} else {
				task.SetStatus(aicommon.AITaskState_Completed)
			}
		})
	}

	taskStartProcessing := func() {
		task.SetStatus(aicommon.AITaskState_Processing)
	}

	defer func() {
		if err := recover(); err != nil {
			utils.PrintCurrentGoroutineRuntimeStack()
			finalError = utils.Errorf("ReActLoop panicked: %v", err)
		}
		// Recover before choosing a terminal state. A separate, later defer
		// would see a nil finalError during panic unwinding and commit Completed.
		if finalError != nil {
			abort(finalError)
		} else {
			complete(nil)
		}
	}()

	nonce := utils.RandStringBytes(4)
	_ = nonce

	var iterationCount int
	var maxIterations int
	if r.maxIterations > 0 {
		maxIterations = r.maxIterations
	} else {
		maxIterations = 100
	}
	var emitter = r.emitter
	if utils.IsNil(emitter) {
		abort(utils.Errorf("Emitter is nil"))
		return utils.Error("emitter is nil in ReActLoop")
	}

	if r.NoActions() {
		abort(utils.Errorf("no action names in ReActLoop"))
		return utils.Error("no action names in ReActLoop")
	}

	var operator = newLoopActionHandlerOperator(task)

	if task.GetStatus() == aicommon.AITaskState_Skipped {
		return utils.Errorf("ReActLoop task is skipped")
	}

	taskStartProcessing()

	// Initialize timeline differ to track changes during this task execution
	// This captures the baseline BEFORE any task-related timeline entries are added
	// We get the timeline from the invoker's config
	if invoker := r.GetInvoker(); invoker != nil {
		if cfg := invoker.GetConfig(); cfg != nil {
			if configWithTimeline, ok := cfg.(*aicommon.Config); ok && configWithTimeline.Timeline != nil {
				r.timelineDiffer = aicommon.NewTimelineDiffer(configWithTimeline.Timeline)
				r.timelineDiffer.SetBaseline()
				log.Debugf("ReactLoop[%s] timeline baseline set, items: %d", r.loopName, configWithTimeline.Timeline.GetIdToTimelineItem().Len())
			}
		}
	}

	if cfg, ok := r.config.(*aicommon.Config); ok && cfg.GetTimeline() != nil {
		// Queue ingress may already own this exact input. Reuse its audit record
		// while nested/new task inputs are recorded once under their task ID.
		cfg.GetTimeline().EnsureTaskUserInput(task.GetId(), task.GetOriginUserInput(), cfg.AcquireId)
	} else {
		r.GetInvoker().AddToTimeline(aicommon.TIMELINE_ITEM_TYPE_CURRENT_TASK_USER_INPUT, task.GetOriginUserInput())
	}

	// 启动主循环卡死兜底观察 goroutine: 周期性比对 lastIterationTickAt,
	// 长时间无推进就 emit timeline + dump goroutine stack. 不会主动 abort
	// 任务, 只是给外部观察者 (人 / 测试 / 监控) 一个明确信号. 关键词:
	// startStallHeartbeat, post-action 卡死兜底观察
	stopStallHeartbeat := r.startStallHeartbeat(task.GetContext(), task)
	defer stopStallHeartbeat()

	needSummary := utils.NewBool(false)
	lastCompressionTokens := 0
	consecutiveRequestFailures := 0
LOOP:
	for {
		if r.handleAsyncDirectAnswerSignal() {
			continue LOOP
		}
		iterationCount++
		r.currentIterationIndex = iterationCount
		// 主循环每轮推进一次都给 stall heartbeat 打个 tick, 让心跳协程
		// 知道 "我还在动"; 心跳逻辑见 startStallHeartbeat / recordIterationTick.
		// 关键词: 主循环 tick, lastIterationTickAt
		r.recordIterationTick()
		// 迭代上限基于 effectiveIterationCount (有效推进轮数): 有活跃 TODO 但
		// 无 todo_delta 变更的空转轮不计入, 不消耗预算. effectiveIterationCount
		// 在每轮 action 执行后递增, 此处检查时反映的是之前已完成的有效迭代数.
		if r.effectiveIterationCount >= maxIterations {
			// 到达迭代上限: 优先尝试向用户申请临时扩充 (仅在允许交互时).
			// 用户同意 -> 提升 maxIterations 并 continue; 拒绝/不可扩充 -> 软性中断.
			if !r.disableIncreaseIterationCount {
				agreed, extDelta, extErr := r.requestIterationExtension(task, iterationCount, maxIterations)
				if extErr != nil {
					log.Warnf("ReactLoop[%v] request iteration extension error (fallback to soft interrupt): %v", r.loopName, extErr)
				}
				if agreed && extDelta > 0 {
					// 用户同意扩充: 提升上限, 不推进计数, 直接 continue.
					maxIterations += extDelta
					r.UserStatus(
						"我会继续推进，并完成剩余步骤",
						"Continuing with the remaining steps",
						aicommon.WithStatusCode("task.extended"),
					)
					continue
				}
			}
			// 未扩充: 软性中断 (按"自然结束"处理, 非硬错误).
			// applyMaxIterationSoftInterrupt 将活跃 TODO 标记 deferred 并记录快照,
			// finishIterationLoopWithError 跑 onPostIteration hook, 各 loop 的
			// finalize 据此生成总结说明, 框架层按 EmitReActSuccess 上报.
			maxIterErr := utils.Errorf("reached max iterations (%d), stopping %s loop", maxIterations, r.loopName)
			r.applyMaxIterationSoftInterrupt(iterationCount, task, maxIterations)
			r.finishIterationLoopWithError(iterationCount, task, maxIterErr)
			log.Infof("Loop soft-exit on max iterations (%d) for %s loop, waiting for user decision", maxIterations, r.loopName)
			needSummary.SetTo(true)
			break LOOP
		}

		if err := task.GetContext().Err(); err != nil {
			return utils.Errorf("task context done before execute ReActLoop: %v", err)
		}

		r.UserStatus(
			"正在准备本轮上下文…",
			"Preparing context for this turn…",
			aicommon.WithStatusCode("response.preparing"),
		)
		var prompt string
		// PE-TASK 的计划上下文交给 Open 区，任务输入仅为历史压缩提供目标。
		taskInput := task.GetUserInput()
		var frozenUserContext string
		if provider, ok := task.(aicommon.CacheableUserInputProvider); ok {
			taskInput, frozenUserContext = provider.GetUserInputSplitForCache()
		}
		// goal-mode finish gate: single application point. Applied here so the
		// operator used to build this iteration's prompt has disallowLoopExit set
		// when the current iteration is below GoalMinIterations, causing finish to
		// be removed from the schema. Idempotent via DisallowNextLoopExit's Once.
		r.ApplyGoalModeGate(operator, iterationCount)
		if cfg != nil {
			cfg.RouteLateClarifications(task.GetId(), r.useSpeedPriorityAI || r.effectiveIterationCount+1 >= maxIterations)
		}
		buildInput := r.captureLoopPromptBuildInput(
			nonce,
			taskInput,
			frozenUserContext,
			nil,
			r.GetCurrentMemoriesContent(),
			operator,
		)
		var (
			assembled          *LoopPromptAssemblyResult
			loopCalls          []LoopCall
			stopReason         LoopStopReason
			resultDescriptor   *LoopResultDescriptor
			transactionErr     error
			transactionElapsed time.Duration
			lastPromptTokens   int
		)
		retryMax := r.promptOverflowRetryMax()
		for attempt := 0; ; attempt++ {
			var promptErr error
			assembled, promptErr = r.generateLoopPromptFromInput(buildInput)
			if promptErr != nil {
				r.finishIterationLoopWithError(iterationCount, task, promptErr)
				log.Errorf("Failed to generate prompt: %v", promptErr)
				needSummary.SetTo(true)
				return promptErr
			}
			prompt = assembled.Prompt
			aicommon.RecordTaskTrajectoryPrompt(task, prompt)
			if assembled.Mode != aicommon.LoopPromptModeNormal || r.promptMode != aicommon.LoopPromptModeGoalAcceptance {
				r.promptMode = assembled.Mode
			}
			r.requestTimelineThroughID = assembled.TimelineThroughID
			r.requestTimelineItemIDs = assembled.TimelineItemIDs
			r.captureUserInputRevision(assembled)
			tokens := r.completeInputTokens(prompt)
			if provider, model, key := r.primaryModelContext(); key != "" {
				r.config.(*aicommon.Config).EmitModelContextFor(provider, model, int64(tokens), key)
			}
			if r.promptMode == aicommon.LoopPromptModeCompressContext {
				r.noteCompressionStatus()
			}
			if r.promptMode == aicommon.LoopPromptModeCompressContext && lastCompressionTokens > 0 && tokens >= lastCompressionTokens*99/100 {
				r.emitContextCompressionNoProgress(lastCompressionTokens, tokens)
			}
			if r.promptMode != aicommon.LoopPromptModeCompressContext && transactionErr != nil && aicommon.IsPromptTooLong(transactionErr) && tokens >= lastPromptTokens*99/100 {
				// 这里只结束本轮的 Prompt 重建重试，不退出主 LOOP。
				// transactionErr 会走下面的统一恢复分支写入 Timeline，然后 continue LOOP。
				log.Warnf(
					"prompt overflow retry made no measurable progress (%d >= %d); recording a recoverable error and continuing the outer loop",
					tokens, lastPromptTokens*99/100,
				)
				break
			}
			lastPromptTokens = tokens
			if r.isDebugModeEnabled() {
				r.savePromptToFile(task, iterationCount, prompt)
			}
			if r.promptMode != aicommon.LoopPromptModeCompressContext {
				r.publishPromptObservation(nonce, assembled, tokens)
			}
			streamWg := new(sync.WaitGroup)
			transactionStart := time.Now()
			loopCalls, stopReason, resultDescriptor, transactionErr = r.callAILoopTransaction(
				streamWg, prompt, nonce, operator, r.emitLoopGeneralOutput, r.emitLoopFunctionCallOutput,
			)
			if resultDescriptor != nil {
				log.Debugf("AI loop transaction stop=%s provider_finish=%q", stopReason, resultDescriptor.Snapshot().ProviderFinishReason)
			}
			streamWg.Wait()
			transactionElapsed = time.Since(transactionStart)
			if transactionErr == nil {
				consecutiveRequestFailures = 0
				if task.GetContext().Err() == nil {
					r.confirmModelContextSuccess(resultDescriptor, int64(tokens))
				}
				r.noteFittingTimelineThroughID(assembled.TimelineThroughID)
				break
			}
			if attempt < retryMax && r.fallbackImageRoute(transactionErr) {
				r.clearCallsExecutionValues(loopCalls)
				continue
			}
			if aicommon.IsPromptTooLong(transactionErr) && r.promptOverflowAutoAdjustDisabled(transactionErr) {
				err := fmt.Errorf("上下文超过模型可接受的范围，自动调整已关闭，任务已停止。请降低压缩阈值或开启自动调整：%w", transactionErr)
				r.finishIterationLoopWithError(iterationCount, task, err)
				return err
			}
			if !aicommon.IsPromptTooLong(transactionErr) || buildInput.overflowCompression {
				break
			}
			if r.lastFittingTimelineThroughID != nil {
				buildInput.overflowCompression = true
				log.Warnf("prompt overflow detected; compressing through the last fitting timeline boundary")
				continue
			}
			if attempt >= retryMax || !r.reduceTimelineLimitForPromptOverflow(transactionErr, prompt) {
				break
			}
			log.Warnf("prompt overflow detected; rebuilding the context (retry %d/%d)", attempt+1, retryMax)
		}
		iterationModelThinking := strings.TrimSpace(r.takeModelThinkingForTimeline())

		// 无条件整理响应形态。这里只做派生，不产生错误，后续校验会复用结果。
		compressionOnly := len(loopCalls) == 1 && isContextCompressionCall(loopCalls[0])
		turnErr := transactionErr
		var eventSink loopActionEventSink

		// 需要判断错误的模型响应校验。任一校验失败都写入 turnErr，最后统一处理。
		if turnErr == nil && r.promptMode == aicommon.LoopPromptModeCompressContext && !compressionOnly {
			turnErr = aicommon.NewRecoverableError(utils.Error(
				"context-compression mode requires exactly one compress_context action",
			))
		}
		if turnErr == nil && len(loopCalls) == 0 {
			turnErr = aicommon.NewRecoverableError(utils.Error("AI loop returned no actions"))
		}

		// 执行前需要判断错误的协议准备，例如 function-call 回放记录。
		if turnErr == nil && r.promptMode != aicommon.LoopPromptModeCompressContext &&
			!compressionOnly && stopReason == LoopStopToolCalls {
			if err := r.appendFunctionCallActionResponse(loopCalls, resultDescriptor); err != nil {
				r.clearCallsExecutionValues(loopCalls)
				turnErr = aicommon.NewRecoverableError(err)
			} else {
				eventSink = r.appendFunctionCallActionEvent
			}
		}
		if turnErr == nil {
			for i := range loopCalls {
				if !isContextCompressionCall(loopCalls[i]) {
					continue
				}
				if resultDescriptor == nil {
					turnErr = aicommon.NewRecoverableError(
						utils.Error("context compression requires a result descriptor"),
					)
					break
				}
				loopCalls[i].trajectoryResponse = resultDescriptor.onTrajectoryResponse
			}
		}

		// Prompt 已成功构建后，除取消控制信号外，所有错误都写入 Timeline 后继续。
		if turnErr != nil {
			r.recordModelThinkingTimeline(iterationModelThinking, "", nonce, false)
			if isLoopControlTermination(turnErr) || task.GetContext().Err() != nil {
				r.finishIterationLoopWithError(iterationCount, task, turnErr)
				return turnErr
			}
			phase, action := "execute_ai_output", "<model-response>"
			replacedKey := false
			if transactionErr != nil {
				phase, action = "request_ai", "<ai-request>"
				// 内置免费额度用尽（429）且本轮路由仍是 aibalance free-user 时，
				// 换成前端登录后写入 KV 的线上 Key。替换只改数据库/运行时配置，
				// 这里不重试：下一次 LOOP 会重新解析模型快照并发起完整重试。
				// 关键词: free-user 替换, 429 恢复, 循环级触发
				replacedKey = r.replaceBuiltinFreeUserKey(transactionErr, buildInput)
			}
			r.recordRecoverableTurnError(iterationCount, phase, action, turnErr)
			if transactionErr != nil {
				if replacedKey {
					consecutiveRequestFailures = 0
				} else {
					consecutiveRequestFailures++
					if cooldown := loopTransactionFailureCooldown(consecutiveRequestFailures, transactionElapsed); cooldown > 0 {
						if waitErr := aicommon.WaitBeforeAIRetry(task.GetContext(), r.config, cooldown); waitErr != nil {
							r.finishIterationLoopWithError(iterationCount, task, waitErr)
							return waitErr
						}
					}
				}
			}
			continue LOOP
		}

		if !compressionOnly && task.GetContext().Err() == nil {
			r.confirmUserInputRevision()
		}

		// 文本协议校验通过后，再记录本轮 reasoning 和 decision。
		// 无效输出不能被记录成已经接受的工作。
		if r.promptMode != aicommon.LoopPromptModeCompressContext && !compressionOnly && stopReason != LoopStopToolCalls {
			decision := r.Get("last_ai_decision_response")
			if loopCalls[0].Action == nil {
				decision = ""
			}
			r.recordModelThinkingTimeline(iterationModelThinking, decision, nonce, loopCalls[0].Action != nil)
		}

		batch := r.execCalls(loopCalls, iterationCount, task, prompt, done, eventSink)
		// A maintenance action does not consume the preceding business action's
		// next-action constraints, including while a rejected selection is retried.
		if len(loopCalls) == 1 && isContextCompressionCall(loopCalls[0]) {
			batch.operator.nextActionMustUse = append(batch.operator.nextActionMustUse, operator.GetNextActionMustUse()...)
			batch.operator.nextActionDisabled = append(batch.operator.nextActionDisabled, operator.GetNextActionDisabled()...)
			if operator.GetDisallowLoopExit() {
				batch.operator.DisallowNextLoopExit()
			}
		}
		operator = batch.operator
		if operator == nil {
			operator = newLoopActionHandlerOperator(task)
		}
		if batch.result == loopActionsRecover {
			continue LOOP
		}
		if batch.err != nil || batch.result == loopActionsError {
			finalError = batch.err
			if finalError == nil {
				finalError = utils.Error("action batch failed")
			}
			if isLoopControlTermination(finalError) || task.GetContext().Err() != nil {
				r.finishIterationLoopWithError(iterationCount, task, finalError)
				return finalError
			}
			r.recordRecoverableTurnError(iterationCount, "execute_ai_output", "<action-batch>", finalError)
			continue LOOP
		}
		if r.promptMode == aicommon.LoopPromptModeCompressContext {
			lastCompressionTokens = r.completeInputTokens(prompt)
		} else {
			lastCompressionTokens = 0
		}
		if batch.result == loopActionsExit || batch.result == loopActionsAsync {
			r.finishIterationLoopWithError(iterationCount, task, nil)
			return nil
		}
		if batch.skipPostIteration || r.promptMode == aicommon.LoopPromptModeCompressContext {
			continue LOOP
		}
		postOp := r.doneCurrentIteration(iterationCount, task)
		if postOp.ShouldEndIteration() {
			if reason := r.admitLoopExit(operator); reason != "" {
				operator = newLoopActionHandlerOperator(task)
				operator.Feedback(reason)
				operator.Continue()
				continue LOOP
			}
			log.Infof("Loop ending due to post-iteration operator request: %v", postOp.GetEndReason())
			needSummary.SetTo(true)
			break LOOP
		}
		continue LOOP
	}
	return nil
}

// Capture the actual prompt snapshot, including a rebuild after overflow.
// An input appended after assembly cannot be acknowledged by this request.
func (r *ReActLoop) captureUserInputRevision(assembled *LoopPromptAssemblyResult) {
	r.requestUserRevision = r.modelSeenUserRevision
	if r.useSpeedPriorityAI || assembled.Mode == aicommon.LoopPromptModeCompressContext {
		return
	}
	revision, id := timelineFromConfig(r.config).UserInputRevision()
	if revision > r.modelSeenUserRevision && slices.Contains(assembled.TimelineItemIDs, id) {
		r.requestUserRevision = revision
	}
}

// A retry can use an older prompt. A successful decision acknowledges only
// the input in that request, never the current revision at response time.
func (r *ReActLoop) confirmUserInputRevision() {
	if r.requestUserRevision > r.modelSeenUserRevision {
		r.modelSeenUserRevision = r.requestUserRevision
		r.Delete(loopVarDirectlyAnswerDeliveredWithoutTodoDelta)
	}
}

// The last model decision can race an async reply. Check child work before
// detaching questions and keep child admission open if the model must run again.
func (r *ReActLoop) admitLoopExit(op *LoopActionHandlerOperator) string {
	if !op.userRequestedExit {
		if reason := r.SubAgentFinishBlockReason(); reason != "" {
			return reason
		}
		if cfg, ok := r.config.(*aicommon.Config); ok && !r.useSpeedPriorityAI {
			if err := cfg.TryFinishUserInput(op.GetTask().GetId(), r.modelSeenUserRevision); err != nil {
				return err.Error()
			}
		}
	}
	return r.admitSubAgentExit(op)
}

// applyActionExecutionRecord copies the handler's objective execution fact into
// the already-appended history record. Declared ToolNames/ToolCallCount remain
// untouched so diagnostics can still explain what the model attempted.
func (r *ReActLoop) applyActionExecutionRecord(record *ActionRecord, operator *LoopActionHandlerOperator) {
	if r == nil || record == nil || operator == nil {
		return
	}
	executed := operator.GetExecutedToolCallCount()
	if executed <= 0 {
		return
	}
	r.actionHistoryMutex.Lock()
	record.ExecutedToolCallCount += executed
	r.actionHistoryMutex.Unlock()
}

func (r *ReActLoop) doneCurrentIteration(current int, task aicommon.AIStatefulTask) *OnPostIterationOperator {
	operator := newOnPostIterationOperator()
	if r.onPostIteration != nil {
		r.callOnPostIteration(current, task, false, nil, operator)
	}
	return operator
}

func (r *ReActLoop) callOnPostIteration(current int, task aicommon.AIStatefulTask, isDone bool, reason any, operator *OnPostIterationOperator) {
	// Phase 1: Run all registered callbacks in order.
	// Callbacks may set flags (e.g. IgnoreError()) and register deferred functions.
	for _, fn := range r.onPostIteration {
		func() {
			defer func() {
				if recovered := recover(); recovered != nil {
					r.emitRecoveryWarning(fmt.Sprintf(
						"post-iteration callback panicked and was skipped: %v",
						recovered,
					))
				}
			}()
			fn(r, current, task, isDone, reason, operator)
		}()
	}
	// Phase 2: Run deferred functions after ALL callbacks have completed.
	// This ensures deferred logic can safely check the final operator state
	// (e.g. ShouldIgnoreError()) regardless of callback registration order.
	operator.RunDeferredFuncs()
}

func (r *ReActLoop) finishIterationLoopWithError(current int, task aicommon.AIStatefulTask, err any) *OnPostIterationOperator {
	// Final summaries must see cancelled/unresolved children before task completion.
	r.shutdownSubAgents()
	operator := newOnPostIterationOperator()
	if r.onPostIteration != nil {
		if err != nil {
			r.callOnPostIteration(current, task, true, utils.Errorf("reason: %v", err), operator)
		} else {
			r.callOnPostIteration(current, task, true, nil, operator)
		}
	}
	return operator
}

const (
	// maxIterationInterruptFlagKey 标记本次 loop 因为到达迭代上限被软性中断.
	// finalize / directly-answer hook 用它判断是否要在回答里加"任务中断"框架.
	// 关键词: max iteration 软中断标记
	maxIterationInterruptFlagKey = "__max_iteration_interrupted__"
	// maxIterationInterruptSummaryKey 存储软性中断时"未完成 TODO"的可读快照,
	// 供 finalize hook 在直接回答里明确告诉用户"哪些事情没来得及做".
	// 关键词: max iteration 软中断, 未完成 TODO 交接
	maxIterationInterruptSummaryKey = "__max_iteration_interrupt_summary__"
)

// IsMaxIterationInterrupted 返回本次 loop 是否因为到达迭代上限被软性中断.
func (r *ReActLoop) IsMaxIterationInterrupted() bool {
	if r == nil {
		return false
	}
	b, _ := r.GetVariable(maxIterationInterruptFlagKey).(bool)
	return b
}

// GetMaxIterationInterruptSummary 返回软性中断时记录的"未完成 TODO"可读快照.
// 未发生中断或没有未完成 TODO 时返回空串.
func (r *ReActLoop) GetMaxIterationInterruptSummary() string {
	if r == nil {
		return ""
	}
	return r.Get(maxIterationInterruptSummaryKey)
}

// applyMaxIterationSoftInterrupt 处理到达迭代上限时的"待办回收 + 软性提示":
//  1. 读取当前任务仍开放的 TODO, 记录其可读快照供直接回答引用;
//  2. 复用 ApplyTodoDeltaAndEmit 把这些 TODO 批量关闭为 deferred，并记录 reason
//     (更新 store + 广播 todo_list_update + TODO_DELTA timeline);
//  3. 在 Timeline 追加一条软性中断说明 (非 error 类别), 只报告一次.
//
// 该方法只负责"回收 + 提示", 不生成直接回答 — 直接回答交给 loop 的 finalize
// hook (见各 loop 的 WithOnPostIteraction), 以便复用每个 loop 已有的答复渲染.
//
// 关键词: max iteration 软性中断, 待办 deferred 留痕, 单条软提示, 复用单源 helper
func (r *ReActLoop) applyMaxIterationSoftInterrupt(iterationCount int, task aicommon.AIStatefulTask, _ int) {
	if r == nil || utils.IsNil(task) {
		return
	}

	cfg := r.config
	scope := aicommon.BuildVerificationTodoScope(task)

	var activeItems []aicommon.VerificationTodoItem
	if cfg != nil && !scope.IsZero() {
		activeItems = cfg.ActiveVerificationTodoItemsByScope(scope)
	}

	// 记录未完成 TODO 的可读快照, 供直接回答引用.
	var summaryBuilder strings.Builder
	for _, item := range activeItems {
		content := strings.TrimSpace(item.Content)
		if content == "" {
			continue
		}
		summaryBuilder.WriteString("- ")
		summaryBuilder.WriteString(content)
		summaryBuilder.WriteString("\n")
	}
	r.Set(maxIterationInterruptFlagKey, true)
	if summary := strings.TrimSpace(summaryBuilder.String()); summary != "" {
		r.Set(maxIterationInterruptSummaryKey, summary)
	}

	// 把开放 TODO 批量关闭为 deferred: 复用与 todo_delta / 主循环兜底
	// 完全一致的单源 helper, 保证 store 更新 + todo_list_update 广播 + timeline
	// breadcrumb 字节级对齐.
	if cfg != nil && len(activeItems) > 0 {
		reason := "Host execution capacity ended after the recorded attempts; unfinished work is deferred until a later continuation."
		delta := aicommon.BuildDeferredDeltaForOpenTodos(activeItems, reason)
		if delta != nil {
			var timelineHook func(category, line string)
			if invoker := r.GetInvoker(); invoker != nil {
				timelineHook = func(category, line string) {
					invoker.AddToTimeline(category, line)
				}
			}
			aicommon.ApplyTodoDeltaAndEmit(
				cfg,
				r.GetEmitter(),
				task,
				scope,
				iterationCount,
				delta,
				timelineHook,
			)
		}
	}

	// 软性中断的单条 timeline 说明 (非 error 类别, 只报告一次).
	if invoker := r.GetInvoker(); invoker != nil {
		loopName := r.loopName
		if loopName == "" {
			loopName = "general-purpose"
		}
		msg := fmt.Sprintf(
			"[%v] host execution capacity ended and the task was paused (NOT a failure). %d unfinished TODO(s) were preserved as deferred with explicit reasons. A direct answer will summarize what remains; reply \"继续\" to resume, or give a new direction.",
			loopName, len(activeItems),
		)
		invoker.AddToTimeline("execution_paused", msg)
	}
}

func testIsFinished(task aicommon.AIStatefulTask) bool {
	return task.GetStatus() == aicommon.AITaskState_Completed || task.GetStatus() == aicommon.AITaskState_Aborted || task.GetStatus() == aicommon.AITaskState_Skipped
}

// ensureLoopDirectory initializes the loop directory metadata for artifact organization.
// It stores the task directory path and loop name prefix, which are used by
// GetLoopContentDir to construct flat content directories like:
//
//	task_{index}/loop_{name}_action_calls/
//	task_{index}/loop_{name}_prompts/
//	task_{index}/loop_{name}_data/
//
// This avoids the deep nesting of the old structure (task_{index}/loops/{name}/action_calls/).
func (r *ReActLoop) ensureLoopDirectory(task aicommon.AIStatefulTask) string {
	if utils.IsNil(r) || utils.IsNil(task) {
		return ""
	}
	workdir := r.config.GetOrCreateWorkDir()
	if workdir == "" {
		workdir = consts.GetDefaultBaseHomeDir()
	}
	taskIndex := task.GetIndex()
	if taskIndex == "" {
		taskIndex = "0"
	}
	loopName := r.loopName
	if loopName == "" {
		loopName = "unknown_loop"
	}

	taskSemanticId := task.GetSemanticIdentifier()
	taskDir := filepath.Join(workdir, aicommon.BuildTaskDirName(taskIndex, taskSemanticId))
	if err := os.MkdirAll(taskDir, 0755); err != nil {
		log.Errorf("failed to create task directory %s: %v", taskDir, err)
		return ""
	}

	loopPrefix := "loop_" + sanitizeActionFilename(loopName)
	r.Set("task_directory", taskDir)
	r.Set("loop_name_prefix", loopPrefix)

	// For backward compatibility: "loop_directory" now points to the flat data directory
	// for callers that write files directly into the loop directory.
	loopDataDir := filepath.Join(taskDir, loopPrefix+"_data")
	r.Set("loop_directory", loopDataDir)
	return loopDataDir
}

// GetLoopContentDir returns a flat directory for a specific content type within the loop.
// Format: task_{index}/loop_{name}_{contentType}/
// Example: task_1-3/loop_default_action_calls/
//
// The directory is created if it does not exist. This method can be called by any code
// that needs to organize loop-specific artifacts into categorized flat directories.
func (r *ReActLoop) GetLoopContentDir(contentType string) string {
	taskDir := r.Get("task_directory")
	prefix := r.Get("loop_name_prefix")

	if taskDir == "" || prefix == "" {
		// Metadata not initialized yet; try to initialize from current task
		task := r.GetCurrentTask()
		if task == nil {
			return ""
		}
		r.ensureLoopDirectory(task)
		taskDir = r.Get("task_directory")
		prefix = r.Get("loop_name_prefix")
	}

	if taskDir == "" || prefix == "" {
		return ""
	}

	dir := filepath.Join(taskDir, prefix+"_"+contentType)
	if err := os.MkdirAll(dir, 0755); err != nil {
		log.Errorf("failed to create loop content directory %s: %v", dir, err)
		return ""
	}
	return dir
}

func (r *ReActLoop) savePromptToFile(task aicommon.AIStatefulTask, iteration int, prompt string) {
	if utils.IsNil(r) || utils.IsNil(task) {
		return
	}
	emitter := r.GetEmitter()
	if emitter == nil {
		return
	}

	// Use flat loop content directory: task_{index}/loop_{name}_prompts/
	promptDir := r.GetLoopContentDir("prompts")
	if promptDir == "" {
		log.Errorf("failed to get loop content directory for prompts")
		return
	}

	filename := fmt.Sprintf("iteration_%d_prompt_%d.md", iteration, time.Now().Unix())
	filePath := filepath.Join(promptDir, filename)

	var content strings.Builder
	content.WriteString(fmt.Sprintf("# Iteration %d - Generated Prompt\n\n", iteration))
	content.WriteString(fmt.Sprintf("**Loop Name:** %s\n\n", r.loopName))
	content.WriteString(fmt.Sprintf("**Generated at:** %s\n\n", utils.DatetimePretty()))
	content.WriteString("---\n\n")
	content.WriteString(aiprojection.RedactNonce(prompt))

	if err := os.WriteFile(filePath, []byte(content.String()), 0644); err != nil {
		log.Errorf("failed to save prompt to file: %v", err)
		return
	}
	emitter.EmitPinFilename(filePath)
	log.Infof("saved prompt to file: %s", filePath)
}

func (r *ReActLoop) emitActionExecutionRecord(task aicommon.AIStatefulTask, action *aicommon.Action, iteration int, prompt string, callID ...string) {
	if utils.IsNil(r) || utils.IsNil(task) || utils.IsNil(action) {
		return
	}
	emitter := r.GetEmitter()
	if emitter == nil {
		return
	}

	// Use flat loop content directory: task_{index}/loop_{name}_action_calls/
	actionDir := r.GetLoopContentDir("action_calls")
	if actionDir == "" {
		log.Errorf("failed to get loop content directory for action_calls")
		return
	}

	actionName := action.Name()
	if actionName == "" {
		actionName = action.ActionType()
	}
	filename := fmt.Sprintf("%d_%s.md", iteration, sanitizeActionFilename(actionName))
	if len(callID) > 0 && callID[0] != "" {
		filename = fmt.Sprintf("%d_%s_%s.md", iteration, sanitizeActionFilename(actionName), sanitizeActionFilename(callID[0]))
	}
	filePath := filepath.Join(actionDir, filename)

	content := r.buildActionExecutionMarkdown(actionName, action.GetParams(), action.GetString("human_readable_thought"), prompt, r.isDebugModeEnabled())
	if err := os.WriteFile(filePath, []byte(content), 0644); err != nil {
		log.Errorf("failed to save action execution record to file: %v", err)
		return
	}
	emitter.EmitPinFilename(filePath)
	log.Infof("saved action execution record to file: %s", filePath)
}

func (r *ReActLoop) buildActionExecutionMarkdown(actionName string, params map[string]any, thought string, prompt string, includePrompt bool) string {
	var content strings.Builder
	content.WriteString("# Action Call Record\n\n")
	content.WriteString("## Action\n\n")
	content.WriteString("- Name: " + actionName + "\n")
	content.WriteString("- Human Readable Thought: " + thought + "\n\n")
	content.WriteString("## Params\n\n")
	content.WriteString("```json\n")
	content.WriteString(string(utils.Jsonify(params)))
	content.WriteString("\n```\n\n")
	if includePrompt {
		content.WriteString("## Prompt\n\n")
		content.WriteString("```\n")
		content.WriteString(aiprojection.RedactNonce(prompt))
		content.WriteString("\n```\n")
	}
	return content.String()
}

func (r *ReActLoop) isDebugModeEnabled() bool {
	// Check debug_mode variable first
	value := r.GetVariable("debug_mode")
	if value != nil {
		if enabled, ok := value.(bool); ok && enabled {
			return true
		}
		if strings.EqualFold(utils.InterfaceToString(value), "true") {
			return true
		}
	}
	return false
}

// extractToolNameFromAction 按优先级从 action 参数里抽取工具名，供执行历史使用。
// 字段优先级:
//  1. directly_call_tool_name 顶层
//  2. next_action.directly_call_tool_name (legacy 兼容)
//  3. require_tool_payload (require_tool 名称或名称数组)
//  4. tool_name / tool 通用兜底
//
// 全部命中为空返回空串, 表示该 action 不是 tool 调用类。
//
// 关键词: extractToolNameFromAction, tool_name 抽取优先级
func extractToolNameFromAction(action *aicommon.Action) string {
	names := extractToolNamesFromAction(action)
	if len(names) > 0 {
		return names[0]
	}
	return ""
}

// extractToolNamesFromAction 按模型声明顺序提取单次或批量工具名。批量字段只从
// canonical action object 解码，避免 ActionMaker 的扁平兼容字段把数组 item 串线。
func extractToolNamesFromAction(action *aicommon.Action) []string {
	if utils.IsNil(action) {
		return nil
	}
	params := action.GetParams()
	roots := []map[string]any{params}
	if nextAction := params.GetObject("next_action"); len(nextAction) > 0 {
		roots = append(roots, nextAction)
	}
	for _, root := range roots {
		if raw, ok := root["require_tool_payload"]; ok {
			if name, ok := raw.(string); ok && strings.TrimSpace(name) != "" {
				return []string{strings.TrimSpace(name)}
			}
			if items, ok := raw.([]any); ok {
				names := make([]string, 0, len(items))
				for _, item := range items {
					if name, ok := item.(string); ok && strings.TrimSpace(name) != "" {
						names = append(names, strings.TrimSpace(name))
					}
				}
				if len(names) > 0 {
					return names
				}
			}
		}
		for _, field := range []string{"directly_call_tool_params_group"} {
			raw, ok := root[field]
			if !ok || raw == nil {
				continue
			}
			encoded, err := json.Marshal(raw)
			if err != nil {
				continue
			}
			var items []struct {
				ToolName string `json:"tool_name"`
			}
			if err := json.Unmarshal(encoded, &items); err != nil {
				continue
			}
			names := make([]string, 0, len(items))
			for _, item := range items {
				if name := strings.TrimSpace(item.ToolName); name != "" {
					names = append(names, name)
				}
			}
			if len(names) > 0 {
				return names
			}
		}
	}
	if name := strings.TrimSpace(action.GetString("directly_call_tool_name")); name != "" {
		return []string{name}
	}
	nextAction := action.GetInvokeParams("next_action")
	if nextAction != nil {
		if name := strings.TrimSpace(nextAction.GetString("directly_call_tool_name")); name != "" {
			return []string{name}
		}
		if name := strings.TrimSpace(nextAction.GetString("tool_require_payload")); name != "" {
			return []string{name}
		}
	}
	if name := strings.TrimSpace(action.GetString("tool_require_payload")); name != "" {
		return []string{name}
	}
	if name := strings.TrimSpace(action.GetString("tool_name")); name != "" {
		return []string{name}
	}
	if name := strings.TrimSpace(action.GetString("tool")); name != "" {
		return []string{name}
	}
	return nil
}

func cloneActionParams(params map[string]any) map[string]any {
	if params == nil {
		return nil
	}
	encoded, err := json.Marshal(params)
	if err != nil {
		cloned := make(map[string]any, len(params))
		for key, value := range params {
			cloned[key] = value
		}
		return cloned
	}
	var cloned map[string]any
	if err := json.Unmarshal(encoded, &cloned); err != nil {
		cloned = make(map[string]any, len(params))
		for key, value := range params {
			cloned[key] = value
		}
	}
	return cloned
}

func sanitizeActionFilename(name string) string {
	result := ""
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			result += string(r)
		} else {
			result += "_"
		}
	}
	if result == "" {
		return "unknown"
	}
	return result
}
