package utils

import (
	"runtime"
	"sync/atomic"
	"testing"
	"time"
)

func TestCacheExCoreNilValuesAndExplicitDelete(t *testing.T) {
	ptrCache := NewCacheExWithKey[string, *int](WithCacheTTL(time.Minute))
	defer ptrCache.Close()

	ptrCache.Set("nil-ptr", nil)
	gotPtr, ok := ptrCache.Get("nil-ptr")
	if !ok || gotPtr != nil {
		t.Fatalf("expected (nil, true), got (%v, %v)", gotPtr, ok)
	}
	allPtr := ptrCache.GetAll()
	if len(allPtr) != 1 || allPtr["nil-ptr"] != nil {
		t.Fatalf("unexpected GetAll: %#v", allPtr)
	}

	var visited int
	ptrCache.ForEach(func(k string, v *int) {
		visited++
		if k != "nil-ptr" || v != nil {
			t.Fatalf("unexpected ForEach entry (%q, %v)", k, v)
		}
	})
	if visited != 1 {
		t.Fatalf("expected 1 visited entry, got %d", visited)
	}

	loaded, err := ptrCache.GetOrLoad("loaded-nil", func() (*int, error) {
		return nil, nil
	})
	if err != nil || loaded != nil {
		t.Fatalf("expected (nil, nil), got (%v, %v)", loaded, err)
	}
	if ptrCache.Count() != 2 {
		t.Fatalf("expected count=2, got %d", ptrCache.Count())
	}

	ptrCache.Delete("nil-ptr")
	if _, ok := ptrCache.Get("nil-ptr"); ok {
		t.Fatal("expected nil-ptr to be deleted")
	}

	ptrCache.DeleteAll()
	if ptrCache.Count() != 0 {
		t.Fatalf("expected count=0 after DeleteAll, got %d", ptrCache.Count())
	}

	anyCache := NewCacheExWithKey[string, any](WithCacheTTL(time.Minute))
	defer anyCache.Close()
	anyCache.Set("empty", nil)
	if v, ok := anyCache.Get("empty"); !ok || v != nil {
		t.Fatalf("expected (nil, true) for any cache, got (%v, %v)", v, ok)
	}
}

func TestDroppedCacheHandleStopsBackgroundWorkers(t *testing.T) {
	runtime.GC()
	runtime.GC()
	baseG := runtime.NumGoroutine()

	func() {
		for i := 0; i < 64; i++ {
			c1 := NewTTLCacheWithKey[string, int](time.Minute)
			c1.Set("k", i)
			c2 := NewCacheExWithKey[string, int](WithCacheTTL(time.Minute))
			c2.Set("k", i)
		}
	}()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		runtime.GC()
		if runtime.NumGoroutine() <= baseG+8 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("background cache workers leaked: base goroutines=%d, current=%d", baseG, runtime.NumGoroutine())
}

type finalizerCanary struct {
	_ [32]byte
}

func TestDroppedSlowCallbackCacheDoesNotBlockFinalizerQueue(t *testing.T) {
	started := make(chan struct{})
	unblock := make(chan struct{})
	defer close(unblock)

	var canaryFinalized atomic.Bool

	func() {
		slow := NewCacheExWithKey[string, int](WithCacheTTL(time.Minute))
		slow.SetExpirationCallback(func(_ string, _ int, _ EvictionReason) {
			select {
			case <-started:
			default:
				close(started)
			}
			<-unblock
		})
		slow.Set("k", 1)
	}()

	// Wait until the slow eviction callback is actually executing (or trigger GC first),
	// then drop an unrelated canary object and verify Go's global finalizer queue is not wedged.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		runtime.GC()
		select {
		case <-started:
			goto canaryCheck
		default:
			time.Sleep(10 * time.Millisecond)
		}
	}
	t.Fatal("expected dropped cache's slow eviction callback to start")

canaryCheck:
	func() {
		canary := new(finalizerCanary)
		runtime.SetFinalizer(canary, func(*finalizerCanary) {
			canaryFinalized.Store(true)
		})
		runtime.KeepAlive(canary)
	}()

	canaryDeadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(canaryDeadline) {
		runtime.GC()
		if canaryFinalized.Load() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("unrelated object finalizer was blocked by slow cache cleanup")
}

func TestCacheGetOrLoadKeepsWrapperAlive(t *testing.T) {
	got, err := NewTTLCacheWithKey[string, int](time.Minute).GetOrLoad("k", func() (int, error) {
		runtime.GC()
		runtime.GC()
		time.Sleep(30 * time.Millisecond)
		return 42, nil
	})
	if err != nil {
		t.Fatalf("unexpected GetOrLoad error: %v", err)
	}
	if got != 42 {
		t.Fatalf("expected 42, got %d", got)
	}
}
