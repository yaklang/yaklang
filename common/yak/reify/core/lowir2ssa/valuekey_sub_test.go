package lowir2ssa

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// TestValueKeyIdentifiesFrameSlotBySubtraction checks that two accesses to the
// same frame slot share a key. A target reaches a local through `base - offset`,
// and without the subtraction the key falls back to the value identifier, so a
// reload never sees what the store wrote.
func TestValueKeyIdentifiesFrameSlotBySubtraction(t *testing.T) {
	ir, err := lowirtext.Parse(`target: linux/loong64 (64-bit, little-endian)
function f @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = read_register %fp [read_register]
  0x1000  v2:i64 = constant 0x14
  0x1000  v3:i64 = sub v1, v2
  0x1004  v4:i64 = read_register %fp [read_register]
  0x1004  v5:i64 = constant 0x14
  0x1004  v6:i64 = sub v4, v5
  0x1008  return`)
	if err != nil {
		t.Fatal(err)
	}
	c := converter{}
	c.resetFunctionState()
	c.indexDefinitions(ir.Functions[0].Blocks)
	if first, second := c.valueKey(3), c.valueKey(6); first != second || first == "" {
		t.Fatalf("keys differ: %q and %q", first, second)
	}
}

func TestDefinitionIndexLifetime(t *testing.T) {
	blocks := []core.Block{
		{Instructions: []core.Instruction{
			{Results: []core.Value{{ID: 1}, {ID: 2, Type: core.ValueType{Kind: core.TypePointer}}}},
			{Results: []core.Value{{ID: 3}}},
		}},
	}
	var c converter
	c.resetFunctionState()
	c.indexDefinitions(blocks)
	if c.defs.get(1) != &blocks[0].Instructions[0] || c.defs.get(2) != c.defs.get(1) || c.defs.get(3) != &blocks[0].Instructions[1] {
		t.Fatal("results must refer to their defining instruction in the block")
	}
	op := core.Operand{Kind: core.OperandValue, Value: 2}
	if c.defs.get(op.Value) != c.defs.get(1) {
		t.Fatal("missing definition for the second result operand")
	}
	if !c.vectorPointer(op) {
		t.Fatal("missing pointer in the second result")
	}

	// A new function can reuse an ID without defining it in LowIR.
	c.resetFunctionState()
	if c.defs.get(op.Value) != nil || c.vectorPointer(op) || c.valueKey(2) != "v2" {
		t.Fatal("stale definition after reset")
	}
	c.values.set(1, &ssa.Parameter{})
	c.values.set(2, &ssa.Parameter{})
	if got := c.x86AddUnsignedCondition(core.CompareLT, flagInfo{operands: []core.ValueID{1, 1, 2}}); got != nil {
		t.Fatal("missing ADD definition must not yield a condition")
	}
}

func TestValueKeySharedOperandsAndCycles(t *testing.T) {
	val := func(id core.ValueID) core.Operand { return core.Operand{Kind: core.OperandValue, Value: id} }
	var c converter
	c.resetFunctionState()
	c.indexDefinitions([]core.Block{{Instructions: []core.Instruction{
		{Kind: core.OpConstant, Results: []core.Value{{ID: 1}}, Operands: []core.Operand{{Literal: []byte{0xab}}}},
		{Kind: core.OpAdd, Results: []core.Value{{ID: 2}}, Operands: []core.Operand{val(1), val(1)}},
		{Kind: core.OpSub, Results: []core.Value{{ID: 3}}, Operands: []core.Operand{val(2), val(3)}},
		{Kind: core.OpIntrinsic, Results: []core.Value{{ID: 4}}, Operands: []core.Operand{{Name: "op"}, val(3), {}, val(5), val(99)}},
		{Kind: core.OpCopy, Results: []core.Value{{ID: 5}}},
	}}})
	if got := c.valueKey(4); got != "intrinsic:op(sub(add(const:ab,const:ab),v3))()(v99)" {
		t.Fatalf("unexpected key %q", got)
	}
}

func TestValueKeyDepthLimit(t *testing.T) {
	var c converter
	for id := core.ValueID(1); id <= 17; id++ {
		c.defs.set(id, &core.Instruction{Kind: core.OpCopy, Operands: []core.Operand{{Value: id + 1}}})
	}
	c.defs.set(18, &core.Instruction{Kind: core.OpReadRegister, Operands: []core.Operand{{Name: "base"}}})
	if got := c.valueKey(1); got != "v18" {
		t.Fatalf("unexpected key at depth 17: %q", got)
	}
	if got := c.valueKey(2); got != "reg:base" {
		t.Fatalf("unexpected key at depth 16: %q", got)
	}
}
