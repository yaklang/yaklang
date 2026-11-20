package aicommon

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yaklang/yaklang/common/ai/aid/aitool/buildinaitools"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func (c *Config) GetTimeline() *Timeline {
	return c.Timeline
}

func (c *Config) GetAIForgeManager() AIForgeFactory {
	return c.AiForgeManager
}

// LookupAIForgeForInvoke returns the forge definition used when invoking a blueprint by name.
// Resolution order matches aireact.ReAct.getForgeByName: ExtendedForge first, then AiForgeManager.
func (c *Config) LookupAIForgeForInvoke(forgeName string) (*schema.AIForge, error) {
	if c == nil {
		return nil, utils.Error("config is nil")
	}
	if forgeName == "" {
		return nil, utils.Error("forge name is empty")
	}
	for _, forge := range c.ExtendedForge {
		if forge != nil && forge.ForgeName == forgeName {
			return forge, nil
		}
	}
	if c.AiForgeManager == nil {
		return nil, utils.Error("AiForgeManager is not configured")
	}
	return c.AiForgeManager.GetAIForge(forgeName)
}

func (c *Config) GetForgeName() string {
	return c.ForgeName
}

func (c *Config) GetInputConsumption() int64 {
	state := c.ensureConsumptionState()
	if state == nil {
		return 0
	}
	input, _ := state.GetConsumptionPointers()
	if input == nil {
		return 0
	}
	return atomic.LoadInt64(input)
}

func (c *Config) GetOutputConsumption() int64 {
	state := c.ensureConsumptionState()
	if state == nil {
		return 0
	}
	_, output := state.GetConsumptionPointers()
	if output == nil {
		return 0
	}
	return atomic.LoadInt64(output)
}

func (c *Config) GetCacheHitToken() int64 {
	state := c.ensureConsumptionState()
	if state == nil {
		return 0
	}
	cacheHit := state.GetCacheHitTokenPointer()
	if cacheHit == nil {
		return 0
	}
	return atomic.LoadInt64(cacheHit)
}

func (c *Config) GetSequenceStart() int64 {
	return c.Seq
}

func (c *Config) GetLanguage() string {
	return c.Language
}

func (c *Config) GetEnablePlanAndExec() bool {
	return c.EnablePlanAndExec
}

func (c *Config) GetEnableDetachedPlan() bool {
	return c.EnableDetachedPlan
}

func (c *Config) GetEnableUserInteract() bool {
	return c.AllowRequireForUserInteract
}

func (c *Config) GetEnhanceKnowledgeManager() *EnhanceKnowledgeManager {
	return c.EnhanceKnowledgeManager
}

func (c *Config) GetDisableEnhanceDirectlyAnswer() bool {
	return c.DisableEnhanceDirectlyAnswer
}

func (c *Config) GetDisableIntentRecognition() bool {
	return c.DisableIntentRecognition
}

func (c *Config) GetSyncPerceptionTrigger() bool {
	return c.SyncPerceptionTrigger
}

func (c *Config) GetAiToolManager() *buildinaitools.AiToolManager {
	return c.AiToolManager
}

func (c *Config) GetTopToolsCount() int {
	return c.TopToolsCount
}

func (c *Config) GetShowForgeListInPrompt() bool {
	return c.ShowForgeListInPrompt
}

func (c *Config) GetMaxIterations() int64 {
	return c.GetMaxIterationCount()
}

func (c *Config) GetToolCallIntervalReviewExtraPrompt() string {
	return c.ToolCallIntervalReviewExtraPrompt
}

func (c *Config) GetPreferDispatchSubReactAgents() bool {
	if c == nil {
		return false
	}
	return c.PreferDispatchSubReactAgents
}

func (c *Config) GetMaxSubAgents() int64 {
	if c == nil {
		return DefaultMaxSubAgentConcurrency
	}
	n := c.MaxSubAgents
	if n <= 0 {
		return DefaultMaxSubAgentConcurrency
	}
	if n > AbsoluteMaxSubAgentConcurrency {
		return AbsoluteMaxSubAgentConcurrency
	}
	return n
}

func (c *Config) GetEnableGoalMode() bool {
	if c == nil {
		return false
	}
	return c.EnableGoalMode
}

func (c *Config) GetGoalMinIterations() int64 {
	if c == nil {
		return DefaultGoalMinIterations
	}
	c.m.Lock()
	defer c.m.Unlock()
	return NormalizeGoalMinIterations(c.GoalMinIterations)
}

func NormalizeGoalMinIterations(n int64) int64 {
	if n < 0 {
		return DefaultGoalMinIterations
	}
	return n
}

func (c *Config) GetGoalDurationSeconds() int64 {
	if c == nil {
		return 0
	}
	c.m.Lock()
	defer c.m.Unlock()
	return c.GoalDurationSeconds
}

// GoalTimeState is the authoritative runtime goal-time view exposed to clients.
// DurationSeconds returns the declared config value as-is; runtime commands only
// move the main task's window, so clients read Started plus DeadlineUnix to
// render the current window.
type GoalTimeState struct {
	Revision        uint64
	TaskID          string
	Active          bool
	Started         bool
	NeverEnding     bool
	DurationSeconds int64
	StartedAtUnix   int64
	DeadlineUnix    int64
	Source          string
}

func (c *Config) goalTimeManagerLocked() *GoalTimeManager {
	if c.goalTime == nil {
		c.goalTime = NewGoalTimeManager()
	}
	return c.goalTime
}

// GoalTimeManager returns the session goal-time manager that routes imperative
// commands to task-owned windows.
func (c *Config) GoalTimeManager() *GoalTimeManager {
	if c == nil {
		return nil
	}
	c.m.Lock()
	defer c.m.Unlock()
	return c.goalTimeManagerLocked()
}

func (c *Config) GetGoalTimeState() GoalTimeState {
	if c == nil {
		return GoalTimeState{}
	}
	c.m.Lock()
	defer c.m.Unlock()
	return c.goalTimeManagerLocked().State(c.GoalDurationSeconds)
}

// setGoalDurationSeconds replaces the declared window length. It deliberately
// does not materialize a deadline for a positive value: a countdown belongs to
// a task, so it is opened at task start. Mode changes (0 and -1) still apply to
// the main task's window immediately, preserving the historical contract.
func (c *Config) setGoalDurationSeconds(seconds int64) {
	if c == nil {
		return
	}
	if c.m == nil {
		c.m = new(sync.Mutex)
	}
	c.m.Lock()
	previous := c.GoalDurationSeconds
	changed := previous != seconds
	c.GoalDurationSeconds = seconds
	if changed {
		c.goalTimeManagerLocked().ApplyDeclaredDuration(previous, seconds)
	}
	c.m.Unlock()
	if changed {
		c.notifyAgentPolicySnapshotEmit()
	}
}

// RefreshGoalDeadlineForTask restarts a detached main window from the declared
// duration. It is retained for legacy callers and tests; task execution uses
// BeginGoalTimeForTask so the window is owned by the task itself.
func (c *Config) RefreshGoalDeadlineForTask() bool {
	if c == nil {
		return false
	}
	if c.m == nil {
		c.m = new(sync.Mutex)
	}
	c.m.Lock()
	changed := c.goalTimeManagerLocked().RefreshMain(c.GoalDurationSeconds, time.Now())
	c.m.Unlock()
	if changed {
		c.notifyAgentPolicySnapshotEmit()
	}
	return changed
}

// BeginGoalTimeForTask creates (or reuses) the goal time window owned by task.
// Only a main task is exposed through snapshot/SimpleInfoMap; secondary tasks
// are still registered so a GoalTimePatch can address them by TaskId.
func (c *Config) BeginGoalTimeForTask(task AIStatefulTask, main bool) bool {
	if c == nil || task == nil {
		return false
	}
	if c.m == nil {
		c.m = new(sync.Mutex)
	}
	c.m.Lock()
	window, changed := c.goalTimeManagerLocked().RegisterTask(task.GetId(), main, c.GoalDurationSeconds, time.Now())
	if carrier, ok := task.(GoalTimeWindowCarrier); ok {
		carrier.SetGoalTimeWindow(window)
	}
	c.m.Unlock()
	if changed {
		c.notifyAgentPolicySnapshotEmit()
	}
	return changed
}

// EndGoalTimeForTask removes the task's window. The deadline disappears with
// the task; no other task inherits it.
func (c *Config) EndGoalTimeForTask(task AIStatefulTask) {
	if c == nil || task == nil {
		return
	}
	if c.m == nil {
		c.m = new(sync.Mutex)
	}
	c.m.Lock()
	changed := c.goalTimeManagerLocked().Unregister(task.GetId())
	c.m.Unlock()
	if changed {
		c.notifyAgentPolicySnapshotEmit()
	}
}

// EndGoalTimeForTaskIfSecondary removes a finished secondary task's window
// without touching the main task's window.
func (c *Config) EndGoalTimeForTaskIfSecondary(task AIStatefulTask) {
	if c == nil || task == nil {
		return
	}
	if c.m == nil {
		c.m = new(sync.Mutex)
	}
	c.m.Lock()
	defer c.m.Unlock()
	manager := c.goalTimeManagerLocked()
	if main := manager.MainWindow(); main != nil && main.TaskID() == task.GetId() {
		return
	}
	manager.Unregister(task.GetId())
}

func (c *Config) GetGoalAcceptanceCriteria() string {
	if c == nil {
		return ""
	}
	c.m.Lock()
	defer c.m.Unlock()
	return c.GoalAcceptanceCriteria
}

// GetGoalDeadline returns the main task's current deadline. Returns the zero
// time when no main task owns a window.
func (c *Config) GetGoalDeadline() time.Time {
	if c == nil {
		return time.Time{}
	}
	c.m.Lock()
	defer c.m.Unlock()
	return c.goalTimeManagerLocked().MainDeadline()
}

// StartGoalDeadline initializes a missing detached main deadline for legacy
// callers that set GoalDurationSeconds directly. Task start goes through
// BeginGoalTimeForTask; finish checks must not start or extend the window.
func (c *Config) StartGoalDeadline() {
	if c == nil {
		return
	}
	c.m.Lock()
	if c.GoalDurationSeconds == 0 {
		c.m.Unlock()
		return
	}
	manager := c.goalTimeManagerLocked()
	changed := manager.StartMain(c.GoalDurationSeconds, time.Now())
	c.m.Unlock()
	if changed {
		c.notifyAgentPolicySnapshotEmit()
	}
}

// ApplyGoalTimePatch applies an imperative command to one task's window. An
// empty taskID targets the main task only; a non-empty taskID targets exactly
// that active task. There is no all-task or next-task fallback.
func (c *Config) ApplyGoalTimePatch(taskID string, patch *ypb.AIGoalTimePatch) error {
	if c == nil {
		return fmt.Errorf("goal time config is nil")
	}
	if patch == nil {
		return fmt.Errorf("goal time patch is nil")
	}
	c.m.Lock()
	defer c.m.Unlock()
	_, err := c.goalTimeManagerLocked().ApplyPatch(taskID, patch, c.GoalDurationSeconds, time.Now())
	return err
}

// goalNeverEndingDeadline is the far-future sentinel that represents an open
// window which never expires. It is the only producer of that value, so the
// window mode can be derived from GoalDeadline alone.
var goalNeverEndingDeadline = time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)

func computeGoalDeadline(start time.Time, durationSeconds int64) time.Time {
	if durationSeconds == 0 {
		return time.Time{}
	}
	if durationSeconds == -1 {
		return goalNeverEndingDeadline
	}
	return start.Add(time.Duration(durationSeconds) * time.Second)
}

func isGoalNeverEndingDeadline(deadline time.Time) bool {
	return !deadline.IsZero() && deadline.Equal(goalNeverEndingDeadline)
}

// IsGoalDeadlinePassed reports whether the main task's goal time window has
// elapsed. Returns false if the window has not been started or is disabled.
func (c *Config) IsGoalDeadlinePassed() bool {
	if c == nil {
		return false
	}
	deadline := c.GetGoalDeadline()
	if deadline.IsZero() || isGoalNeverEndingDeadline(deadline) {
		return false
	}
	return time.Now().After(deadline)
}

func (c *Config) GetExecutionPolicy() string {
	if c == nil {
		return ""
	}
	lines := make([]string, 0, 5)
	lines = append(lines,
		"- 安全拒绝是终态：工具返回 blocked/denied/security rule/安全规则命中 时，立即停止该操作并向用户说明命中规则；禁止更换 shell（bash/cmd/powershell）、工具、参数写法、编码、路径、子命令拆分、脚本文件、MCP、子智能体或后台任务绕过。安全拒绝不可重试；参数校验/Schema 错误可按工具定义修正后重试，其他普通失败按工具返回的 retry 语义处理。",
	)
	if c.EnableDispatchSubReactAgents && !c.GetPreferDispatchSubReactAgents() {
		lines = append(lines,
			"- 默认模式：维护总目标和主线；复杂长链路、跨源验证和有依据的探索分支，尽早通过 dispatch_sub_react_agents 委派。一个子任务可完成含顺序步骤的阶段，无须凑并行任务。简单问答和微小单步任务直接处理，遵守用户的委派限制。",
			"- 派发时写清输入、约束、范围、交付和验收要求（result_contract）；探索另给假设和停止条件。同批任务须独立且无冲突；有依赖则先验收前序，再派发后序。",
			"- 主智能体负责协调、验收和汇总，也可推进必要主线工作。受理不等于完成；无可推进工作时用 wait_sub_react_agents 等待。阶段结束后核对总目标和剩余待办，再决定下一阶段或 finish。",
		)
	}
	if c.GetPreferDispatchSubReactAgents() {
		lines = append(lines,
			"- 【强制】多智能体模式：主智能体以拆解、协调、验收和汇总为主。复杂多步任务在必要摸底后，首先通过 dispatch_sub_react_agents 委派完整阶段或探索分支，资料处理、深入调查和产出制作交给子智能体。单个顺序阶段也可委派；简单问答、微小单步任务及用户禁止委派时除外。",
			"- 子任务说明须包含输入、约束、范围、交付、证据、未确认项和阻塞条件（result_contract）；探索另给假设和停止条件。主智能体维护主线待办，根据真实发现选择后续工作，避免重复执行已委派的细节。",
			"- 【强制】同批任务须独立且无冲突。若后序依赖前序，先派发并验收前序，再携带真实结果派发后序；子任务内部允许顺序执行。",
			"- context_mode 默认 fork，继承派发时的上下文快照；独立检索或审查可用 task_only，但须在 goal 中写全事实、约束和文件路径，因为它不继承父对话、证据和输入附件。两者均不改变宿主权限和取消范围。",
			"- 受理不等于完成。子任务执行时继续协调和验收；无可推进工作时用 wait_sub_react_agents 有界等待，默认 30 秒，超时不取消子任务。全部子任务结束、结果已接收且总目标无遗漏后才可 finish；放弃任务须显式 cancel_sub_react_agents。",
		)
	}
	if c.GetEnableGoalMode() {
		lines = append(lines,
			"- 目标模式：finish 由宿主完成门禁控制；根据真实任务状态持续推进，用具体证据支撑进展。",
			"- 门禁开放前，仅在必要时用 directly_answer 汇报进度；不要反复请求 finish，也不要清空未完成待办来过关。",
		)
	}
	if c.GetPreferDispatchSubReactAgents() && c.GetEnableGoalMode() {
		lines = append(lines,
			"- 多智能体与目标模式同时启用：持续委派、协调和验收，直至完成门禁开放；派发后不能停工，也不能靠清空待办收口。",
		)
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

func EnsureGoalModeMaxIterations(maxIterations, goalMinIterations int64) int64 {
	goalMinIterations = NormalizeGoalMinIterations(goalMinIterations)
	if maxIterations <= 0 || goalMinIterations == 0 {
		return maxIterations
	}
	minRequired := goalMinIterations + GoalModeIterationBuffer
	if maxIterations < minRequired {
		return minRequired
	}
	return maxIterations
}
