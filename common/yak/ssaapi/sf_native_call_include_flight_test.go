package ssaapi

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/syntaxflow/sfdb"
	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// includeFlightFixture compiles a small named program and binds a task-local
// lib rule (the production scan path), returning the program and the ctx that
// resolves the lib. The profile DB is deliberately unavailable so resolution
// can only succeed through the task-local snapshot.
func includeFlightFixture(t *testing.T) (*Program, context.Context) {
	t.Helper()
	bindUnavailableProfileDatabase(t)
	GetSFIncludeCache().Purge()
	t.Cleanup(func() { GetSFIncludeCache().Purge() })

	program, err := Parse(
		`a1 = 1; a2 = "hello world"; b1 = 3; b2 = "second"; localValue = 4;`,
		WithLanguage(ssaconfig.Yak),
	)
	if err != nil {
		t.Fatalf("compile test program: %v", err)
	}
	program.Program.Name = "include-flight-test-" + t.Name()

	const libName = "include-flight-lib"
	library, err := sfdb.CheckSyntaxFlowRuleContent(`
desc(lib: "include-flight-lib");
$input?{have: "hello world"} as $output;
alert $output;
`)
	if err != nil {
		t.Fatalf("compile task-local library: %v", err)
	}
	ctx := WithTaskLocalSyntaxFlowRuleLibraries(context.Background(), map[string]*schema.SyntaxFlowRule{
		libName: library,
	})
	return program, ctx
}

// TestIncludeFlightConcurrentMissComputesOnce asserts that concurrent callers
// of one flight key share a single computation and that the result is cached.
func TestIncludeFlightConcurrentMissComputesOnce(t *testing.T) {
	const key = "flight-share-test"
	GetSFIncludeCache().Purge()
	t.Cleanup(func() { GetSFIncludeCache().Purge() })

	loaderStarted := make(chan struct{})
	releaseLoader := make(chan struct{})
	var computations int64
	compute := func(context.Context) (Values, error) {
		if atomic.AddInt64(&computations, 1) == 1 {
			close(loaderStarted)
		}
		<-releaseLoader
		return Values{}, nil
	}

	const callers = 8
	var wg sync.WaitGroup
	started := make(chan struct{}, callers)
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			started <- struct{}{}
			if _, err := includeFlightValues(context.Background(), includeFlightKey{cacheKey: key}, nil, compute); err != nil {
				t.Errorf("include flight: %v", err)
			}
		}()
	}
	for i := 0; i < callers; i++ {
		<-started
	}
	// The key is registered before the loader goroutine starts, so once it has
	// begun every later caller joins it. Give the remaining callers time to
	// park before releasing the loader.
	<-loaderStarted
	time.Sleep(100 * time.Millisecond)
	close(releaseLoader)
	wg.Wait()

	if got := atomic.LoadInt64(&computations); got != 1 {
		t.Fatalf("include computed %d times for one flight key, want 1", got)
	}
	if _, ok := GetSFIncludeCache().Get(key); !ok {
		t.Fatal("flight result was not cached")
	}
}

func TestIncludeFlightCachesEmptyResult(t *testing.T) {
	key := includeFlightKey{cacheKey: t.Name()}
	t.Cleanup(func() { includeCache.Remove(key.cacheKey) })
	calls := 0
	budget := sfvm.NewScanWorkBudget(0, 0, nil)
	for range 2 {
		values, err := includeFlightValues(context.Background(), key, budget, func(context.Context) (Values, error) {
			calls++
			return nil, nil
		})
		require.NoError(t, err)
		require.Empty(t, values)
	}
	require.Equal(t, 1, calls)
	require.EqualValues(t, 1, budget.IncludeCacheHits())
}

func TestIncludeFlightsRejectConcurrentWaitCycle(t *testing.T) {
	a := includeFlightKey{cacheKey: t.Name() + "/a", ruleName: "a"}
	b := includeFlightKey{cacheKey: t.Name() + "/b", ruleName: "b"}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	done := make(chan error, 2)
	run := func(own, other includeFlightKey) {
		_, err := includeFlightValues(ctx, own, nil, func(child context.Context) (Values, error) {
			started <- struct{}{}
			<-release
			return includeFlightValues(child, other, nil, func(context.Context) (Values, error) {
				return nil, utils.Error("unexpected new owner")
			})
		})
		done <- err
	}
	go run(a, b)
	go run(b, a)
	<-started
	<-started
	close(release)
	deadline := time.After(2 * time.Second)
	for range 2 {
		select {
		case err := <-done:
			require.ErrorContains(t, err, "syntaxflow include cycle")
			require.Regexp(t, "a -> b -> a|b -> a -> b", err.Error())
		case <-deadline:
			t.Fatal("concurrent includes did not resolve their wait cycle")
		}
	}
}

// TestIncludeFlightWaiterHonorsItsContext asserts a waiter leaves while the
// loader is still running: a slow include must not block the waiting rules.
func TestIncludeFlightWaiterHonorsItsContext(t *testing.T) {
	const key = "flight-waiter-ctx-test"
	GetSFIncludeCache().Purge()
	t.Cleanup(func() { GetSFIncludeCache().Purge() })

	loaderStarted := make(chan struct{})
	releaseLoader := make(chan struct{})
	loaderDone := make(chan error, 1)
	go func() {
		_, err := includeFlightValues(context.Background(), includeFlightKey{cacheKey: key}, nil, func(context.Context) (Values, error) {
			close(loaderStarted)
			<-releaseLoader
			return Values{}, nil
		})
		loaderDone <- err
	}()
	<-loaderStarted // the flight key is registered before the loader starts

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := includeFlightValues(ctx, includeFlightKey{cacheKey: key}, nil, func(context.Context) (Values, error) {
		return nil, utils.Errorf("waiter must not compute")
	})
	if err == nil || !strings.Contains(err.Error(), "waiting canceled") {
		t.Fatalf("waiter did not bail on its own ctx: %v", err)
	}
	if time.Since(start) > time.Second {
		t.Fatal("waiter did not return promptly after ctx cancellation")
	}

	close(releaseLoader)
	if err := <-loaderDone; err != nil {
		t.Fatalf("loader failed: %v", err)
	}
}

type includeWaitingContext struct {
	context.Context
	waiting chan struct{}
	once    sync.Once
}

func (c *includeWaitingContext) Done() <-chan struct{} {
	c.once.Do(func() { close(c.waiting) })
	return c.Context.Done()
}

func TestIncludeFlightRetriesAfterOwnerHitsWorkLimit(t *testing.T) {
	key := t.Name()
	GetSFIncludeCache().Purge()
	t.Cleanup(func() { GetSFIncludeCache().Purge() })
	owner, stop := context.WithCancelCause(context.Background())
	defer stop(nil)
	started := make(chan struct{})
	ownerResult := make(chan error, 1)
	go func() {
		_, err := includeFlightValues(owner, includeFlightKey{cacheKey: key}, nil, func(context.Context) (Values, error) {
			close(started)
			<-owner.Done()
			// A VM can return partial values on cancellation. Never publish them.
			return Values{}, nil
		})
		ownerResult <- err
	}()
	<-started

	waiter, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	waiting := &includeWaitingContext{Context: waiter, waiting: make(chan struct{})}
	var retried atomic.Bool
	waiterResult := make(chan error, 1)
	go func() {
		_, err := includeFlightValues(waiting, includeFlightKey{cacheKey: key}, nil, func(context.Context) (Values, error) {
			retried.Store(true)
			return Values{}, nil
		})
		waiterResult <- err
	}()
	<-waiting.waiting
	stop(sfvm.ErrRuleWorkLimitExceeded)
	require.ErrorIs(t, <-ownerResult, sfvm.ErrRuleWorkLimitExceeded)
	require.NoError(t, <-waiterResult)
	require.True(t, retried.Load())
	_, cached := GetSFIncludeCache().Get(key)
	require.True(t, cached)
}

// Each library visits two distinct SSA values. The caller visits a fifth
// value, so completing both cold calls end to end requires exactly five units.
func includeBudgetFixture(t *testing.T) (*Program, context.Context) {
	t.Helper()
	program, _ := includeFlightFixture(t)
	libs := make(map[string]*schema.SyntaxFlowRule)
	for name, query := range map[string]string{"lib-a": "a*<typeName>", "lib-b": "b*<typeName>"} {
		lib, err := sfdb.CheckSyntaxFlowRuleContent(query + " as $out\nalert $out")
		require.NoError(t, err)
		libs[name] = lib
	}
	return program, WithTaskLocalSyntaxFlowRuleLibraries(context.Background(), libs)
}

func runIncludeBudgetQuery(t *testing.T, program *Program, ctx context.Context, ruleLimit, includeLimit int64, query string) (*sfvm.RuleWorkBudget, *SyntaxFlowResult, error) {
	t.Helper()
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	budget := sfvm.NewScanWorkBudget(ruleLimit, includeLimit, func() { stop(sfvm.ErrRuleWorkLimitExceeded) })
	result, err := program.SyntaxFlowWithError(query, QueryWithContext(ctx), QueryWithWorkBudget(budget), QueryWithMemory())
	return budget, result, err
}

func TestIncludeWorkBudgetColdRetryAndWarmHit(t *testing.T) {
	program, ctx := includeBudgetFixture(t)
	const query = `<include("lib-a")> as $included`
	budget, _, err := runIncludeBudgetQuery(t, program, ctx, 1, 0, query)
	require.ErrorIs(t, err, sfvm.ErrRuleWorkLimitExceeded)
	require.EqualValues(t, 1, budget.Visited())
	require.EqualValues(t, 1, budget.IncludeWorkVisited())
	require.True(t, budget.IncludeTruncated())
	require.EqualValues(t, 1, budget.IncludeColdCount())
	require.Zero(t, GetSFIncludeCache().Count())

	budget, result, err := runIncludeBudgetQuery(t, program, ctx, 2, 0, query)
	require.NoError(t, err)
	require.Len(t, result.GetValues("included"), 2)
	require.EqualValues(t, 2, budget.Visited())
	require.EqualValues(t, 2, budget.IncludeWorkVisited())
	require.False(t, budget.IncludeTruncated())
	require.EqualValues(t, 1, budget.IncludeColdCount())
	require.Zero(t, budget.IncludeCacheHits())

	budget, result, err = runIncludeBudgetQuery(t, program, ctx, 1, 0, query)
	require.NoError(t, err)
	require.Len(t, result.GetValues("included"), 2)
	require.EqualValues(t, 1, budget.IncludeCacheHits())
	require.Zero(t, budget.IncludeColdCount())
	require.Zero(t, budget.IncludeWorkVisited())
	require.Zero(t, budget.Visited())
}

func TestIncludeFlightDifferentRemainingBudgets(t *testing.T) {
	program, _ := includeFlightFixture(t)
	lib, err := sfdb.CheckSyntaxFlowRuleContent(`
a1 as $started
a*<typeName> as $out
alert $out`)
	require.NoError(t, err)
	ctx := WithTaskLocalSyntaxFlowRuleLibraries(context.Background(), map[string]*schema.SyntaxFlowRule{"lib": lib})
	ctx, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	const query = `<include("lib")> as $included`
	started, release := make(chan struct{}), make(chan struct{})
	smallCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	small := sfvm.NewScanWorkBudget(2, 0, func() { cancel(sfvm.ErrRuleWorkLimitExceeded) })
	require.False(t, small.EnterWork()) // both callers declare two, only one has two left
	done := make(chan error, 1)
	go func() {
		_, err := program.SyntaxFlowWithError(query, QueryWithContext(smallCtx), QueryWithWorkBudget(small),
			QueryWithResultCaptured(func(name string, _ sfvm.Values) error {
				if name == "started" {
					close(started)
					select {
					case <-release:
					case <-ctx.Done():
					}
				}
				return nil
			}))
		done <- err
	}()
	select {
	case <-started:
	case err := <-done:
		t.Fatalf("cold include did not reach its first capture: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	large, result, err := runIncludeBudgetQuery(t, program, ctx, 2, 0, query)
	close(release)
	smallErr := <-done
	require.NoError(t, err)
	require.Len(t, result.GetValues("included"), 2)
	require.EqualValues(t, 2, large.IncludeWorkVisited())
	require.ErrorIs(t, smallErr, sfvm.ErrRuleWorkLimitExceeded)
	require.EqualValues(t, 1, small.IncludeWorkVisited())
	require.True(t, small.IncludeTruncated())
	warm, result, err := runIncludeBudgetQuery(t, program, ctx, 1, 0, query)
	require.NoError(t, err)
	require.Len(t, result.GetValues("included"), 2)
	require.EqualValues(t, 1, warm.IncludeCacheHits())
}

func TestIncludeWorkBudgetTwoColdLibraries(t *testing.T) {
	const query = `
localValue<typeName> as $local
<include("lib-a")> as $first
<include("lib-b")> as $second
`
	t.Run("end to end", func(t *testing.T) {
		program, ctx := includeBudgetFixture(t)
		budget, _, err := runIncludeBudgetQuery(t, program, ctx, 4, 0, query)
		require.ErrorIs(t, err, sfvm.ErrRuleWorkLimitExceeded)
		require.EqualValues(t, 4, budget.Visited())
		require.EqualValues(t, 3, budget.IncludeWorkVisited())
		require.Zero(t, budget.IncludeWorkLimit())
		require.EqualValues(t, 2, budget.IncludeColdCount())
		require.Zero(t, budget.IncludeCacheHits())
		require.True(t, budget.IncludeTruncated())
		require.Equal(t, 1, GetSFIncludeCache().Count())
	})
	t.Run("unlimited still meters cold work", func(t *testing.T) {
		program, ctx := includeBudgetFixture(t)
		budget, result, err := runIncludeBudgetQuery(t, program, ctx, 0, 0, query)
		require.NoError(t, err)
		require.Len(t, result.GetValues("second"), 2)
		require.EqualValues(t, 5, budget.Visited())
		require.EqualValues(t, 4, budget.IncludeWorkVisited())
		require.False(t, budget.IncludeTruncated())
	})
	t.Run("independent", func(t *testing.T) {
		program, ctx := includeBudgetFixture(t)
		budget, result, err := runIncludeBudgetQuery(t, program, ctx, 1, 2, query)
		require.NoError(t, err)
		require.Len(t, result.GetValues("local"), 1)
		require.Len(t, result.GetValues("first"), 2)
		require.Len(t, result.GetValues("second"), 2)
		require.EqualValues(t, 1, budget.Visited())
		require.EqualValues(t, 4, budget.IncludeWorkVisited())
		require.EqualValues(t, 2, budget.IncludeWorkLimit())
		require.EqualValues(t, 2, budget.IncludeColdCount())
		require.False(t, budget.IncludeTruncated())
	})
}

func TestIncludeWorkBudgetIndependentTruncation(t *testing.T) {
	program, ctx := includeBudgetFixture(t)
	const query = `<include("lib-a")> as $included
localValue<typeName> as $local`
	budget, result, err := runIncludeBudgetQuery(t, program, ctx, 3, 1, query)
	require.NoError(t, err)
	require.Empty(t, result.GetValues("included"))
	require.Len(t, result.GetValues("local"), 1)
	require.False(t, budget.Exceeded())
	require.EqualValues(t, 1, budget.Visited())
	require.EqualValues(t, 1, budget.IncludeWorkVisited())
	require.True(t, budget.IncludeTruncated())
	require.Zero(t, GetSFIncludeCache().Count())

	budget, result, err = runIncludeBudgetQuery(t, program, ctx, 0, 2, query)
	require.NoError(t, err)
	require.EqualValues(t, 1, budget.Visited())
	require.Len(t, result.GetValues("included"), 2)
	require.EqualValues(t, 2, budget.IncludeWorkVisited())
	require.False(t, budget.IncludeTruncated())
}

func TestIncludeWorkBudgetInputScopedSharesParent(t *testing.T) {
	program, _ := includeFlightFixture(t)
	// The library enumerates names of its own, so it performs work beyond the
	// `a*` search that produced its inputs. With the shared unit (one distinct
	// instruction per allowance) a library that only re-fans its inputs is
	// free, which would not exercise the shared allowance.
	lib, err := sfdb.CheckSyntaxFlowRuleContent("b*<typeName> as $out\nalert $out")
	require.NoError(t, err)
	ctx := WithTaskLocalSyntaxFlowRuleLibraries(context.Background(), map[string]*schema.SyntaxFlowRule{"lib": lib})
	// `a*` costs two units and leaves one in the shared allowance. The library
	// then admits one `b*` hit and is rejected on the second. An input-scoped
	// include must not take the independent include limit (two), which would
	// let it finish without truncating.
	budget, _, err := runIncludeBudgetQuery(t, program, ctx, 3, 2, `a*<include("lib")> as $out`)
	require.ErrorIs(t, err, sfvm.ErrRuleWorkLimitExceeded)
	require.EqualValues(t, 3, budget.Visited())
	require.EqualValues(t, 1, budget.IncludeWorkVisited())
	require.True(t, budget.IncludeTruncated())
	require.EqualValues(t, 1, budget.IncludeColdCount())
	require.Zero(t, GetSFIncludeCache().Count())
}

func TestIncludeWorkBudgetNestedTruncationDoesNotCacheOuter(t *testing.T) {
	program, _ := includeFlightFixture(t)
	inner, err := sfdb.CheckSyntaxFlowRuleContent("a*<typeName> as $out\nalert $out")
	require.NoError(t, err)
	outer, err := sfdb.CheckSyntaxFlowRuleContent(`
localValue as $fallback
alert $fallback
<include("inner")> as $inner
alert $inner`)
	require.NoError(t, err)
	ctx := WithTaskLocalSyntaxFlowRuleLibraries(context.Background(), map[string]*schema.SyntaxFlowRule{
		"inner": inner, "outer": outer,
	})
	const query = `<include("outer")> as $out`
	budget, result, err := runIncludeBudgetQuery(t, program, ctx, 1, 1, query)
	require.NoError(t, err)
	require.Empty(t, result.GetValues("out"))
	require.True(t, budget.IncludeTruncated())
	require.EqualValues(t, 2, budget.IncludeColdCount())
	// Two units are admitted inside the include chain: the outer library's
	// `localValue` search (its own allowance of one) and the inner library's
	// first `a*` hit (the second allowance). The inner second hit is rejected
	// and truncates both levels.
	require.EqualValues(t, 2, budget.IncludeWorkVisited())
	require.Zero(t, GetSFIncludeCache().Count())

	budget, result, err = runIncludeBudgetQuery(t, program, ctx, 1, 2, query)
	require.NoError(t, err)
	require.Len(t, result.GetValues("out"), 3)
	require.False(t, budget.IncludeTruncated())
	// localValue plus the inner library's two `a*` hits.
	require.EqualValues(t, 3, budget.IncludeWorkVisited())
}

// TestIncludeFlightLoaderPanicBecomesError asserts a panicking include fails
// the call instead of crashing the process from singleflight's goroutine.
func TestIncludeFlightLoaderPanicBecomesError(t *testing.T) {
	const key = "flight-panic-test"
	GetSFIncludeCache().Purge()
	t.Cleanup(func() { GetSFIncludeCache().Purge() })

	_, err := includeFlightValues(context.Background(), includeFlightKey{cacheKey: key}, nil, func(context.Context) (Values, error) {
		panic("boom")
	})
	if err == nil || !strings.Contains(err.Error(), "panic") {
		t.Fatalf("panic was not converted to an include error: %v", err)
	}
}

// TestIncludeConcurrentSameLibQueriesShareCache asserts the end-to-end path:
// many rules including the same lib on the same program concurrently all get
// the correct result and the cache holds it after the first computation.
func TestIncludeConcurrentSameLibQueriesShareCache(t *testing.T) {
	program, ctx := includeFlightFixture(t)

	const queries = 8
	var wg sync.WaitGroup
	for i := 0; i < queries; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := program.SyntaxFlowWithError(`
a* as $check;
$check<include("include-flight-lib")> as $target;
`, QueryWithContext(ctx), QueryWithMemory())
			if err != nil {
				t.Errorf("concurrent include query: %v", err)
				return
			}
			if got := result.GetValues("target"); len(got) == 0 {
				t.Error("concurrent include query returned no values")
			}
		}()
	}
	wg.Wait()

	if count := GetSFIncludeCache().Count(); count == 0 {
		t.Fatal("include result was not cached after concurrent queries")
	}
}

func TestIncludeFlightCoalescesTighterRemainingBudget(t *testing.T) {
	key := t.Name()
	GetSFIncludeCache().Purge()
	t.Cleanup(func() { GetSFIncludeCache().Purge() })

	started := make(chan struct{})
	release := make(chan struct{})
	var runs atomic.Int32
	ownerErr := make(chan error, 1)
	go func() {
		_, err := includeFlightValues(context.Background(), includeFlightKey{cacheKey: key, remaining: 50000}, nil, func(context.Context) (Values, error) {
			runs.Add(1)
			close(started)
			<-release
			return Values{}, nil
		})
		ownerErr <- err
	}()
	<-started

	waiterCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	waiting := &includeWaitingContext{Context: waiterCtx, waiting: make(chan struct{})}
	waiterBudget := sfvm.NewScanWorkBudget(50000, 0, nil)
	waiterErr := make(chan error, 1)
	go func() {
		_, err := includeFlightValues(waiting, includeFlightKey{cacheKey: key, remaining: 49800}, waiterBudget, func(context.Context) (Values, error) {
			runs.Add(1)
			return Values{}, nil
		})
		waiterErr <- err
	}()
	<-waiting.waiting
	close(release)

	require.NoError(t, <-ownerErr)
	require.NoError(t, <-waiterErr)
	require.EqualValues(t, 1, runs.Load())
	require.EqualValues(t, 1, waiterBudget.IncludeCacheHits())
}
