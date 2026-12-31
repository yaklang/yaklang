package csource

import (
	"context"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssamachine"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestLoopFramePhiUsesSharedStorage(t *testing.T) {
	ctx := context.Background()
	ir := &core.LowIR{Functions: []core.Function{{Name: "carry", Blocks: []core.Block{{
		ID: 1, Instructions: []core.Instruction{{Kind: core.OpReturn}},
	}}}}}
	result, err := lowir2ssa.Convert(ctx, ir)
	if err != nil {
		t.Fatal(err)
	}
	fn := result.Program.GetFunction("carry", "")
	block, ok := fn.GetBasicBlockByID(fn.Blocks[0])
	if !ok {
		t.Fatal("missing entry block")
	}
	register := func(v ssa.Value) ssa.Value {
		v.SetBlock(block)
		v.SetFunc(fn)
		result.Program.SetVirtualRegister(v)
		return v
	}
	sub := func(base ssa.Value, n int) ssa.Value {
		return register(ssa.NewBinOp(ssa.OpSub, base, register(ssa.NewConst(n))))
	}
	frame := register(ssa.NewUndefined("frame"))
	base := sub(frame, 8)
	head, latch := ssa.NewPhi(block, "head"), ssa.NewPhi(block, "latch")
	head.Edge = []int64{base.GetId(), latch.GetId()}
	latch.Edge = []int64{head.GetId()}
	// The incoming pointer stays at frame-8 on every iteration. The load
	// in the loop must still read the slot written before the loop.
	stored, loaded := sub(frame, 0x30), sub(head, 0x28)
	wide := sub(latch, 0x18)
	e := &ssaEmitter{
		ctx: ctx, fn: fn, p: &platform{pointerSize: 8}, model: &Model{},
		valueTypes: make(map[int64]*CType),
		activeExpr: make(map[int64]int),
		resolving:  make(map[int64]bool),
		valueNames: map[int64]string{base.GetId(): "bp"},
		named:      map[int64]bool{base.GetId(): true},
		aliasIDs:   map[int64]int64{head.GetId(): base.GetId(), latch.GetId(): head.GetId()},
		deadPhis:   map[int64]bool{head.GetId(): true, latch.GetId(): true},
		locals: []*ssaLocal{
			{Name: "slot_30", Offset: -0x30, Local: &Local{Type: signedType(8), Size: 8}},
			{Name: "slot_20", Offset: -0x20, Local: &Local{Type: signedType(1), Size: 1}},
			{Name: "slot_1c", Offset: -0x1c, Local: &Local{Type: signedType(4), Size: 4}},
		},
		machine: &ssamachine.Machine{Effects: map[*ssa.Function][]ssamachine.Effect{
			fn: {
				{Kind: ssamachine.Store, Address: stored, Width: 64},
				{Kind: ssamachine.Load, Address: loaded, Width: 64},
				{Kind: ssamachine.Store, Address: wide, Width: 64},
			},
		}},
	}
	e.planFrame()
	write, read := e.analyze(stored, 0), e.analyze(loaded, 0)
	if write.local == nil || write.local.Name != "slot_30" || read.local != write.local {
		t.Fatalf("store and load use different storage: %+v, %+v", write, read)
	}
	// One 64-bit access covers both narrower slots. Neither may become a
	// separate object, or the emitted copy could overrun the first scalar.
	if got := e.analyze(wide, 0); got.local != nil || got.base != "frame" || got.disp != -0x20 ||
		e.localAt(-0x1c) != nil || !e.frameUsed {
		t.Fatalf("overlapping access did not stay in the frame: %+v", got)
	}
}

// A fallback expression may still name the entry stack pointer after
// address analysis reaches its limit, even with no surviving stack load.
func TestBoundFrameSurvivesAddressBudget(t *testing.T) {
	ctx := context.Background()
	ir := &core.LowIR{Functions: []core.Function{{Name: "entry", Blocks: []core.Block{{
		ID: 1, Instructions: []core.Instruction{{Kind: core.OpReturn}},
	}}}}}
	result, err := lowir2ssa.Convert(ctx, ir)
	if err != nil {
		t.Fatal(err)
	}
	fn := result.Program.GetFunction("entry", "")
	v := ssa.NewUndefined("entry_rsp")
	v.SetFunc(fn)
	result.Program.SetVirtualRegister(v)
	fn.Params = append(fn.Params, v.GetId())
	e := &ssaEmitter{
		ctx: ctx, fn: fn, p: &platform{pointerSize: 8}, model: &Model{},
		machine: &ssamachine.Machine{}, frame: ssamachine.Frame{SP: -488},
		paramNames: map[int64]string{}, paramCType: map[int64]*CType{},
		addrWalks: maxAddrWalks,
	}
	e.bindParams(nil)
	e.planFrame()
	e.writeFrame(bodyIdentifiers("return 0;"))
	if e.out.Len() != 0 {
		t.Fatal("unused frame declared")
	}
	e.writeFrame(bodyIdentifiers("return frame - 0x1e8ULL;"))
	if got := e.out.String(); got != "    uint8_t *frame = (uint8_t[560]){0} + 560;\n" {
		t.Fatalf("missing or undersized frame: %q", got)
	}
}

// An address walk that runs while its own expression is being rendered cannot
// use the value name without recursing. Its failure must not be cached, or a
// later memory effect that resolves the same address misses the load.
func TestAnalyzeActiveExpressionFailureIsNotCached(t *testing.T) {
	ctx := context.Background()
	ir := &core.LowIR{Functions: []core.Function{{Name: "probe", Blocks: []core.Block{{
		ID: 1, Instructions: []core.Instruction{{Kind: core.OpReturn}},
	}}}}}
	result, err := lowir2ssa.Convert(ctx, ir)
	if err != nil {
		t.Fatal(err)
	}
	fn := result.Program.GetFunction("probe", "")
	block, ok := fn.GetBasicBlockByID(fn.Blocks[0])
	if !ok {
		t.Fatal("missing entry block")
	}
	register := func(v ssa.Value) ssa.Value {
		v.SetBlock(block)
		v.SetFunc(fn)
		result.Program.SetVirtualRegister(v)
		return v
	}
	left, right := register(ssa.NewConst(1)), register(ssa.NewConst(2))
	v := register(ssa.NewBinOp(ssa.OpXor, left, right))
	e := &ssaEmitter{
		ctx: ctx, fn: fn, p: &platform{pointerSize: 8}, model: &Model{},
		valueTypes: make(map[int64]*CType),
		activeExpr: map[int64]int{v.GetId(): 1},
		exprDepth:  1,
		resolving:  make(map[int64]bool),
	}
	if got := e.analyze(v, 0); !got.failed {
		t.Fatalf("active expression analysis unexpectedly succeeded: %+v", got)
	}
	e.activeExpr[v.GetId()] = 0
	e.exprDepth = 0
	if got := e.analyze(v, 0); got.failed || got.raw == "" {
		t.Fatalf("failed active-expression analysis was cached: %+v", got)
	}
}
