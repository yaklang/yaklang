package reify

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func testLiteral(value uint64, bits uint16) []byte {
	out := make([]byte, int(bits/8))
	for index := range out {
		out[index] = byte(value >> (8 * index))
	}
	return out
}

func testConstant(id core.ValueID, value uint64) core.Instruction {
	return core.Instruction{
		Kind: core.OpConstant,
		Operands: []core.Operand{{
			Kind:    core.OperandConstant,
			Type:    core.ValueType{Kind: core.TypePointer, Bits: 64},
			Literal: testLiteral(value, 64),
		}},
		Results: []core.Value{{ID: id, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}}},
	}
}

func testWriteRegister(register string, value core.ValueID) core.Instruction {
	return core.Instruction{
		Kind: core.OpWriteRegister,
		Operands: []core.Operand{
			{Kind: core.OperandRegister, Name: register},
			{Kind: core.OperandValue, Value: value},
		},
	}
}

func testReadRegister(id core.ValueID, register string) core.Instruction {
	return core.Instruction{
		Kind:     core.OpReadRegister,
		Operands: []core.Operand{{Kind: core.OperandRegister, Name: register}},
		Results:  []core.Value{{ID: id, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}}},
	}
}

// The base lives in the entry block while the dispatch sits after a loop
// header with two predecessors. A same-block writer lookup and a
// single-predecessor walk both stop at the header, so the reaching definition
// has to come from the join.
func TestJumpTableBaseSurvivesLoopJoin(t *testing.T) {
	const base = 0x401000
	function := core.Function{Blocks: []core.Block{
		{ID: 1, Address: 0x1000, Instructions: []core.Instruction{
			testConstant(1, base),
			testWriteRegister("rbx", 1),
			{Kind: core.OpJump, Targets: []core.BlockID{2}},
		}},
		{ID: 2, Address: 0x1010, Instructions: []core.Instruction{
			testReadRegister(2, "rbx"),
			{Kind: core.OpBranch, Targets: []core.BlockID{3, 4}},
		}},
		{ID: 3, Address: 0x1020, Instructions: []core.Instruction{
			testConstant(3, 7),
			{Kind: core.OpJump, Targets: []core.BlockID{2}},
		}},
		{ID: 4, Address: 0x1030, Instructions: []core.Instruction{
			testReadRegister(4, "rbx"),
		}},
	}}
	index := indexLowIR(core.RegisterModel{}, function)
	value, ok := index.constant(4, 0)
	require.True(t, ok, "the base must reach the dispatch through the loop join")
	require.Equal(t, uint64(base), value)
}

// Two definitions on the same straight-line path: the later one wins.
func TestJumpTableBaseUsesLastWriterOnPath(t *testing.T) {
	function := core.Function{Blocks: []core.Block{
		{ID: 1, Address: 0x1000, Instructions: []core.Instruction{
			testConstant(1, 0x401000),
			testWriteRegister("rbx", 1),
			{Kind: core.OpJump, Targets: []core.BlockID{2}},
		}},
		{ID: 2, Address: 0x1010, Instructions: []core.Instruction{
			testConstant(2, 0x402000),
			testWriteRegister("rbx", 2),
			{Kind: core.OpJump, Targets: []core.BlockID{3}},
		}},
		{ID: 3, Address: 0x1020, Instructions: []core.Instruction{
			testReadRegister(3, "rbx"),
		}},
	}}
	index := indexLowIR(core.RegisterModel{}, function)
	value, ok := index.constant(3, 0)
	require.True(t, ok)
	require.Equal(t, uint64(0x402000), value)
}

// A back edge that overwrites the base makes the value at the dispatch
// ambiguous; the resolver must say so instead of returning one of them.
func TestJumpTableBaseRejectsConflictingLoopWrite(t *testing.T) {
	function := core.Function{Blocks: []core.Block{
		{ID: 1, Address: 0x1000, Instructions: []core.Instruction{
			testConstant(1, 0x401000),
			testWriteRegister("rbx", 1),
			{Kind: core.OpJump, Targets: []core.BlockID{2}},
		}},
		{ID: 2, Address: 0x1010, Instructions: []core.Instruction{
			testReadRegister(2, "rbx"),
			{Kind: core.OpBranch, Targets: []core.BlockID{3, 4}},
		}},
		{ID: 3, Address: 0x1020, Instructions: []core.Instruction{
			testConstant(3, 0x402000),
			testWriteRegister("rbx", 3),
			{Kind: core.OpJump, Targets: []core.BlockID{2}},
		}},
		{ID: 4, Address: 0x1030, Instructions: []core.Instruction{
			testReadRegister(4, "rbx"),
		}},
	}}
	index := indexLowIR(core.RegisterModel{}, function)
	_, ok := index.constant(4, 0)
	require.False(t, ok, "a conflicting back-edge write must stay unresolved")
}
