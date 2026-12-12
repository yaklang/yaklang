package pass

import (
	"bytes"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func foldInput(id core.ValueID, typ core.ValueType, data ...byte) core.Instruction {
	return core.Instruction{Kind: core.OpConstant, Results: []core.Value{{ID: id, Type: typ}},
		Operands: []core.Operand{{Kind: core.OperandConstant, Type: typ, Literal: data}}}
}

func foldOperation(id core.ValueID, typ core.ValueType, op core.Opcode, args ...core.ValueID) core.Instruction {
	ins := core.Instruction{Kind: op, Results: []core.Value{{ID: id, Type: typ}}}
	for _, arg := range args {
		ins.Operands = append(ins.Operands, value(arg, typ))
	}
	return ins
}

func TestFoldConstantsKeepsOriginsAcrossBlocks(t *testing.T) {
	add := foldOperation(3, integer(64), core.OpAdd, 1, 2)
	add.ID, add.Address, add.FileOffset, add.Size, add.Bytes = 37, 0x1010, 16, 2, []byte{1, 2}
	copyPtr := foldOperation(4, pointer(), core.OpCopy, 3)
	copyPtr.Operands[0].Type = integer(64)
	fn := functionWithBlocks(
		core.Block{ID: 1, Instructions: []core.Instruction{foldInput(1, integer(64), 0xff), jumpTo(3, 0)}},
		core.Block{ID: 2, Instructions: []core.Instruction{copyPtr}},
		core.Block{ID: 3, Instructions: []core.Instruction{foldInput(2, integer(64), 1), add, jumpTo(2, 0)}},
	)
	if count := FoldConstants(&fn); count != 2 {
		t.Fatalf("folded %d operations, want 2", count)
	}
	got := fn.Blocks[2].Instructions[1]
	if got.ID != add.ID || got.Address != add.Address || got.Size != add.Size || got.FileOffset != add.FileOffset || !bytes.Equal(got.Bytes, add.Bytes) {
		t.Fatalf("instruction origin changed: %+v", got)
	}
	ptr := fn.Blocks[1].Instructions[0]
	if ptr.Kind != core.OpConstant || ptr.Operands[0].Type != pointer() || literalUint64(ptr.Operands[0].Literal) != 0x100 {
		t.Fatalf("pointer copy was not folded: %+v", ptr)
	}
	if n := FoldConstants(&fn); n != 0 {
		t.Fatalf("folding twice changed %d instructions", n)
	}
}

func TestFoldConstantsUsesMachineWidth(t *testing.T) {
	u8 := integer(8)
	fn := functionWithBlocks(core.Block{ID: 1, Instructions: []core.Instruction{
		foldInput(1, u8, 0xff), foldInput(2, u8, 1), foldInput(3, u8, 0x81),
		foldOperation(4, u8, core.OpAdd, 1, 2),
		foldOperation(5, u8, core.OpShl, 2, 4),
		foldOperation(6, u8, core.OpAShr, 3, 2),
		foldOperation(7, u8, core.OpShl, 3, 2),
		foldInput(8, integer(1), 1), foldOperation(9, integer(1), core.OpAdd, 8, 8),
	}})
	if count := FoldConstants(&fn); count != 4 {
		t.Fatalf("folded %d operations, want 4", count)
	}
	if fn.Blocks[0].Instructions[5].Kind != core.OpAShr {
		t.Fatal("right shift must retain signedness for SSA")
	}
	for id, want := range map[int]byte{4: 0, 5: 1, 7: 2, 9: 0} {
		ins := fn.Blocks[0].Instructions[id-1]
		if ins.Kind != core.OpConstant || !bytes.Equal(ins.Operands[0].Literal, []byte{want}) {
			t.Errorf("v%d = %+v, want %#x", id, ins, want)
		}
	}
}

func TestFoldConstantsKeepsUnsupportedOperations(t *testing.T) {
	for _, typ := range []core.ValueType{integer(8), integer(128), integer(0), {Kind: core.TypeFloat, Bits: 32}} {
		add := foldOperation(3, typ, core.OpAdd, 1, 2)
		if typ == integer(8) {
			add.Effects = core.EffectMayTrap
		}
		fn := functionWithBlocks(core.Block{ID: 1, Instructions: []core.Instruction{
			foldInput(1, typ, 0xff), foldInput(2, typ, 8), add,
			foldOperation(4, typ, core.OpShl, 1, 2),
			foldOperation(5, typ, core.OpCopy, 3),
		}})
		if count := FoldConstants(&fn); count != 0 {
			t.Fatalf("%+v: folded %d unsafe operations", typ, count)
		}
	}
}
