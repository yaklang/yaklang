package project

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"sync"
	"testing"
)

func TestPERF05_ProjectSharedParseAndEquivalence(t *testing.T) {
	ctx := context.Background()

	// Baseline: ProjectShareViewsEnabled = false
	orig := ProjectShareViewsEnabled
	t.Cleanup(func() { ProjectShareViewsEnabled = orig })

	ProjectShareViewsEnabled = false
	pOff := newTestProject(t)
	fn := pickTestFunction(t, pOff, "OpenStore")
	ref := fmt.Sprintf("0x%x", fn.Address)

	if _, err := pOff.Lift(ctx, ref, LiftAll); err != nil {
		t.Fatalf("baseline LiftAll: %v", err)
	}
	baseASM, err := pOff.Assembly(ctx, ref)
	if err != nil {
		t.Fatalf("baseline Assembly: %v", err)
	}
	baseLowIR, err := pOff.LowIR(ctx, ref)
	if err != nil {
		t.Fatalf("baseline LowIR: %v", err)
	}
	baseSource, err := pOff.Source(ctx, ref)
	if err != nil {
		t.Fatalf("baseline Source: %v", err)
	}
	baseSSAIR, err := pOff.SSAIR(ctx, ref)
	if err != nil {
		t.Fatalf("baseline SSAIR: %v", err)
	}

	// Optimized: ProjectShareViewsEnabled = true
	ProjectShareViewsEnabled = true
	pOn := newTestProject(t)
	if _, err := pOn.Lift(ctx, ref, LiftAll); err != nil {
		t.Fatalf("optimized LiftAll: %v", err)
	}
	optASM, err := pOn.Assembly(ctx, ref)
	if err != nil {
		t.Fatalf("optimized Assembly: %v", err)
	}
	optLowIR, err := pOn.LowIR(ctx, ref)
	if err != nil {
		t.Fatalf("optimized LowIR: %v", err)
	}
	optSource, err := pOn.Source(ctx, ref)
	if err != nil {
		t.Fatalf("optimized Source: %v", err)
	}
	optSSAIR, err := pOn.SSAIR(ctx, ref)
	if err != nil {
		t.Fatalf("optimized SSAIR: %v", err)
	}

	parses, converts := pOn.PerfCounters()
	if parses != 1 {
		t.Fatalf("expected exactly 1 asm2lowir.Parse across LiftAll+SSAIR, got %d (converts=%d)", parses, converts)
	}

	if baseASM.Text != optASM.Text {
		t.Fatalf("Assembly text mismatch between disabled and enabled")
	}
	if !reflect.DeepEqual(baseLowIR.Blocks, optLowIR.Blocks) || !reflect.DeepEqual(baseLowIR.Instructions, optLowIR.Instructions) {
		t.Fatalf("LowIR blocks/instructions mismatch between disabled and enabled (LowIR may have been mutated in place)")
	}
	if baseSource.Text != optSource.Text {
		t.Fatalf("Source text mismatch between disabled and enabled")
	}
	if len(baseSource.SourceMap) != len(optSource.SourceMap) {
		t.Fatalf("SourceMap length mismatch: baseline=%d optimized=%d", len(baseSource.SourceMap), len(optSource.SourceMap))
	}
	if baseSSAIR.Text != optSSAIR.Text {
		t.Fatalf("SSAIR text mismatch between disabled and enabled")
	}

	// Verify WithLiftForce invalidates the in-memory parse cache and re-parses.
	if _, err := pOn.Lift(ctx, ref, LiftLowIR, WithLiftForce()); err != nil {
		t.Fatalf("forced LiftLowIR: %v", err)
	}
	parsesAfterForce, _ := pOn.PerfCounters()
	if parsesAfterForce != 2 {
		t.Fatalf("expected parse count 2 after WithLiftForce, got %d", parsesAfterForce)
	}

	// Verify WithForceRefresh invalidates the in-memory parse cache and re-parses.
	if _, err := pOn.Source(ctx, ref, WithForceRefresh()); err != nil {
		t.Fatalf("forced Source refresh: %v", err)
	}
	parsesAfterRefresh, _ := pOn.PerfCounters()
	if parsesAfterRefresh != 3 {
		t.Fatalf("expected parse count 3 after WithForceRefresh, got %d", parsesAfterRefresh)
	}
}

func TestPERF05_ProjectConcurrentSharedParse(t *testing.T) {
	orig := ProjectShareViewsEnabled
	ProjectShareViewsEnabled = true
	t.Cleanup(func() { ProjectShareViewsEnabled = orig })

	ctx := context.Background()
	p := newTestProject(t)
	fn := pickTestFunction(t, p, "OpenStore")
	ref := fmt.Sprintf("0x%x", fn.Address)

	const workers = 4
	var wg sync.WaitGroup
	errs := make(chan error, workers*2)
	for i := 0; i < workers; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			if _, err := p.Source(ctx, ref); err != nil {
				errs <- err
			}
		}()
		go func() {
			defer wg.Done()
			if _, err := p.SSAIR(ctx, ref); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent view error: %v", err)
	}
	parses, _ := p.PerfCounters()
	if parses != 1 {
		t.Fatalf("expected 1 parse across concurrent Source+SSAIR callers, got %d", parses)
	}
}

func BenchmarkProjectViews(b *testing.B) {
	ctx := context.Background()
	dir := b.TempDir()
	data, err := os.ReadFile(fixtureDatabase)
	if err != nil {
		b.Fatalf("read fixture: %v", err)
	}
	probeStore, err := OpenStore(dir)
	if err != nil {
		b.Fatalf("open store: %v", err)
	}
	if err := os.WriteFile(databasePath(dir, fixtureProjectID), data, 0o600); err != nil {
		b.Fatalf("write fixture: %v", err)
	}
	probe, err := probeStore.OpenID(ctx, fixtureProjectID)
	if err != nil {
		b.Fatalf("open probe: %v", err)
	}
	page, err := probe.Functions(ctx, FunctionQuery{NameContains: "OpenStore", Limit: 5})
	if err != nil || len(page.Items) == 0 {
		probe.Close()
		b.Fatalf("pick bench func: %v", err)
	}
	ref := fmt.Sprintf("0x%x", page.Items[0].Address)
	probe.Close()

	for _, enabled := range []bool{false, true} {
		name := "ShareDisabled"
		if enabled {
			name = "ShareEnabled"
		}
		b.Run(name, func(b *testing.B) {
			orig := ProjectShareViewsEnabled
			ProjectShareViewsEnabled = enabled
			defer func() { ProjectShareViewsEnabled = orig }()

			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				runDir := b.TempDir()
				if err := os.WriteFile(databasePath(runDir, fixtureProjectID), data, 0o600); err != nil {
					b.Fatalf("copy fixture: %v", err)
				}
				store, err := OpenStore(runDir)
				if err != nil {
					b.Fatalf("open store: %v", err)
				}
				p, err := store.OpenID(ctx, fixtureProjectID)
				if err != nil {
					b.Fatalf("open project: %v", err)
				}
				b.StartTimer()

				if _, err := p.Lift(ctx, ref, LiftAll); err != nil {
					b.Fatalf("LiftAll: %v", err)
				}
				if _, err := p.SSAIR(ctx, ref); err != nil {
					b.Fatalf("SSAIR: %v", err)
				}

				b.StopTimer()
				_ = p.Close()
			}
		})
	}
}
