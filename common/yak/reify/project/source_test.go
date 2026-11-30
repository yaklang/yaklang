package project

import (
	"context"
	"fmt"
	"testing"
)

func TestSourceViewCachesAndRefreshes(t *testing.T) {
	counter := &countingAnalyzer{}
	project := newTestProject(t, WithAnalyzer(counter))
	ctx := context.Background()
	function := pickTestFunction(t, project, "TestSourceViewCachesAndRefreshes")
	ref := fmt.Sprintf("0x%x", function.Address)

	first, err := project.Source(ctx, ref)
	if err != nil {
		t.Fatalf("first source: %v", err)
	}
	if first.Text == "" {
		t.Fatal("source view is empty")
	}
	if counter.Calls() != 1 {
		t.Fatalf("first source parsed %d time(s)", counter.Calls())
	}
	second, err := project.Source(ctx, ref)
	if err != nil {
		t.Fatalf("second source: %v", err)
	}
	if !second.CacheHit || counter.Calls() != 1 {
		t.Fatalf("second source: hit=%v calls=%d", second.CacheHit, counter.Calls())
	}
	refreshed, err := project.Source(ctx, ref, WithForceRefresh())
	if err != nil {
		t.Fatalf("refreshed source: %v", err)
	}
	if refreshed.CacheHit || counter.Calls() != 2 {
		t.Fatalf("refreshed source: hit=%v calls=%d", refreshed.CacheHit, counter.Calls())
	}
	if refreshed.Text == "" {
		t.Fatal("refreshed source view is empty")
	}
	stats, err := project.Stats(ctx)
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if stats.SourceViews != 1 {
		t.Fatalf("source views: %d, want 1", stats.SourceViews)
	}
}
