package lowir2ssa

import (
	"encoding/binary"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssamachine"
)

// lowerExceptions rewrites LowIR functions that carry Itanium C++ ABI
// .gcc_except_table regions so every potentially throwing call inside a
// protected [Start, End) range pushes an EH frame (`__reify_eh_push`), branches
// to its landing pad on exception unwind, and pops the frame (`__reify_eh_pop`)
// on normal return. Landing pad blocks receive `(exception_ptr, selector)` in
// the ABI's exception/selector registers via `__reify_eh_exc` / `__reify_eh_sel`.
func (c *converter) lowerExceptions(function core.Function) core.Function {
	if len(function.Exceptions) == 0 || len(function.Blocks) == 0 {
		return function
	}
	blockByAddr := make(map[uint64]core.BlockID, len(function.Blocks))
	var maxBlockID core.BlockID
	var maxValueID core.ValueID
	for _, blk := range function.Blocks {
		if blk.ID > maxBlockID {
			maxBlockID = blk.ID
		}
		if blk.Address != 0 {
			blockByAddr[blk.Address] = blk.ID
		}
		for _, ins := range blk.Instructions {
			for _, res := range ins.Results {
				if res.ID > maxValueID {
					maxValueID = res.ID
				}
			}
		}
	}

	// Verify at least one call-site region maps to a decoded landing pad block.
	findRegion := func(addr uint64) (core.ExceptionRegion, core.BlockID, bool) {
		for _, r := range function.Exceptions {
			if addr >= r.Start && addr < r.End && r.LandingPad != 0 {
				if lpID := blockByAddr[r.LandingPad]; lpID != 0 {
					return r, lpID, true
				}
			}
		}
		return core.ExceptionRegion{}, 0, false
	}

	excReg, selReg := c.ehLandingPadRegisters()
	if excReg == "" || selReg == "" {
		return function
	}

	ptrBits := uint16(c.pointer * 8)
	if ptrBits != 32 && ptrBits != 64 {
		ptrBits = 64
	}
	i32Type := core.ValueType{Kind: core.TypeInteger, Bits: 32}
	ptrType := core.ValueType{Kind: core.TypeInteger, Bits: ptrBits}
	i1Type := core.ValueType{Kind: core.TypeInteger, Bits: 1}
	encodeU32 := func(v uint32) []byte {
		b := make([]byte, 4)
		binary.LittleEndian.PutUint32(b, v)
		return b
	}
	allocVal := func() core.ValueID {
		maxValueID++
		return maxValueID
	}
	allocBlock := func() core.BlockID {
		maxBlockID++
		return maxBlockID
	}
	registerDesc := func(actions []core.ExceptionAction) int {
		if c.machine == nil {
			return 0
		}
		id := len(c.machine.EHDescriptors)
		copied := make([]core.ExceptionAction, len(actions))
		copy(copied, actions)
		c.machine.EHDescriptors = append(c.machine.EHDescriptors, ssamachine.EHDescriptor{
			ID:      id,
			Actions: copied,
		})
		return id
	}

	usedLandingPads := make(map[core.BlockID]bool)
	var newBlocks []core.Block
	changed := false

	for _, blk := range function.Blocks {
		curID := blk.ID
		curAddr := blk.Address
		var curInsts []core.Instruction
		for i := 0; i < len(blk.Instructions); i++ {
			ins := blk.Instructions[i]
			if ins.Kind == core.OpCall && ins.Address != 0 {
				if reg, lpID, ok := findRegion(ins.Address); ok && lpID != blk.ID {
					changed = true
					usedLandingPads[lpID] = true
					descID := registerDesc(reg.Actions)
					contID := allocBlock()

					vDesc := allocVal()
					vRC := allocVal()
					vZero := allocVal()
					vCond := allocVal()
					curInsts = append(curInsts,
						core.Instruction{
							Kind:     core.OpConstant,
							Operands: []core.Operand{{Kind: core.OperandConstant, Literal: encodeU32(uint32(descID)), Type: i32Type}},
							Results:  []core.Value{{ID: vDesc, Type: i32Type}},
							Address:  ins.Address,
						},
						core.Instruction{
							Kind: core.OpIntrinsic,
							Operands: []core.Operand{
								{Kind: core.OperandSymbol, Name: "__reify_eh_push"},
								{Kind: core.OperandValue, Value: vDesc, Type: i32Type},
							},
							Results: []core.Value{{ID: vRC, Type: i32Type}},
							Effects: core.EffectMayTrap | core.EffectUnknown,
							Address: ins.Address,
						},
						core.Instruction{
							Kind:     core.OpConstant,
							Operands: []core.Operand{{Kind: core.OperandConstant, Literal: encodeU32(0), Type: i32Type}},
							Results:  []core.Value{{ID: vZero, Type: i32Type}},
							Address:  ins.Address,
						},
						core.Instruction{
							Kind: core.OpEqual,
							Operands: []core.Operand{
								{Kind: core.OperandValue, Value: vRC, Type: i32Type},
								{Kind: core.OperandValue, Value: vZero, Type: i32Type},
							},
							Results: []core.Value{{ID: vCond, Type: i1Type}},
							Address: ins.Address,
						},
						core.Instruction{
							Kind:     core.OpBranch,
							Operands: []core.Operand{{Kind: core.OperandValue, Value: vCond, Type: i1Type}},
							Targets:  []core.BlockID{contID, lpID},
							Address:  ins.Address,
						},
					)
					newBlocks = append(newBlocks, core.Block{
						ID:           curID,
						Address:      curAddr,
						Instructions: curInsts,
					})
					// Continue block runs the throwing call and pops the EH frame on normal return.
					curID = contID
					curAddr = ins.Address
					curInsts = []core.Instruction{
						ins,
						{
							Kind:     core.OpIntrinsic,
							Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "__reify_eh_pop"}},
							Effects:  core.EffectUnknown,
							Address:  ins.Address,
						},
					}
					continue
				}
			}
			curInsts = append(curInsts, ins)
		}
		newBlocks = append(newBlocks, core.Block{
			ID:           curID,
			Address:      curAddr,
			Instructions: curInsts,
		})
	}
	if !changed {
		return function
	}

	// Prepend exception pointer + selector register initialization to each landing pad.
	for bi := range newBlocks {
		if !usedLandingPads[newBlocks[bi].ID] {
			continue
		}
		lpAddr := newBlocks[bi].Address
		vExc := allocVal()
		vSel := allocVal()
		prefix := []core.Instruction{
			{
				Kind:     core.OpIntrinsic,
				Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "__reify_eh_exc"}},
				Results:  []core.Value{{ID: vExc, Type: ptrType}},
				Effects:  core.EffectReadMemory,
				Address:  lpAddr,
			},
			{
				Kind: core.OpWriteRegister,
				Operands: []core.Operand{
					{Kind: core.OperandRegister, Name: excReg, Type: ptrType},
					{Kind: core.OperandValue, Value: vExc, Type: ptrType},
				},
				Effects: core.EffectWriteRegister,
				Address: lpAddr,
			},
			{
				Kind:     core.OpIntrinsic,
				Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "__reify_eh_sel"}},
				Results:  []core.Value{{ID: vSel, Type: ptrType}},
				Effects:  core.EffectReadMemory,
				Address:  lpAddr,
			},
			{
				Kind: core.OpWriteRegister,
				Operands: []core.Operand{
					{Kind: core.OperandRegister, Name: selReg, Type: ptrType},
					{Kind: core.OperandValue, Value: vSel, Type: ptrType},
				},
				Effects: core.EffectWriteRegister,
				Address: lpAddr,
			},
		}
		newBlocks[bi].Instructions = append(prefix, newBlocks[bi].Instructions...)
	}

	function.Blocks = newBlocks
	return function
}

func (c *converter) ehLandingPadRegisters() (string, string) {
	if c.machine != nil {
		switch c.machine.Target.Architecture {
		case core.ArchAMD64:
			return "rax", "rdx"
		case core.Arch386:
			return "eax", "edx"
		case core.ArchARM64:
			return "x0", "x1"
		case core.ArchARM:
			return "r0", "r1"
		case core.ArchRISCV64, core.ArchRISCV32:
			return "x10", "x11"
		}
	}
	ret := c.returnRegister()
	switch ret {
	case "rax":
		return "rax", "rdx"
	case "eax":
		return "eax", "edx"
	case "x0":
		return "x0", "x1"
	case "r0":
		return "r0", "r1"
	case "x10":
		return "x10", "x11"
	}
	if ret != "" && len(c.facts.Registers.Arguments) >= 2 {
		return ret, c.facts.Registers.Arguments[1]
	}
	return ret, ""
}
