package utils

import (
	"runtime"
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
