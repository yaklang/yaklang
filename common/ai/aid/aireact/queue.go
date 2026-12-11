package aireact

import (
	"container/list"
	"sync"

	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
)

var (
	REACT_TASK_cancelled = "react_task_cancelled"
	REACT_TASK_enqueue   = "react_task_enqueue"
	REACT_TASK_dequeue   = "react_task_dequeue"
	REACT_TASK_clear     = "react_task_cleared"
)

func (r *ReAct) emitReActTaskStructured(t aicommon.AIStatefulTask, nodeId string, payload map[string]interface{}) {
	if t == nil || r == nil {
		return
	}
	emitter := t.GetEmitter()
	if emitter == nil && r.Emitter != nil {
		// Fallback for tasks without a dedicated emitter (e.g. unit tests).
		emitter = r.Emitter.PushEventProcesser(func(event *schema.AiOutputEvent) *schema.AiOutputEvent {
			if event != nil {
				event.TaskId = t.GetId()
				event.TaskUUID = t.GetUUID()
			}
			return event
		})
	}
	if emitter == nil {
		return
	}
	_, _ = emitter.EmitStructured(nodeId, payload)
}

func (r *ReAct) EmitEnqueueReActTask(t aicommon.AIStatefulTask) {
	if t == nil {
		return
	}
	if r.taskQueue == nil {
		log.Warnf("ReAct task queue is not initialized, cannot emit enqueue event for task [%s]", t.GetId())
		return
	}
	r.emitReActTaskStructured(t, REACT_TASK_enqueue, map[string]interface{}{
		"react_task_id":               t.GetId(),
		"react_task_input":            t.GetUserInput(),
		"react_task_user_input_uuid":  t.GetUserInputUUID(),
		"react_task_input_source":     t.GetInputSource(),
		"react_task_schedule_uuid":    t.GetScheduleUUID(),
		"react_task_schedule_name":    t.GetScheduleName(),
		"react_task_scheduled_at":     t.GetScheduledAt(),
		"react_task_schedule_trigger": t.GetScheduleTrigger(),
		"is_recovery":                 t.GetTaskKind() == aicommon.AITaskKind_Recovery,
		"queue_len":                   r.taskQueue.Len(),
	})
}

func (r *ReAct) EmitDequeueReActTask(t aicommon.AIStatefulTask, reason string) {
	if t == nil {
		return
	}
	if r.taskQueue == nil {
		log.Warnf("ReAct task queue is not initialized, cannot emit dequeue event for task [%s]", t.GetId())
		return
	}
	r.emitReActTaskStructured(t, REACT_TASK_dequeue, map[string]interface{}{
		"react_task_id":               t.GetId(),
		"react_task_input":            t.GetUserInput(),
		"react_task_user_input_uuid":  t.GetUserInputUUID(),
		"react_task_input_source":     t.GetInputSource(),
		"react_task_schedule_uuid":    t.GetScheduleUUID(),
		"react_task_schedule_name":    t.GetScheduleName(),
		"react_task_scheduled_at":     t.GetScheduledAt(),
		"react_task_schedule_trigger": t.GetScheduleTrigger(),
		"is_recovery":                 t.GetTaskKind() == aicommon.AITaskKind_Recovery,
		"reason":                      reason,
		"queue_len":                   r.taskQueue.Len(),
		"focus_mode":                  t.GetFocusMode(),
	})
}

// taskEnqueueHook 定义任务预处理钩子函数类型
// 钩子函数可以修改任务状态，返回值决定是否继续入队
type taskEnqueueHook func(task aicommon.AIStatefulTask) (shouldQueue bool, err error)

type taskDequeueHook func(task aicommon.AIStatefulTask, reason string)

// TaskQueue 任务队列结构
type TaskQueue struct {
	mutex          sync.RWMutex
	queue          *list.List        // 使用链表实现队列
	dequeueHooks   []taskDequeueHook // 取消入队钩子集合
	enqueueHook    []taskEnqueueHook // 预处理钩子集合
	queueName      string            // 队列名称，用于日志记录
	dequeuedTaskID string            // GetFirst 已摘除、尚未发布到 RuntimeTasks 的任务
}

// NewTaskQueue 创建新的任务队列
func NewTaskQueue(name string) *TaskQueue {
	return &TaskQueue{
		queue:        list.New(),
		enqueueHook:  make([]taskEnqueueHook, 0),
		dequeueHooks: make([]taskDequeueHook, 0),
		queueName:    name,
	}
}

func (tq *TaskQueue) Len() int {
	if tq == nil {
		return 0
	}
	tq.mutex.RLock()
	defer tq.mutex.RUnlock()
	return tq.queue.Len()
}

// executeHooks 执行所有预处理钩子
func (tq *TaskQueue) executeHooks(task aicommon.AIStatefulTask) (bool, error) {
	tq.mutex.RLock()
	hooks := append([]taskEnqueueHook(nil), tq.enqueueHook...)
	tq.mutex.RUnlock()

	for _, hook := range hooks {
		shouldQueue, err := hook(task)
		if err != nil {
			log.Errorf("Task queue hook execution failed: %v", err)
			return false, err
		}
		if !shouldQueue {
			log.Infof("Task [%s] was filtered out by hook", task.GetId())
			return false, nil
		}
	}
	return true, nil
}

// executeDequeueHooks 执行所有出队钩子 warning 不要在再有锁的情况下调用这个函数
func (tq *TaskQueue) executeDequeueHooks(task aicommon.AIStatefulTask, reason string) (bool, error) {
	tq.mutex.RLock()
	hooks := append([]taskDequeueHook(nil), tq.dequeueHooks...)
	tq.mutex.RUnlock()

	for _, hook := range hooks {
		hook(task, reason)
	}
	return true, nil
}

// GetFirst 获取并移除队列中的第一个任务
func (tq *TaskQueue) GetFirst() aicommon.AIStatefulTask {
	tq.mutex.Lock()
	front := tq.queue.Front()
	if front == nil {
		tq.mutex.Unlock()
		return nil
	}

	task := front.Value.(aicommon.AIStatefulTask)
	tq.queue.Remove(front)
	// Publish the hand-off marker in the same critical section that removes the
	// task. A concurrent queue control must be able to tell that this task was
	// claimed even while dequeue hooks run and before RuntimeTasks publishes it.
	tq.dequeuedTaskID = task.GetId()
	tq.mutex.Unlock()

	// The task must be removed atomically, but hooks must run after releasing the
	// queue lock. ReAct's dequeue hook emits queue_len via Len(), and arbitrary
	// user hooks may also inspect or mutate the queue.
	shouldDequeue, err := tq.executeDequeueHooks(task, "normal")
	if err != nil {
		log.Errorf("Task dequeue hook failed: %v", err)
		tq.FinishDequeueHandoff(task.GetId())
		return nil
	}
	if !shouldDequeue {
		tq.FinishDequeueHandoff(task.GetId())
		return nil
	}

	log.Debugf("Task queue [%s]: dequeued task [%s]", tq.queueName, task.GetId())
	return task
}

// IsTaskInDequeueHandoff reports whether GetFirst has removed the task from the
// queue and it has not yet been published to RuntimeTasks. Queue controls use
// this to distinguish a consumed task from an unknown identifier even while
// dequeue hooks are still running.
func (tq *TaskQueue) IsTaskInDequeueHandoff(taskID string) bool {
	if tq == nil || taskID == "" {
		return false
	}
	tq.mutex.RLock()
	defer tq.mutex.RUnlock()
	return tq.dequeuedTaskID == taskID
}

// FinishDequeueHandoff clears the marker once the dequeued task is visible to
// the runtime. Clearing after runtime publication keeps control failures
// race-free: they see either the marker or the runtime task.
func (tq *TaskQueue) FinishDequeueHandoff(taskID string) {
	if tq == nil {
		return
	}
	tq.mutex.Lock()
	defer tq.mutex.Unlock()
	if tq.dequeuedTaskID == taskID {
		tq.dequeuedTaskID = ""
	}
}

// Append 将任务添加到队列末尾
func (tq *TaskQueue) Append(task aicommon.AIStatefulTask) error {
	if task == nil {
		return nil
	}

	// 执行预处理钩子
	shouldQueue, err := tq.executeHooks(task)
	if err != nil {
		return err
	}
	if !shouldQueue {
		return nil
	}

	tq.mutex.Lock()
	defer tq.mutex.Unlock()

	tq.queue.PushBack(task)
	log.Debugf("Task queue [%s]: enqueued task [%s] at end", tq.queueName, task.GetId())
	return nil
}

// PrependToFirst 将任务插队到队列最前面
func (tq *TaskQueue) PrependToFirst(task aicommon.AIStatefulTask) error {
	if task == nil {
		return nil
	}

	// 执行预处理钩子
	shouldQueue, err := tq.executeHooks(task)
	if err != nil {
		return err
	}
	if !shouldQueue {
		return nil
	}

	tq.mutex.Lock()
	defer tq.mutex.Unlock()

	tq.queue.PushFront(task)
	log.Debugf("Task queue [%s]: prepended task [%s] to front", tq.queueName, task.GetId())
	return nil
}

// GetQueueingTasks 获取所有排队中的任务（不移除）
func (tq *TaskQueue) GetQueueingTasks() []aicommon.AIStatefulTask {
	tq.mutex.RLock()
	defer tq.mutex.RUnlock()

	tasks := make([]aicommon.AIStatefulTask, 0, tq.queue.Len())
	for e := tq.queue.Front(); e != nil; e = e.Next() {
		tasks = append(tasks, e.Value.(aicommon.AIStatefulTask))
	}

	return tasks
}

// GetQueueingCount 获取队列中任务的数量
func (tq *TaskQueue) GetQueueingCount() int {
	tq.mutex.RLock()
	defer tq.mutex.RUnlock()

	return tq.queue.Len()
}

// AddEnqueueHook 添加预处理钩子
func (tq *TaskQueue) AddEnqueueHook(hook taskEnqueueHook) {
	tq.mutex.Lock()
	defer tq.mutex.Unlock()

	tq.enqueueHook = append(tq.enqueueHook, hook)
	log.Debugf("Task queue [%s]: added new enqueue hook", tq.queueName)
}

// AddDequeueHook 添加出队钩子
func (tq *TaskQueue) AddDequeueHook(hook taskDequeueHook) {
	tq.mutex.Lock()
	defer tq.mutex.Unlock()

	tq.dequeueHooks = append(tq.dequeueHooks, hook)
	log.Debugf("Task queue [%s]: added new remove from queue hook", tq.queueName)
}

// ClearHooks 清除所有预处理钩子
func (tq *TaskQueue) ClearHooks() {
	tq.mutex.Lock()
	defer tq.mutex.Unlock()

	tq.enqueueHook = make([]taskEnqueueHook, 0)
	log.Debugf("Task queue [%s]: cleared all enqueueHook", tq.queueName)
}

// ClearRemoveFromQueueHooks 清除所有出队钩子
func (tq *TaskQueue) ClearRemoveFromQueueHooks() {
	tq.mutex.Lock()
	defer tq.mutex.Unlock()

	tq.dequeueHooks = make([]taskDequeueHook, 0)
	log.Debugf("Task queue [%s]: cleared all dequeueHooks", tq.queueName)
}

func cancelRemovedTask(task aicommon.AIStatefulTask, reason string) {
	task.SetUserCancelled()
	task.Cancel(reason)
	task.SetStatus(aicommon.AITaskState_Skipped)
}

// Clear 清空队列中的所有任务
func (tq *TaskQueue) Clear() {
	tq.mutex.Lock()
	removed := tq.queue
	tq.queue = list.New()
	tq.mutex.Unlock()

	// Detach the whole queue before emitting lifecycle events. Event handlers
	// may re-enter the queue, and newly queued tasks must survive this clear.
	for e := removed.Front(); e != nil; e = e.Next() {
		task := e.Value.(aicommon.AIStatefulTask)
		cancelRemovedTask(task, "user cleared task queue")
	}
	log.Infof("Task queue [%s]: cleared %d tasks", tq.queueName, removed.Len())
}

// IsEmpty 检查队列是否为空
func (tq *TaskQueue) IsEmpty() bool {
	tq.mutex.RLock()
	defer tq.mutex.RUnlock()

	return tq.queue.Len() == 0
}

// PeekFirst 查看队列第一个任务但不移除
func (tq *TaskQueue) PeekFirst() aicommon.AIStatefulTask {
	tq.mutex.RLock()
	defer tq.mutex.RUnlock()

	front := tq.queue.Front()
	if front == nil {
		return nil
	}

	return front.Value.(aicommon.AIStatefulTask)
}

// GetQueueName 获取队列名称
func (tq *TaskQueue) GetQueueName() string {
	return tq.queueName
}

// 预定义的常用Hook函数

// TaskDuplicateFilter 创建一个过滤重复任务的Hook
// 基于任务ID进行去重
func TaskDuplicateFilter() taskEnqueueHook {
	taskIds := make(map[string]bool)
	return func(task aicommon.AIStatefulTask) (bool, error) {
		id := task.GetId()
		if taskIds[id] {
			log.Infof("Duplicate task filtered: %s", id)
			return false, nil
		}
		taskIds[id] = true
		return true, nil
	}
}

// TaskPriorityFilter 创建一个基于任务优先级的Hook
// 可以根据任务属性设置优先级规则
func TaskPriorityFilter(allowedIds []string) taskEnqueueHook {
	allowedMap := make(map[string]bool)
	for _, id := range allowedIds {
		allowedMap[id] = true
	}

	return func(task aicommon.AIStatefulTask) (bool, error) {
		if len(allowedMap) == 0 {
			return true, nil // 如果没有限制，允许所有任务
		}

		id := task.GetId()
		allowed := allowedMap[id]
		if !allowed {
			log.Infof("Task [%s] filtered by priority filter", id)
		}
		return allowed, nil
	}
}

// TaskLogger 创建一个记录任务信息的Hook
func TaskLogger() taskEnqueueHook {
	return func(task aicommon.AIStatefulTask) (bool, error) {
		log.Infof("Processing task: id=[%s], input=[%s], status=[%s]",
			task.GetId(), task.GetUserInput(), task.GetStatus())
		return true, nil
	}
}

// MoveTaskToFirst 将指定 task_id 的任务移动到队列最前面
// 如果找到任务则返回 true，否则返回 false
func (tq *TaskQueue) MoveTaskToFirst(taskId string) bool {
	tq.mutex.Lock()
	defer tq.mutex.Unlock()

	// 遍历队列查找指定的任务
	for e := tq.queue.Front(); e != nil; e = e.Next() {
		task := e.Value.(aicommon.AIStatefulTask)
		if task.GetId() == taskId {
			// 找到任务，将其移动到队列最前面
			tq.queue.Remove(e)       // 先从当前位置移除
			tq.queue.PushFront(task) // 再添加到队列最前面

			log.Infof("Task queue [%s]: moved task [%s] to front of queue", tq.queueName, taskId)
			return true
		}
	}

	log.Warnf("Task queue [%s]: task [%s] not found in queue", tq.queueName, taskId)
	return false
}

// RemoveTask 从队列中移除指定 task_id 的任务
// 如果找到并移除任务则返回 true，否则返回 false
func (tq *TaskQueue) RemoveTask(taskId string) bool {
	tq.mutex.Lock()
	var removedTask aicommon.AIStatefulTask
	// 遍历队列查找指定的任务
	for e := tq.queue.Front(); e != nil; e = e.Next() {
		task := e.Value.(aicommon.AIStatefulTask)
		if task.GetId() == taskId {
			// 找到任务，从队列中移除
			tq.queue.Remove(e)
			removedTask = task
			break
		}
	}
	tq.mutex.Unlock()

	if removedTask == nil {
		log.Warnf("Task queue [%s]: task [%s] not found in queue, cannot remove", tq.queueName, taskId)
		return false
	}

	// As in GetFirst, notify only after ownership of the queue lock has ended.
	// The built-in hook observes the new queue length, and no hook can deadlock
	// by re-entering TaskQueue.
	cancelRemovedTask(removedTask, "user removed task from queue")
	_, _ = tq.executeDequeueHooks(removedTask, "manual_remove")
	log.Infof("Task queue [%s]: removed task [%s] from queue", tq.queueName, taskId)
	return true
}
