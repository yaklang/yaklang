package aicommon

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/schema"
)

func TestAIStatefulTaskBase_TaskBaseOptions(t *testing.T) {
	task := newStatefulTaskBase("task-1", "input",
		WithStatefulTaskBaseName("scan logs"),
		WithStatefulTaskBaseSubAgent(),
	)
	require.Equal(t, "scan logs", task.GetName())
	require.True(t, task.IsSubAgent())
}

func TestAIStatefulTaskBase_TaskSemanticAccessors(t *testing.T) {
	task := NewStatefulTaskBase("task-1", "input", nil, nil, true)

	task.SetTaskRetrievalInfo(&AITaskRetrievalInfo{
		Tags:      []string{"java", "rewrite"},
		Questions: []string{"哪些方法需要重写？"},
		Target:    "提升可读性",
	})

	info := task.GetTaskRetrievalInfo()
	if info == nil {
		t.Fatal("unexpected nil retrieval info")
	}
	if len(info.Tags) != 2 || info.Tags[0] != "java" || info.Tags[1] != "rewrite" {
		t.Fatalf("unexpected tags: %#v", info.Tags)
	}
	if len(info.Questions) != 1 || info.Questions[0] != "哪些方法需要重写？" {
		t.Fatalf("unexpected questions: %#v", info.Questions)
	}
	if info.Target != "提升可读性" {
		t.Fatalf("unexpected target: %#v", info.Target)
	}

	info.Tags[0] = "mutated"
	info.Questions[0] = "mutated"
	info.Target = "mutated"

	got := task.GetTaskRetrievalInfo()
	if got.Tags[0] != "java" {
		t.Fatalf("tags should be returned as a copy")
	}
	if got.Questions[0] != "哪些方法需要重写？" {
		t.Fatalf("questions should be returned as a copy")
	}
	if got.Target != "提升可读性" {
		t.Fatalf("target should be returned as a copy")
	}
}

func TestAIStatefulTaskBase_TaskCannotUpdateFinishStatus(t *testing.T) {
	var changes []*schema.AiOutputEvent
	emitter := NewEmitter(t.Name(), func(e *schema.AiOutputEvent) (*schema.AiOutputEvent, error) {
		if e.NodeId == "react_task_status_changed" {
			changes = append(changes, e)
		}
		return e, nil
	})
	task := NewStatefulTaskBase("task-1", "input", nil, emitter)
	task.SetStatus(AITaskState_Aborted)
	require.Equal(t, AITaskState_Aborted, task.GetStatus())
	task.SetStatus(AITaskState_Completed)
	require.Equal(t, AITaskState_Aborted, task.GetStatus(), "status should not change to Finished after being Aborted")
	require.Len(t, changes, 1)
	require.Equal(t, string(AITaskState_Aborted), requireStructuredPayload(t, changes[0])["react_task_now_status"])
}

func TestAIStatefulTaskBase_ForceSetStatusAllowsRecoveryFromFinishedState(t *testing.T) {
	task := NewStatefulTaskBase("task-1", "input", nil, nil, true)
	task.SetStatus(AITaskState_Aborted)
	require.Equal(t, AITaskState_Aborted, task.GetStatus())

	task.ForceSetStatus(AITaskState_Processing)
	require.Equal(t, AITaskState_Processing, task.GetStatus(), "force set should allow retrying a recovered aborted task")

	task.Finish(nil)
	require.Equal(t, AITaskState_Completed, task.GetStatus(), "task should be able to finish after being forced back to processing")
}

func TestAIStatefulTaskBase_StatusConcurrentReadersAndTerminalWriter(t *testing.T) {
	task := NewStatefulTaskBase("task-status-race", "input", nil, nil, true)
	task.SetStatus(AITaskState_Processing)

	const readerCount = 8
	start := make(chan struct{})
	var readers sync.WaitGroup
	readers.Add(readerCount)
	for i := 0; i < readerCount; i++ {
		go func() {
			defer readers.Done()
			<-start
			for j := 0; j < 1000; j++ {
				_ = task.GetStatus()
				_ = task.IsFinished()
			}
		}()
	}
	close(start)
	task.SetStatus(AITaskState_Completed)
	readers.Wait()

	require.Equal(t, AITaskState_Completed, task.GetStatus())
	require.True(t, task.IsFinished())
}
