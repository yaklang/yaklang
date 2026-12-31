package aicommon

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/ai/aid/interaction"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

const SyncUIInteraction = "ui_interaction"

type UIClientCapabilities struct {
	Protocol  string          `json:"protocol"`
	Questions bool            `json:"questions"`
	Catalog   json.RawMessage `json:"catalog,omitempty"`
}

type uiQuestion struct {
	Request    interaction.QuestionRequest
	origin     *Config
	ctx        context.Context
	done       chan struct{}
	timer      *time.Timer
	answer     string
	receipt    *questionReceipt
	submission *interaction.Submission
	manager    *ClarificationManager
	createdAt  int64
	updatedAt  int64
}

type clarificationResult struct {
	requestID  string
	state      string
	answer     string
	submission *interaction.Submission
}

type UIUserMessage struct {
	ID       string                 `json:"id"`
	TaskID   string                 `json:"taskId,omitempty"` // Set only when the reply starts a new queue task.
	Text     string                 `json:"text"`
	Metadata interaction.Submission `json:"metadata"`
}

// Store just enough to recognize a retried tool submission, without publishing its answers.
type questionReceipt struct {
	ID        string `json:"id"`
	RequestID string `json:"requestId"`
	Digest    string `json:"digest"`
}

func makeQuestionReceipt(submission interaction.Submission) questionReceipt {
	raw, _ := json.Marshal(submission)
	return questionReceipt{ID: submission.ID, RequestID: submission.RequestID, Digest: fmt.Sprintf("%x", sha256.Sum256(raw))}
}

type questionSnapshot struct {
	interaction.QuestionRequest
	Receipt *questionReceipt `json:"submissionReceipt,omitempty"`
}

// UISession is shared by the parent and its workers, but never across sessions.
// Durable snapshots use the existing event journal and are replayable by old
// clients through the ordinary text fallback projected at the delivery boundary.
type UISession struct {
	mu        sync.Mutex
	client    UIClientCapabilities
	questions map[string]*uiQuestion
	tasks     map[string]*ClarificationManager
	receipts  map[string]questionReceipt
	restored  bool
	artifacts map[string]*UIArtifact
}

func newUISession() *UISession {
	return &UISession{
		questions: map[string]*uiQuestion{},
		tasks:     map[string]*ClarificationManager{},
		receipts:  map[string]questionReceipt{},
		artifacts: map[string]*UIArtifact{},
	}
}

func (c *Config) UISession() *UISession {
	s := c.GetSessionPromptState()
	s.m.Lock()
	defer s.m.Unlock()
	if s.uiSession == nil {
		s.uiSession = newUISession()
	}
	return s.uiSession
}

func WithClientUI(raw string) ConfigOption {
	return func(c *Config) error {
		if len(raw) > 1024*1024 {
			return fmt.Errorf("client UI catalog exceeds 1 MiB")
		}
		var client UIClientCapabilities
		if raw != "" {
			if err := json.Unmarshal([]byte(raw), &client); err != nil {
				return fmt.Errorf("invalid client UI capabilities: %w", err)
			}
			if client.Protocol != interaction.Protocol {
				client = UIClientCapabilities{} // Unknown protocol negotiates plain text.
			}
			if len(client.Catalog) > 0 && string(client.Catalog) != "null" {
				var catalog interaction.Catalog
				if err := json.Unmarshal(client.Catalog, &catalog); err != nil {
					return err
				}
				if err := catalog.Validate(); err != nil {
					return err
				}
			}
		}
		s := c.UISession()
		s.mu.Lock()
		s.client = client
		s.mu.Unlock()
		return nil
	}
}

func (c *Config) UIQuestionsEnabled() bool {
	s := c.UISession()
	s.mu.Lock()
	defer s.mu.Unlock()
	return c.GetAllowUserInteraction() && s.client.Protocol == interaction.Protocol && s.client.Questions
}

func (c *Config) RestoreUIInteractions() error {
	var restoredSnapshots []SessionSnapshotClarificationItem
	defer func() {
		if len(restoredSnapshots) > 0 {
			c.syncRestoredSessionSnapshotClarifications(restoredSnapshots...)
		}
	}()
	s := c.UISession()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.restored {
		return nil
	}
	var acceptedMessages []UIUserMessage
	if c.PersistentSessionId != "" && c.GetDB() != nil {
		events, err := yakit.QueryAIEvent(c.GetDB(), &ypb.AIEventFilter{
			SessionID: c.PersistentSessionId, EventType: []string{"ui_question", "user_message", "ui_component"},
		})
		if err != nil {
			return err
		}
		sort.Slice(events, func(i, j int) bool { return events[i].ID < events[j].ID })
		for _, e := range events {
			if e.Type == "ui_question" {
				var q questionSnapshot
				if json.Unmarshal(e.Content, &q) == nil && q.ID != "" {
					createdAt := e.Timestamp
					if prev := s.questions[q.ID]; prev != nil && prev.createdAt > 0 {
						createdAt = prev.createdAt
					}
					s.questions[q.ID] = &uiQuestion{
						Request:   q.QuestionRequest,
						receipt:   q.Receipt,
						createdAt: createdAt,
						updatedAt: e.Timestamp,
					}
					if q.Receipt != nil && q.Receipt.RequestID == q.ID {
						s.receipts[q.Receipt.ID] = *q.Receipt
					}
				}
			} else if e.Type == "ui_component" {
				var artifact UIArtifact
				if json.Unmarshal(e.Content, &artifact) == nil && artifact.Document.ID != "" {
					s.artifacts[artifact.Document.ID] = &artifact
				}
			} else {
				var message UIUserMessage
				if json.Unmarshal(e.Content, &message) == nil && message.ID != "" {
					s.receipts[message.ID] = makeQuestionReceipt(message.Metadata)
					acceptedMessages = append(acceptedMessages, message)
				}
			}
		}
	}
	// A durable user message can precede its terminal question snapshot if the
	// process stops between the two writes. Recover from the accepted receipt.
	for _, receipt := range acceptedMessages {
		if receipt.Metadata.Source != "questionnaire" {
			continue
		}
		if q := s.questions[receipt.Metadata.RequestID]; q != nil && q.Request.State != "submitted" {
			q.Request.State, q.Request.Touched, q.Request.Deadline = "submitted", true, 0
			q.Request.Resolution, q.Request.ResolveReason = "", ""
			q.answer = receipt.Text
			if err := c.emitQuestion(q); err != nil {
				return err
			}
		}
	}
	for _, q := range s.questions {
		if q.Request.State != "pending" && q.Request.State != "expired" {
			continue
		}
		kind := q.Request.ReplyTo.Kind
		// Old blocking questions have no durable recipient. Only conversation
		// questions could run asynchronously.
		if kind == "" && q.Request.Mode == "async" {
			q.Request.ReplyTo.Kind = interaction.ReplyToConversation
			continue
		}
		if kind != interaction.ReplyToConversation {
			q.Request.State, q.Request.Deadline = "cancelled", 0
			if err := c.emitQuestion(q); err != nil {
				return err
			}
		}
	}
	for _, q := range s.questions {
		if q.Request.State == "pending" && q.Request.Deadline > 0 && !q.Request.Touched {
			id := q.Request.ID
			q.timer = time.AfterFunc(time.Until(time.UnixMilli(q.Request.Deadline)), func() {
				if c.GetContext().Err() == nil {
					_ = c.UpdateQuestion(id, "expire")
				}
			})
		}
		restoredSnapshots = append(restoredSnapshots, buildClarificationSnapshotItemFromQuestion(q))
	}
	s.restored = true
	return nil
}

func (c *Config) emitQuestion(q *uiQuestion) error {
	_, err := c.EmitJSON("ui_question", "ui_question", questionSnapshot{q.Request, q.receipt})
	return err
}

// RequestQuestions returns immediately in async mode. Blocking mode waits only
// for this request; cancellation never implies authorization for another action.
func (c *Config) RequestQuestions(ctx context.Context, taskID string, questions []interaction.Question, blocking bool, timeoutSeconds int) (any, error) {
	return c.RequestClarification(ctx, taskID, questions, nil, blocking, timeoutSeconds)
}

func (c *Config) RequestClarification(ctx context.Context, taskID string, questions []interaction.Question, form *interaction.QuestionForm, blocking bool, timeoutSeconds int) (any, error) {
	request := interaction.QuestionRequest{Questions: questions, Form: form, ReplyTo: interaction.QuestionRecipient{Kind: interaction.ReplyToConversation}}
	result, err := c.requestClarification(ctx, nil, taskID, request, blocking, timeoutSeconds)
	if err != nil {
		return nil, err
	}
	if !blocking {
		instruction := "Question sent asynchronously without blocking this call. Continue independent work now and do NOT repeat this question in prose. Before finishing the task, if this question is still pending, use manage_clarification to wait for the user's answer, resolve it if you found the answer yourself, or defer it to a follow-up turn."
		if !c.ClarificationBlockingAllowed() {
			instruction = "Question sent asynchronously without blocking this call. Continue independent work now and do NOT repeat this question in prose. Blocking wait is disabled in this mode; before finishing, if this question is still pending, use manage_clarification to resolve it if confirmed from evidence or defer it to a follow-up turn."
		}
		return map[string]any{"status": "accepted", "requestId": result.requestID, "instruction": instruction}, nil
	}
	return map[string]any{"status": result.state, "answer": result.answer}, nil
}

// requestToolQuestion returns the validated submission to the invoking tool.
// The tool can withdraw ctx independently of the enclosing taskCtx.
// A dismissed question has no submission. An explicit form skip maps to an MCP decline.
func (c *Config) requestToolQuestion(ctx, taskCtx context.Context, taskID string, request interaction.QuestionRequest) (*interaction.Submission, error) {
	request.ReplyTo.Kind = interaction.ReplyToTool
	result, err := c.requestClarification(ctx, taskCtx, taskID, request, true, 0)
	if request.Form != nil && result.state == "skipped" {
		return nil, aitool.ErrFormSkipped
	}
	return result.submission, err
}

func (c *Config) requestClarification(ctx, taskCtx context.Context, taskID string, request interaction.QuestionRequest, blocking bool, timeoutSeconds int) (clarificationResult, error) {
	// A tool may need a human response after the model has already
	// spent its clarification budget. Keep both budgets bounded independently.
	budget := clarificationBudget{taskID: taskID, replyToTool: request.ReplyTo.Kind == interaction.ReplyToTool}
	if err := c.checkClarificationAllowed(budget, blocking); err != nil {
		return clarificationResult{}, err
	}
	if ctx == nil {
		ctx = c.GetContext()
	}
	if err := ctx.Err(); err != nil {
		return clarificationResult{}, err
	}
	if !c.UIQuestionsEnabled() {
		return clarificationResult{}, fmt.Errorf("client does not support structured questions")
	}
	if err := c.RestoreUIInteractions(); err != nil {
		return clarificationResult{}, err
	}
	mode := "async"
	if blocking {
		mode = "blocking"
	}
	request.ID = uuid.NewString()
	request.TaskID = taskID
	request.Mode = mode
	request.State = "pending"
	request.Touched = false
	request.Deadline = 0
	if err := request.Validate(); err != nil {
		return clarificationResult{}, err
	}
	if timeoutSeconds < 0 || timeoutSeconds > 86400 {
		return clarificationResult{}, fmt.Errorf("timeoutSeconds must be between 0 and 86400")
	}
	if !blocking && timeoutSeconds > 0 {
		request.Deadline = time.Now().Add(time.Duration(timeoutSeconds) * time.Second).UnixMilli()
	}
	now := time.Now().Unix()
	done := make(chan struct{})
	q := &uiQuestion{Request: request, origin: c, ctx: ctx, done: done, createdAt: now, updatedAt: now}
	if err := c.acquireClarification(budget, blocking); err != nil {
		return clarificationResult{}, err
	}
	s := c.UISession()
	s.mu.Lock()
	// Serialize admission with disabling/cancelling questions in this session.
	if !c.GetAllowUserInteraction() {
		s.mu.Unlock()
		c.releaseClarification(budget)
		return clarificationResult{}, fmt.Errorf("user clarification is disabled for this session")
	}
	pending := 0
	for _, old := range s.questions {
		if old.Request.State == "pending" {
			pending++
		}
	}
	if pending >= 3 {
		s.mu.Unlock()
		c.releaseClarification(budget)
		return clarificationResult{}, fmt.Errorf("three questions are already pending; continue independent work instead of asking again")
	}
	// Restore and admission may outlive the caller. No question was sent.
	if err := ctx.Err(); err != nil {
		s.mu.Unlock()
		c.releaseClarification(budget)
		return clarificationResult{}, err
	}
	s.questions[request.ID] = q
	if !blocking && taskID != "" {
		q.manager = s.tasks[taskID]
	}
	if err := c.emitQuestion(q); err != nil {
		delete(s.questions, request.ID)
		c.releaseClarification(budget)
		s.mu.Unlock()
		return clarificationResult{}, err
	}
	if q.manager != nil {
		q.manager.registerLocked(q)
	}
	if request.Deadline > 0 {
		q.timer = time.AfterFunc(time.Until(time.UnixMilli(request.Deadline)), func() {
			if c.GetContext().Err() == nil {
				_ = c.UpdateQuestion(request.ID, "expire")
			}
		})
	}
	admittedSnapshot := buildClarificationSnapshotItemFromQuestion(q)
	s.mu.Unlock()
	c.RecordSessionSnapshotClarifications(admittedSnapshot)
	if !blocking {
		return clarificationResult{requestID: request.ID}, nil
	}
	select {
	case <-ctx.Done():
		if !budget.replyToTool {
			operation := "cancel"
			if ctx.Err() == context.DeadlineExceeded {
				operation = "expire"
			}
			_ = c.UpdateQuestion(request.ID, operation)
			return clarificationResult{}, ctx.Err()
		}
	case <-done:
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	result := clarificationResult{state: q.Request.State, answer: q.answer, submission: q.submission}
	if !budget.replyToTool {
		return result, nil
	}

	// Both signals may be ready. Decide delivery under the same lock as
	// AcceptQuestionAnswer and keep only the receipt for idempotent retries.
	q.submission, q.answer, q.ctx, q.origin = nil, "", nil, nil
	waitErr := ctx.Err()
	if waitErr == nil {
		return result, nil
	}
	if result.state == "pending" || result.state == "submitted" {
		// An explicit skip, an answer, a timeout and task cancellation all
		// consume quota. Only an unanswered withdrawal returns a slot.
		if result.state == "pending" && waitErr == context.Canceled && taskCtx.Err() == nil && c.GetContext().Err() == nil {
			c.releaseClarification(budget)
		}
		q.Request.State = "cancelled"
		if waitErr == context.DeadlineExceeded {
			q.Request.State = "expired"
		}
		if q.done != nil {
			close(q.done)
			q.done = nil
		}
		if err := c.emitQuestion(q); err != nil {
			waitErr = errors.Join(waitErr, err)
		}
	}
	return clarificationResult{}, waitErr
}

// Disabling this runtime also releases its pending waits. A worker shares the
// session journal but must not cancel questions owned by its parent.
func (c *Config) cancelPendingClarifications() error {
	var cancelledSnapshots []SessionSnapshotClarificationItem
	defer func() {
		if len(cancelledSnapshots) > 0 {
			c.RecordSessionSnapshotClarifications(cancelledSnapshots...)
		}
	}()
	s := c.UISession()
	s.mu.Lock()
	defer s.mu.Unlock()
	var firstErr error
	now := time.Now().Unix()
	for _, q := range s.questions {
		if q.origin != c || (q.Request.State != "pending" && q.Request.State != "expired") {
			continue
		}
		q.Request.State, q.Request.Deadline = "cancelled", 0
		q.updatedAt = now
		if q.timer != nil {
			q.timer.Stop()
		}
		if q.done != nil {
			close(q.done)
			q.done = nil
		}
		if err := c.emitQuestion(q); err != nil && firstErr == nil {
			firstErr = err
		}
		if q.manager != nil {
			q.manager.notifyStateChangeLocked(q)
		}
		cancelledSnapshots = append(cancelledSnapshots, buildClarificationSnapshotItemFromQuestion(q))
	}
	return firstErr
}

func (c *Config) UpdateQuestion(id, operation string) error {
	if err := c.RestoreUIInteractions(); err != nil {
		return err
	}
	var updatedSnapshot *SessionSnapshotClarificationItem
	defer func() {
		if updatedSnapshot != nil {
			c.RecordSessionSnapshotClarifications(*updatedSnapshot)
		}
	}()
	s := c.UISession()
	s.mu.Lock()
	defer s.mu.Unlock()
	q := s.questions[id]
	if q == nil {
		return fmt.Errorf("question request does not belong to this session")
	}
	if q.Request.State == "submitted" || q.Request.State == "skipped" || q.Request.State == "cancelled" ||
		(q.Request.Mode == "blocking" && q.Request.State == "expired") {
		return nil
	}
	next := *q
	next.updatedAt = time.Now().Unix()
	switch operation {
	case "touch":
		next.Request.Touched = true
		next.Request.Deadline = 0
		if next.Request.State == "expired" {
			next.Request.State = "pending"
		}
	case "expire":
		// A tool's own deadline ends its waiter even after an option was touched.
		// A client cannot end a blocking wait by submitting an early expiry.
		timedOut := q.Request.Mode == "blocking" && q.ctx != nil && q.ctx.Err() == context.DeadlineExceeded
		if !timedOut && (q.Request.State != "pending" || q.Request.Touched || q.Request.Deadline == 0 || time.Now().UnixMilli() < q.Request.Deadline) {
			return nil
		}
		next.Request.State = "expired"
	case "skip":
		next.Request.State = "skipped"
		next.Request.Resolution, next.Request.ResolveReason = "", ""
	case "cancel":
		next.Request.State = "cancelled"
		next.Request.Resolution, next.Request.ResolveReason = "", ""
	default:
		return fmt.Errorf("unknown question operation %q", operation)
	}
	if err := c.emitQuestion(&next); err != nil {
		return err
	}
	*q = next
	snap := buildClarificationSnapshotItemFromQuestion(q)
	updatedSnapshot = &snap
	if (q.Request.State != "pending" || operation == "touch") && q.timer != nil {
		q.timer.Stop()
	}
	if q.Request.State != "pending" && q.done != nil {
		close(q.done)
		q.done = nil
	}
	if q.manager != nil {
		q.manager.notifyStateChangeLocked(q)
	}
	return nil
}

func (c *Config) HandleUIControl(event *ypb.AIInputEvent) error {
	if len(event.SyncJsonInput) > 16*1024 {
		return fmt.Errorf("UI control exceeds 16 KiB")
	}
	var control struct {
		RequestID   string                   `json:"requestId"`
		Operation   string                   `json:"operation"`
		Diagnostics []interaction.Diagnostic `json:"diagnostics"`
	}
	err := json.Unmarshal([]byte(event.SyncJsonInput), &control)
	if err == nil {
		if control.Operation == "diagnostics" {
			err = c.ReportUIDiagnostics(control.RequestID, control.Diagnostics)
		} else {
			err = c.UpdateQuestion(control.RequestID, control.Operation)
		}
	}
	payload := map[string]any{"requestId": control.RequestID, "operation": control.Operation, "ok": err == nil}
	if err != nil {
		payload["error"] = err.Error()
	}
	c.EmitSyncJSON("ui_receipt", "ui_receipt", payload, event.SyncID)
	return err
}

// AcceptQuestionAnswer owns deduplication, validation, journaling and wakeup.
// deliver chooses current-task steering or new-task admission at the server.
func (c *Config) AcceptQuestionAnswer(event *ypb.AIInputEvent, deliver func(string, string, *Config) (string, error)) error {
	if !c.GetAllowUserInteraction() {
		return fmt.Errorf("user clarification is disabled for this session")
	}
	if err := c.RestoreUIInteractions(); err != nil {
		return err
	}
	var receipt interaction.Submission
	if len(event.UserInteraction) > 128*1024 {
		return fmt.Errorf("interaction submission exceeds 128 KiB")
	}
	if err := json.Unmarshal([]byte(event.UserInteraction), &receipt); err != nil {
		return err
	}
	if strings.TrimSpace(receipt.ID) == "" || len(receipt.ID) > 128 || receipt.Source != "questionnaire" {
		return fmt.Errorf("invalid submission id or source")
	}
	var answeredSnapshot *SessionSnapshotClarificationItem
	defer func() {
		if answeredSnapshot != nil {
			c.RecordSessionSnapshotClarifications(*answeredSnapshot)
		}
	}()
	s := c.UISession()
	s.mu.Lock()
	defer s.mu.Unlock()
	key := makeQuestionReceipt(receipt)
	if previous, exists := s.receipts[receipt.ID]; exists {
		if previous.RequestID != receipt.RequestID {
			return fmt.Errorf("submission id already belongs to another request")
		}
		if previous.Digest != key.Digest {
			return fmt.Errorf("submission id was reused with different answers")
		}
		c.EmitSyncJSON("ui_receipt", "ui_receipt", map[string]any{"id": receipt.ID, "ok": true}, event.SyncID)
		return nil
	}
	q := s.questions[receipt.RequestID]
	if q == nil {
		return fmt.Errorf("question request does not belong to this session")
	}
	if q.Request.State == "submitted" {
		return fmt.Errorf("question already answered")
	}
	if q.Request.State == "skipped" || q.Request.State == "cancelled" ||
		(q.Request.Mode == "blocking" && q.Request.State == "expired") {
		return fmt.Errorf("question is already closed")
	}
	if q.Request.ReplyTo.Kind != interaction.ReplyToConversation && q.Request.ReplyTo.Kind != interaction.ReplyToTool {
		return fmt.Errorf("unknown question recipient")
	}
	var text string
	var err error
	if q.Request.Form != nil {
		if len(receipt.Answers) != 0 {
			return fmt.Errorf("form replies must use values")
		}
		text, err = q.Request.Form.AnswerText(receipt.Values)
	} else {
		if receipt.Values != nil {
			return fmt.Errorf("question replies must use answers")
		}
		text, err = q.Request.AnswerText(receipt.Answers)
	}
	if err != nil {
		return err
	}
	steered := false
	// The tool receives its own answer through the waiting invocation.
	if q.Request.ReplyTo.Kind == interaction.ReplyToTool {
		if q.done == nil || q.ctx == nil || q.ctx.Err() != nil {
			return fmt.Errorf("the tool invocation is no longer waiting")
		}
		// Commit the terminal state and its receipt in one journal event.
		// A failed write leaves the waiter and pending question available for retry.
		next := *q
		next.receipt = &key
		next.Request.Touched, next.Request.Deadline = true, 0
		next.Request.Resolution, next.Request.ResolveReason = "", ""
		next.Request.State = "skipped"
		next.updatedAt = time.Now().Unix()
		if q.Request.Form != nil || text != "" {
			next.Request.State, next.submission = "submitted", &receipt
		}
		if err := c.emitQuestion(&next); err != nil {
			return err
		}
		*q = next
	} else if text != "" {
		origin := q.origin
		if q.ctx == nil || q.ctx.Err() != nil || (q.manager != nil && !q.manager.canSteerQuestionLocked(q.Request.ID)) {
			origin = nil
		}
		taskID, err := deliver(text, q.Request.TaskID, origin)
		if err != nil {
			return err
		}
		steered = origin != nil && taskID == ""
		message := UIUserMessage{ID: receipt.ID, TaskID: taskID, Text: text, Metadata: receipt}
		// Admission succeeded: retries in this runtime must never deliver twice,
		// even if the transport disconnects while publishing the receipt. Update
		// in-memory state and manager cursor before emitting over the wire.
		s.receipts[receipt.ID] = key
		q.Request.State = "submitted"
		q.Request.Resolution, q.Request.ResolveReason = "", ""
		q.answer = text
		q.Request.Touched = true
		q.Request.Deadline = 0
		q.updatedAt = time.Now().Unix()
		if q.timer != nil {
			q.timer.Stop()
		}
		if q.manager != nil {
			if steered {
				q.manager.onSteeredAnswerLocked(q)
			} else {
				q.manager.notifyStateChangeLocked(q)
			}
		}
		snap := buildClarificationSnapshotItemFromQuestion(q)
		answeredSnapshot = &snap
		if _, err := c.EmitJSON("user_message", "user_message", message); err != nil {
			return err
		}
	} else {
		q.Request.State = "skipped"
		q.Request.Resolution, q.Request.ResolveReason = "", ""
		q.updatedAt = time.Now().Unix()
	}
	q.answer = text
	q.Request.Touched = true
	q.Request.Deadline = 0
	if q.updatedAt <= 0 {
		q.updatedAt = time.Now().Unix()
	}
	if q.timer != nil {
		q.timer.Stop()
	}
	if q.receipt == nil {
		if err := c.emitQuestion(q); err != nil {
			// A conversation reply already admitted as a user message owns its
			// receipt. Recovery can reconstruct this secondary snapshot.
			if _, accepted := s.receipts[receipt.ID]; !accepted {
				return err
			}
		}
	}
	s.receipts[receipt.ID] = key
	snap := buildClarificationSnapshotItemFromQuestion(q)
	answeredSnapshot = &snap
	if q.done != nil {
		close(q.done)
		q.done = nil
	}
	if q.manager != nil && q.Request.State != "submitted" {
		q.manager.notifyStateChangeLocked(q)
	}
	c.EmitSyncJSON("ui_receipt", "ui_receipt", map[string]any{"id": receipt.ID, "ok": true}, event.SyncID)
	return nil
}
