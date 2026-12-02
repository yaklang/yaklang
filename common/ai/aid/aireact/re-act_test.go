package aireact

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aimem"
	"github.com/yaklang/yaklang/common/ai/aid/aireact/reactloops"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestReAct_QueueEnqueueDequeue(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	const inputs = 3
	in := make(chan *ypb.AIInputEvent, inputs)
	type queueEvent struct{ node, task string }
	events := make(chan queueEvent, inputs+1)

	r, err := NewTestReAct(
		aicommon.WithContext(ctx),
		aicommon.WithWorkdir(t.TempDir()),
		aicommon.WithDisableCreateDBRuntime(true),
		aicommon.WithAICallback(func(aicommon.AICallerConfigIf, *aicommon.AIRequest) (*aicommon.AIResponse, error) {
			// Keep the first task in progress while the remaining inputs are queued.
			<-ctx.Done()
			return nil, ctx.Err()
		}),
		aicommon.WithEventInputChan(in),
		aicommon.WithEventHandler(func(e *schema.AiOutputEvent) {
			if e.NodeId == REACT_TASK_enqueue || e.NodeId == REACT_TASK_dequeue {
				select {
				case events <- queueEvent{e.NodeId, e.TaskId}:
				case <-ctx.Done():
				}
			}
		}),
	)
	require.NoError(t, err)
	t.Cleanup(r.WaitLifecycleStopped)

	for i := 0; i < inputs; i++ {
		in <- &ypb.AIInputEvent{IsFreeInput: true, FreeInput: "hello"}
	}
	close(in)

	enqueued := make(map[string]bool)
	var dequeued string
	for len(enqueued) < inputs || dequeued == "" {
		select {
		case event := <-events:
			require.NotEmpty(t, event.task)
			if event.node == REACT_TASK_enqueue {
				enqueued[event.task] = true
			} else {
				dequeued = event.task
			}
		case <-ctx.Done():
			t.Fatalf("received enqueues %v and dequeue %q", enqueued, dequeued)
		}
	}
	require.Contains(t, enqueued, dequeued)
}

func TestReAct_ContextDoneDieLock(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	basicOption := []aicommon.ConfigOption{
		aicommon.WithMemoryTriage(aimem.NewMockMemoryTriage()),
		aicommon.WithDisallowMCPServers(true),
		aicommon.WithAICallback(func(i aicommon.AICallerConfigIf, req *aicommon.AIRequest) (*aicommon.AIResponse, error) {
			return &aicommon.AIResponse{}, nil
		}),
	}

	ctxDoneErrGet := make(chan struct{})
	go func() {
		_, err := BuildReActInvoker(ctx, basicOption...)
		require.Error(t, err)
		close(ctxDoneErrGet)
	}()

	select {
	case <-time.After(time.Second * 2):
		t.Fatal("timeout")
	case <-ctxDoneErrGet:
	}
}

func TestReAct_Invoker_FreeInputShouldNotSet(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	basicOption := []aicommon.ConfigOption{
		aicommon.WithMemoryTriage(aimem.NewMockMemoryTriage()),
		aicommon.WithDisallowMCPServers(true),
		aicommon.WithAICallback(func(i aicommon.AICallerConfigIf, req *aicommon.AIRequest) (*aicommon.AIResponse, error) {
			return &aicommon.AIResponse{}, nil
		}),
	}

	invoker, err := BuildReActInvoker(ctx, basicOption...)
	require.NoError(t, err)
	reactInvoker, ok := invoker.(*ReAct)
	require.True(t, ok)
	require.True(t, reactInvoker.pureInvokerMode)
	require.False(t, reactInvoker.config.InputEventManager.IsFreeInputCallbackSet())
}

func TestReAct_LoopCoverPeriodicVerificationIntervalOption(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	basicOption := []aicommon.ConfigOption{
		aicommon.WithMemoryTriage(aimem.NewMockMemoryTriage()),
		aicommon.WithContext(ctx),
		aicommon.WithDisallowMCPServers(true),
		aicommon.WithAICallback(func(i aicommon.AICallerConfigIf, req *aicommon.AIRequest) (*aicommon.AIResponse, error) {
			return &aicommon.AIResponse{}, nil
		}),
	}

	t.Run("default config", func(t *testing.T) {
		r, err := NewReAct(basicOption...)
		require.NoError(t, err)
		mainloop, err := reactloops.CreateLoopByName(
			schema.AI_REACT_LOOP_NAME_DEFAULT, r,
			reactloops.BasicAICommonConfigOption(r.config)...,
		)
		require.NoError(t, err)
		require.Equal(t, mainloop.GetPeriodicVerificationInterval(), aicommon.DefaultPeriodicVerificationInterval)
	})

	t.Run("zero config", func(t *testing.T) {
		Option := append(basicOption,
			aicommon.WithPeriodicVerificationInterval(0),
		)

		r, err := NewReAct(Option...)
		require.NoError(t, err)
		mainloop, err := reactloops.CreateLoopByName(
			schema.AI_REACT_LOOP_NAME_DEFAULT, r,
			reactloops.BasicAICommonConfigOption(r.config)...,
		)
		require.NoError(t, err)
		require.Equal(t, mainloop.GetPeriodicVerificationInterval(), 0)
	})

	t.Run("custom config", func(t *testing.T) {
		Option := append(basicOption,
			aicommon.WithPeriodicVerificationInterval(10),
		)

		r, err := NewReAct(Option...)
		require.NoError(t, err)
		mainloop, err := reactloops.CreateLoopByName(
			schema.AI_REACT_LOOP_NAME_DEFAULT, r,
			reactloops.BasicAICommonConfigOption(r.config)...,
		)
		require.NoError(t, err)
		require.Equal(t, mainloop.GetPeriodicVerificationInterval(), 10)
	})

}
