package riscv

import (
	"golang.org/x/arch/riscv64/riscv64asm"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// arithmetic lifts the integer ALU instructions. The result goes to the first
// operand and the inputs follow.
func (l *lifter) arithmetic(ins instruction) (core.ValueID, bool) {
	arguments := args(ins)
	name := opName(ins.inst.Op)
	bits := l.profile.Bits

	switch name {
	case "lui", "c.lui":
		// LUI writes the immediate shifted left by twelve.
		if len(arguments) != 2 {
			return 0, false
		}
		destination, _, ok := registerName(argRegister(arguments[0]))
		if !ok {
			return 0, false
		}
		immediate, ok := upperImmediate(arguments[1])
		if !ok {
			return 0, false
		}
		value := l.constant(ins.address, uint64(immediate)<<12, bits)
		l.writeRegister(ins.address, destination, bits, value)
		return value, true
	case "auipc":
		// AUIPC adds the immediate, shifted left by twelve, to the address of
		// the instruction. In a relocatable object the immediate is zero and the
		// relocation names the real target, so it wins when present.
		if len(arguments) != 2 {
			return 0, false
		}
		destination, _, ok := registerName(argRegister(arguments[0]))
		if !ok {
			return 0, false
		}
		var target uint64
		if ins.hasTarget {
			target = ins.target
		} else {
			immediate, ok := upperImmediate(arguments[1])
			if !ok {
				return 0, false
			}
			target = ins.address + uint64(immediate)<<12
		}
		value := l.pointerConstant(ins.address, target)
		l.writeRegister(ins.address, destination, bits, value)
		if !isZeroRegister(destination) {
			l.auipc[destination] = target
		}
		return value, true
	case "nop", "c.nop":
		l.emit(core.OpNop, nil, nil, nil, core.EffectNone, ins.address)
		return 0, true
	case "mv", "li", "c.mv", "c.li":
		if len(arguments) != 2 {
			return 0, false
		}
		destination, _, ok := registerName(argRegister(arguments[0]))
		if !ok {
			return 0, false
		}
		var propagated uint64
		var hasPropagated bool
		if name == "mv" || name == "c.mv" {
			if src, _, ok := registerName(argRegister(arguments[1])); ok {
				if addr, ok := l.auipc[src]; ok {
					propagated = addr
					hasPropagated = true
				}
			}
		}
		value, ok := l.readOperand(ins, arguments[1])
		if !ok {
			return 0, false
		}
		l.writeRegister(ins.address, destination, bits, value)
		if hasPropagated && !isZeroRegister(destination) {
			l.auipc[destination] = propagated
		}
		return value, true
	case "c.addi16sp":
		if len(arguments) < 1 {
			return 0, false
		}
		immArg := arguments[len(arguments)-1]
		imm, ok := l.readOperand(ins, immArg)
		if !ok {
			return 0, false
		}
		sp := l.readRegister(ins.address, "x2", bits)
		result := l.operation(ins, core.OpAdd, []core.Operand{l.value(sp), l.value(imm)}, bits, core.EffectNone)
		l.writeRegister(ins.address, "x2", bits, result)
		return result, true
	case "c.addi4spn":
		if len(arguments) < 2 {
			return 0, false
		}
		destination, _, ok := registerName(argRegister(arguments[0]))
		if !ok {
			return 0, false
		}
		imm, ok := l.readOperand(ins, arguments[len(arguments)-1])
		if !ok {
			return 0, false
		}
		sp := l.readRegister(ins.address, "x2", bits)
		result := l.operation(ins, core.OpAdd, []core.Operand{l.value(sp), l.value(imm)}, bits, core.EffectNone)
		l.writeRegister(ins.address, destination, bits, result)
		return result, true
	case "seqz", "snez", "sltz", "sgtz", "neg", "not", "negw", "sext.w":
		return l.unaryPseudo(ins, arguments, name)
	case "ror", "rori", "rorw", "roriw", "rol", "rolw", "clz", "ctz", "cpop", "sext.b", "sext.h", "zext.h", "orc.b", "rev8",
		"sh1add", "sh2add", "sh3add", "sh1add.uw", "sh2add.uw", "sh3add.uw", "andn", "orn", "xnor", "max", "maxu", "min", "minu",
		"bclr", "bclri", "bext", "bexti", "binv", "binvi", "bset", "bseti", "clmul", "clmulh", "clmulr":
		if len(arguments) < 2 {
			return 0, false
		}
		destination, _, ok := registerName(argRegister(arguments[0]))
		if !ok {
			return 0, false
		}
		ops := []core.Operand{symbolOperand("riscv." + name)}
		for _, a := range arguments[1:] {
			if op, ok := l.readOperand(ins, a); ok {
				ops = append(ops, l.value(op))
			}
		}
		res := l.operation(ins, core.OpIntrinsic, ops, bits, core.EffectNone)
		l.writeRegister(ins.address, destination, bits, res)
		return res, true
	}

	kind, ok := binaryOpcode(name)
	if !ok {
		return 0, false
	}
	if len(arguments) < 2 {
		return 0, false
	}
	destination, _, ok := registerName(argRegister(arguments[0]))
	if !ok {
		return 0, false
	}
	var left, right core.ValueID
	if len(arguments) >= 3 {
		left, ok = l.readOperand(ins, arguments[1])
		if !ok {
			return 0, false
		}
		right, ok = l.readOperand(ins, arguments[2])
		if !ok {
			return 0, false
		}
	} else {
		// Two-operand compressed arithmetic (c.addi/c.add/c.sub/c.and/...) reads
		// the destination register as the left operand and arguments[1] as right.
		left = l.readRegister(ins.address, destination, bits)
		right, ok = l.readOperand(ins, arguments[1])
		if !ok {
			return 0, false
		}
	}
	opBits := bits
	wordOp := bits == 64 && isWordArithmetic(name)
	if wordOp {
		opBits = 32
		left = l.operation(ins, core.OpTruncate, []core.Operand{l.value(left)}, 32, core.EffectNone)
		right = l.operation(ins, core.OpTruncate, []core.Operand{l.value(right)}, 32, core.EffectNone)
	} else if trimmed(name) == "add.uw" && bits == 64 {
		// Zba add.uw rd, rs1, rs2: rd = rs2 + zero_extend_32(rs1).
		lo := l.operation(ins, core.OpTruncate, []core.Operand{l.value(left)}, 32, core.EffectNone)
		left = l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(lo)}, 64, core.EffectNone)
	}
	var result core.ValueID
	tname := trimmed(name)
	switch tname {
	case "rem", "remw", "remu", "remuw":
		divOp := core.OpSDiv
		if tname == "remu" || tname == "remuw" {
			divOp = core.OpUDiv
		}
		quot := l.operation(ins, divOp, []core.Operand{l.value(left), l.value(right)}, opBits, core.EffectNone)
		prod := l.operation(ins, core.OpMul, []core.Operand{l.value(quot), l.value(right)}, opBits, core.EffectNone)
		result = l.operation(ins, core.OpSub, []core.Operand{l.value(left), l.value(prod)}, opBits, core.EffectNone)
	case "mulh", "mulhu", "mulhsu":
		if opBits == 32 {
			leftExtOp := core.OpSignExtend
			rightExtOp := core.OpSignExtend
			if tname == "mulhu" {
				leftExtOp = core.OpZeroExtend
				rightExtOp = core.OpZeroExtend
			} else if tname == "mulhsu" {
				rightExtOp = core.OpZeroExtend
			}
			lw := l.operation(ins, leftExtOp, []core.Operand{l.value(left)}, 64, core.EffectNone)
			rw := l.operation(ins, rightExtOp, []core.Operand{l.value(right)}, 64, core.EffectNone)
			prod := l.operation(ins, core.OpMul, []core.Operand{l.value(lw), l.value(rw)}, 64, core.EffectNone)
			hi := l.operation(ins, core.OpLShr, []core.Operand{l.value(prod), l.value(l.constant(ins.address, 32, 64))}, 64, core.EffectNone)
			result = l.operation(ins, core.OpTruncate, []core.Operand{l.value(hi)}, 32, core.EffectNone)
		} else {
			result = l.operation(ins, core.OpIntrinsic, []core.Operand{
				symbolOperand("riscv." + tname), l.value(left), l.value(right),
			}, opBits, core.EffectNone)
		}
	default:
		if kind == core.OpIntrinsic {
			result = l.operation(ins, core.OpIntrinsic, []core.Operand{
				symbolOperand("riscv." + tname), l.value(left), l.value(right),
			}, opBits, core.EffectNone)
		} else {
			result = l.operation(ins, kind, []core.Operand{l.value(left), l.value(right)}, opBits, core.EffectNone)
		}
	}
	if wordOp {
		result = l.operation(ins, core.OpSignExtend, []core.Operand{l.value(result)}, bits, core.EffectNone)
	}
	var nextAuipc uint64
	var hasNextAuipc bool
	if kind == core.OpAdd && (name == "addi" || name == "c.addi") {
		srcReg := destination
		immArg := arguments[1]
		if len(arguments) >= 3 {
			if r, _, ok := registerName(argRegister(arguments[1])); ok {
				srcReg = r
			} else {
				srcReg = ""
			}
			immArg = arguments[2]
		}
		if baseAddr, ok := l.auipc[srcReg]; ok {
			if imm, ok := signedImmediate(immArg); ok {
				nextAuipc = uint64(int64(baseAddr) + imm)
				hasNextAuipc = true
			}
		}
	}
	l.writeRegister(ins.address, destination, bits, result)
	if hasNextAuipc && !isZeroRegister(destination) {
		l.auipc[destination] = nextAuipc
	}
	return result, true
}

func isWordArithmetic(name string) bool {
	switch trimmed(name) {
	case "addw", "addiw", "subw", "sllw", "slliw", "srlw", "srliw", "sraw", "sraiw",
		"mulw", "divw", "divuw", "remw", "remuw",
		"c.addiw", "c.addw", "c.subw":
		return true
	}
	return false
}

// unaryPseudo lifts the pseudo instructions the assembler emits for single
// operand comparisons and sign handling.
func (l *lifter) unaryPseudo(ins instruction, arguments []riscv64asm.Arg, name string) (core.ValueID, bool) {
	if len(arguments) < 2 {
		return 0, false
	}
	destination, _, ok := registerName(argRegister(arguments[0]))
	if !ok {
		return 0, false
	}
	value, ok := l.readOperand(ins, arguments[1])
	if !ok {
		return 0, false
	}
	bits := l.profile.Bits
	var result core.ValueID
	switch name {
	case "seqz":
		zero := l.constant(ins.address, 0, bits)
		cmp := l.operation(ins, core.OpEqual, []core.Operand{l.value(value), l.value(zero)}, 1, core.EffectNone)
		result = l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(cmp)}, bits, core.EffectNone)
	case "snez":
		zero := l.constant(ins.address, 0, bits)
		condition := l.operation(ins, core.OpEqual, []core.Operand{l.value(value), l.value(zero)}, 1, core.EffectNone)
		notCond := l.operation(ins, core.OpNot, []core.Operand{l.value(condition)}, 1, core.EffectNone)
		result = l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(notCond)}, bits, core.EffectNone)
	case "sltz":
		zero := l.constant(ins.address, 0, bits)
		cmp := l.operation(ins, core.OpSLess, []core.Operand{l.value(value), l.value(zero)}, 1, core.EffectNone)
		result = l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(cmp)}, bits, core.EffectNone)
	case "sgtz":
		zero := l.constant(ins.address, 0, bits)
		cmp := l.operation(ins, core.OpSLess, []core.Operand{l.value(zero), l.value(value)}, 1, core.EffectNone)
		result = l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(cmp)}, bits, core.EffectNone)
	case "neg":
		result = l.operation(ins, core.OpNeg, []core.Operand{l.value(value)}, bits, core.EffectNone)
	case "negw":
		if bits == 64 {
			narrow := l.operation(ins, core.OpTruncate, []core.Operand{l.value(value)}, 32, core.EffectNone)
			neg := l.operation(ins, core.OpNeg, []core.Operand{l.value(narrow)}, 32, core.EffectNone)
			result = l.operation(ins, core.OpSignExtend, []core.Operand{l.value(neg)}, bits, core.EffectNone)
		} else {
			result = l.operation(ins, core.OpNeg, []core.Operand{l.value(value)}, bits, core.EffectNone)
		}
	case "not":
		result = l.operation(ins, core.OpNot, []core.Operand{l.value(value)}, bits, core.EffectNone)
	case "sext.w":
		if bits == 64 {
			narrow := l.operation(ins, core.OpTruncate, []core.Operand{l.value(value)}, 32, core.EffectNone)
			result = l.operation(ins, core.OpSignExtend, []core.Operand{l.value(narrow)}, bits, core.EffectNone)
		} else {
			result = value
		}
	default:
		return 0, false
	}
	l.writeRegister(ins.address, destination, bits, result)
	return result, true
}

func binaryOpcode(name string) (core.Opcode, bool) {
	switch trimmed(name) {
	case "add", "addi", "addw", "addiw", "add.uw", "c.add", "c.addi", "c.addw", "c.addiw":
		return core.OpAdd, true
	case "sub", "subw", "c.sub", "c.subw":
		return core.OpSub, true
	case "and", "andi", "c.and", "c.andi":
		return core.OpAnd, true
	case "or", "ori", "c.or":
		return core.OpOr, true
	case "xor", "xori", "c.xor":
		return core.OpXor, true
	case "sll", "slli", "sllw", "slliw", "c.slli":
		return core.OpShl, true
	case "srl", "srli", "srlw", "srliw", "c.srli":
		return core.OpLShr, true
	case "sra", "srai", "sraw", "sraiw", "c.srai":
		return core.OpAShr, true
	case "mul", "mulw":
		return core.OpMul, true
	case "mulh", "mulhu", "mulhsu":
		return core.OpIntrinsic, true
	case "div", "divw":
		return core.OpSDiv, true
	case "divu", "divuw":
		return core.OpUDiv, true
	case "rem", "remw", "remu", "remuw":
		return core.OpIntrinsic, true
	case "slt", "slti":
		return core.OpSLess, true
	case "sltu", "sltiu":
		return core.OpULess, true
	}
	return "", false
}

// readOperand reads one register or immediate operand as a value.
func (l *lifter) readOperand(ins instruction, arg riscv64asm.Arg) (core.ValueID, bool) {
	if reg, ok := arg.(riscv64asm.Reg); ok {
		name, _, ok := registerName(reg)
		if !ok {
			return 0, false
		}
		if isFloatRegister(name) {
			return 0, false
		}
		return l.readRegister(ins.address, name, l.profile.Bits), true
	}
	if value, ok := signedImmediate(arg); ok {
		return l.constant(ins.address, uint64(value), l.profile.Bits), true
	}
	return 0, false
}

// load lifts the scalar loads. The address is the base register plus the
// displacement, and the destination receives the loaded value.
func (l *lifter) load(ins instruction) {
	arguments := args(ins)
	name := trimmed(opName(ins.inst.Op))
	if name == "lr" || name == "lr.w" || name == "lr.d" {
		_ = name
		// LR.W / LR.D: the address is the only operand, the result is the value.
		if len(arguments) != 2 {
			l.unsupported(ins)
			return
		}
		destination, _, ok := registerName(argRegister(arguments[0]))
		if !ok {
			l.unsupported(ins)
			return
		}
		base, displacement, ok := memoryOperand(arguments[1])
		if !ok {
			l.unsupported(ins)
			return
		}
		pointer := l.addressFromBase(ins, base, displacement)
		value := l.loadValue(ins.address, pointer, accessWidth(ins.inst.Op, l.profile))
		l.writeRegister(ins.address, destination, l.profile.Bits, value)
		return
	}
	if len(arguments) != 2 {
		l.unsupported(ins)
		return
	}
	destination, _, ok := registerName(argRegister(arguments[0]))
	if !ok {
		l.unsupported(ins)
		return
	}
	base, displacement, ok := memoryOperand(arguments[1])
	if !ok {
		l.unsupported(ins)
		return
	}
	pointer := l.addressFromBase(ins, base, displacement)
	width := accessWidth(ins.inst.Op, l.profile)
	value := l.loadValue(ins.address, pointer, width)
	if isSignExtendingLoad(name) {
		value = l.operation(ins, core.OpSignExtend, []core.Operand{l.value(value)}, l.profile.Bits, core.EffectNone)
	} else if width < l.profile.Bits {
		value = l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(value)}, l.profile.Bits, core.EffectNone)
	}
	l.writeRegister(ins.address, destination, l.profile.Bits, value)
}

// store lifts the scalar stores. SC.W and SC.D report their outcome in the first
// operand, so the value is the second one.
func (l *lifter) store(ins instruction) {
	arguments := args(ins)
	name := trimmed(opName(ins.inst.Op))
	if name == "sc" || name == "sc.w" || name == "sc.d" {
		if len(arguments) != 3 {
			l.unsupported(ins)
			return
		}
		status, _, ok := registerName(argRegister(arguments[0]))
		if !ok {
			l.unsupported(ins)
			return
		}
		value, ok := l.readOperand(ins, arguments[1])
		if !ok {
			l.unsupported(ins)
			return
		}
		base, displacement, ok := memoryOperand(arguments[2])
		if !ok {
			l.unsupported(ins)
			return
		}
		pointer := l.addressFromBase(ins, base, displacement)
		l.storeValue(ins.address, pointer, value)
		outcome := l.operation(ins, core.OpIntrinsic, []core.Operand{
			symbolOperand("riscv.exclusive.monitor"),
		}, l.profile.Bits, core.EffectAtomic|core.EffectUnknown)
		l.writeRegister(ins.address, status, l.profile.Bits, outcome)
		return
	}
	if len(arguments) != 2 {
		l.unsupported(ins)
		return
	}
	// Floating-point stores move a float register to memory. The value is read
	// as an opaque register, because the lane layout is not modeled.
	if reg, ok := arguments[0].(riscv64asm.Reg); ok {
		if name, _, ok := registerName(reg); ok && isFloatRegister(name) {
			base, displacement, ok := memoryOperand(arguments[1])
			if !ok {
				l.unsupported(ins)
				return
			}
			pointer := l.addressFromBase(ins, base, displacement)
			value := l.newValue(core.TypeFloat, floatWidth(ins.inst.Op, l.profile))
			l.emit(core.OpReadRegister, []core.Operand{core.Operand{
				Kind: core.OperandRegister,
				Type: value.Type,
				Name: name,
			}}, []core.Value{value}, nil, core.EffectReadRegister, ins.address)
			l.storeValue(ins.address, pointer, value.ID)
			return
		}
	}
	value, ok := l.readOperand(ins, arguments[0])
	if !ok {
		l.unsupported(ins)
		return
	}
	base, displacement, ok := memoryOperand(arguments[1])
	if !ok {
		l.unsupported(ins)
		return
	}
	pointer := l.addressFromBase(ins, base, displacement)
	width := accessWidth(ins.inst.Op, l.profile)
	if width > 0 && width < l.profile.Bits {
		value = l.operation(ins, core.OpTruncate, []core.Operand{l.value(value)}, width, core.EffectNone)
	}
	l.storeValue(ins.address, pointer, value)
}

// accessWidth returns the memory access width of one load or store.
func accessWidth(op riscv64asm.Op, profile Profile) uint16 {
	name := trimmed(opName(op))
	switch name {
	case "lb", "lbu", "sb":
		return 8
	case "lh", "lhu", "sh":
		return 16
	case "lw", "lwu", "sw", "flw", "fsw", "lr.w", "sc.w",
		"c.lw", "c.sw", "c.flw", "c.fsw", "c.lwsp", "c.swsp", "c.flwsp", "c.fswsp":
		return 32
	case "ld", "sd", "fld", "fsd", "lr.d", "sc.d",
		"c.ld", "c.sd", "c.fld", "c.fsd", "c.ldsp", "c.sdsp", "c.fldsp", "c.fsdsp":
		return 64
	}
	if len(name) >= 3 && name[len(name)-1] == 'u' {
		name = name[:len(name)-1]
	}
	switch {
	case len(name) >= 2 && name[len(name)-1] == 'b':
		return 8
	case len(name) >= 2 && name[len(name)-1] == 'h':
		return 16
	case len(name) >= 2 && name[len(name)-1] == 'w':
		return 32
	case len(name) >= 2 && name[len(name)-1] == 'd':
		return 64
	}
	return profile.Bits
}

// floatWidth returns the width of one floating-point memory access.
func floatWidth(op riscv64asm.Op, profile Profile) uint16 {
	name := opName(op)
	if len(name) > 0 && name[len(name)-1] == 's' {
		return 32
	}
	return 64
}

func isSignExtendingLoad(name string) bool {
	switch name {
	case "lb", "lh", "lw", "ld", "c.lw", "c.ld", "c.lwsp", "c.ldsp":
		return true
	}
	return false
}

// branch lifts one conditional branch. RISC-V compares two registers (or one
// register against zero for pseudo/compressed forms) and jumps to the offset.
func (l *lifter) branch(ins instruction) {
	target, ok := branchTarget(ins)
	if !ok {
		l.unsupported(ins)
		return
	}
	arguments := args(ins)
	name := trimmed(opName(ins.inst.Op))
	if len(arguments) < 2 {
		l.unsupported(ins)
		return
	}
	left, ok := l.readOperand(ins, arguments[0])
	if !ok {
		l.unsupported(ins)
		return
	}
	var right core.ValueID
	switch name {
	case "beqz", "bnez", "blez", "bgez", "bltz", "bgtz", "c.beqz", "c.bnez":
		right = l.constant(ins.address, 0, l.profile.Bits)
	default:
		if len(arguments) < 3 {
			l.unsupported(ins)
			return
		}
		right, ok = l.readOperand(ins, arguments[1])
		if !ok {
			l.unsupported(ins)
			return
		}
	}
	kind := core.OpEqual
	lhs, rhs := left, right
	negated := false
	switch name {
	case "beq", "beqz", "c.beqz":
		kind = core.OpEqual
	case "bne", "bnez", "c.bnez":
		kind = core.OpEqual
		negated = true
	case "blt", "bltz":
		kind = core.OpSLess
	case "bge", "bgez":
		kind = core.OpSLess
		negated = true
	case "bgtz":
		// left > 0  <=>  0 < left
		kind = core.OpSLess
		lhs, rhs = right, left
	case "blez":
		// left <= 0  <=>  !(0 < left)
		kind = core.OpSLess
		lhs, rhs = right, left
		negated = true
	case "bltu":
		kind = core.OpULess
	case "bgeu":
		kind = core.OpULess
		negated = true
	}
	condition := l.operation(ins, kind, []core.Operand{l.value(lhs), l.value(rhs)}, 1, core.EffectNone)
	if negated {
		condition = l.operation(ins, core.OpNot, []core.Operand{l.value(condition)}, 1, core.EffectNone)
	}
	targets := []core.BlockID{}
	if block, ok := l.blockIDs[target]; ok {
		targets = append(targets, block)
	}
	next := ins.address + uint64(ins.size)
	if block, ok := l.blockIDs[next]; ok && !containsBlock(targets, block) {
		targets = append(targets, block)
	}
	effects := core.EffectNone
	if len(targets) == 0 {
		effects = core.EffectUnknown
	}
	l.emit(core.OpBranch, []core.Operand{l.value(condition)}, nil, targets, effects, ins.address)
}

// jumpOrCall lifts JAL, JALR and their pseudo forms. JAL with the zero
// destination register is an unconditional jump; otherwise it is a call.
func (l *lifter) jumpOrCall(ins instruction) {
	name := opName(ins.inst.Op)
	arguments := args(ins)
	switch name {
	case "jal":
		target, ok := branchTarget(ins)
		if !ok {
			l.unsupported(ins)
			return
		}
		if len(arguments) == 0 {
			l.unsupported(ins)
			return
		}
		destination := ""
		if len(arguments) > 0 {
			destination, _, _ = registerName(argRegister(arguments[0]))
		}
		if destination == "" || destination == "x0" {
			if block, ok := l.blockIDs[target]; ok {
				l.emit(core.OpJump, nil, nil, []core.BlockID{block}, core.EffectNone, ins.address)
				return
			}
			l.emit(core.OpJump, []core.Operand{pointerOperand(target, l.profile.Bits)}, nil, nil, core.EffectUnknown, ins.address)
			return
		}
		l.emit(core.OpCall, []core.Operand{pointerOperand(target, l.profile.Bits)}, nil, nil,
			core.EffectCall|core.EffectMayTrap|core.EffectUnknown, ins.address)
		clear(l.auipc)
		l.writeRegister(ins.address, destination, l.profile.Bits, l.constant(ins.address, ins.address+uint64(ins.size), l.profile.Bits))
	case "c.jalr":
		if len(arguments) == 0 {
			l.unsupported(ins)
			return
		}
		base, _, ok := registerName(argRegister(arguments[0]))
		if !ok || base == "" {
			l.unsupported(ins)
			return
		}
		if baseAddr, ok := l.auipc[base]; ok {
			target := baseAddr &^ 1
			l.emit(core.OpCall, []core.Operand{pointerOperand(target, l.profile.Bits)}, nil, nil,
				core.EffectCall|core.EffectMayTrap|core.EffectUnknown, ins.address)
			clear(l.auipc)
			l.writeRegister(ins.address, "x1", l.profile.Bits, l.constant(ins.address, ins.address+uint64(ins.size), l.profile.Bits))
			return
		}
		pointer := l.addressFromBase(ins, base, 0)
		l.emit(core.OpCall, []core.Operand{l.value(l.pointerFrom(ins.address, pointer))}, nil, nil,
			core.EffectCall|core.EffectMayTrap|core.EffectUnknown, ins.address)
		clear(l.auipc)
		l.writeRegister(ins.address, "x1", l.profile.Bits, l.constant(ins.address, ins.address+uint64(ins.size), l.profile.Bits))
	case "c.jr", "jr":
		if len(arguments) == 0 {
			l.unsupported(ins)
			return
		}
		base, _, ok := registerName(argRegister(arguments[0]))
		if !ok || base == "" {
			l.unsupported(ins)
			return
		}
		if baseAddr, ok := l.auipc[base]; ok {
			target := baseAddr &^ 1
			if block, ok := l.blockIDs[target]; ok {
				l.emit(core.OpJump, nil, nil, []core.BlockID{block}, core.EffectNone, ins.address)
				return
			}
			l.emit(core.OpJump, []core.Operand{pointerOperand(target, l.profile.Bits)}, nil, nil, core.EffectUnknown, ins.address)
			return
		}
		if base == "x1" {
			l.emit(core.OpReturn, nil, nil, nil, core.EffectMayTrap|core.EffectUnknown, ins.address)
			return
		}
		pointer := l.addressFromBase(ins, base, 0)
		l.emit(core.OpJump, []core.Operand{l.value(l.pointerFrom(ins.address, pointer))}, nil, nil, core.EffectUnknown, ins.address)
	case "j", "c.j", "tail":
		target, ok := branchTarget(ins)
		if !ok {
			l.unsupported(ins)
			return
		}
		if block, ok := l.blockIDs[target]; ok {
			l.emit(core.OpJump, nil, nil, []core.BlockID{block}, core.EffectNone, ins.address)
			return
		}
		l.emit(core.OpJump, []core.Operand{pointerOperand(target, l.profile.Bits)}, nil, nil, core.EffectUnknown, ins.address)
	case "c.jal", "call":
		target, ok := branchTarget(ins)
		if !ok {
			l.unsupported(ins)
			return
		}
		l.emit(core.OpCall, []core.Operand{pointerOperand(target, l.profile.Bits)}, nil, nil,
			core.EffectCall|core.EffectMayTrap|core.EffectUnknown, ins.address)
		clear(l.auipc)
		l.writeRegister(ins.address, "x1", l.profile.Bits, l.constant(ins.address, ins.address+uint64(ins.size), l.profile.Bits))
	case "ret":
		l.emit(core.OpReturn, nil, nil, nil, core.EffectMayTrap|core.EffectUnknown, ins.address)
	case "jalr":
		if len(arguments) < 2 {
			l.unsupported(ins)
			return
		}
		destination, _, _ := registerName(argRegister(arguments[0]))
		// JALR <rd>, <rs1>, <imm>: the base and the displacement are packed
		// into one RegOffset operand.
		base, displacement, ok := memoryOperand(arguments[1])
		if !ok {
			l.unsupported(ins)
			return
		}
		if baseAddr, ok := l.auipc[base]; ok {
			target := uint64(int64(baseAddr)+displacement) &^ 1
			if destination == "" || destination == "x0" {
				if block, ok := l.blockIDs[target]; ok {
					l.emit(core.OpJump, nil, nil, []core.BlockID{block}, core.EffectNone, ins.address)
					return
				}
				l.emit(core.OpJump, []core.Operand{pointerOperand(target, l.profile.Bits)}, nil, nil, core.EffectUnknown, ins.address)
				return
			}
			l.emit(core.OpCall, []core.Operand{pointerOperand(target, l.profile.Bits)}, nil, nil,
				core.EffectCall|core.EffectMayTrap|core.EffectUnknown, ins.address)
			clear(l.auipc)
			l.writeRegister(ins.address, destination, l.profile.Bits, l.constant(ins.address, ins.address+uint64(ins.size), l.profile.Bits))
			return
		}
		pointer := l.addressFromBase(ins, base, displacement)
		if destination == "" || destination == "x0" {
			if base == "x1" && displacement == 0 {
				l.emit(core.OpReturn, nil, nil, nil, core.EffectMayTrap|core.EffectUnknown, ins.address)
				return
			}
			l.emit(core.OpJump, []core.Operand{l.value(l.pointerFrom(ins.address, pointer))}, nil, nil, core.EffectUnknown, ins.address)
			return
		}
		l.emit(core.OpCall, []core.Operand{l.value(l.pointerFrom(ins.address, pointer))}, nil, nil,
			core.EffectCall|core.EffectMayTrap|core.EffectUnknown, ins.address)
		clear(l.auipc)
		l.writeRegister(ins.address, destination, l.profile.Bits, l.constant(ins.address, ins.address+uint64(ins.size), l.profile.Bits))
	default:
		l.unsupported(ins)
	}
}

func pointerOperand(value uint64, bits uint16) core.Operand {
	return core.Operand{
		Kind:    core.OperandConstant,
		Type:    core.ValueType{Kind: core.TypePointer, Bits: bits},
		Literal: literal(value, bits),
	}
}

// system lifts the environment calls and fences. None of them carry a data
// result the decompiler models.
func (l *lifter) system(ins instruction) {
	name := opName(ins.inst.Op)
	if name == "ecall" {
		// Linux RISC-V syscall ABI: a7 (x17) = nr, a0..a5 (x10..x15) = args, a0 (x10) = return.
		bits := l.profile.Bits
		sym := "riscv.ecall"
		if bits == 32 {
			sym = "riscv.ecall32"
		}
		nr := l.readRegister(ins.address, "x17", bits)
		a0 := l.readRegister(ins.address, "x10", bits)
		a1 := l.readRegister(ins.address, "x11", bits)
		a2 := l.readRegister(ins.address, "x12", bits)
		a3 := l.readRegister(ins.address, "x13", bits)
		a4 := l.readRegister(ins.address, "x14", bits)
		a5 := l.readRegister(ins.address, "x15", bits)
		ret := l.operation(ins, core.OpIntrinsic, []core.Operand{
			symbolOperand(sym),
			l.value(nr), l.value(a0), l.value(a1), l.value(a2),
			l.value(a3), l.value(a4), l.value(a5),
		}, bits, core.EffectCall|core.EffectReadMemory|core.EffectWriteMemory|core.EffectMayTrap|core.EffectUnknown)
		l.writeRegister(ins.address, "x10", bits, ret)
		return
	}
	effects := core.EffectUnknown
	switch name {
	case "ebreak", "mret", "sret", "uret":
		effects |= core.EffectCall | core.EffectMayTrap
	case "fence", "fence.i", "fence.tso", "sfence.vma":
		effects |= core.EffectReadMemory | core.EffectWriteMemory
	case "csrrw", "csrrs", "csrrc", "csrrwi", "csrrsi", "csrrci":
		bits := l.profile.Bits
		operands := []core.Operand{symbolOperand("riscv." + name)}
		arguments := args(ins)
		var dst string
		if len(arguments) > 0 {
			if name, _, ok := registerName(argRegister(arguments[0])); ok {
				dst = name
			}
		}
		for _, arg := range arguments[min(1, len(arguments)):] {
			if op, ok := l.readOperand(ins, arg); ok {
				operands = append(operands, l.value(op))
			} else if csr, ok := arg.(riscv64asm.CSR); ok {
				operands = append(operands, l.value(l.constant(ins.address, uint64(csr), bits)))
			}
		}
		if dst != "" && !isZeroRegister(dst) {
			res := l.operation(ins, core.OpIntrinsic, operands, bits, core.EffectReadRegister|core.EffectWriteRegister|core.EffectUnknown)
			l.writeRegister(ins.address, dst, bits, res)
			return
		}
		l.emit(core.OpIntrinsic, operands, nil, nil, core.EffectReadRegister|core.EffectWriteRegister|core.EffectUnknown, ins.address)
		return
	}
	l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("riscv." + name)}, nil, nil, effects, ins.address)
	if name == "ebreak" {
		l.emit(core.OpTrap, []core.Operand{symbolOperand("riscv." + name)}, nil, nil,
			core.EffectMayTrap|core.EffectUnknown, ins.address)
	}
}

// atomic lifts the AMO instructions. The destination receives the previous
// memory value; the source is folded into memory. The ordering is not modeled.
func (l *lifter) atomic(ins instruction) {
	arguments := args(ins)
	if len(arguments) != 3 {
		l.unsupported(ins)
		return
	}
	destination, _, ok := registerName(argRegister(arguments[0]))
	if !ok {
		l.unsupported(ins)
		return
	}
	source, ok := l.readOperand(ins, arguments[1])
	if !ok {
		l.unsupported(ins)
		return
	}
	base, displacement, ok := memoryOperand(arguments[2])
	if !ok {
		l.unsupported(ins)
		return
	}
	pointer := l.addressFromBase(ins, base, displacement)
	width := accessWidth(ins.inst.Op, l.profile)
	result := l.operation(ins, core.OpIntrinsic, []core.Operand{
		symbolOperand("riscv." + opName(ins.inst.Op)),
		l.value(l.pointerFrom(ins.address, pointer)),
		l.value(source),
	}, width, core.EffectReadMemory|core.EffectWriteMemory|core.EffectAtomic|core.EffectUnknown)
	l.writeRegister(ins.address, destination, l.profile.Bits, result)
}

// float lifts one floating-point instruction as an opaque vector operation: the
// destination register receives a value, the sources are read, and the lane
// semantics stay unmodeled.
func (l *lifter) float(ins instruction) {
	operands := []core.Operand{symbolOperand("riscv." + opName(ins.inst.Op))}
	var results []core.Value
	effects := core.EffectNone
	for index, arg := range ins.inst.Args {
		if arg == nil {
			break
		}
		if reg, ok := arg.(riscv64asm.Reg); ok {
			name, _, ok := registerName(reg)
			if !ok {
				continue
			}
			bits := uint16(64)
			if l.profile.Bits == 32 {
				bits = 32
			}
			if index == 0 {
				value := l.newValue(core.TypeFloat, bits)
				results = append(results, value)
				operands = append(operands, core.Operand{Kind: core.OperandRegister, Type: value.Type, Name: name})
				effects |= core.EffectWriteRegister
				continue
			}
			operands = append(operands, core.Operand{
				Kind: core.OperandRegister,
				Type: core.ValueType{Kind: core.TypeFloat, Bits: bits},
				Name: name,
			})
			effects |= core.EffectReadRegister
			continue
		}
		if operand, ok := l.rawOperand(ins, index, arg); ok {
			operands = append(operands, operand)
		}
	}
	l.emit(core.OpIntrinsic, operands, results, nil, effects|core.EffectUnknown, ins.address)
}
