package ssa2source

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// TestAuditStructurerElseIfChainLinear guards ALG-06 and REC-06:
// A 2,000-branch if / else if chain must render iteratively with flat
// indentation in milliseconds rather than O(D^3) string dedent or stack overflow.
func TestAuditStructurerElseIfChainLinear(t *testing.T) {
	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName("audit-elseif-chain"))
	if err != nil {
		t.Fatal(err)
	}
	prog := ssa.NewProgram(cfg, ssa.ProgramCacheMemory, ssa.Application, nil, "", 0)
	fn := prog.NewFunction("big_elseif")
	builder := fn.GetOrCreateBuilder()

	const branches = 2000
	cur := builder.CurrentBlock
	x := builder.EmitConstInst(int64(99999))
	for i := 0; i < branches; i++ {
		thenB := fn.NewBasicBlock("hit")
		thenB.SetScope(ssa.NewScope(fn, prog.GetProgramName()))
		elseB := fn.NewBasicBlock("next")
		elseB.SetScope(ssa.NewScope(fn, prog.GetProgramName()))

		builder.CurrentBlock = cur
		k := builder.EmitConstInst(int64(i))
		cond := builder.EmitBinOp(ssa.OpEq, x, k)
		ifInst := builder.EmitIf()
		ifInst.Cond = cond.GetId()
		ifInst.True = thenB.GetId()
		ifInst.False = elseB.GetId()
		cur.AddSucc(thenB)
		cur.AddSucc(elseB)
		cur.SetConditionInstID(ifInst.GetId())
		builder.EmitReturn(nil)

		builder.CurrentBlock = thenB
		retVal := builder.EmitConstInst(int64(i + 1))
		builder.EmitReturn([]ssa.Value{retVal})

		cur = elseB
	}
	builder.CurrentBlock = cur
	zero := builder.EmitConstInst(int64(0))
	builder.EmitReturn([]ssa.Value{zero})
	fn.Finish()

	start := time.Now()
	src, err := RenderText(context.Background(), prog)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("RenderText failed: %v", err)
	}
	if elapsed > 1*time.Second {
		t.Fatalf("2,000-branch else-if chain took %v (want < 1s)", elapsed)
	}
	// Verify flat indentation (no nested indentation cascade proportional to D).
	if strings.Contains(src, strings.Repeat(" ", 40)) {
		t.Fatalf("excessive indentation cascade detected in 2,000-branch chain")
	}
	if strings.Count(src, "if (") < branches {
		t.Fatalf("expected %d branches rendered, got %d", branches, strings.Count(src, "if ("))
	}
}

// TestAuditStructurerLoopPhiSwapCycleParallelCopy guards SEM-04:
// A loop with mutually swapping phis (a, b = b, a) must emit a parallel-copy
// temporary rather than clobbering a before reading it for b.
func TestAuditStructurerLoopPhiSwapCycleParallelCopy(t *testing.T) {
	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName("audit-phi-swap"))
	if err != nil {
		t.Fatal(err)
	}
	prog := ssa.NewProgram(cfg, ssa.ProgramCacheMemory, ssa.Application, nil, "", 0)
	fn := prog.NewFunction("swap_loop")
	builder := fn.GetOrCreateBuilder()

	entry := builder.CurrentBlock
	a0 := builder.EmitConstInst(int64(1))
	b0 := builder.EmitConstInst(int64(2))
	hdr := fn.NewBasicBlock("hdr")
	hdr.SetScope(ssa.NewScope(fn, prog.GetProgramName()))
	body := fn.NewBasicBlock("body")
	body.SetScope(ssa.NewScope(fn, prog.GetProgramName()))
	exit := fn.NewBasicBlock("exit")
	exit.SetScope(ssa.NewScope(fn, prog.GetProgramName()))

	builder.CurrentBlock = entry
	builder.EmitJump(hdr)
	builder.EmitReturn(nil)

	builder.CurrentBlock = hdr
	phiA := builder.EmitPhi("a", ssa.Values{a0})
	phiB := builder.EmitPhi("b", ssa.Values{b0})
	zero := builder.EmitConstInst(int64(0))
	cond := builder.EmitBinOp(ssa.OpNotEq, phiA, zero)
	ifInst := builder.EmitIf()
	ifInst.Cond = cond.GetId()
	ifInst.True = body.GetId()
	ifInst.False = exit.GetId()
	cond.AddUser(ifInst)
	hdr.AddSucc(body)
	hdr.AddSucc(exit)
	hdr.SetConditionInstID(ifInst.GetId())
	builder.EmitReturn(nil)

	builder.CurrentBlock = body
	// Swap cycle: phiA <- phiB, phiB <- phiA on back-edge body -> hdr.
	phiA.Edge = append(phiA.Edge, phiB.GetId())
	phiB.AddUser(phiA)
	phiB.Edge = append(phiB.Edge, phiA.GetId())
	phiA.AddUser(phiB)
	builder.EmitJump(hdr)
	builder.EmitReturn(nil)

	builder.CurrentBlock = exit
	sum := builder.EmitBinOp(ssa.OpAdd, phiA, phiB)
	builder.EmitReturn([]ssa.Value{sum})
	fn.Finish()

	src, err := RenderText(context.Background(), prog)
	if err != nil {
		t.Fatalf("RenderText: %v", err)
	}
	if !strings.Contains(src, "_phi_tmp_") {
		t.Fatalf("swap cycle missing parallel-copy temporary (_phi_tmp_):\n%s", src)
	}
}

// TestAuditStructurerIrreducibleLoopEmitsGoto guards SEM-04:
// An irreducible two-entry cycle must emit explicit label + goto rather than
// silently dropping the back-edge and turning the loop into straight-line code.
func TestAuditStructurerIrreducibleLoopEmitsGoto(t *testing.T) {
	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName("audit-irreducible"))
	if err != nil {
		t.Fatal(err)
	}
	prog := ssa.NewProgram(cfg, ssa.ProgramCacheMemory, ssa.Application, nil, "", 0)
	fn := prog.NewFunction("irred")
	builder := fn.GetOrCreateBuilder()

	entry := builder.CurrentBlock
	x := builder.EmitConstInst(int64(7))
	bA := fn.NewBasicBlock("a")
	bA.SetScope(ssa.NewScope(fn, prog.GetProgramName()))
	bB := fn.NewBasicBlock("b")
	bB.SetScope(ssa.NewScope(fn, prog.GetProgramName()))
	exit := fn.NewBasicBlock("exit")
	exit.SetScope(ssa.NewScope(fn, prog.GetProgramName()))

	zero := builder.EmitConstInst(int64(0))
	c1 := builder.EmitBinOp(ssa.OpEq, x, zero)
	if0 := builder.EmitIf()
	if0.Cond = c1.GetId()
	if0.True = bA.GetId()
	if0.False = bB.GetId()
	entry.AddSucc(bA)
	entry.AddSucc(bB)
	entry.SetConditionInstID(if0.GetId())
	builder.EmitReturn(nil)

	builder.CurrentBlock = bA
	c2 := builder.EmitBinOp(ssa.OpNotEq, x, zero)
	if1 := builder.EmitIf()
	if1.Cond = c2.GetId()
	if1.True = bB.GetId()
	if1.False = exit.GetId()
	bA.AddSucc(bB)
	bA.AddSucc(exit)
	bA.SetConditionInstID(if1.GetId())
	builder.EmitReturn(nil)

	builder.CurrentBlock = bB
	c3 := builder.EmitBinOp(ssa.OpNotEq, x, zero)
	if2 := builder.EmitIf()
	if2.Cond = c3.GetId()
	if2.True = bA.GetId()
	if2.False = exit.GetId()
	bB.AddSucc(bA)
	bB.AddSucc(exit)
	bB.SetConditionInstID(if2.GetId())
	builder.EmitReturn(nil)

	builder.CurrentBlock = exit
	builder.EmitReturn([]ssa.Value{zero})
	fn.Finish()

	src, err := RenderText(context.Background(), prog)
	if err != nil {
		t.Fatalf("RenderText: %v", err)
	}
	if !strings.Contains(src, "goto L_b") {
		t.Fatalf("irreducible cycle dropped back-edge (no 'goto L_b'):\n%s", src)
	}
}
