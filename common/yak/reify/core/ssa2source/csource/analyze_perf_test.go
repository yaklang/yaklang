package csource

import (
	"testing"
	"time"

	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// TestAnalyzeRawDiamondPhiDAGLinearTime guards against O(2^D) exponential blowup
// when analyzeRaw traverses a deep diamond DAG of phis (both acyclic and cyclic).
func TestAnalyzeRawDiamondPhiDAGLinearTime(t *testing.T) {
	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName("phi-dag-perf"))
	if err != nil {
		t.Fatal(err)
	}
	prog := ssa.NewProgram(cfg, ssa.ProgramCacheMemory, ssa.Application, &filesys.LocalFs{}, "", 0)
	defer prog.Cache.CloseWithoutSave()

	fn := prog.NewFunction("phi_dag")
	b := fn.GetOrCreateBuilder()
	frame := ssa.NewParam("frame", false, b)
	zero := b.EmitConstInst(int64(0))

	// 1. Build a 16-level direct diamond phi DAG (depth=16, 2^16 = 65,536 paths
	// without memoization) where each level has two distinct phi nodes pointing
	// to the previous level so edge deduplication cannot collapse it.
	leftCur := ssa.Value(frame)
	rightCur := ssa.Value(frame)
	for i := 0; i < 15; i++ {
		nextLeft := b.EmitPhi("phiL", ssa.Values{leftCur, rightCur})
		nextRight := b.EmitPhi("phiR", ssa.Values{rightCur, leftCur})
		leftCur = nextLeft
		rightCur = nextRight
	}
	cur := b.EmitPhi("phiTop", ssa.Values{leftCur, rightCur})

	// 2. Also test a 14-level cyclic diamond DAG where a root loop phi feeds back
	// into itself through a diamond of phis + adds.
	loopPhi := b.EmitPhi("loop", ssa.Values{frame})
	cLeft := ssa.Value(loopPhi)
	cRight := ssa.Value(loopPhi)
	for i := 0; i < 14; i++ {
		nL := b.EmitPhi("cL", ssa.Values{cLeft, cRight})
		nR := b.EmitPhi("cR", ssa.Values{cRight, cLeft})
		cLeft = nL
		cRight = nR
	}
	cyclic := b.EmitBinOp(ssa.OpAdd, cLeft, zero)
	loopPhi.Edge = append(loopPhi.Edge, cyclic.GetId())
	b.EmitReturn([]ssa.Value{cur})
	fn.Finish()

	emitter := &ssaEmitter{
		p:          &platform{bits: 64, pointerSize: 8},
		fn:         fn,
		paramNames: map[int64]string{frame.GetId(): "frame"},
		valueNames: make(map[int64]string),
		valueTypes: make(map[int64]*CType),
	}

	start := time.Now()
	info := emitter.analyzeRaw(cur, 0)
	cyclicInfo := emitter.analyzeRaw(loopPhi, 0)
	elapsed := time.Since(start)

	if elapsed > 200*time.Millisecond {
		t.Fatalf("analyzeRaw took %v on diamond phi DAG (expected O(N) < 200ms)", elapsed)
	}
	if info.failed || info.base != "frame" {
		t.Fatalf("acyclic diamond phi DAG resolved to %+v, want base=frame", info)
	}
	if cyclicInfo.failed || cyclicInfo.raw == "" {
		t.Fatalf("cyclic diamond phi DAG resolved to %+v, want non-failed fallback", cyclicInfo)
	}
}

func TestEvalConstIntDeepXorChainLinearTime(t *testing.T) {
	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName("const-xor-perf"))
	if err != nil {
		t.Fatal(err)
	}
	prog := ssa.NewProgram(cfg, ssa.ProgramCacheMemory, ssa.Application, &filesys.LocalFs{}, "", 0)
	defer prog.Cache.CloseWithoutSave()

	fn := prog.NewFunction("xor_chain")
	b := fn.GetOrCreateBuilder()
	seed := ssa.NewParam("seed", false, b)
	shiftAmt := b.EmitConstInst(int64(3))
	cur := ssa.Value(seed)
	for i := 0; i < 40; i++ {
		sh := b.EmitBinOp(ssa.OpShl, cur, shiftAmt)
		cur = b.EmitBinOp(ssa.OpXor, cur, sh)
	}
	b.EmitReturn([]ssa.Value{cur})
	fn.Finish()

	emitter := &ssaEmitter{
		p:          &platform{bits: 32, pointerSize: 4},
		fn:         fn,
		paramNames: map[int64]string{seed.GetId(): "seed"},
		valueNames: make(map[int64]string),
		valueTypes: make(map[int64]*CType),
	}
	start := time.Now()
	_, ok := emitter.evalConstInt(cur, 0)
	elapsed := time.Since(start)
	if ok {
		t.Fatalf("expected non-constant xor chain to return ok=false")
	}
	if elapsed > 50*time.Millisecond {
		t.Fatalf("evalConstInt took %v on 40-level xor chain (expected < 50ms)", elapsed)
	}
}
