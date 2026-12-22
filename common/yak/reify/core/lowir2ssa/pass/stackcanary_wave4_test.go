package pass

import (
	"testing"
	"time"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
)

func TestWave4ConstAddressBitwiseAndShl(t *testing.T) {
	fn := &core.Function{
		Blocks: []core.Block{{
			ID:      1,
			Address: 0x1000,
			Instructions: []core.Instruction{
				{
					Kind:     core.OpConstant,
					Operands: []core.Operand{{Kind: core.OperandConstant, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}, Literal: []byte{0x12, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}}},
					Results:  []core.Value{{ID: 1, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}},
				},
				{
					Kind:     core.OpConstant,
					Operands: []core.Operand{{Kind: core.OperandConstant, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}, Literal: []byte{0x10, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}}},
					Results:  []core.Value{{ID: 2, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}},
				},
				{
					Kind:     core.OpShl,
					Operands: []core.Operand{{Kind: core.OperandValue, Value: 1}, {Kind: core.OperandValue, Value: 2}},
					Results:  []core.Value{{ID: 3, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}},
				},
				{
					Kind:     core.OpConstant,
					Operands: []core.Operand{{Kind: core.OperandConstant, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}, Literal: []byte{0x38, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}}},
					Results:  []core.Value{{ID: 4, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}},
				},
				{
					Kind:     core.OpOr,
					Operands: []core.Operand{{Kind: core.OperandValue, Value: 3}, {Kind: core.OperandValue, Value: 4}},
					Results:  []core.Value{{ID: 5, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}},
				},
				{
					Kind:     core.OpConstant,
					Operands: []core.Operand{{Kind: core.OperandConstant, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}, Literal: []byte{0xff, 0xff, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}}},
					Results:  []core.Value{{ID: 6, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}},
				},
				{
					Kind:     core.OpAnd,
					Operands: []core.Operand{{Kind: core.OperandValue, Value: 5}, {Kind: core.OperandValue, Value: 6}},
					Results:  []core.Value{{ID: 7, Type: core.ValueType{Kind: core.TypeInteger, Bits: 32}}},
				},
			},
		}},
	}
	s := newCanaryState(fn, amd64Facts)
	s.defs = make(map[core.ValueID]*core.Instruction)
	for i := range fn.Blocks[0].Instructions {
		ins := &fn.Blocks[0].Instructions[i]
		for _, r := range ins.Results {
			s.defs[r.ID] = ins
		}
	}
	if got, ok := s.constAddress(5); !ok || got != 0x120038 {
		t.Fatalf("constAddress(OpOr(OpShl)) = 0x%x, %v; want 0x120038, true", got, ok)
	}
	if got, ok := s.constAddress(7); !ok || got != 0x0038 {
		t.Fatalf("constAddress(OpAnd) = 0x%x, %v; want 0x38, true", got, ok)
	}
}

func TestWave4SymbolicGOTCanaryWithBlock0Spill(t *testing.T) {
	const mips64Canary = `target: linux/mips64 (64-bit, big-endian)
function f1 @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = read_register %fp [read_register]
  0x1000  v2:i64 = constant 0x10
  0x1000  v3:ptr64 = add v1, v2
  0x1000  v4:i64 = read_register %gp [read_register]
  0x1000  store v3, v4 [write_memory]
  0x1004  v5:i64 = constant 0x20
  0x1004  v6:ptr64 = add v4, v5
  0x1004  v7:i64 = load v6 [read_memory]
  0x1008  v8:i64 = constant 0xfffffffffffffff8
  0x1008  v9:ptr64 = add v1, v8
  0x1008  store v9, v7 [write_memory]
  0x100c  v10:i64 = read_register %fp [read_register]
  0x100c  v11:i64 = constant 0x10
  0x100c  v12:ptr64 = add v10, v11
  0x100c  v13:i64 = load v12 [read_memory]
  0x1010  v14:i64 = constant 0x20
  0x1010  v15:ptr64 = add v13, v14
  0x1010  v16:i64 = load v15 [read_memory]
  0x1014  v17:i64 = constant 0xfffffffffffffff8
  0x1014  v18:ptr64 = add v10, v17
  0x1014  v19:i64 = load v18 [read_memory]
  0x1018  v20:i1 = eq v19, v16
  0x1018  branch v20 -> b3, b2
block b2 @ 0x1020
  0x1020  call 0x9000 [call, may_trap, unknown]
  0x1024  trap @abort [may_trap, unknown]
block b3 @ 0x1028
  0x1028  return [may_trap, unknown]
`
	ir, err := lowirtext.Parse(mips64Canary)
	if err != nil {
		t.Fatal(err)
	}
	facts := core.ArchFacts{
		Registers: core.RegisterModel{Width: 64},
		Frame:     core.FrameModel{StackPointer: "sp", FramePointer: "fp"},
	}
	fn := ir.Functions[0]
	if removed := RemoveStackCanary(&fn, facts); removed == 0 {
		t.Fatal("expected symbolic GOT-indirect canary with block-0 gp spill to be removed")
	}
	if len(fn.Blocks) != 2 {
		t.Fatalf("expected failure block removed, got %d blocks", len(fn.Blocks))
	}
}

func TestWave4SymbolicLinearKeyDiamondNoBlowup(t *testing.T) {
	fn := &core.Function{
		Blocks: []core.Block{{ID: 1, Address: 0x1000}},
	}
	// Seed register root v1, then build a 30-layer diamond of OpAdd(cur, cur).
	fn.Blocks[0].Instructions = append(fn.Blocks[0].Instructions, core.Instruction{
		Kind:     core.OpReadRegister,
		Operands: []core.Operand{{Kind: core.OperandRegister, Name: "gp"}},
		Results:  []core.Value{{ID: 1, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}},
	})
	cur := core.ValueID(1)
	for i := 0; i < 30; i++ {
		next := cur + 1
		fn.Blocks[0].Instructions = append(fn.Blocks[0].Instructions, core.Instruction{
			Kind:     core.OpAdd,
			Operands: []core.Operand{{Kind: core.OperandValue, Value: cur}, {Kind: core.OperandValue, Value: cur}},
			Results:  []core.Value{{ID: next, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}},
		})
		cur = next
	}
	s := newCanaryState(fn, amd64Facts)
	s.defs = make(map[core.ValueID]*core.Instruction)
	for i := range fn.Blocks[0].Instructions {
		ins := &fn.Blocks[0].Instructions[i]
		for _, r := range ins.Results {
			s.defs[r.ID] = ins
		}
	}
	start := time.Now()
	if key := s.symbolicGlobalKey(cur, nil); key != "" {
		t.Fatalf("unexpected symbolic key for doubled register: %q", key)
	}
	if elapsed := time.Since(start); elapsed > 200*time.Millisecond {
		t.Fatalf("symbolicGlobalKey diamond took %v, want < 200ms", elapsed)
	}
}
