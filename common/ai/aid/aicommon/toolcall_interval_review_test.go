package aicommon

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/ai/aid/interaction"
	"github.com/yaklang/yaklang/common/schema"
)

func TestToolCallerIntervalReviewReceivesDeepParamsSnapshot(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	toolMutatedParams := make(chan struct{})
	reviewObservedParams := make(chan aitool.InvokeParams, 1)
	reviewReleasedTool := make(chan struct{})
	var reviewOnce sync.Once
	var pluginParams aitool.InvokeParams

	tool, err := aitool.New(
		"interval_review_params_snapshot_tool",
		aitool.WithStringParam("marker", aitool.WithParam_Required(true)),
		aitool.WithStructParam(
			"payload",
			[]aitool.PropertyOption{aitool.WithParam_Required(true)},
			aitool.WithStringParam("value", aitool.WithParam_Required(true)),
		),
		aitool.WithDangerousNoNeedUserReview(true),
		aitool.WithNoRuntimeCallback(func(callCtx context.Context, params aitool.InvokeParams, _ io.Writer, _ io.Writer) (any, error) {
			delete(params, "marker")
			params["payload"].(map[string]any)["value"] = "mutated-by-tool"
			pluginParams = cloneEndpointParams(params)
			close(toolMutatedParams)
			select {
			case <-reviewReleasedTool:
				return "done", nil
			case <-callCtx.Done():
				return nil, callCtx.Err()
			}
		}),
	)
	require.NoError(t, err)

	cfg := NewTestConfig(ctx, WithAgreeYOLO(), WithWorkdir(t.TempDir()))
	caller, err := NewToolCaller(
		ctx,
		WithToolCaller_AICallerConfig(cfg),

		WithToolCaller_Task(cfg.DefaultTask),
		WithToolCaller_Emitter(cfg.Emitter),
		WithToolCaller_IntervalReviewDuration(time.Millisecond),
		WithToolCaller_IntervalReviewHandler(func(
			reviewCtx context.Context,
			_ *aitool.Tool,
			params aitool.InvokeParams,
			_, _ []byte,
			_ string,
		) (bool, error) {
			select {
			case <-toolMutatedParams:
			case <-reviewCtx.Done():
				return false, reviewCtx.Err()
			}
			reviewOnce.Do(func() {
				reviewObservedParams <- cloneEndpointParams(params)
				close(reviewReleasedTool)
			})
			return true, nil
		}),
	)
	require.NoError(t, err)

	initialParams := aitool.InvokeParams{
		"marker":  "original-marker",
		"payload": map[string]any{"value": "original-value"},
	}
	result, directlyAnswer, callErr := caller.CallToolWithExistedParams(tool, initialParams)
	require.NoError(t, callErr)
	require.False(t, directlyAnswer)
	require.NotNil(t, result)
	require.True(t, result.Success)

	select {
	case observed := <-reviewObservedParams:
		require.Equal(t, "original-marker", observed.GetString("marker"))
		require.Equal(t, "original-value", observed.GetObject("payload").GetString("value"))
		require.NotEmpty(t, observed.GetString("runtime_id"))
	case <-ctx.Done():
		t.Fatal("interval review did not observe its params snapshot")
	}
	require.Empty(t, pluginParams.GetString("marker"), "the tool may mutate its private params")
	require.Equal(t, "mutated-by-tool", pluginParams.GetObject("payload").GetString("value"))
	require.Equal(t, "original-marker", initialParams.GetString("marker"))
	require.Equal(t, "original-value", initialParams.GetObject("payload").GetString("value"))
	require.NotContains(t, initialParams, "runtime_id", "runtime metadata must not enter the source payload")
}

const (
	// Test timing constants - keep tests fast (total < 10s)
	testShortInterval  = time.Millisecond * 20  // short interval for handler calls
	testMediumInterval = time.Millisecond * 50  // medium interval
	testLongInterval   = time.Millisecond * 100 // long interval for comparison tests
	testWaitTimeout    = time.Millisecond * 500 // timeout for waiting operations
	testQuickTimeout   = time.Millisecond * 200 // quick timeout for fast operations
)

// TestGetIntervalReviewDuration tests the GetIntervalReviewDuration method
func TestGetIntervalReviewDuration(t *testing.T) {
	t.Run("default duration is 60 seconds", func(t *testing.T) {
		tc := &ToolCaller{}
		duration := tc.GetIntervalReviewDuration()
		require.Equal(t, time.Second*60, duration, "default duration should be 60 seconds")
	})

	t.Run("zero duration returns default", func(t *testing.T) {
		tc := &ToolCaller{
			intervalReviewDuration: 0,
		}
		duration := tc.GetIntervalReviewDuration()
		require.Equal(t, time.Second*60, duration, "zero duration should return default 60 seconds")
	})

	t.Run("negative duration returns default", func(t *testing.T) {
		tc := &ToolCaller{
			intervalReviewDuration: -time.Second,
		}
		duration := tc.GetIntervalReviewDuration()
		require.Equal(t, time.Second*60, duration, "negative duration should return default 60 seconds")
	})

	t.Run("custom duration is preserved", func(t *testing.T) {
		tc := &ToolCaller{
			intervalReviewDuration: time.Second * 5,
		}
		duration := tc.GetIntervalReviewDuration()
		require.Equal(t, time.Second*5, duration, "custom duration should be preserved")
	})

	t.Run("very short duration is preserved", func(t *testing.T) {
		tc := &ToolCaller{
			intervalReviewDuration: time.Millisecond * 100,
		}
		duration := tc.GetIntervalReviewDuration()
		require.Equal(t, time.Millisecond*100, duration, "short duration should be preserved")
	})
}

// TestWithToolCallerIntervalReviewDuration tests the WithToolCaller_IntervalReviewDuration option
func TestWithToolCallerIntervalReviewDuration(t *testing.T) {
	t.Run("set custom duration", func(t *testing.T) {
		tc := &ToolCaller{}
		opt := WithToolCaller_IntervalReviewDuration(time.Second * 30)
		opt(tc)
		require.Equal(t, time.Second*30, tc.intervalReviewDuration)
	})

	t.Run("set millisecond duration", func(t *testing.T) {
		tc := &ToolCaller{}
		opt := WithToolCaller_IntervalReviewDuration(time.Millisecond * 500)
		opt(tc)
		require.Equal(t, time.Millisecond*500, tc.intervalReviewDuration)
	})

	t.Run("set minute duration", func(t *testing.T) {
		tc := &ToolCaller{}
		opt := WithToolCaller_IntervalReviewDuration(time.Minute)
		opt(tc)
		require.Equal(t, time.Minute, tc.intervalReviewDuration)
	})
}

// TestWithToolCallerIntervalReviewHandler tests the WithToolCaller_IntervalReviewHandler option
func TestWithToolCallerIntervalReviewHandler(t *testing.T) {
	t.Run("set handler", func(t *testing.T) {
		tc := &ToolCaller{}
		handler := func(ctx context.Context, tool *aitool.Tool, params aitool.InvokeParams, stdout, stderr []byte, callExpectations string) (bool, error) {
			return true, nil
		}
		opt := WithToolCaller_IntervalReviewHandler(handler)
		opt(tc)
		require.NotNil(t, tc.intervalReviewHandler)
	})

	t.Run("handler is callable", func(t *testing.T) {
		tc := &ToolCaller{}
		called := false
		handler := func(ctx context.Context, tool *aitool.Tool, params aitool.InvokeParams, stdout, stderr []byte, callExpectations string) (bool, error) {
			called = true
			return true, nil
		}
		opt := WithToolCaller_IntervalReviewHandler(handler)
		opt(tc)

		// Call the handler
		result, err := tc.intervalReviewHandler(context.Background(), nil, nil, nil, nil, "")
		require.NoError(t, err)
		require.True(t, result)
		require.True(t, called)
	})
}

// TestIntervalReviewContext tests the intervalReviewContext function
func TestIntervalReviewContext(t *testing.T) {
	t.Run("exits immediately when handler is nil", func(t *testing.T) {
		tc := &ToolCaller{}
		ctx, cancel := context.WithTimeout(context.Background(), testQuickTimeout)
		defer cancel()

		// Should return immediately without blocking
		done := make(chan struct{})
		go func() {
			tc.intervalReviewContext(ctx, cancel, nil, nil, nil, nil, nil)
			close(done)
		}()

		select {
		case <-done:
			// Expected: should return immediately
		case <-ctx.Done():
			t.Fatal("intervalReviewContext should return immediately when handler is nil")
		}
	})

	t.Run("exits when context is cancelled", func(t *testing.T) {
		tc := &ToolCaller{
			// Deliberately much longer than the assertion timeout: cancellation
			// must interrupt the wait rather than linger until the next review.
			intervalReviewDuration: 5 * time.Second,
			intervalReviewHandler: func(ctx context.Context, tool *aitool.Tool, params aitool.InvokeParams, stdout, stderr []byte, callExpectations string) (bool, error) {
				return true, nil
			},
		}
		ctx, cancel := context.WithTimeout(context.Background(), testWaitTimeout)
		defer cancel()

		done := make(chan struct{})
		go func() {
			tc.intervalReviewContext(ctx, cancel, nil, nil, nil, nil, nil)
			close(done)
		}()

		// Cancel the context after a short delay
		time.Sleep(testShortInterval)
		cancel()

		select {
		case <-done:
			// Expected: should return after context cancellation
		case <-time.After(testQuickTimeout):
			t.Fatal("intervalReviewContext should exit when context is cancelled")
		}
	})

	t.Run("calls handler at configured interval", func(t *testing.T) {
		var callCount int32

		tc := &ToolCaller{
			intervalReviewDuration: testShortInterval,
			intervalReviewHandler: func(ctx context.Context, tool *aitool.Tool, params aitool.InvokeParams, stdout, stderr []byte, callExpectations string) (bool, error) {
				atomic.AddInt32(&callCount, 1)
				return true, nil
			},
		}

		ctx, cancel := context.WithTimeout(context.Background(), testWaitTimeout)
		defer cancel()

		done := make(chan struct{})
		go func() {
			tc.intervalReviewContext(ctx, cancel, nil, nil, nil, nil, nil)
			close(done)
		}()

		// Wait for at least 2 handler calls (2 * 20ms + buffer)
		time.Sleep(testShortInterval * 4)
		cancel()

		select {
		case <-done:
			count := atomic.LoadInt32(&callCount)
			require.GreaterOrEqual(t, count, int32(2), "handler should be called at least 2 times")
		case <-time.After(testQuickTimeout):
			t.Fatal("intervalReviewContext should exit after context cancellation")
		}
	})

	t.Run("cancels when handler returns false", func(t *testing.T) {
		var callCount int32
		var reviewCancelCalled bool
		var userCancelCalled bool
		var userCancelReason any
		var userCancelMu sync.Mutex

		tc := &ToolCaller{
			intervalReviewDuration: testShortInterval,
			intervalReviewHandler: func(ctx context.Context, tool *aitool.Tool, params aitool.InvokeParams, stdout, stderr []byte, callExpectations string) (bool, error) {
				count := atomic.AddInt32(&callCount, 1)
				if count >= 2 {
					return false, nil // Stop after 2 calls
				}
				return true, nil
			},
		}

		ctx, cancel := context.WithTimeout(context.Background(), testWaitTimeout)
		defer cancel()

		reviewCancel := func() {
			reviewCancelCalled = true
		}

		userCancel := func(reason any) {
			userCancelMu.Lock()
			userCancelCalled = true
			userCancelReason = reason
			userCancelMu.Unlock()
		}

		done := make(chan struct{})
		go func() {
			tc.intervalReviewContext(ctx, reviewCancel, nil, nil, nil, nil, userCancel)
			close(done)
		}()

		select {
		case <-done:
			require.True(t, reviewCancelCalled, "reviewCancel should be called when handler returns false")
			userCancelMu.Lock()
			require.True(t, userCancelCalled, "userCancel should be called when handler returns false")
			require.Equal(t, "tool execution cancelled by interval progress review", userCancelReason)
			userCancelMu.Unlock()
		case <-time.After(testQuickTimeout):
			t.Fatal("intervalReviewContext should exit after handler returns false")
		}
	})

	t.Run("continues when handler returns error", func(t *testing.T) {
		var callCount int32

		tc := &ToolCaller{
			intervalReviewDuration: testShortInterval,
			intervalReviewHandler: func(ctx context.Context, tool *aitool.Tool, params aitool.InvokeParams, stdout, stderr []byte, callExpectations string) (bool, error) {
				count := atomic.AddInt32(&callCount, 1)
				if count == 1 {
					return false, context.DeadlineExceeded // Return error on first call
				}
				return true, nil
			},
		}

		ctx, cancel := context.WithTimeout(context.Background(), testWaitTimeout)
		defer cancel()

		done := make(chan struct{})
		go func() {
			tc.intervalReviewContext(ctx, cancel, nil, nil, nil, nil, nil)
			close(done)
		}()

		// Wait for a few handler calls (3 * 20ms + buffer)
		time.Sleep(testShortInterval * 5)
		cancel()

		select {
		case <-done:
			count := atomic.LoadInt32(&callCount)
			require.GreaterOrEqual(t, count, int32(2), "handler should continue after error")
		case <-time.After(testQuickTimeout):
			t.Fatal("intervalReviewContext should exit after context cancellation")
		}
	})

	t.Run("passes correct parameters to handler", func(t *testing.T) {
		var receivedTool *aitool.Tool
		var receivedParams aitool.InvokeParams
		var receivedStdout, receivedStderr []byte
		var mu sync.Mutex

		// Create a simple tool for testing - use a pointer that will be compared by reference
		expectedTool := &aitool.Tool{}
		expectedParams := aitool.InvokeParams{"key": "value"}
		expectedStdout := []byte("stdout content")
		expectedStderr := []byte("stderr content")

		tc := &ToolCaller{
			intervalReviewDuration: testShortInterval,
			intervalReviewHandler: func(ctx context.Context, tool *aitool.Tool, params aitool.InvokeParams, stdout, stderr []byte, callExpectations string) (bool, error) {
				mu.Lock()
				receivedTool = tool
				receivedParams = params
				receivedStdout = stdout
				receivedStderr = stderr
				mu.Unlock()
				return false, nil // Stop after first call
			},
		}

		ctx, cancel := context.WithTimeout(context.Background(), testWaitTimeout)
		defer cancel()

		done := make(chan struct{})
		go func() {
			tc.intervalReviewContext(ctx, cancel, expectedTool, expectedParams, staticSnapshot(expectedStdout), staticSnapshot(expectedStderr), nil)
			close(done)
		}()

		select {
		case <-done:
			mu.Lock()
			require.Same(t, expectedTool, receivedTool, "tool pointer should be the same")
			require.Equal(t, expectedParams, receivedParams)
			require.Equal(t, expectedStdout, receivedStdout)
			require.Equal(t, expectedStderr, receivedStderr)
			mu.Unlock()
		case <-time.After(testQuickTimeout):
			t.Fatal("intervalReviewContext should complete")
		}
	})

	t.Run("reads latest buffer snapshot on each interval", func(t *testing.T) {
		stdoutBuffer := &toolOutputBuffer{}
		stderrBuffer := &toolOutputBuffer{}
		_, err := stdoutBuffer.Write([]byte("stdout-1"))
		require.NoError(t, err)
		_, err = stderrBuffer.Write([]byte("stderr-1"))
		require.NoError(t, err)

		var stdoutSnapshots []string
		var stderrSnapshots []string
		var mu sync.Mutex

		tc := &ToolCaller{
			intervalReviewDuration: testShortInterval,
			intervalReviewHandler: func(ctx context.Context, tool *aitool.Tool, params aitool.InvokeParams, stdout, stderr []byte, callExpectations string) (bool, error) {
				mu.Lock()
				stdoutSnapshots = append(stdoutSnapshots, string(stdout))
				stderrSnapshots = append(stderrSnapshots, string(stderr))
				callCount := len(stdoutSnapshots)
				mu.Unlock()

				if callCount == 1 {
					_, _ = stdoutBuffer.Write([]byte(" stdout-2"))
					_, _ = stderrBuffer.Write([]byte(" stderr-2"))
					return true, nil
				}
				return false, nil
			},
		}

		ctx, cancel := context.WithTimeout(context.Background(), testWaitTimeout)
		defer cancel()

		done := make(chan struct{})
		go func() {
			tc.intervalReviewContext(ctx, cancel, nil, nil, stdoutBuffer.Snapshot, stderrBuffer.Snapshot, nil)
			close(done)
		}()

		select {
		case <-done:
			mu.Lock()
			require.Len(t, stdoutSnapshots, 2)
			require.Len(t, stderrSnapshots, 2)
			require.Equal(t, "stdout-1", stdoutSnapshots[0])
			require.Equal(t, "stderr-1", stderrSnapshots[0])
			require.Equal(t, "stdout-1 stdout-2", stdoutSnapshots[1])
			require.Equal(t, "stderr-1 stderr-2", stderrSnapshots[1])
			mu.Unlock()
		case <-time.After(testQuickTimeout):
			t.Fatal("intervalReviewContext should observe updated buffer content")
		}
	})

	t.Run("emits bounded progress review lifecycle events", func(t *testing.T) {
		var eventsMu sync.Mutex
		var payloads []ToolCallProgressReviewPayload
		emitter := NewEmitter("test-progress-review", func(event *schema.AiOutputEvent) (*schema.AiOutputEvent, error) {
			if event.Type != schema.EVENT_TOOL_CALL_PROGRESS_REVIEW {
				return event, nil
			}
			var payload ToolCallProgressReviewPayload
			require.NoError(t, json.Unmarshal(event.Content, &payload))
			eventsMu.Lock()
			payloads = append(payloads, payload)
			eventsMu.Unlock()
			return event, nil
		})

		tc := &ToolCaller{
			callToolId:             "call-progress-review",
			emitter:                emitter,
			intervalReviewDuration: testShortInterval,
			intervalReviewHandler: func(ctx context.Context, tool *aitool.Tool, params aitool.InvokeParams, stdout, stderr []byte, callExpectations string) (bool, error) {
				metadata, ok := ToolCallIntervalReviewMetadataFromContext(ctx)
				require.True(t, ok)
				require.False(t, metadata.ToolExecutionStartedAt.IsZero())
				require.Equal(t, 1, metadata.ReviewCount)
				return false, nil
			},
		}
		ctx, cancel := context.WithTimeout(context.Background(), testWaitTimeout)
		defer cancel()

		done := make(chan struct{})
		go func() {
			tc.intervalReviewContext(
				ctx, cancel,
				aitool.NewWithoutCallback("long-running-tool"), nil,
				staticSnapshot([]byte("stdout")), staticSnapshot([]byte("stderr")), nil,
			)
			close(done)
		}()

		select {
		case <-done:
		case <-time.After(testQuickTimeout):
			t.Fatal("intervalReviewContext should finish after cancel decision")
		}

		eventsMu.Lock()
		defer eventsMu.Unlock()
		require.Len(t, payloads, 3)
		require.Equal(t, []string{
			schema.TOOL_CALL_PROGRESS_REVIEW_PHASE_SCHEDULED,
			schema.TOOL_CALL_PROGRESS_REVIEW_PHASE_STARTED,
			schema.TOOL_CALL_PROGRESS_REVIEW_PHASE_COMPLETED,
		}, []string{
			payloads[0].Phase, payloads[1].Phase, payloads[2].Phase,
		})
		require.Equal(t, "call-progress-review", payloads[0].CallToolID)
		require.Equal(t, "long-running-tool", payloads[1].Tool)
		require.Equal(t, 1, payloads[1].ReviewCount)
		require.Equal(t, len("stdout"), payloads[1].StdoutSnapshotSize)
		require.Equal(t, len("stderr"), payloads[1].StderrSnapshotSize)
		require.Equal(t, "cancel", payloads[2].Decision)
		require.Zero(t, payloads[2].NextReviewAtMS)
	})

	t.Run("emits failed review and continues to next check", func(t *testing.T) {
		var eventsMu sync.Mutex
		var payloads []ToolCallProgressReviewPayload
		emitter := NewEmitter("test-progress-review-failure", func(event *schema.AiOutputEvent) (*schema.AiOutputEvent, error) {
			if event.Type == schema.EVENT_TOOL_CALL_PROGRESS_REVIEW {
				var payload ToolCallProgressReviewPayload
				require.NoError(t, json.Unmarshal(event.Content, &payload))
				eventsMu.Lock()
				payloads = append(payloads, payload)
				eventsMu.Unlock()
			}
			return event, nil
		})

		var calls int32
		tc := &ToolCaller{
			callToolId:             "call-progress-review-failure",
			emitter:                emitter,
			intervalReviewDuration: testShortInterval,
			intervalReviewHandler: func(ctx context.Context, tool *aitool.Tool, params aitool.InvokeParams, stdout, stderr []byte, callExpectations string) (bool, error) {
				if atomic.AddInt32(&calls, 1) == 1 {
					return true, errors.New(strings.Repeat("review failure ", 100))
				}
				return false, nil
			},
		}
		ctx, cancel := context.WithTimeout(context.Background(), testWaitTimeout)
		defer cancel()

		done := make(chan struct{})
		go func() {
			tc.intervalReviewContext(ctx, cancel, aitool.NewWithoutCallback("tool"), nil, nil, nil, nil)
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(testQuickTimeout):
			t.Fatal("intervalReviewContext should continue after failure and then cancel")
		}

		eventsMu.Lock()
		defer eventsMu.Unlock()
		require.Len(t, payloads, 5)
		require.Equal(t, schema.TOOL_CALL_PROGRESS_REVIEW_PHASE_FAILED, payloads[2].Phase)
		require.Equal(t, "continue", payloads[2].Decision)
		require.NotEmpty(t, payloads[2].Error)
		require.LessOrEqual(t, len(payloads[2].Error), 512)
		require.Positive(t, payloads[2].NextReviewAtMS)
		require.Equal(t, 2, payloads[3].ReviewCount)
		require.Equal(t, "cancel", payloads[4].Decision)
	})
}

// TestIntervalReviewDurationIntegration tests the integration of duration configuration
func TestIntervalReviewDurationIntegration(t *testing.T) {
	t.Run("shorter duration results in more calls", func(t *testing.T) {
		var shortDurationCalls, longDurationCalls int32

		// Test with short duration (20ms)
		tcShort := &ToolCaller{
			intervalReviewDuration: testShortInterval,
			intervalReviewHandler: func(ctx context.Context, tool *aitool.Tool, params aitool.InvokeParams, stdout, stderr []byte, callExpectations string) (bool, error) {
				atomic.AddInt32(&shortDurationCalls, 1)
				return true, nil
			},
		}

		// Test with long duration (100ms)
		tcLong := &ToolCaller{
			intervalReviewDuration: testLongInterval,
			intervalReviewHandler: func(ctx context.Context, tool *aitool.Tool, params aitool.InvokeParams, stdout, stderr []byte, callExpectations string) (bool, error) {
				atomic.AddInt32(&longDurationCalls, 1)
				return true, nil
			},
		}

		ctx1, cancel1 := context.WithTimeout(context.Background(), testWaitTimeout)
		ctx2, cancel2 := context.WithTimeout(context.Background(), testWaitTimeout)
		defer cancel1()
		defer cancel2()

		var wg sync.WaitGroup
		wg.Add(2)

		go func() {
			defer wg.Done()
			tcShort.intervalReviewContext(ctx1, cancel1, nil, nil, nil, nil, nil)
		}()

		go func() {
			defer wg.Done()
			tcLong.intervalReviewContext(ctx2, cancel2, nil, nil, nil, nil, nil)
		}()

		// Run for 150ms (enough for short to call ~7 times, long to call ~1 time)
		time.Sleep(time.Millisecond * 150)
		cancel1()
		cancel2()
		wg.Wait()

		short := atomic.LoadInt32(&shortDurationCalls)
		long := atomic.LoadInt32(&longDurationCalls)

		require.Greater(t, short, long, "shorter duration should result in more handler calls")
	})
}

// TestToolCallerOptionsChaining tests chaining multiple options
func TestToolCallerOptionsChaining(t *testing.T) {
	t.Run("chain handler and duration options", func(t *testing.T) {
		handlerCalled := false
		handler := func(ctx context.Context, tool *aitool.Tool, params aitool.InvokeParams, stdout, stderr []byte, callExpectations string) (bool, error) {
			handlerCalled = true
			return true, nil
		}

		tc := &ToolCaller{}
		WithToolCaller_IntervalReviewHandler(handler)(tc)
		WithToolCaller_IntervalReviewDuration(time.Second * 5)(tc)

		require.NotNil(t, tc.intervalReviewHandler)
		require.Equal(t, time.Second*5, tc.intervalReviewDuration)

		// Call the handler to verify it works
		_, err := tc.intervalReviewHandler(context.Background(), nil, nil, nil, nil, "")
		require.NoError(t, err)
		require.True(t, handlerCalled)
	})
}

func TestToolQuestionPausesIntervalReview(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	events := make(chan *schema.AiOutputEvent, 8)
	cfg := NewTestConfig(ctx, WithAgreeYOLO(), WithWorkdir(t.TempDir()),
		WithClientUI(`{"protocol":"memfit.ui/1","questions":true}`),
		WithEventHandler(func(event *schema.AiOutputEvent) {
			if event.Type == "ui_question" {
				events <- event
			}
		}))
	reviewed := make(chan struct{}, 1)
	tool, err := aitool.New("blocking_question_tool", aitool.WithDangerousNoNeedUserReview(true),
		aitool.WithCallback(func(ctx context.Context, _ aitool.InvokeParams, runtime *aitool.ToolRuntimeConfig, _, _ io.Writer) (any, error) {
			_, err := runtime.RequestQuestion(ctx, interaction.QuestionRequest{Questions: uiQuestions()})
			if err != nil {
				return nil, err
			}
			select {
			case <-reviewed:
				return "resumed", nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}))
	require.NoError(t, err)
	caller, err := NewToolCaller(ctx, WithToolCaller_AICallerConfig(cfg),
		WithToolCaller_Task(cfg.DefaultTask), WithToolCaller_Emitter(cfg.Emitter),
		WithToolCaller_IntervalReviewDuration(testShortInterval),
		WithToolCaller_IntervalReviewHandler(func(context.Context, *aitool.Tool, aitool.InvokeParams, []byte, []byte, string) (bool, error) {
			select {
			case reviewed <- struct{}{}:
			default:
			}
			return true, nil
		}))
	require.NoError(t, err)
	done := make(chan *aitool.ToolResult, 1)
	go func() {
		result, _, _ := caller.CallToolWithExistedParams(tool, aitool.InvokeParams{})
		done <- result
	}()
	event := waitForOutputEvent(t, events, func(e *schema.AiOutputEvent) bool { return e.Type == "ui_question" })
	var question interaction.QuestionRequest
	require.NoError(t, json.Unmarshal(event.Content, &question))
	require.Equal(t, "blocking", question.Mode)
	select {
	case <-reviewed:
		t.Fatal("review ran while the tool was waiting for a blocking answer")
	case <-time.After(3 * testShortInterval):
	}
	require.NoError(t, cfg.UpdateQuestion(question.ID, "cancel"))
	select {
	case result := <-done:
		require.NotNil(t, result)
		require.True(t, result.Success, result.Error)
	case <-ctx.Done():
		t.Fatal("review did not resume after the question closed")
	}
}

func TestToolQuestionInterruptsActiveReview(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	started, interrupted, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	caller := &ToolCaller{
		intervalReviewDuration: testShortInterval,
		intervalReviewHandler: func(reviewCtx context.Context, _ *aitool.Tool, _ aitool.InvokeParams, _, _ []byte, _ string) (bool, error) {
			close(started)
			<-reviewCtx.Done()
			close(interrupted)
			return false, nil // This stale decision must not cancel the tool.
		},
	}
	go func() {
		defer close(done)
		caller.intervalReviewContext(ctx, cancel, nil, nil, nil, nil, nil)
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("review never started")
	}
	resume := caller.intervalReviewWait.pause()
	defer resume()
	select {
	case <-interrupted:
	case <-ctx.Done():
		t.Fatal("blocking question did not interrupt the review")
	}
	select {
	case <-done:
		t.Fatal("stale decision stopped the waiting tool")
	case <-time.After(2 * testShortInterval):
	}
	cancel()
	select {
	case <-done:
	case <-time.After(testWaitTimeout):
		t.Fatal("cancelling a tool must also stop a paused review loop")
	}
}

func TestIntervalReviewCommitsCancellationBeforePublishing(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), testWaitTimeout)
	defer cancel()
	caller := &ToolCaller{
		intervalReviewDuration: testShortInterval,
		intervalReviewHandler: func(context.Context, *aitool.Tool, aitool.InvokeParams, []byte, []byte, string) (bool, error) {
			return false, nil
		},
	}
	var completed bool
	caller.emitter = NewEmitter("review-commit", func(event *schema.AiOutputEvent) (*schema.AiOutputEvent, error) {
		if event.Type == schema.EVENT_TOOL_CALL_PROGRESS_REVIEW {
			var payload ToolCallProgressReviewPayload
			require.NoError(t, json.Unmarshal(event.Content, &payload))
			if payload.Phase == schema.TOOL_CALL_PROGRESS_REVIEW_PHASE_COMPLETED {
				// A synchronous subscriber can start a question. By this point
				// cancellation must already be visible and the lock released.
				resume := caller.intervalReviewWait.pause()
				defer resume()
				require.Equal(t, "cancel", payload.Decision)
				require.ErrorIs(t, ctx.Err(), context.Canceled)
				completed = true
			}
		}
		return event, nil
	})
	caller.intervalReviewContext(ctx, cancel, nil, nil, nil, nil, nil)
	require.True(t, completed)
}

func TestIntervalReviewDiscardsDecisionAcrossQuestion(t *testing.T) {
	for _, answered := range []bool{false, true} {
		t.Run(map[bool]string{false: "waiting", true: "already answered"}[answered], func(t *testing.T) {
			var wait toolReviewWait
			ctx, cancel := context.WithTimeout(context.Background(), testWaitTimeout)
			defer cancel()
			active, finish := wait.next(ctx, 0)
			defer finish()

			// Hold a completed decision just before applying it. Even an
			// entire pause/resume between these two points invalidates it.
			decided, apply := make(chan struct{}), make(chan struct{})
			committed := make(chan bool, 1)
			go func() {
				close(decided)
				<-apply
				committed <- wait.commit(active, cancel)
			}()
			<-decided
			resume := wait.pause()
			if answered {
				resume()
			}
			close(apply)
			require.False(t, <-committed)
			require.NoError(t, ctx.Err())
			if !answered {
				resume()
			}
			fresh, end := wait.next(ctx, 0)
			defer end()
			require.True(t, wait.commit(fresh, cancel))
			require.ErrorIs(t, ctx.Err(), context.Canceled)
		})
	}
}
