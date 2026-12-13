package ssa

import (
	"runtime"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// TestAuditResolvePlacesDiamondPhiAndBinOp guards ALG-01:
// 1. A 32-layer diamond Phi chain must resolve in milliseconds (memoized), not O(2^32).
// 2. BinOp offset resolution (p0 + 24) must not produce a duplicate bogus offset=0 place.
// 3. AliasEdgeIndirectStore must not pollute pointer place resolution.
func TestAuditResolvePlacesDiamondPhiAndBinOp(t *testing.T) {
	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName("audit-resolve-places"))
	if err != nil {
		t.Fatal(err)
	}
	prog := NewProgram(cfg, ProgramCacheMemory, Application, nil, "", 0)
	fn := prog.NewFunction("diamond_phi")
	b := fn.GetOrCreateBuilder()

	p0 := b.EmitUndefined("p0")
	p1 := b.EmitUndefined("p1")
	prog.MemFacts().RecordObject(ssadb.IrMemObject{ObjectID: p0.GetId(), FuncID: fn.GetId(), Kind: 1})
	prog.MemFacts().RecordObject(ssadb.IrMemObject{ObjectID: p1.GetId(), FuncID: fn.GetId(), Kind: 1})

	// Test 1: BinOp offset precision (p0 + 24 -> ONLY [24, 25), not [0, 1)).
	c24 := b.EmitConstInst(int64(24))
	ptr24 := b.EmitBinOp(OpAdd, p0, c24)
	places := prog.ResolvePlaces(ptr24.GetId())
	if len(places) != 1 || places[0].ObjectID != p0.GetId() || places[0].Start != 24 {
		t.Fatalf("ResolvePlaces(p0+24) = %+v, want single place on object %d at start=24", places, p0.GetId())
	}

	// Test 2: AliasEdgeIndirectStore must not cause pointer p0 to resolve to stored value p1.
	prog.MemFacts().RecordAliasEdge(ssadb.IrAliasEdge{
		FuncID:   fn.GetId(),
		EdgeKind: int64(ssadb.AliasEdgeIndirectStore),
		SrcID:    p1.GetId(),
		DstID:    p0.GetId(),
	})
	p0Places := prog.ResolvePlaces(p0.GetId())
	for _, pl := range p0Places {
		if pl.ObjectID == p1.GetId() {
			t.Fatalf("AliasEdgeIndirectStore leaked into ResolvePlaces(p0): %+v", p0Places)
		}
	}

	// Test 3: 32-layer diamond Phi chain — previously O(2^32) hang.
	cur := Value(p0)
	for i := 0; i < 32; i++ {
		phi := b.EmitPhi("p", Values{cur, cur})
		cur = phi
	}
	start := time.Now()
	got := prog.ResolvePlaces(cur.GetId())
	elapsed := time.Since(start)
	if elapsed > 100*time.Millisecond {
		t.Fatalf("32-layer diamond Phi ResolvePlaces took %v (want < 100ms)", elapsed)
	}
	if len(got) != 1 || got[0].ObjectID != p0.GetId() {
		t.Fatalf("32-layer diamond Phi returned %+v, want object %d", got, p0.GetId())
	}
}

// TestAuditProgramCacheCloseWithoutSaveNoLeak guards RES-01 and MEM-10:
// Repeatedly opening ProgramCacheDBWrite and aborting via CloseWithoutSave must
// not leak background saver goroutines, and MemFactStore.Flush must clear stores.
func TestAuditProgramCacheCloseWithoutSaveNoLeak(t *testing.T) {
	runCycle := func() {
		name := "audit-dbwrite-abort-" + uuid.NewString()
		defer ssadb.DeleteProgram(ssadb.GetDB(), name)

		vf := filesys.NewVirtualFs()
		prog := newProgramWithTTL(name, 0, ProgramCacheDBWrite, vf)
		fn := prog.NewFunction("f")
		b := fn.GetOrCreateBuilder()
		c := b.EmitConstInst(int64(42))
		b.EmitReturn([]Value{c})
		fn.Finish()

		// Exercise MemFactStore.Flush clearing stores index (MEM-10).
		prog.MemFacts().RecordStore(MemStoreRecord{FuncID: fn.GetId(), ObjectID: c.GetId(), Key: "k", ValueID: c.GetId()})
		prog.MemFacts().Flush()
		if len(prog.MemFacts().stores) != 0 {
			t.Fatalf("MemFactStore.Flush did not clear stores map: len=%d", len(prog.MemFacts().stores))
		}
		// Abort without saving (RES-01).
		prog.Cache.CloseWithoutSave()
		prog.Cache.ReleaseShard()
	}

	// Warm up one-time shared SQLite pool goroutines before taking baseline.
	runCycle()
	runtime.GC()
	time.Sleep(30 * time.Millisecond)
	baseGoroutines := runtime.NumGoroutine()

	for i := 0; i < 8; i++ {
		runCycle()
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		runtime.GC()
		if runtime.NumGoroutine() <= baseGoroutines+2 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("goroutine leak after 8 DBWrite CloseWithoutSave cycles: baseline=%d current=%d",
		baseGoroutines, runtime.NumGoroutine())
}
