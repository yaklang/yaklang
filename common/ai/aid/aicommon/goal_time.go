package aicommon

import (
	"fmt"
	"sync"
	"time"

	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

// GoalTimeWindow is the runtime goal time window owned by one task.
//
// The declared policy (EnableGoalMode / GoalMinIterations / GoalDurationSeconds
// / GoalAcceptanceCriteria) stays on Config. The deadline is task state: it is
// created when the task starts executing, may only be moved by an imperative
// GoalTimePatch addressed to that task, and is discarded when the task ends.
type GoalTimeWindow struct {
	mu sync.RWMutex

	taskID    string
	main      bool
	deadline  time.Time
	startedAt time.Time
	source    GoalWindowSource
}

// GoalWindowSource records why a window has its current deadline.
type GoalWindowSource string

const (
	GoalWindowSourceDeclared GoalWindowSource = "declared"
	GoalWindowSourcePatch    GoalWindowSource = "patch"
)

// GoalTimeWindowCarrier is implemented by AIStatefulTaskBase. It is deliberately
// an optional interface: AIStatefulTask stays unchanged and test doubles which
// embed AIStatefulTaskBase satisfy it for free.
type GoalTimeWindowCarrier interface {
	GetGoalTimeWindow() *GoalTimeWindow
	SetGoalTimeWindow(*GoalTimeWindow)
}

// NewGoalTimeWindow creates an empty window for taskID.
func NewGoalTimeWindow(taskID string, main bool) *GoalTimeWindow {
	return &GoalTimeWindow{taskID: taskID, main: main}
}

func (w *GoalTimeWindow) TaskID() string {
	if w == nil {
		return ""
	}
	return w.taskID
}

func (w *GoalTimeWindow) IsMain() bool {
	if w == nil {
		return false
	}
	return w.main
}

func (w *GoalTimeWindow) Deadline() time.Time {
	if w == nil {
		return time.Time{}
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.deadline
}

func (w *GoalTimeWindow) StartedAt() time.Time {
	if w == nil {
		return time.Time{}
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.startedAt
}

func (w *GoalTimeWindow) Source() GoalWindowSource {
	if w == nil {
		return ""
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.source
}

// Passed reports whether a finite deadline has elapsed. Disabled and
// never-ending windows never pass.
func (w *GoalTimeWindow) Passed(now time.Time) bool {
	deadline := w.Deadline()
	if deadline.IsZero() || isGoalNeverEndingDeadline(deadline) {
		return false
	}
	return now.After(deadline)
}

// Start materializes the window from a declared duration. It returns true when
// the deadline changed.
func (w *GoalTimeWindow) Start(now time.Time, durationSeconds int64, source GoalWindowSource) bool {
	if w == nil {
		return false
	}
	deadline := computeGoalDeadline(now, durationSeconds)
	w.mu.Lock()
	defer w.mu.Unlock()
	changed := !w.deadline.Equal(deadline)
	w.deadline = deadline
	w.startedAt = now
	w.source = source
	return changed
}

// ApplyPatch applies one imperative goal-time command to this window using the
// same rules as the previous Config-level implementation.
func (w *GoalTimeWindow) ApplyPatch(patch *ypb.AIGoalTimePatch, declaredDurationSeconds int64, now time.Time) (bool, error) {
	if w == nil {
		return false, fmt.Errorf("goal time window is nil")
	}
	if patch == nil {
		return false, fmt.Errorf("goal time patch is nil")
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	var (
		changed bool
		err     error
	)
	switch patch.GetAction() {
	case ypb.AIGoalTimeAction_AI_GOAL_TIME_ACTION_EXTEND:
		changed, err = w.extendGoalTimeLocked(patch.GetExtendSeconds(), declaredDurationSeconds, now)
	case ypb.AIGoalTimeAction_AI_GOAL_TIME_ACTION_SET_DEADLINE:
		changed, err = w.setGoalDeadlineLocked(patch.GetDeadlineUnix())
	case ypb.AIGoalTimeAction_AI_GOAL_TIME_ACTION_DISABLE:
		changed = !w.deadline.IsZero()
		w.deadline = time.Time{}
	case ypb.AIGoalTimeAction_AI_GOAL_TIME_ACTION_NEVER_ENDING:
		w.deadline = computeGoalDeadline(now, -1)
		changed = true
	case ypb.AIGoalTimeAction_AI_GOAL_TIME_ACTION_SET_DURATION:
		changed, err = w.replaceGoalDurationLocked(patch.GetDurationSeconds(), now)
	default:
		return false, fmt.Errorf("unsupported goal time action: %s", patch.GetAction())
	}
	if err != nil {
		return false, err
	}
	if changed {
		w.source = GoalWindowSourcePatch
	}
	return changed, nil
}

func (w *GoalTimeWindow) extendGoalTimeLocked(delta int64, declaredDurationSeconds int64, now time.Time) (bool, error) {
	if delta == 0 {
		return false, fmt.Errorf("goal time extension must not be zero")
	}
	switch {
	case isGoalNeverEndingDeadline(w.deadline):
		return false, nil
	case w.deadline.IsZero():
		// No window is open for this task. A running task always starts a
		// window, so this branch is only reachable for a legacy detached main
		// window. Reopen from the declared length, matching the old contract.
		switch {
		case declaredDurationSeconds == 0:
			return false, fmt.Errorf("goal time window is disabled")
		case declaredDurationSeconds == -1:
			w.deadline = computeGoalDeadline(now, -1)
		default:
			nextDuration := declaredDurationSeconds + delta
			if nextDuration <= 0 {
				return false, fmt.Errorf("goal duration must remain positive")
			}
			w.deadline = computeGoalDeadline(now, nextDuration)
		}
	default:
		base := w.deadline
		if base.Before(now) {
			base = now
		}
		w.deadline = base.Add(time.Duration(delta) * time.Second)
		if w.deadline.Before(now) {
			w.deadline = now
		}
	}
	return true, nil
}

func (w *GoalTimeWindow) setGoalDeadlineLocked(deadlineUnix int64) (bool, error) {
	if deadlineUnix <= 0 {
		return false, fmt.Errorf("goal deadline unix timestamp must be positive")
	}
	w.deadline = time.Unix(deadlineUnix, 0)
	return true, nil
}

func (w *GoalTimeWindow) replaceGoalDurationLocked(seconds int64, now time.Time) (bool, error) {
	if err := validateGoalDurationSeconds(seconds); err != nil {
		return false, err
	}
	if seconds <= 0 {
		return false, fmt.Errorf("goal duration must be positive for SET_DURATION; use DISABLE or NEVER_ENDING instead")
	}
	w.deadline = computeGoalDeadline(now, seconds)
	return true, nil
}

// applyDeclaredDuration mirrors the old applyDeclaredGoalDuration side effects:
// 0 clears the window, -1 turns an open window into the never-ending sentinel,
// a positive value never re-times an already running window.
func (w *GoalTimeWindow) applyDeclaredDuration(seconds int64) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	switch seconds {
	case 0:
		w.deadline = time.Time{}
	case -1:
		if !w.deadline.IsZero() {
			w.deadline = goalNeverEndingDeadline
		}
	}
}

func (w *GoalTimeWindow) state(declaredDurationSeconds int64) GoalTimeState {
	if w == nil {
		return GoalTimeState{DurationSeconds: declaredDurationSeconds, NeverEnding: declaredDurationSeconds == -1}
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
	state := GoalTimeState{
		TaskID:          w.taskID,
		Active:          w.taskID != "",
		Started:         !w.deadline.IsZero(),
		NeverEnding:     declaredDurationSeconds == -1,
		DurationSeconds: declaredDurationSeconds,
		Source:          string(w.source),
	}
	if !w.startedAt.IsZero() {
		state.StartedAtUnix = w.startedAt.Unix()
	}
	if !state.Started || state.NeverEnding {
		return state
	}
	state.DeadlineUnix = w.deadline.Unix()
	return state
}

// GoalTimeManager owns the goal time windows of one ReAct session. The windows
// belong to tasks; the manager only routes imperative commands and exposes the
// main task's window to snapshots.
type GoalTimeManager struct {
	mu sync.Mutex

	windows    map[string]*GoalTimeWindow
	mainTaskID string
	revision   uint64
}

func NewGoalTimeManager() *GoalTimeManager {
	return &GoalTimeManager{windows: make(map[string]*GoalTimeWindow)}
}

func (m *GoalTimeManager) revisionValue() uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.revision
}

func (m *GoalTimeManager) bumpRevisionLocked() {
	m.revision++
}

// MainWindow returns the window of the registered main task, if any.
func (m *GoalTimeManager) MainWindow() *GoalTimeWindow {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.windows[m.mainTaskID]
}

func (m *GoalTimeManager) Window(taskID string) *GoalTimeWindow {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.windows[taskID]
}

// RegisterTask creates the task's window from the declared duration. Re-entering
// the same task (for example a retry) keeps its existing window and deadline.
// It returns true when the session-visible main deadline changed.
func (m *GoalTimeManager) RegisterTask(taskID string, main bool, durationSeconds int64, now time.Time) (*GoalTimeWindow, bool) {
	if m == nil {
		return nil, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	if window := m.windows[taskID]; window != nil {
		if main && m.mainTaskID != taskID {
			if taskID != "" {
				delete(m.windows, "")
			}
			m.mainTaskID = taskID
			m.bumpRevisionLocked()
		}
		return window, false
	}

	window := NewGoalTimeWindow(taskID, main)
	window.Start(now, durationSeconds, GoalWindowSourceDeclared)
	m.windows[taskID] = window

	changed := false
	if main {
		previous := m.windows[m.mainTaskID]
		// A real task supersedes any legacy detached main window.
		if taskID != "" {
			delete(m.windows, "")
		}
		m.mainTaskID = taskID
		if previous == nil {
			// The historical Config slot started at the zero deadline, so a
			// task that opens no window is not a visible change.
			changed = !window.Deadline().IsZero()
		} else {
			changed = !previous.Deadline().Equal(window.Deadline())
		}
	}
	if changed {
		m.bumpRevisionLocked()
	}
	return window, changed
}

// Unregister removes a finished task's window and reports whether it cleared
// the session-visible deadline.
func (m *GoalTimeManager) Unregister(taskID string) bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	window := m.windows[taskID]
	delete(m.windows, taskID)
	if taskID != m.mainTaskID {
		return false
	}
	m.mainTaskID = ""
	if window == nil || window.Deadline().IsZero() {
		return false
	}
	m.bumpRevisionLocked()
	return true
}

// ApplyPatch routes an imperative goal-time command. An empty taskID targets the
// main task only; a non-empty taskID targets exactly that active task. There is
// no "all tasks" or "next task" semantics.
func (m *GoalTimeManager) ApplyPatch(targetTaskID string, patch *ypb.AIGoalTimePatch, declaredDurationSeconds int64, now time.Time) (bool, error) {
	if m == nil {
		return false, fmt.Errorf("goal time manager is nil")
	}
	if patch == nil {
		return false, fmt.Errorf("goal time patch is nil")
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	var window *GoalTimeWindow
	if targetTaskID != "" {
		window = m.windows[targetTaskID]
		if window == nil {
			return false, fmt.Errorf("goal time task %q is not active", targetTaskID)
		}
	} else {
		window = m.windows[m.mainTaskID]
		if window == nil {
			return false, fmt.Errorf("no active task owns the goal time window")
		}
	}

	changed, err := window.ApplyPatch(patch, declaredDurationSeconds, now)
	if err != nil {
		return false, err
	}
	if changed {
		m.bumpRevisionLocked()
	}
	return changed, nil
}

// RefreshMain restarts the current main window from the declared duration. If a
// real task owns the main window, that task's window is restarted; otherwise a
// detached legacy window is used.
func (m *GoalTimeManager) RefreshMain(durationSeconds int64, now time.Time) bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.mainTaskID != "" {
		if window := m.windows[m.mainTaskID]; window != nil {
			changed := window.Start(now, durationSeconds, GoalWindowSourceDeclared)
			if changed {
				m.bumpRevisionLocked()
			}
			return changed
		}
	}
	return m.startDetachedMainLocked(durationSeconds, now, true)
}

// StartMain starts a missing main window. If a real task owns the main window,
// that task's window is used; otherwise a detached legacy window is created.
func (m *GoalTimeManager) StartMain(durationSeconds int64, now time.Time) bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.mainTaskID != "" {
		if window := m.windows[m.mainTaskID]; window != nil {
			if !window.Deadline().IsZero() {
				return false
			}
			changed := window.Start(now, durationSeconds, GoalWindowSourceDeclared)
			if changed {
				m.bumpRevisionLocked()
			}
			return changed
		}
	}
	return m.startDetachedMainLocked(durationSeconds, now, false)
}

// StartDetachedMain creates or restarts a main window without a task. It exists
// only for legacy callers and tests which used Config.StartGoalDeadline before
// tasks owned the deadline.
func (m *GoalTimeManager) StartDetachedMain(durationSeconds int64, now time.Time, restart bool) bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.startDetachedMainLocked(durationSeconds, now, restart)
}

func (m *GoalTimeManager) startDetachedMainLocked(durationSeconds int64, now time.Time, restart bool) bool {
	window := m.windows[""]
	if window == nil {
		window = NewGoalTimeWindow("", true)
		m.windows[""] = window
	}
	m.mainTaskID = ""
	if !restart && !window.Deadline().IsZero() {
		return false
	}
	changed := window.Start(now, durationSeconds, GoalWindowSourceDeclared)
	if changed {
		m.bumpRevisionLocked()
	}
	return changed
}

// ApplyDeclaredDuration updates the declared policy's immediate side effects.
// It returns true when the declared value changed (which is what the historical
// revision incremented on), independently of whether a window existed.
func (m *GoalTimeManager) ApplyDeclaredDuration(oldSeconds, newSeconds int64) bool {
	if m == nil || oldSeconds == newSeconds {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if window := m.windows[m.mainTaskID]; window != nil {
		window.applyDeclaredDuration(newSeconds)
	}
	m.bumpRevisionLocked()
	return true
}

func (m *GoalTimeManager) MainDeadline() time.Time {
	window := m.MainWindow()
	if window == nil {
		return time.Time{}
	}
	return window.Deadline()
}

func (m *GoalTimeManager) MainStartedAt() time.Time {
	window := m.MainWindow()
	if window == nil {
		return time.Time{}
	}
	return window.StartedAt()
}

func (m *GoalTimeManager) State(declaredDurationSeconds int64) GoalTimeState {
	if m == nil {
		return GoalTimeState{DurationSeconds: declaredDurationSeconds, NeverEnding: declaredDurationSeconds == -1}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	state := m.windows[m.mainTaskID].state(declaredDurationSeconds)
	state.Revision = m.revision
	return state
}

// ActiveWindows returns a snapshot of all active task windows. It is used by
// tests and by future per-task snapshot delivery; the main snapshot only shows
// the main task.
func (m *GoalTimeManager) ActiveWindows() []*GoalTimeWindow {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	windows := make([]*GoalTimeWindow, 0, len(m.windows))
	for _, window := range m.windows {
		windows = append(windows, window)
	}
	return windows
}
