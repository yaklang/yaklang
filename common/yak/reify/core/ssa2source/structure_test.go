package ssa2source

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssairtext"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestStructurerLargeDiamondCFGPerformance(t *testing.T) {
	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName("large-diamond"))
	if err != nil {
		t.Fatal(err)
	}
	prog := ssa.NewProgram(cfg, ssa.ProgramCacheMemory, ssa.Application, nil, "", 0)
	fn := prog.NewFunction("big_diamond")
	builder := fn.GetOrCreateBuilder()

	const stages = 500
	cur := builder.CurrentBlock
	zero := builder.EmitConstInst(int64(0))
	one := builder.EmitConstInst(int64(1))
	for i := 0; i < stages; i++ {
		thenB := fn.NewBasicBlock("t")
		thenB.SetScope(ssa.NewScope(fn, prog.GetProgramName()))
		elseB := fn.NewBasicBlock("f")
		elseB.SetScope(ssa.NewScope(fn, prog.GetProgramName()))
		joinB := fn.NewBasicBlock("j")
		joinB.SetScope(ssa.NewScope(fn, prog.GetProgramName()))
		builder.CurrentBlock = cur
		cond := builder.EmitBinOp(ssa.OpEq, zero, one)
		ifInst := builder.EmitIf()
		ifInst.Cond = cond.GetId()
		ifInst.True = thenB.GetId()
		ifInst.False = elseB.GetId()
		cur.AddSucc(thenB)
		cur.AddSucc(elseB)
		cur.SetConditionInstID(ifInst.GetId())
		builder.EmitReturn(nil)

		builder.CurrentBlock = thenB
		builder.EmitJump(joinB)
		builder.EmitReturn(nil)

		builder.CurrentBlock = elseB
		builder.EmitJump(joinB)
		builder.EmitReturn(nil)

		cur = joinB
	}
	builder.CurrentBlock = cur
	builder.EmitReturn([]ssa.Value{zero})
	fn.Finish()

	start := time.Now()
	src, err := RenderText(context.Background(), prog)
	if err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("Render took %v on %d-block CFG", elapsed, len(fn.Blocks))
	}
	if !strings.Contains(src, "big_diamond") || !strings.Contains(src, "return 0x0;") {
		t.Fatalf("unexpected source output:\n%s", src[:min(len(src), 300)])
	}
}

func TestSingleBlockSelfLoopNoBodyDuplication(t *testing.T) {
	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName("self-loop"))
	if err != nil {
		t.Fatal(err)
	}
	program := ssa.NewProgram(cfg, ssa.ProgramCacheMemory, ssa.Application, nil, "", 0)
	fn := program.NewFunction("self_loop")
	b := fn.GetOrCreateBuilder()
	entry := b.CurrentBlock
	loop := fn.NewBasicBlock("loop")
	exit := fn.NewBasicBlock("exit")
	loop.SetScope(ssa.NewScope(fn, program.GetProgramName()))
	exit.SetScope(ssa.NewScope(fn, program.GetProgramName()))

	b.CurrentBlock = entry
	zero := b.EmitConstInst(0)
	one := b.EmitConstInst(1)
	limit := b.EmitConstInst(10)
	b.EmitJump(loop)

	b.CurrentBlock = loop
	phi := ssa.NewPhi(loop, "i")
	phi.SetType(ssa.NewBasicType(ssa.NumberTypeKind, "i64"))
	loop.Phis = append(loop.Phis, phi.GetId())
	program.SetVirtualRegister(phi)
	next := b.EmitBinOp(ssa.OpAdd, phi, one)
	cond := b.EmitBinOp(ssa.OpLt, next, limit)
	phi.Edge = []int64{zero.GetId(), next.GetId()}
	zero.AddUser(phi)
	next.AddUser(phi)
	ifInst := b.EmitIf()
	ifInst.Cond = cond.GetId()
	cond.AddUser(ifInst)
	ifInst.True = loop.GetId()
	ifInst.False = exit.GetId()
	loop.AddSucc(loop)
	loop.AddSucc(exit)

	b.CurrentBlock = exit
	b.EmitReturn([]ssa.Value{next})
	fn.Finish()

	src, err := RenderText(context.Background(), program)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(src, "while (true) {") || !strings.Contains(src, "break;") {
		t.Fatalf("expected structured while loop with break:\n%s", src)
	}
	if count := strings.Count(src, "+ 0x1;"); count != 1 {
		t.Fatalf("loop body duplicated (count=%d):\n%s", count, src)
	}
}

func TestInlineFrameBaseAliasesWordBoundary(t *testing.T) {
	lines := []string{
		"void fn(uint64_t arg0) {",
		"    v1 = entry_rsp - 0x10;",
		"    v10 = v1 + 0x8;",
		"    v11 = v10 + arg0;",
		"    return;",
		"}",
	}
	got := strings.Join(inlineFrameBaseAliases(lines), "\n")
	if strings.Contains(got, "entry_rsp0") || strings.Contains(got, "entry_rsp1") {
		t.Fatalf("inlineFrameBaseAliases corrupted v10/v11:\n%s", got)
	}
	if !strings.Contains(got, "v10 = entry_rsp + 0x8;") {
		t.Fatalf("expected v1 replaced inside v10:\n%s", got)
	}
}

func TestCleanSourceInsertsForwardDeclInsideFunctionBody(t *testing.T) {
	src := "uint64_t fn(uint64_t arg0) {\n    if (v9 != 0x0) {\n        return v9;\n    }\n    v9 = arg0 + 0x2;\n    return v9;\n}"
	program, err := ssairtext.Parse("fn <i64> (1) a0\ntype: (i64) -> i64\nentry_0: (<nil condition>)\n\tret <i64> a0")
	if err != nil {
		t.Fatal(err)
	}
	fn := program.Funcs.Values()[0]
	cleaned, err := cleanSource(fn, src)
	if err != nil {
		t.Fatalf("cleanSource failed: %v", err)
	}
	openIdx := strings.Index(cleaned, ") {")
	declIdx := strings.Index(cleaned, "forward declaration")
	if openIdx < 0 || declIdx < openIdx {
		t.Fatalf("forward declaration placed before function header:\n%s", cleaned)
	}
}

func TestStructurerGuardFlatteningElseIfChainAndPointerInlining(t *testing.T) {
	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName("semantic-purify"))
	if err != nil {
		t.Fatal(err)
	}
	program := ssa.NewProgram(cfg, ssa.ProgramCacheMemory, ssa.Application, nil, "", 0)
	panicFn := program.NewFunction("runtime.panicIndex")
	panicFn.SetExtern(true)
	panicFn.Type = &ssa.FunctionType{ReturnType: ssa.CreateNullType()}

	fn := program.NewFunction("check_args")
	b := fn.GetOrCreateBuilder()
	entry := b.CurrentBlock
	guard := fn.NewBasicBlock("guard")
	next := fn.NewBasicBlock("next")
	brA := fn.NewBasicBlock("br_a")
	brB := fn.NewBasicBlock("br_b")
	brC := fn.NewBasicBlock("br_c")
	for _, blk := range []*ssa.BasicBlock{guard, next, brA, brB, brC} {
		blk.SetScope(ssa.NewScope(fn, program.GetProgramName()))
	}

	ptr := ssa.NewParam("arg0", false, b)
	ptr.SetType(ssa.NewBasicType(ssa.NumberTypeKind, "ptr64"))
	count := ssa.NewParam("arg1", false, b)
	count.SetType(ssa.NewBasicType(ssa.NumberTypeKind, "i64"))
	fn.Params = append(fn.Params, ptr.GetId(), count.GetId())

	b.CurrentBlock = entry
	zero := b.EmitConstInst(int64(0))
	one := b.EmitConstInst(int64(1))
	two := b.EmitConstInst(int64(2))
	off16 := b.EmitConstInst(int64(16))
	c0 := b.EmitBinOp(ssa.OpLt, count, one)
	ifGuard := b.EmitIf()
	ifGuard.Cond = c0.GetId()
	c0.AddUser(ifGuard)
	ifGuard.True = guard.GetId()
	ifGuard.False = next.GetId()
	entry.AddSucc(guard)
	entry.AddSucc(next)

	b.CurrentBlock = guard
	b.EmitCall(b.NewCall(panicFn, []ssa.Value{zero}))
	b.EmitReturn(nil)

	b.CurrentBlock = next
	c1 := b.EmitBinOp(ssa.OpEq, count, one)
	ifNext := b.EmitIf()
	ifNext.Cond = c1.GetId()
	c1.AddUser(ifNext)
	ifNext.True = brA.GetId()
	ifNext.False = brB.GetId()
	next.AddSucc(brA)
	next.AddSucc(brB)

	b.CurrentBlock = brA
	addr := b.EmitBinOp(ssa.OpAdd, ptr, off16)
	addr.SetType(ssa.NewBasicType(ssa.NumberTypeKind, "ptr64"))
	loaded := b.EmitUndefined("")
	loaded.SetType(ssa.NewBasicType(ssa.NumberTypeKind, "i64"))
	ssa.RecordMemoryRead(loaded, addr, loaded.GetType(), false)
	b.EmitReturn([]ssa.Value{loaded})

	b.CurrentBlock = brB
	c2 := b.EmitBinOp(ssa.OpEq, count, two)
	ifB := b.EmitIf()
	ifB.Cond = c2.GetId()
	c2.AddUser(ifB)
	brBElse := fn.NewBasicBlock("br_b_else")
	brBElse.SetScope(ssa.NewScope(fn, program.GetProgramName()))
	ifB.True = brC.GetId()
	ifB.False = brBElse.GetId()
	brB.AddSucc(brC)
	brB.AddSucc(brBElse)

	b.CurrentBlock = brC
	three := b.EmitConstInst(int64(3))
	b.EmitReturn([]ssa.Value{two})

	b.CurrentBlock = brBElse
	b.EmitReturn([]ssa.Value{three})
	fn.Finish()

	src, err := RenderText(context.Background(), program)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(src, "} else {\n      if (") {
		t.Fatalf("expected flattened top-level guard without deep nesting:\n%s", src)
	}
	if !strings.Contains(src, "if (arg1 < 0x1)") || !strings.Contains(src, "if (arg1 == 0x1)") || !strings.Contains(src, "if (arg1 == 0x2)") {
		t.Fatalf("expected flattened guards and branch checks:\n%s", src)
	}
	if !strings.Contains(src, "*(uint64_t *)(arg0 + 0x10)") {
		t.Fatalf("expected single-use pointer offset inlined into load:\n%s", src)
	}
}
