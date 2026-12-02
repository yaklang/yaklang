package bruteutils

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/brute/core"
	"github.com/yaklang/yaklang/common/log"
)

func TestStreamBruteContextKeepsCallbacksIsolated(t *testing.T) {
	const first, second = "first-fixture.invalid", "second-fixture.invalid"
	firstEntered := make(chan struct{})
	release := make(chan struct{})
	util, err := NewMultiTargetBruteUtilEx(WithBruteCallback(func(item *BruteItem) *BruteItemResult {
		if item.Target == first {
			close(firstEntered)
			select {
			case <-release:
			case <-item.Context.Done():
			}
		}
		return item.Result()
	}))
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	firstDone := make(chan struct{})
	firstResults := make(chan string, 2)
	secondResults := make(chan string, 2)
	var firstErr error
	go func() {
		defer close(firstDone)
		firstErr = util.StreamBruteContext(ctx, "fixture", []string{first}, []string{"fixture"}, []string{"one"},
			func(result *BruteItemResult) { firstResults <- result.Target })
	}()
	defer func() {
		cancel()
		<-firstDone
	}()
	select {
	case <-firstEntered:
	case <-ctx.Done():
		t.Fatal("first fixture never reached its callback")
	}
	require.NoError(t, util.StreamBruteContext(ctx, "fixture", []string{second}, []string{"fixture"}, []string{"two"},
		func(result *BruteItemResult) { secondResults <- result.Target }))
	close(release)
	<-firstDone
	require.NoError(t, firstErr)
	require.Len(t, firstResults, 1)
	require.Len(t, secondResults, 1)
	require.Equal(t, first, <-firstResults)
	require.Equal(t, second, <-secondResults)
}

func TestStreamBruteContextConcurrentCallbacks(t *testing.T) {
	util, err := NewMultiTargetBruteUtilEx(WithBruteCallback(func(item *BruteItem) *BruteItemResult {
		return item.Result()
	}))
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	start := make(chan struct{})
	done := make(chan error, 2)
	for _, target := range []string{"one.invalid", "two.invalid"} {
		go func() {
			<-start
			done <- util.StreamBruteContext(ctx, "fixture", []string{target}, []string{"fixture"}, []string{"fixture"},
				func(*BruteItemResult) {})
		}()
	}
	close(start)
	require.NoError(t, <-done)
	require.NoError(t, <-done)
}

func TestLegacyProbeErrorRedactsResolvedPassword(t *testing.T) {
	const marker = "resolved-fixture-secret"
	original := core.Result{ErrDetail: "fixture diagnostic " + marker}
	result := coreResultFromLegacy(context.Background(), &BruteItem{Password: marker}, &BruteItemResult{
		ProbeResult: &original,
	})
	require.Equal(t, "fixture diagnostic <redacted>", result.ErrDetail)
	require.Equal(t, "fixture diagnostic "+marker, original.ErrDetail)
}

func TestBrutePanicRecoveryKeepsPayloadOutOfResultsAndLogs(t *testing.T) {
	const marker = "panic-fixture-secret"
	panicHandler := func(*BruteItem) *BruteItemResult { panic(marker) }
	logPath := filepath.Join(t.TempDir(), "diagnostics.log")
	file, err := os.Create(logPath)
	require.NoError(t, err)
	log.SetOutput(file)
	t.Cleanup(func() {
		log.SetOutput(os.Stderr)
		_ = file.Close()
	})

	service := &DefaultServiceAuthInfo{BrutePass: panicHandler}
	wrapped := service.GetBruteHandler()(&BruteItem{Target: "fixture.invalid"})
	require.NotNil(t, wrapped)
	require.Equal(t, "brute item failed: handler panicked", string(wrapped.ExtraInfo))

	var received *BruteItemResult
	util, err := NewMultiTargetBruteUtilEx(WithBruteCallback(panicHandler),
		WithResultCallback(func(result *BruteItemResult) {
			received = result
			panic(marker)
		}))
	require.NoError(t, err)
	util.Feed(&BruteItem{Target: "fixture.invalid"})
	require.NoError(t, util.RunWithContext(context.Background()))
	require.NotNil(t, received)
	require.Equal(t, string(wrapped.ExtraInfo), string(received.ExtraInfo))

	raw, err := os.ReadFile(logPath)
	require.NoError(t, err)
	require.Contains(t, string(raw), "brute result callback panic")
	require.NotContains(t, string(raw), marker)
}

func TestLegacyRunCancellationInterruptsDelay(t *testing.T) {
	util, err := NewMultiTargetBruteUtil(1, 1, 1, func(item *BruteItem) *BruteItemResult {
		return item.Result()
	})
	require.NoError(t, err)
	resultReady := make(chan struct{})
	util.SetResultCallback(func(*BruteItemResult) { close(resultReady) })
	util.Feed(&BruteItem{Target: "fixture.invalid"})

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- util.RunWithContext(ctx) }()
	select {
	case <-resultReady:
	case <-ctx.Done():
		t.Fatal("fixture never reached the result callback")
	}
	cancel()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(500 * time.Millisecond):
		t.Fatal("legacy run kept waiting after caller cancellation")
	}
}

func TestLegacyCancellationRetiresUndispatchedRecord(t *testing.T) {
	t.Run("already cancelled", func(t *testing.T) {
		util, err := NewMultiTargetBruteUtilEx(WithBruteCallback(func(*BruteItem) *BruteItemResult {
			t.Error("cancelled fixture reached the handler")
			return nil
		}))
		require.NoError(t, err)
		util.Feed(&BruteItem{Target: "discarded.invalid", Password: "fixture"})
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		require.Error(t, util.RunWithContext(ctx))
		_, err = util.GetProcessingByTarget("discarded.invalid")
		require.Error(t, err, "cancelled record was retained")
	})

	t.Run("waiting to dispatch", func(t *testing.T) {
		entered := make(chan struct{})
		util, err := NewMultiTargetBruteUtilEx(
			WithTargetsConcurrent(1),
			WithBruteCallback(func(item *BruteItem) *BruteItemResult {
				if item.Target != "started.invalid" {
					t.Error("undispatched fixture reached the handler")
					return nil
				}
				close(entered)
				<-item.Context.Done()
				return item.Result()
			}),
		)
		require.NoError(t, err)
		util.Feed(&BruteItem{Target: "started.invalid"})
		util.Feed(&BruteItem{Target: "discarded.invalid", Password: "fixture"})
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		done := make(chan struct{})
		go func() {
			defer close(done)
			_ = util.RunWithContext(ctx)
		}()
		defer func() {
			cancel()
			<-done
		}()
		select {
		case <-entered:
		case <-ctx.Done():
			t.Fatal("started fixture never reached its handler")
		}
		require.Eventually(t, func() bool {
			util.targetListLock.Lock()
			defer util.targetListLock.Unlock()
			return util.targetList.Len() == 0
		}, time.Second, time.Millisecond)
		cancel()
		<-done
		_, err = util.GetProcessingByTarget("discarded.invalid")
		require.Error(t, err, "cancelled record waiting for dispatch was retained")
	})
}

func TestLegacyCompletedRunKeepsProgressItems(t *testing.T) {
	type fixtureKey struct{}
	const target = "finished-fixture.invalid"
	for _, scenario := range []struct {
		name      string
		cancelRun bool
	}{
		{name: "completed"},
		{name: "cancelled after result", cancelRun: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			parent := context.WithValue(context.Background(), fixtureKey{}, make([]byte, 1<<20))
			ctx, cancel := context.WithCancel(parent)
			defer cancel()

			delivered := make(chan *BruteItemResult, 1)
			util, err := NewMultiTargetBruteUtilEx(
				WithBruteCallback(func(item *BruteItem) *BruteItemResult { return item.Result() }),
				WithResultCallback(func(result *BruteItemResult) {
					delivered <- result
					if scenario.cancelRun {
						cancel()
					}
				}),
			)
			require.NoError(t, err)
			item := &BruteItem{Target: target}
			util.Feed(item)
			original, err := util.GetProcessingByTarget(target)
			require.NoError(t, err)

			require.NoError(t, util.RunWithContext(ctx))
			require.Len(t, delivered, 1)
			require.Equal(t, target, (<-delivered).Target)

			completed, err := util.GetProcessingByTarget(target)
			require.NoError(t, err)
			require.Same(t, original, completed)
			require.True(t, completed.Finished)
			require.Equal(t, 1, completed.GetCurrentCount())
			require.Equal(t, target, completed.Target)
			require.Len(t, completed.Items, 1)
			require.Same(t, item, completed.Items[0])
			require.Len(t, completed.Items[0].Context.Value(fixtureKey{}), 1<<20)
		})
	}
}

func TestLegacyCompletionExpiryPreservesReplacement(t *testing.T) {
	const target = "reused-fixture.invalid"
	util, err := NewMultiTargetBruteUtilEx(WithBruteCallback(func(item *BruteItem) *BruteItemResult {
		return item.Result()
	}))
	require.NoError(t, err)
	util.Feed(&BruteItem{Target: target})
	original, err := util.GetProcessingByTarget(target)
	require.NoError(t, err)
	require.NoError(t, util.RunWithContext(context.Background()))

	expireCompletedTarget(util.processes.Load(), target, original.Swg)
	_, err = util.GetProcessingByTarget(target)
	require.Error(t, err, "the completed progress record must expire with its original entry")

	util.Feed(&BruteItem{Target: target})
	replacement, err := util.GetProcessingByTarget(target)
	require.NoError(t, err)
	expireCompletedTarget(util.processes.Load(), target, original.Swg)
	current, err := util.GetProcessingByTarget(target)
	require.NoError(t, err)
	require.Same(t, replacement, current, "a delayed cleanup must preserve a replacement entry")
}

func TestLegacyProgressQueriesAllowZeroValue(t *testing.T) {
	var util BruteUtil
	_, err := util.GetProcessingByTarget("fixture.invalid")
	require.Error(t, err)
	require.Nil(t, util.GetAllTargetsProcessing())
	util.RemoteProcessingByTarget("fixture.invalid")
	require.Nil(t, util.processes.Load())
}
