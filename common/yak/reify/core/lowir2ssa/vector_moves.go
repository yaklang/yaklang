package lowir2ssa

import (
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssamachine"
)

type vectorMove struct {
	load  int
	value *ssamachine.ByteValue
}

// The generic x86 lifter spells vector registers as operands of intrinsics.
// Match only whole-register moves within one block. Keep the read at its
// original instruction: a write between it and the store may alias the source.
func (c *converter) vectorMoves(insts []core.Instruction) map[int]*vectorMove {
	regs := make(map[string]*vectorMove)
	var moves map[int]*vectorMove
	for i, ins := range insts {
		ops := ins.Operands
		switch ins.Kind {
		case core.OpCall, core.OpTrap, core.OpBranch, core.OpJump, core.OpReturn:
			clear(regs)
		case core.OpWriteRegister:
			if len(ops) == 0 {
				continue
			}
			name := ops[0].Name
			if strings.HasPrefix(name, "ymm") || strings.HasPrefix(name, "zmm") {
				clear(regs)
			} else if strings.HasPrefix(name, "xmm") {
				delete(regs, name)
				if len(ops) >= 2 && ops[1].Kind == core.OperandValue && c.zeroVectorValue(ops[1].Value) {
					regs[name] = &vectorMove{value: &ssamachine.ByteValue{Zero: true}}
				} else if i >= 3 && zeroXMM(insts[i-3:i+1]) {
					regs[name] = &vectorMove{value: &ssamachine.ByteValue{Zero: true}}
				}
			}
		case core.OpIntrinsic:
			if len(ops) == 0 || ops[0].Kind != core.OperandSymbol {
				clear(regs)
				continue
			}
			name := ops[0].Name
			if strings.HasPrefix(name, core.FlagsIntrinsicPrefix) || strings.HasPrefix(name, core.ConditionIntrinsicPrefix) {
				continue
			}
			width, ok := simdStoreWidth(name)
			if !ok || width != 16 || len(ops) != 3 || ins.Effects&(core.EffectVolatile|core.EffectAtomic) != 0 ||
				len(ins.Results) > 1 || (len(ins.Results) == 1 && ins.Results[0].Type.Bits != 128) {
				clear(regs)
				continue
			}
			dst, src := ops[1], ops[2]
			dstReg, srcReg := xmmOperand(dst), xmmOperand(src)
			switch {
			case dstReg && srcReg:
				regs[dst.Name] = regs[src.Name]
			case dstReg && c.vectorPointer(src):
				regs[dst.Name] = &vectorMove{load: i}
			case srcReg && len(ins.Results) == 0 && c.vectorPointer(dst):
				mv := regs[src.Name]
				if mv == nil {
					continue
				}
				if moves == nil {
					moves = make(map[int]*vectorMove)
				}
				if mv.value == nil {
					moves[mv.load] = mv
				}
				moves[i] = mv
			default:
				clear(regs)
			}
		}
	}
	return moves
}

func xmmOperand(op core.Operand) bool {
	name, ok := strings.CutPrefix(op.Name, "xmm")
	return op.Kind == core.OperandRegister && ok && name != "" && strings.Trim(name, "0123456789") == ""
}

func (c *converter) vectorPointer(op core.Operand) bool {
	if op.Kind != core.OperandValue {
		return false
	}
	if op.Type.Kind != "" {
		return op.Type.Kind == core.TypePointer
	}
	// Text LowIR puts the type on the definition only.
	if def, ok := c.defOf(op.Value); ok && def != nil {
		for _, result := range def.Results {
			if result.ID == op.Value {
				return result.Type.Kind == core.TypePointer
			}
		}
	}
	return false
}

func (c *converter) zeroVectorValue(id core.ValueID) bool {
	def, ok := c.defOf(id)
	if !ok || def == nil || def.Kind != core.OpConstant || len(def.Results) == 0 ||
		def.Results[0].Type.Bits != 128 || len(def.Operands) == 0 ||
		def.Operands[0].Kind != core.OperandConstant || len(def.Operands[0].Literal) == 0 {
		return false
	}
	for _, b := range def.Operands[0].Literal {
		if b != 0 {
			return false
		}
	}
	return true
}

// PXOR/XORPS/XORPD are lowered to two reads and one 128-bit xor.
func zeroXMM(group []core.Instruction) bool {
	a, b, xor, write := group[0], group[1], group[2], group[3]
	if a.Address != write.Address || b.Address != write.Address || xor.Address != write.Address ||
		a.Kind != core.OpReadRegister || b.Kind != core.OpReadRegister || xor.Kind != core.OpXor ||
		len(a.Operands) != 1 || len(b.Operands) != 1 || len(xor.Operands) != 2 || len(write.Operands) != 2 ||
		len(a.Results) != 1 || len(b.Results) != 1 || len(xor.Results) != 1 {
		return false
	}
	return xmmOperand(a.Operands[0]) && xmmOperand(b.Operands[0]) && xmmOperand(write.Operands[0]) &&
		a.Operands[0].Name == write.Operands[0].Name && b.Operands[0].Name == write.Operands[0].Name &&
		xor.Operands[0].Kind == core.OperandValue && xor.Operands[1].Kind == core.OperandValue && write.Operands[1].Kind == core.OperandValue &&
		a.Results[0].Type.Bits == 128 && b.Results[0].Type.Bits == 128 && xor.Results[0].Type.Bits == 128 &&
		xor.Operands[0].Value == a.Results[0].ID && xor.Operands[1].Value == b.Results[0].ID &&
		write.Operands[1].Value == xor.Results[0].ID
}

func (c *converter) recordVectorMove(ins core.Instruction, move *vectorMove) {
	kind := ssamachine.Store
	operand := ins.Operands[1]
	if operand.Kind == core.OperandRegister {
		kind, operand = ssamachine.Load, ins.Operands[2]
	}
	address := c.operandValue(operand)
	if address == nil || (address.IsUndefined() && !c.isMemoryRead(address)) {
		return
	}
	if kind == ssamachine.Load {
		move.value = &ssamachine.ByteValue{}
	}
	if move.value == nil {
		return
	}
	c.machine.Add(c.function, ssamachine.Effect{
		Block: c.builder.CurrentBlock, After: c.anchor, Sequence: c.effectSeq,
		Kind: kind, Address: address, Width: 128, Bytes: move.value,
	})
	c.effectSeq++
}
