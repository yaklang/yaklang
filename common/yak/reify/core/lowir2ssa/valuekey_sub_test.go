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
	if first, second := valueKey(c.defs, 3), valueKey(c.defs, 6); first != second || first == "" {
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
	if c.defs[1] != &blocks[0].Instructions[0] || c.defs[2] != c.defs[1] || c.defs[3] != &blocks[0].Instructions[1] {
		t.Fatal("results must refer to their defining instruction in the block")
	}
	op := core.Operand{Kind: core.OperandValue, Value: 2}
	if !c.vectorPointer(op) {
		t.Fatal("missing pointer in the second result")
	}

	// A new function can reuse an ID without defining it in LowIR.
	c.resetFunctionState()
	if c.vectorPointer(op) || valueKey(c.defs, 2) != "v2" {
		t.Fatal("stale definition after reset")
	}
	c.values[1], c.values[2] = &ssa.Parameter{}, &ssa.Parameter{}
	if got := c.x86AddUnsignedCondition(core.CompareLT, flagInfo{operands: []core.ValueID{1, 1, 2}}); got != nil {
		t.Fatal("missing ADD definition must not yield a condition")
	}
}
