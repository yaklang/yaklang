package lowir2ssa

import (
	"context"
	"runtime"
	"testing"
	"time"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// TestConvertDoesNotLeakGoroutines ensures Convert does not spawn per-program
// background goroutines (such as LocalFs TTL cache cleaners) that linger until GC.
func TestConvertDoesNotLeakGoroutines(t *testing.T) {
	ir := &core.LowIR{Functions: []core.Function{{
		Name:    "noop",
		Address: 0x1000,
		Blocks: []core.Block{{ID: 1, Instructions: []core.Instruction{
			{Kind: core.OpReturn},
		}}},
	}}}

	// Warm up one-time package initialization.
	res, err := Convert(context.Background(), ir)
	if err != nil {
		t.Fatal(err)
	}
	res.Program.Cache.CloseWithoutSave()
	time.Sleep(20 * time.Millisecond)

	before := runtime.NumGoroutine()
	for i := 0; i < 10; i++ {
		res, err := Convert(context.Background(), ir)
		if err != nil {
			t.Fatal(err)
		}
		res.Program.Cache.CloseWithoutSave()
	}
	time.Sleep(30 * time.Millisecond)
	after := runtime.NumGoroutine()
	if after > before {
		t.Fatalf("Convert leaked goroutines across 10 runs without GC: before=%d after=%d", before, after)
	}
}
