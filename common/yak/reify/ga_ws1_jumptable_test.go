package reify

import (
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestJumpTableProbeUnwrapsMulStrideIndex(t *testing.T) {
	t64 := core.ValueType{Kind: core.TypeInteger, Bits: 64}
	t32 := core.ValueType{Kind: core.TypeInteger, Bits: 32}
	p64 := core.ValueType{Kind: core.TypePointer, Bits: 64}
	u64 := func(v uint64) []byte {
		var b [8]byte
		binary.LittleEndian.PutUint64(b[:], v)
		return b[:]
	}
	// Simulates PIC switch jump:
	//   v1 = read_register %rax (index)
	//   v2 = constant 4
	//   v3 = mul v1, v2          (scaled byte offset = index * 4)
	//   v4 = constant 0x3000     (table base)
	//   v5 = add v4, v3
	//   v6 = load v5             (32-bit relative offset)
	//   v7 = add v4, v6
	//   jump v7
	fn := core.Function{
		ID:      1,
		Name:    "switch_fn",
		Address: 0x1000,
		Blocks: []core.Block{
			{
				ID:      1,
				Address: 0x1000,
				Instructions: []core.Instruction{
					{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rax", Type: t64}}, Results: []core.Value{{ID: 1, Type: t64}}, Address: 0x1000},
					{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: u64(4), Type: t64}}, Results: []core.Value{{ID: 2, Type: t64}}, Address: 0x1004},
					{Kind: core.OpMul, Operands: []core.Operand{{Kind: core.OperandValue, Value: 1, Type: t64}, {Kind: core.OperandValue, Value: 2, Type: t64}}, Results: []core.Value{{ID: 3, Type: t64}}, Address: 0x1008},
					{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: u64(0x3000), Type: p64}}, Results: []core.Value{{ID: 4, Type: p64}}, Address: 0x100c},
					{Kind: core.OpAdd, Operands: []core.Operand{{Kind: core.OperandValue, Value: 4, Type: p64}, {Kind: core.OperandValue, Value: 3, Type: t64}}, Results: []core.Value{{ID: 5, Type: p64}}, Address: 0x1010},
					{Kind: core.OpLoad, Operands: []core.Operand{{Kind: core.OperandValue, Value: 5, Type: p64}}, Results: []core.Value{{ID: 6, Type: t32}}, Effects: core.EffectReadMemory, Address: 0x1014},
					{Kind: core.OpAdd, Operands: []core.Operand{{Kind: core.OperandValue, Value: 4, Type: p64}, {Kind: core.OperandValue, Value: 6, Type: t32}}, Results: []core.Value{{ID: 7, Type: p64}}, Address: 0x1018},
					{Kind: core.OpJump, Operands: []core.Operand{{Kind: core.OperandValue, Value: 7, Type: p64}}, Address: 0x101c},
				},
			},
		},
	}
	idx := indexLowIRWithArtifact(nil, core.RegisterModel{Naming: core.RegisterNamingX86, Width: 64}, fn)
	var probe jumpTableProbe
	if !idx.trace(7, 7, &probe, 0) {
		t.Fatal("expected trace to succeed")
	}
	if probe.indexValue != 1 {
		t.Fatalf("probe.indexValue = %d, want 1 (unscaled index before OpMul by 4)", probe.indexValue)
	}
	if probe.stride != 4 {
		t.Fatalf("probe.stride = %d, want 4", probe.stride)
	}
}
