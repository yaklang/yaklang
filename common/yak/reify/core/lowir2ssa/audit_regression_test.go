package lowir2ssa

import (
	"context"
	"encoding/binary"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa/pass"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssa2source"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func int64Lit(v uint64) []byte {
	var b [8]byte
	binary.LittleEndian.PutUint64(b[:], v)
	return b[:]
}

// TestAuditValueKeyDiamondNoBlowup guards ALG-02:
// A 30-layer diamond OpAdd DAG feeding 100 memory loads must lift in linear time
// and bounded memory rather than O(2^30) exponential string expansion.
func TestAuditValueKeyDiamondNoBlowup(t *testing.T) {
	ir := &core.LowIR{
		Target:    core.Target{OS: "linux", Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Frame:     core.FrameModel{StackPointer: "rsp", FramePointer: "rbp"},
		Registers: core.RegisterModel{Arguments: []string{"rdi"}, Return: "rax"},
	}
	var insts []core.Instruction
	nextID := core.ValueID(1)
	newVal := func(kind core.TypeKind, bits uint16) core.Value {
		v := core.Value{ID: nextID, Type: core.ValueType{Kind: kind, Bits: bits}}
		nextID++
		return v
	}
	base := newVal(core.TypeInteger, 64)
	insts = append(insts, core.Instruction{
		Kind:     core.OpReadRegister,
		Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rdi", Type: base.Type}},
		Results:  []core.Value{base},
		Effects:  core.EffectReadRegister,
		Address:  0x1000,
	})
	cur := base
	for i := 0; i < 30; i++ {
		next := newVal(core.TypeInteger, 64)
		insts = append(insts, core.Instruction{
			Kind: core.OpAdd,
			Operands: []core.Operand{
				{Kind: core.OperandValue, Value: cur.ID, Type: cur.Type},
				{Kind: core.OperandValue, Value: cur.ID, Type: cur.Type},
			},
			Results: []core.Value{next},
			Address: 0x1004 + uint64(i*4),
		})
		cur = next
	}
	var lastLoad core.Value
	for i := 0; i < 100; i++ {
		ld := newVal(core.TypeInteger, 64)
		insts = append(insts, core.Instruction{
			Kind:     core.OpLoad,
			Operands: []core.Operand{{Kind: core.OperandValue, Value: cur.ID, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}}},
			Results:  []core.Value{ld},
			Effects:  core.EffectReadMemory,
			Address:  0x2000 + uint64(i*4),
		})
		lastLoad = ld
	}
	insts = append(insts,
		core.Instruction{
			Kind: core.OpWriteRegister,
			Operands: []core.Operand{
				{Kind: core.OperandRegister, Name: "rax", Type: lastLoad.Type},
				{Kind: core.OperandValue, Value: lastLoad.ID, Type: lastLoad.Type},
			},
			Effects: core.EffectWriteRegister,
			Address: 0x3000,
		},
		core.Instruction{Kind: core.OpReturn, Address: 0x3004},
	)
	ir.Functions = []core.Function{{
		ID: 1, Name: "diamond_valuekey", Address: 0x1000,
		Blocks: []core.Block{{ID: 1, Address: 0x1000, Instructions: insts}},
	}}

	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	start := time.Now()
	res, err := Convert(context.Background(), ir)
	elapsed := time.Since(start)
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatalf("Convert failed: %v", err)
	}
	if res == nil || res.Program == nil {
		t.Fatal("nil program")
	}
	if elapsed > 500*time.Millisecond {
		t.Fatalf("30-layer diamond valueKey took %v (want < 500ms)", elapsed)
	}
	if delta := after.TotalAlloc - before.TotalAlloc; delta > 32<<20 {
		t.Fatalf("30-layer diamond valueKey allocated %d bytes (want < 32 MiB)", delta)
	}
}

// TestAuditSparseValueIDPassNoOOM guards MEM-07:
// A function containing a huge sparse ValueID (1,000,000,000) must not allocate
// a 4 GiB slice in DCE / RuntimeCFG / RemoveStackCanary.
func TestAuditSparseValueIDPassNoOOM(t *testing.T) {
	hugeID := core.ValueID(1_000_000_000)
	t64 := core.ValueType{Kind: core.TypeInteger, Bits: 64}
	facts := core.ArchFacts{
		Frame:     core.FrameModel{StackPointer: "rsp", FramePointer: "rbp"},
		Registers: core.RegisterModel{Arguments: []string{"rdi"}, Return: "rax"},
	}
	fn := &core.Function{
		ID: 1, Name: "sparse_id", Address: 0x1000,
		Blocks: []core.Block{{
			ID: 1, Address: 0x1000,
			Instructions: []core.Instruction{
				{
					Kind:     core.OpConstant,
					Operands: []core.Operand{{Kind: core.OperandConstant, Type: t64, Literal: int64Lit(7)}},
					Results:  []core.Value{{ID: hugeID, Type: t64}},
					Address:  0x1000,
				},
				{
					Kind: core.OpWriteRegister,
					Operands: []core.Operand{
						{Kind: core.OperandRegister, Name: "rax", Type: t64},
						{Kind: core.OperandValue, Value: hugeID, Type: t64},
					},
					Effects: core.EffectWriteRegister,
					Address: 0x1004,
				},
				{Kind: core.OpReturn, Address: 0x1008},
			},
		}},
	}

	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	if err := pass.ApplyContext(context.Background(), fn, facts, pass.DefaultNames()...); err != nil {
		t.Fatalf("pass.ApplyContext failed: %v", err)
	}
	runtime.ReadMemStats(&after)
	if delta := after.TotalAlloc - before.TotalAlloc; delta > 8<<20 {
		t.Fatalf("sparse ValueID pass allocated %d bytes (want < 8 MiB)", delta)
	}
}

// TestAuditOLLVMFlattenedCFGAndSplitSelect guards ALG-05:
// 1. A 1,500-block flattened dispatcher CFG converts quickly with bounded RSS.
// 2. 1,000 consecutive OpSelect instructions split linearly without quadratic copying.
func TestAuditOLLVMFlattenedCFGAndSplitSelect(t *testing.T) {
	t64 := core.ValueType{Kind: core.TypeInteger, Bits: 64}
	t1 := core.ValueType{Kind: core.TypeInteger, Bits: 1}
	const states = 1500
	blocks := make([]core.Block, 0, states+2)
	blocks = append(blocks, core.Block{
		ID: 1, Address: 0x1000,
		Instructions: []core.Instruction{
			{
				Kind:     core.OpReadRegister,
				Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rdi", Type: t64}},
				Results:  []core.Value{{ID: 1, Type: t64}},
				Effects:  core.EffectReadRegister,
				Address:  0x1000,
			},
			{
				Kind:     core.OpConstant,
				Operands: []core.Operand{{Kind: core.OperandConstant, Type: t64, Literal: int64Lit(0)}},
				Results:  []core.Value{{ID: 2, Type: t64}},
				Address:  0x1004,
			},
			{
				Kind:     core.OpEqual,
				Operands: []core.Operand{{Kind: core.OperandValue, Value: 1, Type: t64}, {Kind: core.OperandValue, Value: 2, Type: t64}},
				Results:  []core.Value{{ID: 3, Type: t1}},
				Address:  0x1008,
			},
			{
				Kind:     core.OpBranch,
				Operands: []core.Operand{{Kind: core.OperandValue, Value: 3, Type: t1}},
				Targets:  []core.BlockID{core.BlockID(states + 2), 2},
				Address:  0x100c,
			},
		},
	})
	nextVal := core.ValueID(10)
	for i := 0; i < states; i++ {
		bid := core.BlockID(i + 2)
		nextTarget := core.BlockID(1)
		if i+1 < states {
			nextTarget = bid + 1
		}
		v := nextVal
		nextVal++
		blocks = append(blocks, core.Block{
			ID: bid, Address: 0x2000 + uint64(i*8),
			Instructions: []core.Instruction{
				{
					Kind:     core.OpConstant,
					Operands: []core.Operand{{Kind: core.OperandConstant, Type: t64, Literal: int64Lit(uint64(i))}},
					Results:  []core.Value{{ID: v, Type: t64}},
					Address:  0x2000 + uint64(i*8),
				},
				{
					Kind: core.OpWriteRegister,
					Operands: []core.Operand{
						{Kind: core.OperandRegister, Name: "rax", Type: t64},
						{Kind: core.OperandValue, Value: v, Type: t64},
					},
					Effects: core.EffectWriteRegister,
					Address: 0x2000 + uint64(i*8) + 2,
				},
				{Kind: core.OpJump, Targets: []core.BlockID{nextTarget}, Address: 0x2000 + uint64(i*8) + 4},
			},
		})
	}
	blocks = append(blocks, core.Block{
		ID: core.BlockID(states + 2), Address: 0x20000,
		Instructions: []core.Instruction{{Kind: core.OpReturn, Address: 0x20000}},
	})
	ir := &core.LowIR{
		Target:    core.Target{OS: "linux", Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Frame:     core.FrameModel{StackPointer: "rsp", FramePointer: "rbp"},
		Registers: core.RegisterModel{Arguments: []string{"rdi"}, Return: "rax"},
		Functions: []core.Function{{ID: 1, Name: "ollvm_flat", Address: 0x1000, Blocks: blocks}},
	}

	start := time.Now()
	if _, err := Convert(context.Background(), ir); err != nil {
		t.Fatalf("OLLVM Convert failed: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("OLLVM %d-block Convert took %v (want < 2s)", states, elapsed)
	}

	// Stress SplitSelect with 1,000 consecutive OpSelect instructions.
	var selInsts []core.Instruction
	selInsts = append(selInsts,
		core.Instruction{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rdi", Type: t64}}, Results: []core.Value{{ID: 1, Type: t64}}, Effects: core.EffectReadRegister, Address: 0x1000},
		core.Instruction{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Type: t1, Literal: []byte{1}}}, Results: []core.Value{{ID: 2, Type: t1}}, Address: 0x1004},
	)
	curID := core.ValueID(1)
	nextVal = 3
	for i := 0; i < 1000; i++ {
		outID := nextVal
		nextVal++
		selInsts = append(selInsts, core.Instruction{
			Kind: core.OpSelect,
			Operands: []core.Operand{
				{Kind: core.OperandValue, Value: 2, Type: t1},
				{Kind: core.OperandValue, Value: curID, Type: t64},
				{Kind: core.OperandValue, Value: 1, Type: t64},
			},
			Results: []core.Value{{ID: outID, Type: t64}},
			Address: 0x1008 + uint64(i*4),
		})
		curID = outID
	}
	selInsts = append(selInsts, core.Instruction{Kind: core.OpReturn, Address: 0x9000})
	selFn := &core.Function{ID: 1, Name: "many_cmov", Address: 0x1000, Blocks: []core.Block{{ID: 1, Address: 0x1000, Instructions: selInsts}}}
	start = time.Now()
	pass.SplitSelect(selFn)
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("SplitSelect on 1,000 selects took %v (want < 500ms)", elapsed)
	}
}

// TestAuditSEM01NarrowLoadDoesNotMutateArgType guards SEM-01:
// Storing 64-bit arg0 and loading a narrow byte from the slot does not mutate
// arg0's parameter type in-place to i8.
func TestAuditSEM01NarrowLoadDoesNotMutateArgType(t *testing.T) {
	text := strings.Join([]string{
		"target: linux/amd64 (64-bit, little-endian)",
		"frame: sp=rsp fp=rbp",
		"registers: args=rdi returns=rax",
		"function narrow_arg_load @ 0x1000",
		"block b1 @ 0x1000",
		"  0x1000  v1:i64 = read_register %rsp [read_register]",
		"  0x1004  v2:i64 = read_register %rdi [read_register]",
		"  0x1008  v3:i64 = constant 0x10",
		"  0x100c  v4:ptr64 = add v1, v3",
		"  0x1010  store v4, v2 [write_memory]",
		"  0x1014  v5:i8 = load v4 [read_memory]",
		"  0x1018  v6:i64 = zext v5",
		"  0x101c  write_register %rax, v6 [write_register]",
		"  0x1020  return",
	}, "\n")
	ir, err := lowirtext.Parse(text)
	if err != nil {
		t.Fatalf("parse lowir: %v", err)
	}
	res, err := Convert(context.Background(), ir)
	if err != nil {
		t.Fatalf("Convert: %v", err)
	}
	var fn *ssa.Function
	res.Program.Funcs.ForEach(func(_ string, candidate *ssa.Function) bool {
		if candidate != nil && candidate.GetName() == "narrow_arg_load" {
			fn = candidate
			return false
		}
		return true
	})
	if fn == nil || len(fn.Params) == 0 {
		t.Fatalf("missing function or parameter (fn=%v)", fn)
	}
	paramVal, ok := fn.GetInstructionById(fn.Params[0])
	if !ok || paramVal == nil {
		t.Fatalf("missing parameter instruction %d", fn.Params[0])
	}
	if p, ok := ssa.ToParameter(paramVal); ok && p != nil && p.GetType() != nil && p.GetType().String() == "i8" {
		t.Fatalf("arg0 parameter type was corrupted in-place to i8: %+v", p.GetType())
	}
}

// TestAuditSEM02SiblingRegisterNoLeak guards SEM-02:
// A register written in a sibling returning if-branch must NOT leak into the
// else-branch via variable.GetValue() fallback.
func TestAuditSEM02SiblingRegisterNoLeak(t *testing.T) {
	text := strings.Join([]string{
		"target: linux/amd64 (64-bit, little-endian)",
		"frame: sp=rsp fp=rbp",
		"registers: args=rdi returns=rax",
		"function sibling_no_leak @ 0x1000",
		"block b1 @ 0x1000",
		"  0x1000  v1:i64 = read_register %rdi [read_register]",
		"  0x1004  v2:i64 = constant 0x0",
		"  0x1008  v3:i1 = eq v1, v2",
		"  0x100c  branch v3 -> b2, b3",
		"block b2 @ 0x1010",
		"  0x1010  v4:i64 = constant 0xdeadbeef",
		"  0x1014  write_register %rbx, v4 [write_register]",
		"  0x1018  write_register %rax, v4 [write_register]",
		"  0x101c  return",
		"block b3 @ 0x1020",
		"  0x1020  v5:i64 = read_register %rbx [read_register]",
		"  0x1024  write_register %rax, v5 [write_register]",
		"  0x1028  return",
	}, "\n")
	ir, err := lowirtext.Parse(text)
	if err != nil {
		t.Fatalf("parse lowir: %v", err)
	}
	res, err := Convert(context.Background(), ir)
	if err != nil {
		t.Fatalf("Convert: %v", err)
	}
	src, err := ssa2source.RenderText(context.Background(), res.Program)
	if err != nil {
		t.Fatalf("RenderText: %v", err)
	}
	if strings.Count(strings.ToLower(src), "deadbeef") > 1 {
		t.Fatalf("sibling branch register leaked into else branch:\n%s", src)
	}
}

// TestAuditSEM03PassesPreserveSemantics guards SEM-03:
// 1. DuplicateReturnBlocks assigns fresh unique ValueIDs per duplicated block.
// 2. FoldReturnTails does not fold branches containing abort/trap calls.
// 3. RemoveStackCanary does not delete a normal cleanup epilogue calling free().
func TestAuditSEM03PassesPreserveSemantics(t *testing.T) {
	t64 := core.ValueType{Kind: core.TypeInteger, Bits: 64}
	t1 := core.ValueType{Kind: core.TypeInteger, Bits: 1}

	// 1. taildup unique ValueIDs
	dupFn := &core.Function{
		ID: 1, Name: "dup_ret", Address: 0x1000,
		Blocks: []core.Block{
			{ID: 1, Address: 0x1000, Instructions: []core.Instruction{
				{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Type: t1, Literal: []byte{1}}}, Results: []core.Value{{ID: 1, Type: t1}}, Address: 0x1000},
				{Kind: core.OpBranch, Operands: []core.Operand{{Kind: core.OperandValue, Value: 1, Type: t1}}, Targets: []core.BlockID{2, 3}, Address: 0x1004},
			}},
			{ID: 2, Address: 0x1010, Instructions: []core.Instruction{{Kind: core.OpJump, Targets: []core.BlockID{4}, Address: 0x1010}}},
			{ID: 3, Address: 0x1020, Instructions: []core.Instruction{{Kind: core.OpJump, Targets: []core.BlockID{4}, Address: 0x1020}}},
			{ID: 4, Address: 0x1030, Instructions: []core.Instruction{
				{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Type: t64, Literal: int64Lit(9)}}, Results: []core.Value{{ID: 2, Type: t64}}, Address: 0x1030},
				{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rax", Type: t64}, {Kind: core.OperandValue, Value: 2, Type: t64}}, Effects: core.EffectWriteRegister, Address: 0x1034},
				{Kind: core.OpReturn, Address: 0x1038},
			}},
		},
	}
	pass.DuplicateReturnBlocks(dupFn)
	seen := make(map[core.ValueID]bool)
	for _, blk := range dupFn.Blocks {
		for _, inst := range blk.Instructions {
			for _, res := range inst.Results {
				if seen[res.ID] {
					t.Fatalf("DuplicateReturnBlocks produced duplicate ValueID %d", res.ID)
				}
				seen[res.ID] = true
			}
		}
	}

	// 2. FoldReturnTails preserves abort() call block even when entered via
	// single-target OpJump under a real x86 return register configuration.
	abortFacts := core.ArchFacts{
		Frame: core.FrameModel{StackPointer: "rsp", FramePointer: "rbp"},
		Registers: core.RegisterModel{
			Naming: core.RegisterNamingX86,
			Return: "rax",
			Width:  64,
		},
	}
	abortFn := &core.Function{
		ID: 1, Name: "keep_abort", Address: 0x1000,
		Blocks: []core.Block{
			{ID: 1, Address: 0x1000, Instructions: []core.Instruction{
				{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Type: t64, Literal: int64Lit(7)}}, Results: []core.Value{{ID: 1, Type: t64}}, Address: 0x1000},
				{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rax", Type: t64}, {Kind: core.OperandValue, Value: 1, Type: t64}}, Effects: core.EffectWriteRegister, Address: 0x1004},
				{Kind: core.OpJump, Targets: []core.BlockID{2}, Address: 0x1008},
			}},
			{ID: 2, Address: 0x1010, Instructions: []core.Instruction{
				{Kind: core.OpCall, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "abort"}}, Effects: core.EffectCall | core.EffectMayTrap, Address: 0x1010},
				{Kind: core.OpReturn, Address: 0x1014},
			}},
		},
	}
	pass.FoldReturnTails(abortFn, abortFacts)
	pass.DropUnreachable(abortFn)
	if last := abortFn.Blocks[0].Instructions[len(abortFn.Blocks[0].Instructions)-1]; last.Kind != core.OpJump || len(last.Targets) != 1 || last.Targets[0] != 2 {
		t.Fatalf("FoldReturnTails folded jump into abort() tail: %+v", last)
	}
	foundAbort := false
	for _, blk := range abortFn.Blocks {
		if blk.ID != 2 {
			continue
		}
		for _, inst := range blk.Instructions {
			if inst.Kind == core.OpCall && len(inst.Operands) > 0 && inst.Operands[0].Name == "abort" {
				foundAbort = true
			}
		}
	}
	if !foundAbort {
		t.Fatal("FoldReturnTails + DropUnreachable made abort() unreachable!")
	}

	// 3. RemoveStackCanary preserves cleanup block calling free() when fail block calls __stack_chk_fail via trampoline.
	canaryFacts := core.ArchFacts{
		Frame:  core.FrameModel{StackPointer: "rsp", FramePointer: "rbp", Flags: "rflags"},
		Canary: core.CanaryModel{Kind: core.CanaryTLS, Register: "fs", Offset: 0x28},
	}
	ptr64 := core.ValueType{Kind: core.TypePointer, Bits: 64}
	canaryFn := &core.Function{
		ID: 1, Name: "canary_with_free", Address: 0x1000,
		Blocks: []core.Block{
			{ID: 1, Address: 0x1000, Instructions: []core.Instruction{
				{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rbp", Type: t64}}, Results: []core.Value{{ID: 1, Type: t64}}, Effects: core.EffectReadRegister, Address: 0x1000},
				{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Type: t64, Literal: int64Lit(8)}}, Results: []core.Value{{ID: 2, Type: t64}}, Address: 0x1004},
				{Kind: core.OpSub, Operands: []core.Operand{{Kind: core.OperandValue, Value: 1, Type: t64}, {Kind: core.OperandValue, Value: 2, Type: t64}}, Results: []core.Value{{ID: 3, Type: ptr64}}, Address: 0x1008},
				{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Type: t64, Literal: int64Lit(0x28)}}, Results: []core.Value{{ID: 10, Type: t64}}, Address: 0x100a},
				{Kind: core.OpIntrinsic, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: core.TLSBaseIntrinsic}, {Kind: core.OperandValue, Value: 10, Type: t64}}, Results: []core.Value{{ID: 11, Type: ptr64}}, Address: 0x100b},
				{Kind: core.OpLoad, Operands: []core.Operand{{Kind: core.OperandValue, Value: 11, Type: ptr64}}, Results: []core.Value{{ID: 4, Type: t64}}, Effects: core.EffectReadMemory, Address: 0x100c},
				{Kind: core.OpStore, Operands: []core.Operand{{Kind: core.OperandValue, Value: 3, Type: ptr64}, {Kind: core.OperandValue, Value: 4, Type: t64}}, Effects: core.EffectWriteMemory, Address: 0x1010},
				{Kind: core.OpLoad, Operands: []core.Operand{{Kind: core.OperandValue, Value: 3, Type: ptr64}}, Results: []core.Value{{ID: 5, Type: t64}}, Effects: core.EffectReadMemory, Address: 0x1014},
				{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Type: t64, Literal: int64Lit(0x28)}}, Results: []core.Value{{ID: 12, Type: t64}}, Address: 0x1016},
				{Kind: core.OpIntrinsic, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: core.TLSBaseIntrinsic}, {Kind: core.OperandValue, Value: 12, Type: t64}}, Results: []core.Value{{ID: 13, Type: ptr64}}, Address: 0x1017},
				{Kind: core.OpLoad, Operands: []core.Operand{{Kind: core.OperandValue, Value: 13, Type: ptr64}}, Results: []core.Value{{ID: 6, Type: t64}}, Effects: core.EffectReadMemory, Address: 0x1018},
				{Kind: core.OpSub, Operands: []core.Operand{{Kind: core.OperandValue, Value: 5, Type: t64}, {Kind: core.OperandValue, Value: 6, Type: t64}}, Results: []core.Value{{ID: 14, Type: t64}}, Address: 0x1019},
				{Kind: core.OpIntrinsic, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "flags.sub"}, {Kind: core.OperandValue, Value: 5, Type: t64}, {Kind: core.OperandValue, Value: 6, Type: t64}, {Kind: core.OperandValue, Value: 14, Type: t64}}, Results: []core.Value{{ID: 15, Type: t64}}, Effects: core.EffectWriteRegister, Address: 0x101a},
				{Kind: core.OpIntrinsic, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "cond.e"}, {Kind: core.OperandValue, Value: 15, Type: t64}}, Results: []core.Value{{ID: 7, Type: t1}}, Effects: core.EffectReadRegister, Address: 0x101c},
				{Kind: core.OpBranch, Operands: []core.Operand{{Kind: core.OperandValue, Value: 7, Type: t1}}, Targets: []core.BlockID{2, 3}, Address: 0x1020},
			}},
			{ID: 2, Address: 0x1030, Instructions: []core.Instruction{
				{Kind: core.OpCall, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "free"}}, Effects: core.EffectCall, Address: 0x1030},
				{Kind: core.OpReturn, Address: 0x1034},
			}},
			{ID: 3, Address: 0x1040, Instructions: []core.Instruction{
				{Kind: core.OpJump, Targets: []core.BlockID{4}, Address: 0x1040},
			}},
			{ID: 4, Address: 0x1050, Instructions: []core.Instruction{
				{Kind: core.OpCall, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "__stack_chk_fail"}}, Effects: core.EffectCall | core.EffectMayTrap, Address: 0x1050},
				{Kind: core.OpTrap, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "canary"}}, Effects: core.EffectMayTrap, Address: 0x1054},
			}},
		},
	}
	pass.RemoveStackCanary(canaryFn, canaryFacts)
	foundFree := false
	foundFail := false
	for _, blk := range canaryFn.Blocks {
		for _, inst := range blk.Instructions {
			if inst.Kind == core.OpCall && len(inst.Operands) > 0 {
				if inst.Operands[0].Name == "free" {
					foundFree = true
				}
				if inst.Operands[0].Name == "__stack_chk_fail" {
					foundFail = true
				}
			}
		}
	}
	if !foundFree {
		t.Fatal("RemoveStackCanary deleted the normal cleanup block calling free()!")
	}
	if foundFail {
		t.Fatal("RemoveStackCanary failed to eliminate trampoline to __stack_chk_fail!")
	}
}
