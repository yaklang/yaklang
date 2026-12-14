package lowir2ssa

import (
	"context"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// TestFlagsIDSpaceCollisionAcrossMergedLowIR guards against writing LowIR
// core.ValueID keys into converter.flags (which is queried by YakSSA
// ssa.Value.GetId()). When mergeLowIR shifts a callee's LowIR ValueIDs, a
// previously converted block's LowIR flag result ID can equal an entry block's
// YakSSA flag marker ID and overwrite its condition predicate for later blocks.
func TestFlagsIDSpaceCollisionAcrossMergedLowIR(t *testing.T) {
	t64 := core.ValueType{Kind: core.TypeInteger, Bits: 64}
	t1 := core.ValueType{Kind: core.TypeInteger, Bits: 1}
	u64 := func(v uint64) []byte {
		return []byte{byte(v), byte(v >> 8), byte(v >> 16), byte(v >> 24), byte(v >> 32), byte(v >> 40), byte(v >> 48), byte(v >> 56)}
	}

	// b13 (converted BEFORE b11) defines flags.sub(..., 0x15) using shifted
	// LowIR ValueIDs 2..24 spanning the YakSSA marker ID assigned in entry b10.
	b3ValA := core.ValueID(100)
	b3ValC := core.ValueID(101)
	b3Insts := make([]core.Instruction, 0, 30)
	b3Insts = append(b3Insts,
		core.Instruction{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rsi", Type: t64}}, Results: []core.Value{{ID: b3ValA, Type: t64}}},
		core.Instruction{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: u64(0x15), Type: t64}}, Results: []core.Value{{ID: b3ValC, Type: t64}}},
	)
	var lastFlag core.ValueID
	for id := core.ValueID(2); id <= 24; id++ {
		b3Insts = append(b3Insts, core.Instruction{
			Kind: core.OpIntrinsic,
			Operands: []core.Operand{
				{Kind: core.OperandSymbol, Name: core.FlagsIntrinsicPrefix + "sub", Type: core.ValueType{Kind: core.TypeOpaque}},
				{Kind: core.OperandValue, Value: b3ValA, Type: t64},
				{Kind: core.OperandValue, Value: b3ValC, Type: t64},
				{Kind: core.OperandValue, Value: b3ValA, Type: t64},
			},
			Results: []core.Value{{ID: id, Type: t64}},
		})
		lastFlag = id
	}
	b3Insts = append(b3Insts,
		core.Instruction{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rflags", Type: t64}, {Kind: core.OperandValue, Value: lastFlag, Type: t64}}},
		core.Instruction{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: u64(2), Type: t64}}, Results: []core.Value{{ID: 201, Type: t64}}},
		core.Instruction{Kind: core.OpCall, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "side_b", Type: core.ValueType{Kind: core.TypeOpaque}}, {Kind: core.OperandValue, Value: 201, Type: t64}}},
		core.Instruction{Kind: core.OpReturn},
	)

	ir := &core.LowIR{
		Target:    core.Target{OS: core.OSLinux, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Frame:     core.FrameModel{StackPointer: "rsp", FramePointer: "rbp", StackGrowth: -1},
		Registers: core.RegisterModel{Naming: core.RegisterNamingX86, Width: 64, Arguments: []string{"rdi", "rsi"}, Return: "rax", Flags: "rflags"},
		Functions: []core.Function{
			{
				ID:      2,
				Name:    "merged_fn",
				Address: 0x2000,
				Blocks: []core.Block{
					{
						// b10 (Blocks[0]) compares rdi against 0x1f -> writes rflags,
						// while branching on arg1 (rsi == 0) to b13 first or b11 later.
						ID:      10,
						Address: 0x2000,
						Instructions: []core.Instruction{
							{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rdi", Type: t64}}, Results: []core.Value{{ID: 50, Type: t64}}},
							{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rsi", Type: t64}}, Results: []core.Value{{ID: 51, Type: t64}}},
							{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: u64(0), Type: t64}}, Results: []core.Value{{ID: 52, Type: t64}}},
							{Kind: core.OpEqual, Operands: []core.Operand{{Kind: core.OperandValue, Value: 51, Type: t64}, {Kind: core.OperandValue, Value: 52, Type: t64}}, Results: []core.Value{{ID: 53, Type: t1}}},
							{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: u64(0x1f), Type: t64}}, Results: []core.Value{{ID: 54, Type: t64}}},
							{
								Kind: core.OpIntrinsic,
								Operands: []core.Operand{
									{Kind: core.OperandSymbol, Name: core.FlagsIntrinsicPrefix + "sub", Type: core.ValueType{Kind: core.TypeOpaque}},
									{Kind: core.OperandValue, Value: 50, Type: t64},
									{Kind: core.OperandValue, Value: 54, Type: t64},
									{Kind: core.OperandValue, Value: 50, Type: t64},
								},
								Results: []core.Value{{ID: 55, Type: t64}},
							},
							{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rflags", Type: t64}, {Kind: core.OperandValue, Value: 55, Type: t64}}},
							{Kind: core.OpBranch, Operands: []core.Operand{{Kind: core.OperandValue, Value: 53, Type: t1}}, Targets: []core.BlockID{13, 11}},
						},
					},
					{
						// b13 (Blocks[1]): converted BEFORE b11.
						ID:           13,
						Address:      0x2010,
						Instructions: b3Insts,
					},
					{
						// b11 (Blocks[2]): reads rflags inherited from idom b10.
						ID:      11,
						Address: 0x2040,
						Instructions: []core.Instruction{
							{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rflags", Type: t64}}, Results: []core.Value{{ID: 56, Type: t64}}},
							{Kind: core.OpIntrinsic, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: core.ConditionIntrinsicPrefix + "a", Type: core.ValueType{Kind: core.TypeOpaque}}, {Kind: core.OperandValue, Value: 56, Type: t64}}, Results: []core.Value{{ID: 57, Type: t1}}},
							{Kind: core.OpBranch, Operands: []core.Operand{{Kind: core.OperandValue, Value: 57, Type: t1}}, Targets: []core.BlockID{12, 14}},
						},
					},
					{
						ID:      12,
						Address: 0x2050,
						Instructions: []core.Instruction{
							{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: u64(1), Type: t64}}, Results: []core.Value{{ID: 60, Type: t64}}},
							{Kind: core.OpCall, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "side_a", Type: core.ValueType{Kind: core.TypeOpaque}}, {Kind: core.OperandValue, Value: 60, Type: t64}}},
							{Kind: core.OpReturn},
						},
					},
					{
						ID:      14,
						Address: 0x2060,
						Instructions: []core.Instruction{
							{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: u64(3), Type: t64}}, Results: []core.Value{{ID: 61, Type: t64}}},
							{Kind: core.OpCall, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "side_c", Type: core.ValueType{Kind: core.TypeOpaque}}, {Kind: core.OperandValue, Value: 61, Type: t64}}},
							{Kind: core.OpReturn},
						},
					},
				},
			},
		},
	}

	res, err := Convert(context.Background(), ir)
	if err != nil {
		t.Fatalf("Convert: %v", err)
	}
	var mergedFn *ssa.Function
	var b11 *ssa.BasicBlock
	res.Program.Funcs.ForEach(func(_ string, fn *ssa.Function) bool {
		if fn.GetName() == "merged_fn" {
			mergedFn = fn
			if len(fn.Blocks) > 2 {
				b11, _ = fn.GetBasicBlockByID(fn.Blocks[2])
			}
		}
		return true
	})
	if mergedFn == nil || b11 == nil {
		t.Fatalf("missing converted merged_fn or b11:\n%s", Text(res.Program))
	}
	saw0x1f := false
	for _, iid := range b11.Insts {
		val, ok := mergedFn.GetValueById(iid)
		if !ok {
			continue
		}
		if bo, ok := ssa.ToBinOp(val); ok {
			if rv, ok := mergedFn.GetValueById(bo.Y); ok {
				if rc, ok := ssa.ToConstInst(rv); ok {
					if cv, ok := constInteger(rc); ok {
						if cv == 0x1f {
							saw0x1f = true
						}
						if cv == 0x15 {
							t.Fatalf("b11 condition was corrupted by b13 LowIR flag ID collision (saw 0x15 instead of 0x1f): %v", bo)
						}
					}
				}
			}
		}
	}
	if !saw0x1f {
		t.Fatalf("expected b11 branch comparison against 0x1f, saw text:\n%s", Text(res.Program))
	}
}
