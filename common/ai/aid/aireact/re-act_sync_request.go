package aireact

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aireact/reactloops"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"

	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

// handleSyncMessage 处理同步消息 - 现在仅作为分发器
func (r *ReAct) handleSyncMessage(event *ypb.AIInputEvent) error {
	switch event.SyncType {
	case SYNC_TYPE_QUEUE_INFO:
		return r.HandleSyncTypeQueueInfoEvent(event)
	case SYNC_TYPE_KNOWLEDGE:
		return r.HandleSyncTypeKnowledgeEvent(event)
	case SYNC_TYPE_REACT_JUMP_QUEUE:
		return r.HandleSyncTypeReactJumpQueueEvent(event)
	case SYNC_TYPE_REACT_CANCEL_CURRENT_TASK:
		return r.HandleSyncTypeReactCancelCurrentTaskEvent(event)
	case SYNC_TYPE_REACT_CANCEL_TASK:
		return r.HandleSyncTypeCancelTaskEvent(event)
	case SYNC_TYPE_REACT_REMOVE_TASK:
		return r.HandleSyncTypeReactRemoveTaskEvent(event)
	case SYNC_TYPE_REACT_CLEAR_TASK:
		return r.HandleSyncTypeReactClearTaskEvent(event)
	case SYNC_TYPE_RECOVERY_PLAN_AND_EXEC:
		return r.HandleSyncTypeRecoveryPlanAndExecEvent(event)
	case SYNC_TYPE_EXECUTE_DETACHED_PLAN:
		return r.HandleSyncTypeExecuteDetachedPlanEvent(event)
	case aicommon.SYNC_TYPE_CAPABILITY_INVENTORY:
		return r.HandleSyncTypeCapabilityInventoryEvent(event)
	case aicommon.SYNC_TYPE_PERCEPTION:
		return r.HandleSyncTypePerceptionEvent(event)
	case aicommon.SYNC_TYPE_SESSION_SNAPSHOT:
		return r.HandleSyncTypeSessionSnapshotEvent(event)
	case aicommon.SYNC_TYPE_TASK_SNAPSHOT:
		return r.HandleSyncTypeTaskSnapshotEvent(event)
	case aicommon.SYNC_TYPE_AGENT_POLICY_SNAPSHOT:
		return r.config.HandleSyncAgentPolicySnapshotEvent(event)
	case aicommon.SYNC_TYPE_ASYNC_EXECUTION:
		return r.HandleSyncTypeAsyncExecutionEvent(event)
	case aicommon.SYNC_TYPE_STOP_ASYNC_EXECUTION:
		return r.HandleSyncTypeStopAsyncExecutionEvent(event)
	case aicommon.SYNC_TYPE_CLOSE_BROWSER:
		return r.HandleSyncTypeCloseBrowserEvent(event)
	case aicommon.SYNC_TYPE_LOAD_SKILL:
		return r.HandleSyncTypeLoadSkillEvent(event)
	case aicommon.SYNC_TYPE_SKILL_LOADED:
		return r.HandleSyncTypeSkillLoadedEvent(event)
	case aicommon.SYNC_TYPE_SKILL_AVAILABLE:
		return r.HandleSyncTypeSkillAvailableEvent(event)
	case aicommon.SYNC_TYPE_SKILL_DETAIL:
		return r.HandleSyncTypeSkillDetailEvent(event)
	case SYNC_TYPE_AI_MINI_TASK:
		return r.HandleSyncTypeAIMiniTaskEvent(event)
	case SYNC_TYPE_ADD_TODO:
		return r.HandleSyncTypeAddTodoEvent(event)
	default:
		return fmt.Errorf("unsupported sync type: %s", event.SyncType)
	}
}

func (r *ReAct) RegisterReActSyncEvent() {
	r.config.InputEventManager.RegisterSyncCallback(SYNC_TYPE_QUEUE_INFO, r.HandleSyncTypeQueueInfoEvent)
	r.config.InputEventManager.RegisterSyncCallback(SYNC_TYPE_KNOWLEDGE, r.HandleSyncTypeKnowledgeEvent)
	r.config.InputEventManager.RegisterSyncCallback(SYNC_TYPE_REACT_JUMP_QUEUE, r.HandleSyncTypeReactJumpQueueEvent)
	r.config.InputEventManager.RegisterSyncCallback(SYNC_TYPE_REACT_CANCEL_CURRENT_TASK, r.HandleSyncTypeReactCancelCurrentTaskEvent)
	r.config.InputEventManager.RegisterSyncCallback(SYNC_TYPE_REACT_REMOVE_TASK, r.HandleSyncTypeReactRemoveTaskEvent)
	r.config.InputEventManager.RegisterSyncCallback(SYNC_TYPE_REACT_CLEAR_TASK, r.HandleSyncTypeReactClearTaskEvent)
	r.config.InputEventManager.RegisterSyncCallback(SYNC_TYPE_REACT_CANCEL_TASK, r.HandleSyncTypeCancelTaskEvent)
	r.config.InputEventManager.RegisterSyncCallback(SYNC_TYPE_RECOVERY_PLAN_AND_EXEC, r.HandleSyncTypeRecoveryPlanAndExecEvent)
	r.config.InputEventManager.RegisterSyncCallback(SYNC_TYPE_EXECUTE_DETACHED_PLAN, r.HandleSyncTypeExecuteDetachedPlanEvent)
	r.config.InputEventManager.RegisterSyncCallback(aicommon.SYNC_TYPE_CAPABILITY_INVENTORY, r.HandleSyncTypeCapabilityInventoryEvent)
	r.config.InputEventManager.RegisterSyncCallback(aicommon.SYNC_TYPE_PERCEPTION, r.HandleSyncTypePerceptionEvent)
	r.config.InputEventManager.RegisterSyncCallback(aicommon.SYNC_TYPE_SESSION_SNAPSHOT, r.HandleSyncTypeSessionSnapshotEvent)
	r.config.InputEventManager.RegisterSyncCallback(aicommon.SYNC_TYPE_TASK_SNAPSHOT, r.HandleSyncTypeTaskSnapshotEvent)
	r.config.InputEventManager.RegisterSyncCallback(aicommon.SYNC_TYPE_ASYNC_EXECUTION, r.HandleSyncTypeAsyncExecutionEvent)
	r.config.InputEventManager.RegisterSyncCallback(aicommon.SYNC_TYPE_STOP_ASYNC_EXECUTION, r.HandleSyncTypeStopAsyncExecutionEvent)
	r.config.InputEventManager.RegisterSyncCallback(aicommon.SYNC_TYPE_CLOSE_BROWSER, r.HandleSyncTypeCloseBrowserEvent)
	r.config.InputEventManager.RegisterSyncCallback(aicommon.SYNC_TYPE_LOAD_SKILL, r.HandleSyncTypeLoadSkillEvent)
	r.config.InputEventManager.RegisterSyncCallback(aicommon.SYNC_TYPE_SKILL_LOADED, r.HandleSyncTypeSkillLoadedEvent)
	r.config.InputEventManager.RegisterSyncCallback(aicommon.SYNC_TYPE_SKILL_AVAILABLE, r.HandleSyncTypeSkillAvailableEvent)
	r.config.InputEventManager.RegisterSyncCallback(aicommon.SYNC_TYPE_SKILL_DETAIL, r.HandleSyncTypeSkillDetailEvent)
	r.config.InputEventManager.RegisterSyncCallback(SYNC_TYPE_AI_MINI_TASK, r.HandleSyncTypeAIMiniTaskEvent)
	r.config.InputEventManager.RegisterSyncCallback(SYNC_TYPE_ADD_TODO, r.HandleSyncTypeAddTodoEvent)
}

func (r *ReAct) UnRegisterReActSyncEvent() {
	r.config.InputEventManager.UnRegisterSyncCallback(SYNC_TYPE_QUEUE_INFO)
	r.config.InputEventManager.UnRegisterSyncCallback(SYNC_TYPE_KNOWLEDGE)
	r.config.InputEventManager.UnRegisterSyncCallback(SYNC_TYPE_REACT_JUMP_QUEUE)
	r.config.InputEventManager.UnRegisterSyncCallback(SYNC_TYPE_REACT_CANCEL_CURRENT_TASK)
	r.config.InputEventManager.UnRegisterSyncCallback(SYNC_TYPE_REACT_REMOVE_TASK)
	r.config.InputEventManager.UnregisterMirrorOfAIInputEvent(SYNC_TYPE_REACT_CLEAR_TASK)
	r.config.InputEventManager.UnRegisterSyncCallback(SYNC_TYPE_REACT_CANCEL_TASK)
	r.config.InputEventManager.UnRegisterSyncCallback(SYNC_TYPE_RECOVERY_PLAN_AND_EXEC)
	r.config.InputEventManager.UnRegisterSyncCallback(SYNC_TYPE_EXECUTE_DETACHED_PLAN)
	r.config.InputEventManager.UnRegisterSyncCallback(aicommon.SYNC_TYPE_CAPABILITY_INVENTORY)
	r.config.InputEventManager.UnRegisterSyncCallback(aicommon.SYNC_TYPE_PERCEPTION)
	r.config.InputEventManager.UnRegisterSyncCallback(aicommon.SYNC_TYPE_SESSION_SNAPSHOT)
	r.config.InputEventManager.UnRegisterSyncCallback(aicommon.SYNC_TYPE_TASK_SNAPSHOT)
	r.config.InputEventManager.UnRegisterSyncCallback(aicommon.SYNC_TYPE_ASYNC_EXECUTION)
	r.config.InputEventManager.UnRegisterSyncCallback(aicommon.SYNC_TYPE_STOP_ASYNC_EXECUTION)
	r.config.InputEventManager.UnRegisterSyncCallback(aicommon.SYNC_TYPE_CLOSE_BROWSER)
	r.config.InputEventManager.UnRegisterSyncCallback(aicommon.SYNC_TYPE_LOAD_SKILL)
	r.config.InputEventManager.UnRegisterSyncCallback(aicommon.SYNC_TYPE_SKILL_LOADED)
	r.config.InputEventManager.UnRegisterSyncCallback(aicommon.SYNC_TYPE_SKILL_AVAILABLE)
	r.config.InputEventManager.UnRegisterSyncCallback(aicommon.SYNC_TYPE_SKILL_DETAIL)
	r.config.InputEventManager.UnRegisterSyncCallback(SYNC_TYPE_AI_MINI_TASK)
	r.config.InputEventManager.UnRegisterSyncCallback(SYNC_TYPE_ADD_TODO)
}

func (r *ReAct) HandleSyncTypeQueueInfoEvent(event *ypb.AIInputEvent) error {
	// 获取队列信息并通过事件发送
	queueInfo := r.GetQueueInfo()
	// 通过 Emitter 发送队列信息事件
	r.EmitSyncEvent("queue_info", queueInfo, event.SyncID)
	return nil
}

func (r *ReAct) HandleSyncTypeKnowledgeEvent(event *ypb.AIInputEvent) error {
	// 同步某个任务已经获取到的知识
	taskID := r.GetCurrentTask().GetId() // 默认使用当前任务ID
	if r.config.EnhanceKnowledgeManager == nil {
		// 检查知识管理器是否配置, 如果没有则报错记录但不会返回错误
		r.EmitError("knowledge manager is not configured")
		return nil
	}
	if event.SyncJsonInput != "" {
		var params map[string]interface{}
		if err := json.Unmarshal([]byte(event.SyncJsonInput), &params); err == nil {
			if id, ok := params["taskid"].(string); ok && id != "" {
				taskID = id
			}
		}
	}
	knowledgeList := r.config.EnhanceKnowledgeManager.GetKnowledgeByTaskID(taskID)
	if len(knowledgeList) <= 0 {
		log.Error("no knowledge found")
	}
	r.EmitKnowledgeListAboutTask(taskID, knowledgeList, event.SyncID)
	return nil
}

func (r *ReAct) HandleSyncTypeRecoveryPlanAndExecEvent(event *ypb.AIInputEvent) error {
	sessionID := r.config.PersistentSessionId
	coordinatorID := ""
	startTaskID := ""
	if event.SyncJsonInput != "" {
		var params map[string]interface{}
		if err := json.Unmarshal([]byte(event.SyncJsonInput), &params); err != nil {
			r.EmitSyncEventError("recover_plan_and_exec", fmt.Errorf("failed to parse recovery params: %v", err), event.SyncID)
			return nil
		}
		if sid, ok := params["session_id"].(string); ok && sid != "" {
			sessionID = sid
		}
		if cid, ok := params["coordinator_id"].(string); ok && cid != "" {
			coordinatorID = cid
		}
		if id, ok := params["start_task_id"].(string); ok && id != "" {
			startTaskID = id
		}
	}
	if coordinatorID == "" {
		r.EmitSyncEventError("recover_plan_and_exec", errors.New("coordinator_id is empty"), event.SyncID)
		return nil
	}
	db := r.config.GetDB()
	if db == nil {
		r.EmitSyncEventError("recover_plan_and_exec", errors.New("db is nil"), event.SyncID)
		return nil
	}
	record, err := yakit.GetAISessionPlanAndExecByCoordinatorID(db, coordinatorID)
	if err != nil || record == nil || record.TaskTree == "" {
		if err == nil {
			err = errors.New("no plan-exec recovery data")
		}
		r.EmitSyncEventError("recover_plan_and_exec", err, event.SyncID)
		return nil
	}
	if record.SessionID != "" && record.SessionID != sessionID {
		r.EmitSyncEventError("recover_plan_and_exec", errors.New("session_id mismatch for plan recovery"), event.SyncID)
		return nil
	}
	if _, err := r.coordinatorChannel(coordinatorID); err != nil {
		r.EmitSyncEventError("recover_plan_and_exec", err, event.SyncID)
		return nil
	}

	// Create a recovery task and enqueue it so the QueueProcessor
	// handles it serially alongside normal free-input tasks.
	userInput := extractRecoveryTaskUserInput(record)
	recoveryTask := aicommon.NewStatefulTaskBase(
		formatRecoveryTaskID(coordinatorID),
		userInput,
		r.config.GetContext(),
		r.Emitter,
	)
	recoveryTask.SetTaskKind(aicommon.AITaskKind_Recovery)
	recoveryTask.SetRecoveryData(&aicommon.RecoveryTaskData{
		CoordinatorID: coordinatorID,
		StartTaskID:   startTaskID,
	})
	recoveryTask.SetStatus(aicommon.AITaskState_Queueing)
	if err := r.taskQueue.Append(recoveryTask); err != nil {
		r.EmitSyncEventError("recover_plan_and_exec", err, event.SyncID)
		return nil
	}
	r.EmitSyncEvent("recover_plan_and_exec", map[string]interface{}{
		"started":        true,
		"session_id":     sessionID,
		"coordinator_id": coordinatorID,
		"start_task_id":  startTaskID,
	}, event.SyncID)
	return nil
}

func (r *ReAct) HandleSyncTypeCancelTaskEvent(event *ypb.AIInputEvent) error {
	sendError := func(err error) {
		r.EmitSyncEventError(event.SyncID, err, event.SyncID)
		log.Error(err)
	}

	var targetTaskId string
	if event.SyncJsonInput != "" {
		var params map[string]interface{}
		if err := json.Unmarshal([]byte(event.SyncJsonInput), &params); err != nil {
			sendError(fmt.Errorf("failed to parse jump queue parameters: %v", err))
			return nil
		}

		if taskId, ok := params["task_id"].(string); ok && taskId != "" {
			targetTaskId = taskId
		} else {
			sendError(errors.New("task_id is required for jump queue operation"))
			return nil
		}
	} else {
		sendError(errors.New("SyncJsonInput is required for jump queue operation"))
		return nil
	}

	if targetTaskId == "" {
		sendError(errors.New("task_id is required for cancel task operation"))
		return nil
	}
	getTaskById := func(taskId string) aicommon.AIStatefulTask {
		for _, task := range r.GetRuntimeTasks() {
			if task.GetId() == taskId {
				return task
			}
		}
		return nil
	}
	targetTask := getTaskById(targetTaskId)
	if targetTask == nil {
		sendError(errors.New("no task to cancel"))
		return nil
	}
	if targetTask.IsFinished() {
		sendError(errors.New("task already finished"))
		return nil
	}

	log.Infof("cancelling task: %s", targetTaskId)

	r.CancelTask(targetTask, event)
	// 设置任务状态为 Aborted
	return nil
}

func (r *ReAct) HandleSyncTypeReactJumpQueueEvent(event *ypb.AIInputEvent) error {
	// 插队任务：将指定 task_id 的任务移动到队列最前面，并取消当前任务
	targetTaskId, err := parseQueueControlTaskID(event)
	if err != nil {
		r.emitQueueControlFailure(event, err, QueueControlErrorInvalidRequest)
		return nil
	}

	log.Infof("attempting to jump queue for task: %s", targetTaskId)

	// 尝试将指定任务移动到队列最前面
	taskMoved := r.taskQueue.MoveTaskToFirst(targetTaskId)
	if !taskMoved {
		code, failure := r.queueControlTargetFailure("jump it to the front", targetTaskId)
		r.emitQueueControlFailure(event, failure, code)
		return nil
	}

	// 取消当前正在执行的任务（如果有的话）
	currentTask := r.GetCurrentTask()
	if currentTask != nil {
		log.Infof("cancelling current task %s to allow jump queue for task %s", currentTask.GetId(), targetTaskId)

		// 标记为用户主动取消，阻止 abort 覆盖为 Aborted
		currentTask.SetUserCancelled()
		// 调用任务的 Cancel 方法，这会取消任务的 context
		currentTask.Cancel(fmt.Sprintf("jump_queue: cancelled to allow task %s to run first; do NOT re-dispatch or retry this cancelled sub agent", targetTaskId))
		r.StopAsyncExecutionsForTask(currentTask.GetId())

		// 设置任务状态为 Aborted（插队场景设 Aborted 而非 Skipped）
		currentTask.SetStatus(aicommon.AITaskState_Aborted)

		// 发送任务取消事件
		r.EmitSyncEvent(REACT_TASK_cancelled, map[string]interface{}{
			"task_id":      currentTask.GetId(),
			"user_input":   currentTask.GetUserInput(),
			"cancelled_at": time.Now(),
			"reason":       "jump_queue",
		}, event.SyncID)

		log.Infof("current task %s has been cancelled for jump queue", currentTask.GetId())
	}

	// 发送插队成功事件
	queueInfo := r.GetQueueInfo()
	r.EmitSyncEvent("react_task_jumped_queue", map[string]interface{}{
		"jumped_task_id": targetTaskId,
		"jumped_at":      time.Now(),
		"queue_info":     queueInfo,
	}, event.SyncID)

	log.Infof("task %s has successfully jumped to front of queue", targetTaskId)
	return nil
}

func (r *ReAct) CancelTask(task aicommon.AIStatefulTask, event *ypb.AIInputEvent) {
	r.StopAsyncExecutionsForTask(task.GetId())
	if task.IsAsyncMode() {
		task.SetAsyncDeferCallback(func(err error) {
			// 发送任务取消事件
			r.EmitSyncEvent("react_task_cancelled", map[string]interface{}{
				"task_id":      task.GetId(),
				"user_input":   task.GetUserInput(),
				"cancelled_at": time.Now(),
			}, event.SyncID)
			// 设置任务状态为 Skipped（用户主动取消）
			task.SetStatus(aicommon.AITaskState_Skipped)
		})
		// 标记为用户主动取消，阻止 abort 覆盖为 Aborted
		task.SetUserCancelled()
		// 调用任务的 Cancel 方法，这会取消任务的 context
		task.Cancel("user requested cancellation; do NOT re-dispatch or retry this cancelled sub agent")
	} else {
		// 标记为用户主动取消，阻止 abort 覆盖为 Aborted
		task.SetUserCancelled()
		task.Cancel("user requested cancellation; do NOT re-dispatch or retry this cancelled sub agent")
		r.EmitSyncEvent("react_task_cancelled", map[string]interface{}{
			"task_id":      task.GetId(),
			"user_input":   task.GetUserInput(),
			"cancelled_at": time.Now(),
		}, event.SyncID)
		// 设置任务状态为 Skipped（用户主动取消）
		task.SetStatus(aicommon.AITaskState_Skipped)
	}
}

func (r *ReAct) HandleSyncTypeReactCancelCurrentTaskEvent(event *ypb.AIInputEvent) error {
	// 中断当前正在执行的任务
	currentTask := r.getProcessingRuntimeTask()
	if currentTask == nil {
		// Pure-invoker callers and legacy tests may not populate RuntimeTasks.
		currentTask = r.GetCurrentTask()
	}
	if currentTask == nil {
		r.EmitError("no current task to cancel")
		return nil
	}

	r.CancelTask(currentTask, event)

	log.Infof("current task %s has been cancelled", currentTask.GetId())
	return nil
}

// parseQueueControlTaskID extracts the required target task_id from a queue
// control request.
func parseQueueControlTaskID(event *ypb.AIInputEvent) (string, error) {
	if event.SyncJsonInput == "" {
		return "", errors.New("SyncJsonInput is required for queue control operation")
	}
	var params map[string]interface{}
	if err := json.Unmarshal([]byte(event.SyncJsonInput), &params); err != nil {
		return "", fmt.Errorf("failed to parse queue control parameters: %v", err)
	}
	taskID, _ := params["task_id"].(string)
	if taskID == "" {
		return "", errors.New("task_id is required for queue control operation")
	}
	return taskID, nil
}

// findQueueControlRuntimeTask reports whether the target already left the queue
// and is owned by the runtime. Queue controls must answer on the command's sync
// ID either way; the client needs to distinguish a consumed message from an
// unknown identifier.
func (r *ReAct) findQueueControlRuntimeTask(taskID string) aicommon.AIStatefulTask {
	for _, task := range r.GetRuntimeTasks() {
		if task != nil && task.GetId() == taskID {
			return task
		}
	}
	return nil
}

func (r *ReAct) queueControlTargetFailure(operation, taskID string) (string, error) {
	if r.taskQueue.IsTaskInDequeueHandoff(taskID) {
		return QueueControlErrorTaskAlreadyConsumed, fmt.Errorf("task %s is already running; cannot %s", taskID, operation)
	}
	if task := r.findQueueControlRuntimeTask(taskID); task != nil {
		return QueueControlErrorTaskAlreadyConsumed, fmt.Errorf("task %s is already running; cannot %s", taskID, operation)
	}
	return QueueControlErrorTaskNotFound, fmt.Errorf("task %s is not in the queue; cannot %s", taskID, operation)
}

// emitQueueControlFailure answers a lost queue control on its own sync ID and
// carries the authoritative queue snapshot, so the client can clear a stale
// row and report the real outcome instead of timing out.
func (r *ReAct) emitQueueControlFailure(event *ypb.AIInputEvent, err error, code string) {
	payload := r.GetQueueInfo()
	payload["success"] = false
	payload["error"] = err.Error()
	payload["error_code"] = code
	log.Warnf("queue control failed: %v (code=%s)", err, code)
	_, _ = r.EmitSyncEvent(SYNC_TYPE_QUEUE_INFO, payload, event.SyncID)
}

func (r *ReAct) HandleSyncTypeReactRemoveTaskEvent(event *ypb.AIInputEvent) error {
	// 移除任务：从队列中移除指定 task_id 的任务
	targetTaskId, err := parseQueueControlTaskID(event)
	if err != nil {
		r.emitQueueControlFailure(event, err, QueueControlErrorInvalidRequest)
		return nil
	}

	log.Infof("attempting to remove task: %s", targetTaskId)

	// 尝试从队列中移除指定任务
	taskRemoved := r.taskQueue.RemoveTask(targetTaskId)
	if !taskRemoved {
		code, failure := r.queueControlTargetFailure("remove it", targetTaskId)
		r.emitQueueControlFailure(event, failure, code)
		return nil
	}

	log.Infof("task %s has been successfully removed from queue", targetTaskId)

	// 发送队列信息更新事件（调用拆分后的队列信息 handler）
	return r.HandleSyncTypeQueueInfoEvent(&ypb.AIInputEvent{
		IsSyncMessage: true,
		SyncType:      SYNC_TYPE_QUEUE_INFO,
		SyncID:        event.SyncID,
	})
}

func (r *ReAct) HandleSyncTypeReactClearTaskEvent(event *ypb.AIInputEvent) error {
	r.taskQueue.Clear()
	r.EmitSyncEvent(REACT_TASK_clear, fmt.Sprintf("clear react tas queue at %s", time.Now().String()), event.SyncID)
	return nil
}

func (r *ReAct) HandleSyncTypeCapabilityInventoryEvent(event *ypb.AIInputEvent) error {
	payload := reactloops.BuildCapabilityInventoryPayload(r.config, r.GetCurrentLoop())
	taskIndex := aicommon.BuildVerificationTodoScope(r.GetCurrentTask()).TaskIndex
	_, _ = r.EmitSyncJSONWithTaskIndex(schema.EVENT_TYPE_STRUCTURED, aicommon.CapabilityInventoryNodeID, payload, event.SyncID, taskIndex)
	return nil
}

func (r *ReAct) HandleSyncTypePerceptionEvent(event *ypb.AIInputEvent) error {
	var state *reactloops.PerceptionState
	if loop := r.GetCurrentLoop(); loop != nil {
		state = loop.GetPerceptionState()
	}
	_, _ = r.EmitSyncJSON(schema.EVENT_TYPE_PERCEPTION, "perception", perceptionStateToSyncPayload(state), event.SyncID)
	return nil
}

func (r *ReAct) HandleSyncTypeSessionSnapshotEvent(event *ypb.AIInputEvent) error {
	snapshot := reactloops.BuildSessionSnapshot(r.config, r.GetCurrentLoop(), r.GetCurrentTask())
	taskIndex := aicommon.BuildVerificationTodoScope(r.GetCurrentTask()).TaskIndex
	_, _ = r.EmitSyncJSONWithTaskIndex(schema.EVENT_TYPE_STRUCTURED, aicommon.SessionSnapshotNodeID, snapshot, event.SyncID, taskIndex)
	return nil
}

func (r *ReAct) HandleSyncTypeTaskSnapshotEvent(event *ypb.AIInputEvent) error {
	if event == nil {
		return errors.New("task snapshot sync event is nil")
	}
	emitError := func(err error) error {
		_, emitErr := r.EmitSyncEventError(aicommon.SessionTaskSnapshotNodeID, err, event.SyncID)
		return emitErr
	}
	var params struct {
		TaskID string `json:"task_id"`
	}
	if err := json.Unmarshal([]byte(event.SyncJsonInput), &params); err != nil {
		return emitError(fmt.Errorf("parse task snapshot sync input: %w", err))
	}
	params.TaskID = strings.TrimSpace(params.TaskID)
	if params.TaskID == "" {
		return emitError(errors.New("task_id is required"))
	}
	snapshot := r.config.GetSessionTaskSnapshot(params.TaskID)
	if snapshot == nil {
		return emitError(fmt.Errorf("task snapshot %q not found", params.TaskID))
	}
	_, _ = r.EmitSyncJSONWithTaskIndex(
		schema.EVENT_TYPE_STRUCTURED,
		aicommon.SessionTaskSnapshotNodeID,
		snapshot,
		event.SyncID,
		snapshot.TaskIndex,
	)
	return nil
}

func (r *ReAct) HandleSyncTypeCloseBrowserEvent(event *ypb.AIInputEvent) error {
	browserID := parseCloseBrowserSyncID(event)
	closed := make([]string, 0)
	var firstErr error

	if browserID != "" {
		if err := r.CloseBrowserSession(browserID); err != nil {
			firstErr = err
		} else {
			closed = append(closed, browserID)
		}
	} else {
		for _, id := range r.ListTrackedBrowserSessionIDs() {
			if err := r.CloseBrowserSession(id); err != nil {
				if firstErr == nil {
					firstErr = err
				}
				log.Warnf("close browser session %q via sync request failed: %v", id, err)
				continue
			}
			closed = append(closed, id)
		}
	}

	response := map[string]interface{}{
		"closed_browser_ids":   closed,
		"background_processes": r.config.BuildSessionSnapshotBackgroundProcesses(),
	}
	if firstErr != nil {
		response["error"] = firstErr.Error()
	}
	_, _ = r.EmitSyncJSON(schema.EVENT_TYPE_STRUCTURED, "close_browser", response, event.SyncID)
	reactloops.EmitSessionSnapshot(r.config, r.GetCurrentLoop(), r.GetCurrentTask())
	return nil
}

func parseCloseBrowserSyncID(event *ypb.AIInputEvent) string {
	if event == nil || event.SyncJsonInput == "" {
		return ""
	}
	var params map[string]interface{}
	if err := json.Unmarshal([]byte(event.SyncJsonInput), &params); err != nil {
		return ""
	}
	for _, key := range []string{"browser_id", "process_id", "id"} {
		if raw, ok := params[key]; ok {
			if id := strings.TrimSpace(fmt.Sprint(raw)); id != "" && id != "<nil>" {
				return id
			}
		}
	}
	return ""
}

func perceptionStateToSyncPayload(state *reactloops.PerceptionState) map[string]any {
	if state == nil {
		return map[string]any{"state": nil}
	}
	return map[string]any{
		"state": map[string]any{
			"topics":           state.Topics,
			"keywords":         state.Keywords,
			"summary":          state.OneLinerSummary,
			"confidence":       state.ConfidenceLevel,
			"changed":          state.Changed,
			"epoch":            state.Epoch,
			"last_trigger":     state.LastTrigger,
			"last_update_at":   state.LastUpdateAt.Unix(),
			"prev_topics_hash": state.PrevTopicsHash,
			"intent_shift":     state.IntentShift,
		},
	}
}
