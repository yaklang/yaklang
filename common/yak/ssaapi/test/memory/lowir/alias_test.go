package lowir

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/memory"
)

// AA tests: points-to and may-alias behavior on LowIR memory addresses.

func TestAAliasAddressArithmetic(t *testing.T) {
	program, meta := loadSample(t, "normal-alias.lowir")
	require.Equal(t, "normal", meta.Kind)

	var malloc *ssa.Call
	var add *ssa.BinOp
	program.Funcs.ForEach(func(name string, fn *ssa.Function) bool {
		if fn == nil || name != "alias" {
			return true
		}
		for _, blockID := range fn.Blocks {
			block, ok := fn.GetBasicBlockByID(blockID)
			if !ok || block == nil {
				continue
			}
			for _, instructionID := range block.Insts {
				instruction, ok := block.GetInstructionById(instructionID)
				if !ok || instruction == nil {
					continue
				}
				switch value := instruction.(type) {
				case *ssa.Call:
					if calleeName(value) == "malloc" {
						malloc = value
					}
				case *ssa.BinOp:
					if value.Op == ssa.OpAdd && add == nil {
						add = value
					}
				}
			}
		}
		return true
	})
	require.NotNil(t, malloc, "malloc call must exist")
	require.NotNil(t, add, "pointer addition must exist")

	objects := program.Memory()
	_, ok := objects.Object(malloc.GetId())
	require.True(t, ok, "malloc result must have an object identity")

	points := program.Alias().PointsTo(objects, add.GetId())
	require.Contains(t, points, malloc.GetId(),
		"p+0 must point to the object allocated by malloc")
}

func TestMemoryStackSlotObject(t *testing.T) {
	program, meta := loadSample(t, "normal-alloca-load-store.lowir")
	require.Equal(t, "normal", meta.Kind)

	var slot *ssa.BinOp
	program.Funcs.ForEach(func(name string, fn *ssa.Function) bool {
		if fn == nil || name != "alloca_slot" {
			return true
		}
		for _, blockID := range fn.Blocks {
			block, ok := fn.GetBasicBlockByID(blockID)
			if !ok || block == nil {
				continue
			}
			for _, instructionID := range block.Insts {
				instruction, ok := block.GetInstructionById(instructionID)
				if !ok || instruction == nil {
					continue
				}
				if bin, ok := instruction.(*ssa.BinOp); ok && bin.Op == ssa.OpSub {
					slot = bin
				}
			}
		}
		return true
	})
	require.NotNil(t, slot, "frame slot subtraction must exist")
	object, ok := program.Memory().Object(slot.GetId())
	require.True(t, ok)
	require.Equal(t, memory.ObjectStack, object.Kind)
}
