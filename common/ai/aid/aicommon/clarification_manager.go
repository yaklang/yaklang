package aicommon

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/yaklang/yaklang/common/ai/aid/interaction"
)

const (
	ClarificationResolutionResolved = "resolved"
	ClarificationResolutionDeferred = "deferred"
	ClarificationMaxWaitTimeout     = 10 * time.Minute
)

// ClarificationSnapshot is an immutable value view of an async clarification
// request tracked for a task execution.
type ClarificationSnapshot struct {
	RequestID     string    `json:"request_id"`
	Summary       string    `json:"summary"`
	State         string    `json:"state"`
	Resolution    string    `json:"resolution,omitempty"`
	ResolveReason string    `json:"resolve_reason,omitempty"`
	Answer        string    `json:"answer,omitempty"`
	Touched       bool      `json:"touched"`
	Deadline      int64     `json:"deadline,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
}

// NeedsResolution reports whether this async question is still waiting for a
// user reply and has not been explicitly resolved or deferred by the model.
func (s ClarificationSnapshot) NeedsResolution() bool {
	return s.State == "pending" && s.Resolution == ""
}

type ClarificationObservation struct {
	Reason    string                  `json:"reason"`
	TimedOut  bool                    `json:"timed_out"`
	Questions []ClarificationSnapshot `json:"questions"`
}

type managedClarification struct {
	question      *uiQuestion
	summary       string
	createdAt     time.Time
	resolution    string
	resolveReason string
}

// ClarificationRevision pairs Timeline live user-input cursor with manager-level
// steered answer count so both free interventions and UI questionnaire replies
// are gated consistently against the prompt snapshot actually seen by the model.
type ClarificationRevision struct {
	UserInput uint64
	Answers   uint64
}

// ClarificationManager owns the active async clarification checklist and
// steering boundary for a single loop task execution. All mutable fields are
// serialized by session.mu alongside UISession question state transitions.
type ClarificationManager struct {
	config          *Config
	session         *UISession
	taskID          string
	activeLoops     int
	closed          bool
	steeringAllowed bool
	items           map[string]*managedClarification
	order           []string
	seenRev         ClarificationRevision
	answerRevision  uint64
	stateRevision   uint64
	changed         chan struct{}
}

func newClarificationManager(cfg *Config, session *UISession, taskID string) *ClarificationManager {
	return &ClarificationManager{
		config:          cfg,
		session:         session,
		taskID:          taskID,
		steeringAllowed: true,
		items:           make(map[string]*managedClarification),
		changed:         make(chan struct{}),
	}
}

func summarizeQuestionRequest(req interaction.QuestionRequest) string {
	if req.Form != nil {
		title := strings.TrimSpace(req.Form.Title)
		if title != "" {
			return "表单：" + title
		}
		return "参数收集表单"
	}
	parts := make([]string, 0, len(req.Questions))
	for _, q := range req.Questions {
		title := strings.TrimSpace(q.Title)
		prompt := strings.TrimSpace(q.Prompt)
		switch {
		case title != "" && prompt != "":
			parts = append(parts, fmt.Sprintf("%s（%s）", title, prompt))
		case prompt != "":
			parts = append(parts, prompt)
		case title != "":
			parts = append(parts, title)
		}
	}
	if len(parts) == 0 {
		return "结构化追问"
	}
	return strings.Join(parts, "；")
}

// OpenClarificationManager attaches a fresh ClarificationManager to taskID for
// the lifetime of a loop execution. Calling Close detaches late replies so
// they enqueue a follow-up task instead of writing to a finished task.
func (c *Config) OpenClarificationManager(taskID string) *ClarificationManager {
	s := c.UISession()
	s.mu.Lock()
	defer s.mu.Unlock()
	if prev := s.tasks[taskID]; prev != nil {
		prev.closeLocked()
	}
	mgr := newClarificationManager(c, s, taskID)
	mgr.activeLoops = 1
	mgr.seenRev = ClarificationRevision{
		UserInput: c.UserInputRevision(),
		Answers:   mgr.answerRevision,
	}
	if taskID != "" {
		s.tasks[taskID] = mgr
	}
	return mgr
}

// AcquireClarificationManager reuses an active ClarificationManager when a
// nested Focus/pipeline loop runs under the same taskID, closing it only when
// the outermost loop releases its reference.
func (c *Config) AcquireClarificationManager(taskID string) *ClarificationManager {
	s := c.UISession()
	s.mu.Lock()
	defer s.mu.Unlock()
	if taskID != "" {
		if existing := s.tasks[taskID]; existing != nil && !existing.closed && existing.activeLoops > 0 {
			existing.activeLoops++
			return existing
		}
		if prev := s.tasks[taskID]; prev != nil {
			prev.closeLocked()
		}
	}
	mgr := newClarificationManager(c, s, taskID)
	mgr.activeLoops = 1
	mgr.seenRev = ClarificationRevision{
		UserInput: c.UserInputRevision(),
		Answers:   mgr.answerRevision,
	}
	if taskID != "" {
		s.tasks[taskID] = mgr
	}
	return mgr
}

func (c *Config) GetClarificationManager(taskID string) *ClarificationManager {
	if c == nil || taskID == "" {
		return nil
	}
	s := c.UISession()
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tasks[taskID]
}

// CurrentRevision snapshots the causal user-input and clarification-answer
// cursors before prompt assembly. Any reply committed after this call will
// advance at least one cursor and block premature loop exit.
func (c *Config) CurrentClarificationRevision(mgr *ClarificationManager) ClarificationRevision {
	if c == nil {
		return ClarificationRevision{}
	}
	s := c.UISession()
	s.mu.Lock()
	defer s.mu.Unlock()
	var answers uint64
	if mgr != nil {
		answers = mgr.answerRevision
	}
	return ClarificationRevision{
		UserInput: c.UserInputRevision(),
		Answers:   answers,
	}
}

func (r ClarificationRevision) NewerThan(seen ClarificationRevision) bool {
	return r.UserInput > seen.UserInput || r.Answers > seen.Answers
}

func mergeClarificationRevision(a, b ClarificationRevision) ClarificationRevision {
	out := a
	if b.UserInput > out.UserInput {
		out.UserInput = b.UserInput
	}
	if b.Answers > out.Answers {
		out.Answers = b.Answers
	}
	return out
}

func (m *ClarificationManager) registerLocked(q *uiQuestion) {
	if m == nil || m.closed || q == nil {
		return
	}
	id := q.Request.ID
	if _, exists := m.items[id]; exists {
		return
	}
	m.items[id] = &managedClarification{
		question:  q,
		summary:   summarizeQuestionRequest(q.Request),
		createdAt: time.Now(),
	}
	m.order = append(m.order, id)
	m.bumpStateLocked()
}

func (m *ClarificationManager) canSteerQuestionLocked(requestID string) bool {
	if m == nil || m.closed || !m.steeringAllowed {
		return false
	}
	if entry := m.items[requestID]; entry != nil && entry.resolution != "" {
		return false
	}
	return true
}

func (m *ClarificationManager) onSteeredAnswerLocked(q *uiQuestion) {
	if m == nil {
		return
	}
	m.answerRevision++
	m.bumpStateLocked()
}

func (m *ClarificationManager) notifyStateChangeLocked(q *uiQuestion) {
	if m == nil || q == nil {
		return
	}
	if _, ok := m.items[q.Request.ID]; ok {
		m.bumpStateLocked()
	}
}

func (m *ClarificationManager) bumpStateLocked() {
	m.stateRevision++
	close(m.changed)
	m.changed = make(chan struct{})
}

func (m *ClarificationManager) closeLocked() {
	if m == nil || m.closed {
		return
	}
	m.closed = true
	if m.session != nil && m.session.tasks[m.taskID] == m {
		delete(m.session.tasks, m.taskID)
	}
	m.bumpStateLocked()
}

func (m *ClarificationManager) Close() {
	if m == nil || m.session == nil {
		return
	}
	m.session.mu.Lock()
	defer m.session.mu.Unlock()
	m.activeLoops = 0
	m.closeLocked()
}

// Release decrements the active loop reference count for taskID and closes the
// manager when the outermost loop finishes.
func (m *ClarificationManager) Release() {
	if m == nil || m.session == nil {
		return
	}
	m.session.mu.Lock()
	defer m.session.mu.Unlock()
	if m.activeLoops > 0 {
		m.activeLoops--
	}
	if m.activeLoops == 0 {
		m.closeLocked()
	}
}

// AdvanceSeenRevision monotonically records the latest prompt revision seen by
// any nested loop sharing this task's ClarificationManager.
func (m *ClarificationManager) AdvanceSeenRevision(rev ClarificationRevision) {
	if m == nil || m.session == nil {
		return
	}
	m.session.mu.Lock()
	defer m.session.mu.Unlock()
	m.seenRev = mergeClarificationRevision(m.seenRev, rev)
}

// EffectiveSeenRevision merges a loop's local cursor with the shared monotonic
// cursor confirmed by nested loops executing the same taskID.
func (m *ClarificationManager) EffectiveSeenRevision(local ClarificationRevision) ClarificationRevision {
	if m == nil || m.session == nil {
		return local
	}
	m.session.mu.Lock()
	defer m.session.mu.Unlock()
	return mergeClarificationRevision(local, m.seenRev)
}

// Reopen restores steering registration if a subsequent exit gate (such as
// SubAgentManager) rejects termination after ClarificationManager closed.
func (m *ClarificationManager) Reopen() {
	if m == nil || m.session == nil {
		return
	}
	m.session.mu.Lock()
	defer m.session.mu.Unlock()
	m.closed = false
	if m.activeLoops <= 0 {
		m.activeLoops = 1
	}
	if m.taskID != "" && m.session.tasks[m.taskID] == nil {
		m.session.tasks[m.taskID] = m
	}
}

// SetSteeringAllowed controls whether new async replies steer the current loop
// or enqueue a new task (for example on the final non-extensible iteration).
func (m *ClarificationManager) SetSteeringAllowed(allowed bool) {
	if m == nil || m.session == nil {
		return
	}
	m.session.mu.Lock()
	defer m.session.mu.Unlock()
	if !m.closed {
		m.steeringAllowed = allowed
	}
}

func (m *ClarificationManager) StateRevision() uint64 {
	if m == nil || m.session == nil {
		return 0
	}
	m.session.mu.Lock()
	defer m.session.mu.Unlock()
	return m.stateRevision
}

func (m *ClarificationManager) snapshotEntryLocked(entry *managedClarification) ClarificationSnapshot {
	req := entry.question.Request
	return ClarificationSnapshot{
		RequestID:     req.ID,
		Summary:       entry.summary,
		State:         req.State,
		Resolution:    entry.resolution,
		ResolveReason: entry.resolveReason,
		Answer:        entry.question.answer,
		Touched:       req.Touched,
		Deadline:      req.Deadline,
		CreatedAt:     entry.createdAt,
	}
}

func (m *ClarificationManager) snapshotsLocked(ids []string) ([]ClarificationSnapshot, error) {
	if len(ids) == 0 {
		ids = m.order
	}
	out := make([]ClarificationSnapshot, 0, len(ids))
	for _, id := range ids {
		entry, ok := m.items[id]
		if !ok {
			return nil, fmt.Errorf("unknown clarification request_id %q for current task", id)
		}
		out = append(out, m.snapshotEntryLocked(entry))
	}
	return out, nil
}

func (m *ClarificationManager) Inspect(ids []string) ([]ClarificationSnapshot, error) {
	if m == nil || m.session == nil {
		if len(ids) > 0 {
			return nil, fmt.Errorf("no active clarification manager for current task")
		}
		return nil, nil
	}
	m.session.mu.Lock()
	defer m.session.mu.Unlock()
	return m.snapshotsLocked(ids)
}

func (m *ClarificationManager) PendingUnresolved() []ClarificationSnapshot {
	if m == nil || m.session == nil {
		return nil
	}
	m.session.mu.Lock()
	defer m.session.mu.Unlock()
	var out []ClarificationSnapshot
	for _, id := range m.order {
		snap := m.snapshotEntryLocked(m.items[id])
		if snap.NeedsResolution() {
			out = append(out, snap)
		}
	}
	return out
}

// Wait blocks up to timeout until target clarification(s) leave the unresolved
// pending state (answered, skipped, cancelled, expired, or resolved/deferred).
// Touch events reset the question's expiry timer without ending the wait early.
func (m *ClarificationManager) Wait(ctx context.Context, ids []string, timeout time.Duration) (*ClarificationObservation, error) {
	if m == nil || m.session == nil {
		return nil, fmt.Errorf("当前任务没有已发出的异步追问")
	}
	if timeout < 0 || timeout > ClarificationMaxWaitTimeout {
		return nil, fmt.Errorf("timeout_ms must be between 0 and %d", ClarificationMaxWaitTimeout.Milliseconds())
	}

	m.session.mu.Lock()
	targetIDs := append([]string(nil), ids...)
	if len(targetIDs) == 0 {
		for _, id := range m.order {
			if m.snapshotEntryLocked(m.items[id]).NeedsResolution() {
				targetIDs = append(targetIDs, id)
			}
		}
		if len(targetIDs) == 0 {
			targetIDs = append(targetIDs, m.order...)
		}
	}
	m.session.mu.Unlock()

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	waited := false
	for {
		m.session.mu.Lock()
		questions, err := m.snapshotsLocked(targetIDs)
		changed := m.changed
		m.session.mu.Unlock()
		if err != nil {
			return nil, err
		}
		if len(questions) == 0 {
			return &ClarificationObservation{Reason: "no_questions"}, nil
		}
		allSettled, anySettled := true, false
		for _, q := range questions {
			settled := !q.NeedsResolution()
			allSettled = allSettled && settled
			anySettled = anySettled || settled
		}
		if allSettled {
			return &ClarificationObservation{Reason: "all_settled", Questions: questions}, nil
		}
		if waited && anySettled {
			return &ClarificationObservation{Reason: "state_changed", Questions: questions}, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-changed:
			waited = true
			continue
		case <-timer.C:
			questions, err = m.Inspect(targetIDs)
			return &ClarificationObservation{Reason: "observation_timeout", TimedOut: true, Questions: questions}, err
		}
	}
}

// Resolve lets the model explicitly close ("resolved") or detach ("deferred")
// pending async questions before finishing. An already-submitted user reply can
// never be overwritten or detached by Resolve.
func (m *ClarificationManager) Resolve(ids []string, resolution, reason string) ([]ClarificationSnapshot, error) {
	if m == nil || m.session == nil {
		return nil, fmt.Errorf("当前任务没有待处理的异步追问")
	}
	if resolution != ClarificationResolutionResolved && resolution != ClarificationResolutionDeferred {
		return nil, fmt.Errorf("unsupported clarification resolution %q", resolution)
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, fmt.Errorf("resolve_reason is required when resolving or deferring a clarification")
	}
	var snapshotUpdates []SessionSnapshotClarificationItem
	defer func() {
		if len(snapshotUpdates) > 0 && m.config != nil {
			m.config.RecordSessionSnapshotClarifications(snapshotUpdates...)
		}
	}()

	m.session.mu.Lock()
	defer m.session.mu.Unlock()

	targetIDs := ids
	if len(targetIDs) == 0 {
		for _, id := range m.order {
			if m.snapshotEntryLocked(m.items[id]).NeedsResolution() {
				targetIDs = append(targetIDs, id)
			}
		}
		if len(targetIDs) == 0 {
			return nil, fmt.Errorf("当前没有待处理的未决异步追问")
		}
	}
	entries := make([]*managedClarification, 0, len(targetIDs))
	for _, id := range targetIDs {
		entry, ok := m.items[id]
		if !ok {
			return nil, fmt.Errorf("unknown clarification request_id %q for current task", id)
		}
		if entry.question.Request.State == "submitted" {
			return nil, fmt.Errorf("追问 %s 用户已提交回答，请先结合 Timeline 中的最新回答继续处理，不能覆盖或跳过", id)
		}
		entries = append(entries, entry)
	}

	now := time.Now().Unix()
	for _, entry := range entries {
		q := entry.question
		next := *q
		next.Request.Resolution = resolution
		next.Request.ResolveReason = reason
		next.updatedAt = now
		shouldClose := resolution == ClarificationResolutionResolved &&
			(q.Request.State == "pending" || q.Request.State == "expired")
		if shouldClose {
			next.Request.State = "cancelled"
			next.Request.Deadline = 0
		}
		if shouldClose || next.Request.Resolution != q.Request.Resolution || next.Request.ResolveReason != q.Request.ResolveReason {
			if err := m.config.emitQuestion(&next); err != nil {
				return nil, err
			}
		}
		*q = next
		if shouldClose {
			if q.timer != nil {
				q.timer.Stop()
			}
			if q.done != nil {
				close(q.done)
				q.done = nil
			}
		}
		entry.resolution = resolution
		entry.resolveReason = reason
		snapshotUpdates = append(snapshotUpdates, buildClarificationSnapshotItemFromQuestion(q))
	}
	m.bumpStateLocked()
	return m.snapshotsLocked(targetIDs)
}

// FinishBlockReason checks both unseen user inputs and unresolved pending async
// clarifications in the exact same critical section as AcceptQuestionAnswer.
// When closeOnAdmit is true and no block applies, the manager is closed
// atomically so any subsequent reply routes to the follow-up task queue.
func (m *ClarificationManager) FinishBlockReason(seen ClarificationRevision, requirePendingResolution, closeOnAdmit bool) string {
	if m == nil || m.session == nil {
		return ""
	}
	m.session.mu.Lock()
	defer m.session.mu.Unlock()

	effectiveSeen := mergeClarificationRevision(seen, m.seenRev)
	current := ClarificationRevision{
		UserInput: m.config.UserInputRevision(),
		Answers:   m.answerRevision,
	}
	if current.NewerThan(effectiveSeen) {
		return "用户刚刚补充了输入或回答了追问，请先结合 Timeline 中的最新用户消息继续处理，再判断是否结束任务。"
	}
	if requirePendingResolution {
		var pending []string
		for _, id := range m.order {
			snap := m.snapshotEntryLocked(m.items[id])
			if !snap.NeedsResolution() {
				continue
			}
			status := "待用户作答"
			if snap.Touched {
				status = "用户正在填写/选择中"
			}
			pending = append(pending, fmt.Sprintf("- [%s] %s（%s）", snap.RequestID, snap.Summary, status))
		}
		if len(pending) > 0 {
			if m.config != nil && !m.config.ClarificationBlockingAllowed() {
				return fmt.Sprintf(
					"当前仍有 %d 个主动发起的异步追问尚未处理，不能直接结束任务：\n%s\n"+
						"当前模式禁止阻塞等待用户回答，请通过 manage_clarification 明确选择下一步：\n"+
						"1. 自行解决（clarification_op=\"resolve\"，附 resolve_reason）：若已通过上下文/工具自行确认答案或不再需要用户作答，主动关闭提问卡片后再 finish；\n"+
						"2. 留待后续并结束（clarification_op=\"defer\"，附 resolve_reason）：若当前可自主推进的工作已全部完成，将该追问脱离当前任务（前端保留提问卡，用户稍后作答将自动开启新任务），随后调用 finish。",
					len(pending),
					strings.Join(pending, "\n"),
				)
			}
			return fmt.Sprintf(
				"当前仍有 %d 个主动发起的异步追问尚未处理，不能直接结束任务：\n%s\n"+
					"请通过 manage_clarification 明确选择下一步：\n"+
					"1. 等待回答（clarification_op=\"wait\"）：若后续执行仍依赖用户选择或确认（尤其是用户正在填写，或本问题实质为前置必答项），等待用户作答后再继续，严禁再用文字重复追问；\n"+
					"2. 自行解决（clarification_op=\"resolve\"，附 resolve_reason）：若已通过上下文/工具自行确认答案或不再需要用户作答，主动关闭提问卡片后再 finish；\n"+
					"3. 留待后续并结束（clarification_op=\"defer\"，附 resolve_reason）：仅当当前可交付工作已全部完成、该追问仅为可选后续补充时，显式将其脱离当前任务（前端保留提问卡，用户稍后作答将自动开启新任务），随后调用 finish。",
				len(pending),
				strings.Join(pending, "\n"),
			)
		}
	}
	if closeOnAdmit && m.activeLoops <= 1 {
		m.closeLocked()
	}
	return ""
}
