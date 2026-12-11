package aireact

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func waitEvent(
	t *testing.T,
	ctx context.Context,
	out <-chan *schema.AiOutputEvent,
	match func(*schema.AiOutputEvent) bool,
) *schema.AiOutputEvent {
	t.Helper()
	for {
		select {
		case event := <-out:
			if match(event) {
				return event
			}
		case <-ctx.Done():
			t.Fatal("timed out waiting for runtime event")
			return nil
		}
	}
}

// A queue control that loses the race with consumption must still answer on its
// own sync ID. The Console keeps the row pending until a correlated response
// arrives; an uncorrelated error event would time out and hide the real reason.
func TestReAct_QueueControlAfterConsumptionReturnsCorrelatedFailure(t *testing.T) {
	in := make(chan *ypb.AIInputEvent, 16)
	out := make(chan *schema.AiOutputEvent, 1024)

	var rootOnce, followOnce sync.Once
	var releaseRootOnce, releaseFollowOnce sync.Once
	rootStarted := make(chan struct{})
	followStarted := make(chan struct{})
	releaseRoot := make(chan struct{})
	releaseFollow := make(chan struct{})
	releaseRootNow := func() { releaseRootOnce.Do(func() { close(releaseRoot) }) }
	releaseFollowNow := func() { releaseFollowOnce.Do(func() { close(releaseFollow) }) }

	ins, err := NewTestReAct(
		aicommon.WithAICallback(func(i aicommon.AICallerConfigIf, req *aicommon.AIRequest) (*aicommon.AIResponse, error) {
			prompt := req.GetPrompt()
			if isPrimaryDecisionPrompt(prompt) && utils.MatchAnyOfSubString(prompt, "root task") {
				rootOnce.Do(func() { close(rootStarted) })
				select {
				case <-releaseRoot:
				case <-req.GetContext().Done():
					return nil, req.GetContext().Err()
				}
			}
			if isPrimaryDecisionPrompt(prompt) && utils.MatchAnyOfSubString(prompt, "follow-up task") {
				followOnce.Do(func() { close(followStarted) })
				select {
				case <-releaseFollow:
				case <-req.GetContext().Done():
					return nil, req.GetContext().Err()
				}
			}
			return mockedToolCallingForRemove(i, req)
		}),
		aicommon.WithEventInputChan(in),
		aicommon.WithEventHandler(func(event *schema.AiOutputEvent) {
			select {
			case out <- event:
			default:
			}
		}),
		aicommon.WithAgreePolicy(aicommon.AgreePolicyYOLO),
	)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	defer releaseRootNow()
	defer releaseFollowNow()
	defer close(in)

	if err := ins.SendInputEvent(&ypb.AIInputEvent{IsFreeInput: true, FreeInput: "root task"}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-rootStarted:
	case <-ctx.Done():
		t.Fatal("root task did not start")
	}

	if err := ins.SendInputEvent(&ypb.AIInputEvent{IsFreeInput: true, FreeInput: "follow-up task"}); err != nil {
		t.Fatal(err)
	}
	var followUpTaskID string
	waitEvent(t, ctx, out, func(event *schema.AiOutputEvent) bool {
		if event.NodeId != "react_task_enqueue" {
			return false
		}
		var payload map[string]any
		if json.Unmarshal(event.Content, &payload) != nil {
			return false
		}
		if payload["react_task_input"] != "follow-up task" {
			return false
		}
		followUpTaskID, _ = payload["react_task_id"].(string)
		return followUpTaskID != ""
	})

	// Let the current turn finish: the queued follow-up is dequeued and starts
	// executing, which is the exact window the reported removal race hits.
	releaseRootNow()
	select {
	case <-followStarted:
	case <-ctx.Done():
		t.Fatal("follow-up task did not start after the root turn finished")
	}

	for _, control := range []struct {
		syncType string
		syncID   string
	}{
		{syncType: SYNC_TYPE_REACT_REMOVE_TASK, syncID: "remove-after-consume"},
		{syncType: SYNC_TYPE_REACT_JUMP_QUEUE, syncID: "jump-after-consume"},
	} {
		payload, _ := json.Marshal(map[string]string{"task_id": followUpTaskID})
		if err := ins.SendInputEvent(&ypb.AIInputEvent{
			IsSyncMessage: true,
			SyncType:      control.syncType,
			SyncJsonInput: string(payload),
			SyncID:        control.syncID,
		}); err != nil {
			t.Fatal(err)
		}
		result := waitEvent(t, ctx, out, func(event *schema.AiOutputEvent) bool {
			return event.IsSync && event.SyncID == control.syncID
		})
		var receipt map[string]any
		if err := json.Unmarshal(result.Content, &receipt); err != nil {
			t.Fatalf("%s receipt is not JSON: %v", control.syncType, err)
		}
		if success, ok := receipt["success"].(bool); !ok || success {
			t.Fatalf("%s must report success=false for a consumed task, got %v", control.syncType, receipt)
		}
		if code, _ := receipt["error_code"].(string); code != QueueControlErrorTaskAlreadyConsumed {
			t.Fatalf("%s error_code = %q, want %q", control.syncType, code, QueueControlErrorTaskAlreadyConsumed)
		}
		if message, _ := receipt["error"].(string); message == "" {
			t.Fatalf("%s must include a human-readable error", control.syncType)
		}
		if tasks, ok := receipt["tasks"].([]any); !ok || len(tasks) != 0 {
			t.Fatalf("%s receipt must carry the current queue snapshot, got %v", control.syncType, receipt["tasks"])
		}
	}
}

// A dequeue hook runs after GetFirst removes the task but before RuntimeTasks
// publishes it. A queue control processed in that window must still classify
// the task as consumed, not unknown; otherwise the UI reports "not in queue"
// for a message that is about to execute.
func TestReAct_QueueControlDuringDequeueHandoffReturnsConsumed(t *testing.T) {
	in := make(chan *ypb.AIInputEvent, 16)
	out := make(chan *schema.AiOutputEvent, 1024)

	var rootOnce, followOnce, dequeueOnce sync.Once
	var releaseRootOnce, releaseFollowOnce, releaseDequeueOnce sync.Once
	rootStarted := make(chan struct{})
	followStarted := make(chan struct{})
	dequeueStarted := make(chan struct{})
	releaseRoot := make(chan struct{})
	releaseFollow := make(chan struct{})
	releaseDequeue := make(chan struct{})
	releaseRootNow := func() { releaseRootOnce.Do(func() { close(releaseRoot) }) }
	releaseFollowNow := func() { releaseFollowOnce.Do(func() { close(releaseFollow) }) }
	releaseDequeueNow := func() { releaseDequeueOnce.Do(func() { close(releaseDequeue) }) }

	ins, err := NewTestReAct(
		aicommon.WithAICallback(func(i aicommon.AICallerConfigIf, req *aicommon.AIRequest) (*aicommon.AIResponse, error) {
			prompt := req.GetPrompt()
			if isPrimaryDecisionPrompt(prompt) && utils.MatchAnyOfSubString(prompt, "root task") {
				rootOnce.Do(func() { close(rootStarted) })
				select {
				case <-releaseRoot:
				case <-req.GetContext().Done():
					return nil, req.GetContext().Err()
				}
			}
			if isPrimaryDecisionPrompt(prompt) && utils.MatchAnyOfSubString(prompt, "follow-up task") {
				followOnce.Do(func() { close(followStarted) })
				select {
				case <-releaseFollow:
				case <-req.GetContext().Done():
					return nil, req.GetContext().Err()
				}
			}
			return mockedToolCallingForRemove(i, req)
		}),
		aicommon.WithEventInputChan(in),
		aicommon.WithEventHandler(func(event *schema.AiOutputEvent) {
			select {
			case out <- event:
			default:
			}
		}),
		aicommon.WithAgreePolicy(aicommon.AgreePolicyYOLO),
	)
	if err != nil {
		t.Fatal(err)
	}

	ins.taskQueue.AddDequeueHook(func(task aicommon.AIStatefulTask, reason string) {
		if reason != "normal" || task.GetUserInput() != "follow-up task" {
			return
		}
		dequeueOnce.Do(func() { close(dequeueStarted) })
		<-releaseDequeue
	})

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	defer releaseRootNow()
	defer releaseFollowNow()
	defer releaseDequeueNow()
	defer close(in)

	if err := ins.SendInputEvent(&ypb.AIInputEvent{IsFreeInput: true, FreeInput: "root task"}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-rootStarted:
	case <-ctx.Done():
		t.Fatal("root task did not start")
	}

	if err := ins.SendInputEvent(&ypb.AIInputEvent{IsFreeInput: true, FreeInput: "follow-up task"}); err != nil {
		t.Fatal(err)
	}
	var followUpTaskID string
	waitEvent(t, ctx, out, func(event *schema.AiOutputEvent) bool {
		if event.NodeId != "react_task_enqueue" {
			return false
		}
		var payload map[string]any
		if json.Unmarshal(event.Content, &payload) != nil {
			return false
		}
		if payload["react_task_input"] != "follow-up task" {
			return false
		}
		followUpTaskID, _ = payload["react_task_id"].(string)
		return followUpTaskID != ""
	})

	// Release the root turn and stop inside the dequeue hook: the task has left
	// the queue but is not yet in RuntimeTasks.
	releaseRootNow()
	select {
	case <-dequeueStarted:
	case <-ctx.Done():
		t.Fatal("follow-up task was not dequeued")
	}

	payload, _ := json.Marshal(map[string]string{"task_id": followUpTaskID})
	syncID := "remove-during-dequeue-handoff"
	if err := ins.SendInputEvent(&ypb.AIInputEvent{
		IsSyncMessage: true,
		SyncType:      SYNC_TYPE_REACT_REMOVE_TASK,
		SyncJsonInput: string(payload),
		SyncID:        syncID,
	}); err != nil {
		t.Fatal(err)
	}
	result := waitEvent(t, ctx, out, func(event *schema.AiOutputEvent) bool {
		return event.IsSync && event.SyncID == syncID
	})
	var receipt map[string]any
	if err := json.Unmarshal(result.Content, &receipt); err != nil {
		t.Fatalf("remove receipt is not JSON: %v", err)
	}
	if success, ok := receipt["success"].(bool); !ok || success {
		t.Fatalf("remove during hand-off must report success=false, got %v", receipt)
	}
	if code, _ := receipt["error_code"].(string); code != QueueControlErrorTaskAlreadyConsumed {
		t.Fatalf("error_code = %q, want %q", code, QueueControlErrorTaskAlreadyConsumed)
	}

	releaseDequeueNow()
	select {
	case <-followStarted:
	case <-ctx.Done():
		t.Fatal("follow-up task did not start after the dequeue hook was released")
	}
}
