package reify

import (
	"context"
	"os"
	"sync"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestArtifactCacheReuseConcurrencyAndRelease(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Skipf("os.Executable: %v", err)
	}
	ctx, releaseCache := WithArtifactCache(context.Background())
	defer releaseCache()

	var wg sync.WaitGroup
	ptrs := make([]*core.Artifact, 8)
	errs := make([]error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			artifact, release, err := InspectCached(ctx, exe)
			if err != nil {
				errs[index] = err
				return
			}
			defer release()
			ptrs[index] = artifact
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d: %v", i, err)
		}
	}
	first, releaseFirst, err := InspectCached(ctx, exe)
	if err != nil {
		t.Fatal(err)
	}
	defer releaseFirst()
	for i, ptr := range ptrs {
		if ptr != first {
			t.Fatalf("worker %d artifact %p != cached %p", i, ptr, first)
		}
	}
	// A fresh session opens a distinct handle after the old one is released.
	releaseFirst()
	releaseCache()
	ctx2, release2 := WithArtifactCache(context.Background())
	defer release2()
	second, releaseSecond, err := InspectCached(ctx2, exe)
	if err != nil {
		t.Fatal(err)
	}
	defer releaseSecond()
	if second == first {
		t.Fatal("closed cache returned the old artifact")
	}
}
