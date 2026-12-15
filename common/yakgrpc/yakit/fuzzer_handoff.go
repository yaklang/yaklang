package yakit

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

const (
	WorkspaceSubscribe = "web_fuzzer_workspace/subscribe"
	WorkspaceAck       = "web_fuzzer_workspace/ack"
	WorkspaceEvent     = "web_fuzzer_workspace"
	handoffWait        = 8 * time.Second
)

type sequenceFocus struct {
	GroupID string `json:"groupId"`
	StepID  string `json:"stepId"`
}

type workspaceFrame struct {
	OperationID   string         `json:"operationId"`
	ProjectID     string         `json:"projectId"`
	Phase         string         `json:"phase"`
	Revision      string         `json:"workspaceRevision,omitempty"`
	FocusPageID   string         `json:"focusPageId,omitempty"`
	FocusSequence *sequenceFocus `json:"focusSequence,omitempty"`
	Error         string         `json:"error,omitempty"`
}

type WorkspaceHandoff struct {
	peer     *serverPushDescription
	frame    workspaceFrame
	replies  chan workspaceFrame
	finished bool
}

var workspaceOperations sync.Map // operation id -> *WorkspaceHandoff

// Only the renderer that received Prepare can acknowledge this operation.
func AcknowledgeWorkspace(peer string, data []byte) error {
	var ack workspaceFrame
	if err := json.Unmarshal(data, &ack); err != nil {
		return err
	}
	v, ok := workspaceOperations.Load(ack.OperationID)
	if !ok {
		return nil
	}
	op := v.(*WorkspaceHandoff)
	if op.peer.Name != peer || op.frame.ProjectID != ack.ProjectID {
		return nil
	}
	select {
	case op.replies <- ack:
	default:
	}
	return nil
}

func (op *WorkspaceHandoff) send(frame workspaceFrame) bool {
	data, err := json.Marshal(frame)
	return err == nil && op.peer.enqueue(&ypb.DuplexConnectionResponse{MessageType: WorkspaceEvent, Data: data, Timestamp: time.Now().UnixNano()})
}

func (op *WorkspaceHandoff) exchange(ctx context.Context, frame workspaceFrame, expected string) error {
	if !op.send(frame) {
		return ErrWorkspaceEditorUnavailable
	}
	timer := time.NewTimer(handoffWait)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-op.peer.done:
			return ErrWorkspaceEditorUnavailable
		case <-timer.C:
			return context.DeadlineExceeded
		case ack := <-op.replies:
			if ack.Phase != expected {
				continue
			}
			if ack.Error != "" {
				return fmt.Errorf("renderer %s failed: %s", expected, ack.Error)
			}
			if expected == "synced" && ack.Revision != frame.Revision {
				continue
			}
			// Older editors can acknowledge a snapshot without selecting a Sequence.
			if frame.FocusSequence != nil && (ack.FocusSequence == nil || *ack.FocusSequence != *frame.FocusSequence) {
				return fmt.Errorf("editor did not acknowledge sequence focus")
			}
			return nil
		}
	}
}

func WebFuzzerEditorConnected() bool {
	return len(snapshotServerPushSubscribers(WorkspaceEvent)) != 0
}

func PrepareWebFuzzerWorkspace(ctx context.Context, projectID string) (*WorkspaceHandoff, error) {
	peers := snapshotServerPushSubscribers(WorkspaceEvent)
	if len(peers) == 0 {
		return nil, nil
	}
	if len(peers) != 1 {
		return nil, fmt.Errorf("workspace has multiple active editors")
	}
	op := &WorkspaceHandoff{
		peer: peers[0], replies: make(chan workspaceFrame, 2),
		frame: workspaceFrame{Phase: "prepare", OperationID: uuid.NewString(), ProjectID: projectID},
	}
	workspaceOperations.Store(op.frame.OperationID, op)
	if err := op.exchange(ctx, op.frame, "ready"); err != nil {
		op.Close()
		return nil, fmt.Errorf("prepare workspace: %w", err)
	}
	workspaceStorage.Lock()
	workspaceStorage.owner = op
	workspaceStorage.Unlock()
	return op, nil
}

func (op *WorkspaceHandoff) releaseWriter() {
	workspaceStorage.Lock()
	if workspaceStorage.owner == op {
		workspaceStorage.owner = nil
	}
	workspaceStorage.Unlock()
}

// Finish is sent only after commit. An acknowledgement timeout cannot undo a commit.
func (op *WorkspaceHandoff) Finish(revision, focus string) string {
	return op.finish(revision, focus, nil)
}

func (op *WorkspaceHandoff) FocusSequence(revision, groupID, stepID string) string {
	return op.finish(revision, "", &sequenceFocus{GroupID: groupID, StepID: stepID})
}

func (op *WorkspaceHandoff) finish(revision, focus string, sequence *sequenceFocus) string {
	op.finished = true
	op.releaseWriter()
	frame := op.frame
	frame.Phase, frame.Revision, frame.FocusPageID, frame.FocusSequence = "finish", revision, focus, sequence
	if err := op.exchange(context.Background(), frame, "synced"); err != nil {
		if err == context.DeadlineExceeded {
			return "timeout"
		}
		return "failed"
	}
	return "synced"
}

func (op *WorkspaceHandoff) Close() {
	if op == nil {
		return
	}
	op.releaseWriter()
	workspaceOperations.Delete(op.frame.OperationID)
	if !op.finished {
		frame := op.frame
		frame.Phase = "abort"
		op.send(frame)
	}
}
