package ssa2source

import (
	"context"
	"testing"
	"time"

	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// TestStructureIrreducibleAndCyclicCFGNoHang ensures dominator computation and
// CFG structuring terminate cleanly on irreducible multi-entry loops.
func TestStructureIrreducibleAndCyclicCFGNoHang(t *testing.T) {
	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName("irreducible"))
	if err != nil {
		t.Fatal(err)
	}
	prog := ssa.NewProgram(cfg, ssa.ProgramCacheMemory, ssa.Application, &filesys.LocalFs{}, "", 0)
	defer prog.Cache.CloseWithoutSave()

	fn := prog.NewFunction("irred")
	b := fn.GetOrCreateBuilder()
	entry := b.CurrentBlock
	loopA := fn.NewBasicBlock("loopA")
	loopB := fn.NewBasicBlock("loopB")
	exit := fn.NewBasicBlock("exit")
	for _, blk := range []*ssa.BasicBlock{loopA, loopB, exit} {
		blk.SetScope(ssa.NewScope(fn, prog.GetProgramName()))
	}

	b.CurrentBlock = entry
	zero := b.EmitConstInst(int64(0))
	one := b.EmitConstInst(int64(1))
	cond0 := b.EmitBinOp(ssa.OpEq, zero, one)
	if0 := b.EmitIf()
	if0.Cond = cond0.GetId()
	if0.True = loopA.GetId()
	if0.False = loopB.GetId()
	entry.AddSucc(loopA)
	entry.AddSucc(loopB)
	entry.SetConditionInstID(if0.GetId())

	b.CurrentBlock = loopA
	condA := b.EmitBinOp(ssa.OpEq, zero, one)
	ifA := b.EmitIf()
	ifA.Cond = condA.GetId()
	ifA.True = loopB.GetId()
	ifA.False = exit.GetId()
	loopA.AddSucc(loopB)
	loopA.AddSucc(exit)
	loopA.SetConditionInstID(ifA.GetId())

	b.CurrentBlock = loopB
	condB := b.EmitBinOp(ssa.OpEq, zero, one)
	ifB := b.EmitIf()
	ifB.Cond = condB.GetId()
	ifB.True = loopA.GetId()
	ifB.False = exit.GetId()
	loopB.AddSucc(loopA)
	loopB.AddSucc(exit)
	loopB.SetConditionInstID(ifB.GetId())

	b.CurrentBlock = exit
	b.EmitReturn([]ssa.Value{zero})
	fn.Finish()

	start := time.Now()
	if _, err := RenderText(context.Background(), prog); err != nil {
		t.Fatalf("RenderText failed: %v", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("RenderText took %v on irreducible CFG", elapsed)
	}
}
