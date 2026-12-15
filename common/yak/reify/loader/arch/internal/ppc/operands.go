package ppc

import (
	"fmt"
	"strings"

	"golang.org/x/arch/ppc64/ppc64asm"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// readOperand reads one register or immediate operand as a value.
func (l *lifter) readOperand(ins instruction, arg ppc64asm.Arg) (core.ValueID, bool) {
	if reg, ok := arg.(ppc64asm.Reg); ok {
		name, _, ok := registerName(reg)
		if !ok {
			return 0, false
		}
		if isFloatRegister(name) || isVectorRegister(name) {
			return 0, false
		}
		return l.readRegister(ins.address, name, l.profile.Bits), true
	}
	if value, ok := signedImmediate(arg); ok {
		return l.constant(ins.address, uint64(value), l.profile.Bits), true
	}
	return 0, false
}

// arithmetic lifts the integer ALU instructions. The destination is the first
// register operand; the inputs follow.
func (l *lifter) arithmetic(ins instruction) (core.ValueID, bool) {
	name := normalize(opName(ins.inst.Op))
	arguments := args(ins)
	bits := l.profile.Bits

	switch name {
	case "li", "lis", "mr":
		if len(arguments) < 2 {
			return 0, false
		}
		destination, ok := l.destinationName(arguments[0])
		if !ok {
			return 0, false
		}
		value, ok := l.readOperand(ins, arguments[1])
		if !ok {
			return 0, false
		}
		if name == "lis" {
			value = l.operation(ins, core.OpShl, []core.Operand{l.value(value), l.value(l.constant(ins.address, 16, bits))}, bits, core.EffectNone)
		}
		l.writeRegister(ins.address, destination, bits, value)
		return value, true
	case "nop":
		l.emit(core.OpNop, nil, nil, nil, core.EffectNone, ins.address)
		return 0, true
	case "cmpwi", "cmpdi", "cmplwi", "cmpldi", "cmpw", "cmpd", "cmplw", "cmpld":
		return l.compare(ins, name)
	case "extsb", "extsh", "extsw", "extswsli", "cntlzw", "cntlzd", "cnttzd", "popcntd", "popcntw":
		return l.unary(ins, name)
	case "mfspr", "mtspr", "mfcr", "mtcrf", "mfctr", "mtctr", "mflr", "mtlr", "mfxer", "mtxer":
		return l.specialRegister(ins, name)
	case "rlwinm", "rlwimi", "rldicl", "rldicr", "rldic", "rldimi", "rlwnm", "rldcl", "rldcr":
		return l.rotateMask(ins, name)
	case "isel":
		return l.selectInstruction(ins)
	}

	if normalize(name) == "or" && len(arguments) == 3 && arguments[1] == arguments[2] {
		// or rA, rS, rS is the canonical register move on PowerPC. Keeping it
		// as a bitwise OR makes every later address look like a value it is not.
		return l.moveRegister(ins, arguments[0], arguments[1])
	}
	if name == "neg" {
		if len(arguments) < 2 {
			return 0, false
		}
		destination, ok := l.destinationName(arguments[0])
		if !ok {
			return 0, false
		}
		src, ok := l.readOperand(ins, arguments[1])
		if !ok {
			return 0, false
		}
		result := l.operation(ins, core.OpNeg, []core.Operand{l.value(src)}, bits, core.EffectNone)
		l.writeRegister(ins.address, destination, bits, result)
		return result, true
	}
	kind, ok := binaryOpcode(name)
	if !ok {
		return 0, false
	}
	if len(arguments) < 2 {
		return 0, false
	}
	destination, ok := l.destinationName(arguments[0])
	if !ok {
		return 0, false
	}
	var left core.ValueID
	if (name == "addi" || name == "addis") && isR0Arg(arguments[1]) {
		// PowerPC addi/addis with RA=r0 uses literal 0 instead of register r0
		// (this is the encoding of li / lis).
		left = l.constant(ins.address, 0, bits)
	} else {
		left, ok = l.readOperand(ins, arguments[1])
		if !ok {
			return 0, false
		}
	}
	var right core.ValueID
	if len(arguments) >= 3 {
		right, ok = l.readOperand(ins, arguments[2])
		if !ok {
			return 0, false
		}
		if shiftedImmediate(name) {
			// The "is" forms carry the high half of a 32-bit constant: addis,
			// andis, oris and xoris all shift their immediate left by sixteen.
			right = l.operation(ins, core.OpShl, []core.Operand{l.value(right), l.value(l.constant(ins.address, 16, bits))}, bits, core.EffectNone)
		}
	} else if name == "subfze" || name == "subfme" {
		right = l.constant(ins.address, 0, bits)
	} else {
		right = left
	}
	switch name {
	case "subf", "subfc", "subfe", "subfic", "subfme", "subfze":
		// PowerPC subf* computes RB - RA (or SI - RA), not RA - RB.
		left, right = right, left
	case "andc", "orc":
		// andc = RA & ~RB, orc = RA | ~RB.
		right = l.operation(ins, core.OpNot, []core.Operand{l.value(right)}, bits, core.EffectNone)
	}
	result := l.operation(ins, kind, []core.Operand{l.value(left), l.value(right)}, bits, core.EffectNone)
	if name == "nor" || name == "eqv" {
		// nor = ~(RA | RB), eqv = ~(RA ^ RB).
		result = l.operation(ins, core.OpNot, []core.Operand{l.value(result)}, bits, core.EffectNone)
	}
	l.writeRegister(ins.address, destination, bits, result)
	return result, true
}

func isR0Arg(arg ppc64asm.Arg) bool {
	reg, ok := arg.(ppc64asm.Reg)
	return ok && reg == ppc64asm.R0
}

// shiftedImmediate reports whether one mnemonic shifts its immediate left by
// sixteen bits. PowerPC spells those forms with a trailing "is".
func shiftedImmediate(name string) bool {
	switch name {
	case "addis", "andis", "oris", "xoris":
		return true
	}
	return false
}

// destinationName returns the register name of one destination operand.
func (l *lifter) destinationName(arg ppc64asm.Arg) (string, bool) {
	reg, ok := arg.(ppc64asm.Reg)
	if !ok {
		return "", false
	}
	name, _, ok := registerName(reg)
	return name, ok
}

// unary lifts the sign-extension and bit-count instructions.
func (l *lifter) unary(ins instruction, name string) (core.ValueID, bool) {
	arguments := args(ins)
	if len(arguments) != 2 {
		return 0, false
	}
	destination, ok := l.destinationName(arguments[0])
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
	case "extsb", "extsh", "extsw":
		result = l.operation(ins, core.OpSignExtend, []core.Operand{l.value(value)}, bits, core.EffectNone)
	default:
		result = l.operation(ins, core.OpIntrinsic, []core.Operand{
			symbolOperand("ppc." + name), l.value(value),
		}, bits, core.EffectNone)
	}
	l.writeRegister(ins.address, destination, bits, result)
	return result, true
}

// compare lifts the compare instructions. The result is written to the
// condition register, which the conditional branches read.
func (l *lifter) compare(ins instruction, name string) (core.ValueID, bool) {
	arguments := args(ins)
	if len(arguments) < 2 {
		return 0, false
	}
	index := 0
	fieldName := "cr0"
	if reg, ok := arguments[0].(ppc64asm.CondReg); ok {
		fieldName = "cr" + conditionIndex(reg)
		index = 1
	}
	if len(arguments) < index+2 {
		return 0, false
	}
	left, ok := l.readOperand(ins, arguments[index])
	if !ok {
		return 0, false
	}
	right, ok := l.readOperand(ins, arguments[index+1])
	if !ok {
		return 0, false
	}
	result := l.operation(ins, core.OpIntrinsic, []core.Operand{
		symbolOperand("flags." + name), l.value(left), l.value(right),
	}, 32, core.EffectWriteRegister)
	l.writeRegister(ins.address, fieldName, 32, result)
	l.flagsValue = result
	l.hasFlagsValue = true
	return result, true
}

// conditionIndex renders the CR field number of a condition operand.
func conditionIndex(reg ppc64asm.CondReg) string {
	text := reg.String()
	if len(text) == 0 {
		return "0"
	}
	return text[len(text)-1:]
}

func binaryOpcode(name string) (core.Opcode, bool) {
	switch normalize(name) {
	case "add", "addi", "addis", "addc", "adde", "addme", "addze", "addic":
		return core.OpAdd, true
	case "subf", "subfc", "subfe", "subfic", "subfme", "subfze", "neg":
		return core.OpSub, true
	case "and", "andi", "andis", "andc":
		return core.OpAnd, true
	case "or", "ori", "oris", "orc", "nor":
		return core.OpOr, true
	case "xor", "xori", "xoris", "eqv":
		return core.OpXor, true
	case "slw", "sld", "sla", "slwi", "sldi":
		return core.OpShl, true
	case "sraw", "srawi", "srad", "sradi":
		return core.OpAShr, true
	case "srw", "srd", "srwi", "srdi":
		return core.OpLShr, true
	case "mulld", "mullw", "mulli":
		return core.OpMul, true
	case "mulhd", "mulhdu", "mulhw", "mulhwu":
		return core.OpIntrinsic, true
	case "divd", "divw":
		return core.OpSDiv, true
	case "divdu", "divwu":
		return core.OpUDiv, true
	case "fadd", "fadds", "fsub", "fsubs", "fmul", "fmuls", "fdiv", "fdivs":
		return core.OpIntrinsic, true
	}
	return "", false
}

// call lifts BL and its variants: the link register receives the return address.
func (l *lifter) call(ins instruction) {
	target, ok := branchTarget(ins)
	if ok {
		l.emit(core.OpCall, []core.Operand{pointerOperand(target, l.profile.Bits)}, nil, nil,
			core.EffectCall|core.EffectMayTrap|core.EffectUnknown, ins.address)
	} else {
		// bctrl/bcctrl dispatch through CTR; blrl/bclrl dispatch through LR.
		regName := "ctr"
		if name := normalize(opName(ins.inst.Op)); name == "blrl" || name == "bclrl" {
			regName = "lr"
		}
		value := l.pointerFrom(ins.address, l.readRegister(ins.address, regName, l.profile.Bits))
		l.emit(core.OpCall, []core.Operand{l.value(value)}, nil, nil,
			core.EffectCall|core.EffectMayTrap|core.EffectUnknown, ins.address)
	}
	l.writeRegister(ins.address, "lr", l.profile.Bits, l.constant(ins.address, ins.address+uint64(ins.size), l.profile.Bits))
}

// branch lifts BC and the decrement-count forms: the condition register decides
// the successor.
func (l *lifter) branch(ins instruction) {
	target, ok := branchTarget(ins)
	if !ok {
		l.unsupported(ins)
		return
	}
	name := opName(ins.inst.Op)
	targets := []core.BlockID{}
	if block, ok := l.blockIDs[target]; ok {
		targets = append(targets, block)
	}
	next := ins.address + uint64(ins.size)
	if block, ok := l.blockIDs[next]; ok && !containsBlock(targets, block) {
		targets = append(targets, block)
	}
	// A branch names the condition register bit it tests. Without that bit the
	// condition reads as the whole compare result, which is what the lifted value
	// carries anyway.
	symbol := "ppc.branch." + name
	if cc, ok := branchConditionCode(ins); ok {
		symbol = core.ConditionIntrinsicPrefix + cc
	}
	// A branch that ignores the condition register has one successor. Listing the
	// instruction after it as a second successor invents a condition the program
	// never tests.
	if len(targets) == 1 {
		l.emit(core.OpJump, nil, nil, targets[:1], core.EffectNone, ins.address)
		return
	}
	if unconditionalBranch(ins, name) {
		// An unconditional branch never falls through. Reporting the following
		// block as a second successor invents an edge the program does not take,
		// and a two-target jump has no static successor in the SSA layer.
		if len(targets) > 0 {
			l.emit(core.OpJump, nil, nil, targets[:1], core.EffectNone, ins.address)
			return
		}
		// An unconditional branch whose target lies outside the decoded region has
		// no successor to record. Emitting the jump without a target keeps the
		// control transfer visible; slicing an empty list would panic.
		l.emit(core.OpJump, nil, nil, targets, core.EffectUnknown, ins.address)
		return
	}
	condition := l.newValue(core.TypeInteger, 1)
	// Name the comparison itself when this block made one. The condition register
	// read loses the comparison once the value crosses a block boundary, so it is
	// only the fallback.
	var flags core.ValueID
	if l.hasFlagsValue {
		flags = l.flagsValue
	} else {
		flags = l.readRegister(ins.address, "cr0", 32)
	}
	l.emit(core.OpIntrinsic, []core.Operand{
		symbolOperand(symbol),
		l.value(flags),
	}, []core.Value{condition}, nil, core.EffectReadRegister|core.EffectUnknown, ins.address)
	effects := core.EffectNone
	if len(targets) == 0 {
		effects = core.EffectUnknown
	}
	l.emit(core.OpBranch, []core.Operand{l.value(condition.ID)}, nil, targets, effects, ins.address)
}

// jump lifts B and BA.
func (l *lifter) jump(ins instruction) {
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
}

func pointerOperand(value uint64, bits uint16) core.Operand {
	return core.Operand{
		Kind:    core.OperandConstant,
		Type:    core.ValueType{Kind: core.TypePointer, Bits: bits},
		Literal: literal(value, bits),
	}
}

// returnInstruction lifts blr and bclr. Unconditional blr/bclr 20 emits
// OpReturn; conditional bclr (e.g. beqlr, bnelr) emits a conditional branch
// to a synthetic return block so the fallthrough path stays intact.
func (l *lifter) returnInstruction(ins instruction, name string) {
	if name == "blr" || name == "blrl" || unconditionalBranch(ins, name) {
		l.emit(core.OpReturn, nil, nil, nil, core.EffectMayTrap|core.EffectUnknown, ins.address)
		return
	}
	symbol := "ppc.branch." + name
	if cc, ok := branchConditionCode(ins); ok {
		symbol = core.ConditionIntrinsicPrefix + cc
	}
	condition := l.newValue(core.TypeInteger, 1)
	var flags core.ValueID
	if l.hasFlagsValue {
		flags = l.flagsValue
	} else {
		flags = l.readRegister(ins.address, "cr0", 32)
	}
	l.emit(core.OpIntrinsic, []core.Operand{
		symbolOperand(symbol),
		l.value(flags),
	}, []core.Value{condition}, nil, core.EffectReadRegister|core.EffectUnknown, ins.address)
	l.nextBlockID++
	retBlockID := l.nextBlockID
	l.extraBlocks = append(l.extraBlocks, core.Block{
		ID:      retBlockID,
		Address: ins.address,
		Instructions: []core.Instruction{{
			Kind:    core.OpReturn,
			Effects: core.EffectMayTrap | core.EffectUnknown,
			Address: ins.address,
			Size:    uint32(ins.size),
		}},
	})
	targets := []core.BlockID{retBlockID}
	next := ins.address + uint64(ins.size)
	if block, ok := l.blockIDs[next]; ok {
		targets = append(targets, block)
	}
	l.emit(core.OpBranch, []core.Operand{l.value(condition.ID)}, nil, targets, core.EffectNone, ins.address)
}

// memoryAddress computes the effective address for D-form (<rt>, <disp>, <ra>)
// and X-form indexed (<rt>, <ra>, <rb>) loads and stores, honoring RA=r0 as
// literal 0 on non-update forms.
func (l *lifter) memoryAddress(ins instruction, arguments []ppc64asm.Arg) (pointer core.ValueID, base string, ok bool) {
	if len(arguments) < 2 {
		return 0, "", false
	}
	update := hasUpdate(ins.inst.Op)
	if disp, isImm := signedImmediate(arguments[1]); isImm {
		if len(arguments) < 3 {
			return 0, "", false
		}
		base, ok = l.destinationName(arguments[2])
		if !ok {
			return 0, "", false
		}
		if base == "r0" && !update {
			return l.pointerConstant(ins.address, uint64(disp)), base, true
		}
		return l.addressFromBase(ins, base, disp), base, true
	}
	base, ok = l.destinationName(arguments[1])
	if !ok {
		return 0, "", false
	}
	// X-form indexed: <rt>, <ra>, <rb> -> EA = (ra==r0 ? 0 : ra) + rb.
	if len(arguments) >= 3 {
		if indexReg, idxOK := l.destinationName(arguments[2]); idxOK {
			idxVal := l.readRegister(ins.address, indexReg, l.profile.Bits)
			if base == "r0" && !update {
				return l.pointerFrom(ins.address, idxVal), base, true
			}
			basePtr := l.pointerFrom(ins.address, l.readRegister(ins.address, base, l.profile.Bits))
			return l.addAddress(ins, basePtr, idxVal), base, true
		}
	}
	if base == "r0" && !update {
		return l.pointerConstant(ins.address, 0), base, true
	}
	return l.addressFromBase(ins, base, 0), base, true
}

func isSignExtendingLoad(op ppc64asm.Op) bool {
	name := opName(op)
	return strings.HasPrefix(name, "lha") || strings.HasPrefix(name, "lwa")
}

// load lifts the integer and floating-point loads. The operand order is
// <rt>, <displacement>, <ra> (D-form) or <rt>, <ra>, <rb> (X-form indexed).
func (l *lifter) load(ins instruction) {
	arguments := args(ins)
	if len(arguments) < 2 {
		l.unsupported(ins)
		return
	}
	destination, ok := l.destinationName(arguments[0])
	if !ok {
		l.unsupported(ins)
		return
	}
	pointer, base, ok := l.memoryAddress(ins, arguments)
	if !ok {
		l.unsupported(ins)
		return
	}
	width := accessWidth(ins.inst.Op, l.profile)
	if hasUpdate(ins.inst.Op) {
		l.writeRegister(ins.address, base, l.profile.Bits, pointer)
	}
	if isFloatRegister(destination) || isVectorRegister(destination) {
		value := l.newValue(core.TypeFloat, width)
		l.emit(core.OpLoad, []core.Operand{l.value(pointer)}, []core.Value{value}, nil, core.EffectReadMemory, ins.address)
		l.emit(core.OpWriteRegister, []core.Operand{
			{Kind: core.OperandRegister, Type: value.Type, Name: destination},
			l.value(value.ID),
		}, nil, nil, core.EffectWriteRegister, ins.address)
		return
	}
	value := l.loadValue(ins.address, pointer, width)
	if width < l.profile.Bits {
		ext := core.OpZeroExtend
		if isSignExtendingLoad(ins.inst.Op) {
			ext = core.OpSignExtend
		}
		value = l.operation(ins, ext, []core.Operand{l.value(value)}, l.profile.Bits, core.EffectNone)
	}
	l.writeRegister(ins.address, destination, l.profile.Bits, value)
}

// store lifts the integer and floating-point stores.
func (l *lifter) store(ins instruction) {
	arguments := args(ins)
	if len(arguments) < 2 {
		l.unsupported(ins)
		return
	}
	source, ok := l.destinationName(arguments[0])
	if !ok {
		l.unsupported(ins)
		return
	}
	pointer, base, ok := l.memoryAddress(ins, arguments)
	if !ok {
		l.unsupported(ins)
		return
	}
	if hasUpdate(ins.inst.Op) {
		// A store-update form writes the computed address back into the base
		// register. Without the write-back the frame cannot be seen at all,
		// because the prologue allocates with stdu.
		l.writeRegister(ins.address, base, l.profile.Bits, pointer)
	}
	if isFloatRegister(source) || isVectorRegister(source) {
		value := l.newValue(core.TypeFloat, accessWidth(ins.inst.Op, l.profile))
		l.emit(core.OpReadRegister, []core.Operand{{
			Kind: core.OperandRegister,
			Type: value.Type,
			Name: source,
		}}, []core.Value{value}, nil, core.EffectReadRegister, ins.address)
		l.storeValue(ins.address, pointer, value.ID)
		return
	}
	value := l.readRegister(ins.address, source, l.profile.Bits)
	l.storeValue(ins.address, pointer, value)
}

// accessWidth returns the memory access width of one load or store.
func accessWidth(op ppc64asm.Op, profile Profile) uint16 {
	name := opName(op)
	switch {
	case strings.HasPrefix(name, "lb"), strings.HasPrefix(name, "stb"):
		return 8
	case strings.HasPrefix(name, "lh"), strings.HasPrefix(name, "sth"):
		return 16
	case strings.HasPrefix(name, "lw"), strings.HasPrefix(name, "stw"):
		return 32
	case strings.HasPrefix(name, "ld"), strings.HasPrefix(name, "std"):
		return 64
	}
	return profile.Bits
}

// system lifts synchronization, trap and cache-control instructions.
func (l *lifter) system(ins instruction) {
	name := opName(ins.inst.Op)
	if name == "sc" {
		bits := l.profile.Bits
		nr := l.readRegister(ins.address, "r0", bits)
		a0 := l.readRegister(ins.address, "r3", bits)
		a1 := l.readRegister(ins.address, "r4", bits)
		a2 := l.readRegister(ins.address, "r5", bits)
		a3 := l.readRegister(ins.address, "r6", bits)
		a4 := l.readRegister(ins.address, "r7", bits)
		a5 := l.readRegister(ins.address, "r8", bits)
		ret := l.operation(ins, core.OpIntrinsic, []core.Operand{
			symbolOperand("ppc.sc"),
			l.value(nr), l.value(a0), l.value(a1), l.value(a2),
			l.value(a3), l.value(a4), l.value(a5),
		}, bits, core.EffectCall|core.EffectReadMemory|core.EffectWriteMemory|core.EffectMayTrap|core.EffectUnknown)
		l.writeRegister(ins.address, "r3", bits, ret)
		crZero := l.constant(ins.address, 0, 32)
		l.writeRegister(ins.address, "cr0", 32, crZero)
		return
	}
	effects := core.EffectUnknown
	switch name {
	case "trap", "tw", "td", "twi", "tdi":
		effects |= core.EffectMayTrap | core.EffectCall
	case "sync", "lwsync", "isync", "eieio":
		effects |= core.EffectReadMemory | core.EffectWriteMemory
	}
	l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("ppc." + name)}, nil, nil, effects, ins.address)
}

// vector lifts one floating-point or vector instruction as an opaque register
// operation: the destination receives a value, the sources are read, and the
// lane semantics stay unmodeled.
func (l *lifter) vector(ins instruction) {
	operands := []core.Operand{symbolOperand("ppc." + opName(ins.inst.Op))}
	var results []core.Value
	effects := core.EffectNone
	for index, arg := range ins.inst.Args {
		if arg == nil {
			break
		}
		reg, ok := arg.(ppc64asm.Reg)
		if !ok {
			if operand, ok := l.rawOperand(ins, index, arg); ok {
				operands = append(operands, operand)
			}
			continue
		}
		name, _, ok := registerName(reg)
		if !ok {
			continue
		}
		if index == 0 {
			value := l.newValue(core.TypeFloat, l.profile.Bits)
			results = append(results, value)
			operands = append(operands, core.Operand{Kind: core.OperandRegister, Type: value.Type, Name: name})
			effects |= core.EffectWriteRegister
			continue
		}
		operands = append(operands, core.Operand{
			Kind: core.OperandRegister,
			Type: core.ValueType{Kind: core.TypeFloat, Bits: l.profile.Bits},
			Name: name,
		})
		effects |= core.EffectReadRegister
	}
	l.emit(core.OpIntrinsic, operands, results, nil, effects|core.EffectUnknown, ins.address)
}

// specialRegister lifts the SPR file accesses. The SPR numbers are
// architectural: 1 is XER, 8 is LR, 9 is CTR, and reads and writes are
// explicit so the data flow stays visible.
func (l *lifter) specialRegister(ins instruction, name string) (core.ValueID, bool) {
	arguments := args(ins)
	bits := l.profile.Bits
	switch name {
	case "mfspr", "mtspr":
		if len(arguments) != 2 {
			return 0, false
		}
		if name == "mfspr" {
			destination, ok := l.destinationName(arguments[0])
			if !ok {
				return 0, false
			}
			spr, ok := argumentSprNumber(arguments[1])
			if !ok {
				return 0, false
			}
			if l.hasPushedPC && sprName(spr) == "lr" {
				// The branch just before this read pushed the address of the
				// instruction after it; the link register holds that constant.
				l.hasPushedPC = false
				value := l.pointerConstant(ins.address, l.pushedPC)
				l.writeRegister(ins.address, destination, bits, value)
				return value, true
			}
			value := l.readRegister(ins.address, sprName(spr), bits)
			l.writeRegister(ins.address, destination, bits, value)
			return value, true
		}
		spr, ok := argumentSprNumber(arguments[0])
		if !ok {
			return 0, false
		}
		value, ok := l.readOperand(ins, arguments[1])
		if !ok {
			return 0, false
		}
		l.writeRegister(ins.address, sprName(spr), bits, value)
		return value, true
	case "mfcr":
		if len(arguments) != 1 {
			return 0, false
		}
		destination, ok := l.destinationName(arguments[0])
		if !ok {
			return 0, false
		}
		value := l.readRegister(ins.address, "cr", 32)
		l.writeRegister(ins.address, destination, bits, value)
		return value, true
	case "mtcrf":
		if len(arguments) < 2 {
			return 0, false
		}
		value, ok := l.readOperand(ins, arguments[1])
		if !ok {
			return 0, false
		}
		l.writeRegister(ins.address, "cr", 32, value)
		return value, true
	case "mflr":
		value := l.readRegister(ins.address, "lr", bits)
		if len(arguments) > 0 {
			if destination, ok := l.destinationName(arguments[0]); ok {
				l.writeRegister(ins.address, destination, bits, value)
			}
		}
		return value, true
	case "mtlr":
		if len(arguments) > 0 {
			if value, ok := l.readOperand(ins, arguments[0]); ok {
				l.writeRegister(ins.address, "lr", bits, value)
				return value, true
			}
		}
		return 0, false
	}
	// The remaining special registers are opaque.
	operands := []core.Operand{symbolOperand("ppc." + name)}
	for _, arg := range arguments {
		if operand, ok := l.rawOperand(ins, 0, arg); ok {
			operands = append(operands, operand)
		}
	}
	l.emit(core.OpIntrinsic, operands, nil, nil, core.EffectUnknown, ins.address)
	return 0, true
}

// argumentSprNumber extracts the SPR number from one operand.
func argumentSprNumber(arg ppc64asm.Arg) (int, bool) {
	value, ok := arg.(ppc64asm.SpReg)
	if !ok {
		return 0, false
	}
	return spprNumber(value), true
}

// spprNumber reads the SPR number from its printed form.
func spprNumber(value ppc64asm.SpReg) int {
	text := value.String()
	number := 0
	for _, current := range text {
		if current < '0' || current > '9' {
			continue
		}
		number = number*10 + int(current-'0')
	}
	return number
}

// sprName maps the architectural SPR numbers to register names.
func sprName(number int) string {
	switch number {
	case 1:
		return "xer"
	case 8:
		return "lr"
	case 9:
		return "ctr"
	default:
		return fmt.Sprintf("spr%d", number)
	}
}

// rotateMask lifts the rotate-and-mask family. The mask is a bit range, so the
// operation keeps its positions and stays an intrinsic.
func (l *lifter) rotateMask(ins instruction, name string) (core.ValueID, bool) {
	arguments := args(ins)
	if len(arguments) < 3 {
		return 0, false
	}
	destination, ok := l.destinationName(arguments[0])
	if !ok {
		return 0, false
	}
	source, ok := l.readOperand(ins, arguments[1])
	if !ok {
		return 0, false
	}
	bits := l.profile.Bits
	operands := []core.Operand{symbolOperand("ppc." + name), l.value(source)}
	for _, arg := range arguments[2:] {
		if value, ok := signedImmediate(arg); ok {
			operands = append(operands, l.value(l.constant(ins.address, uint64(value), 8)))
			continue
		}
		if value, ok := l.readOperand(ins, arg); ok {
			operands = append(operands, l.value(value))
		}
	}
	result := l.operation(ins, core.OpIntrinsic, operands, bits, core.EffectNone)
	l.writeRegister(ins.address, destination, bits, result)
	return result, true
}

// selectInstruction lifts ISEL: it chooses between two registers on a condition.
func (l *lifter) selectInstruction(ins instruction) (core.ValueID, bool) {
	arguments := args(ins)
	if len(arguments) != 4 {
		return 0, false
	}
	destination, ok := l.destinationName(arguments[0])
	if !ok {
		return 0, false
	}
	whenTrue, ok := l.readOperand(ins, arguments[1])
	if !ok {
		return 0, false
	}
	whenFalse, ok := l.readOperand(ins, arguments[2])
	if !ok {
		return 0, false
	}
	code, ok := arguments[3].(ppc64asm.CondReg)
	if !ok {
		return 0, false
	}
	condition := l.conditionValue(ins, code)
	bits := l.profile.Bits
	result := l.operation(ins, core.OpSelect, []core.Operand{
		l.value(condition), l.value(whenTrue), l.value(whenFalse),
	}, bits, core.EffectNone)
	l.writeRegister(ins.address, destination, bits, result)
	return result, true
}

// conditionValue materializes one CR field condition.
func (l *lifter) conditionValue(ins instruction, code ppc64asm.CondReg) core.ValueID {
	cr := l.readRegister(ins.address, "cr", 32)
	return l.operation(ins, core.OpIntrinsic, []core.Operand{
		symbolOperand("cond." + strings.ToLower(code.String())), l.value(cr),
	}, 1, core.EffectReadRegister)
}

// hasUpdate reports whether one load or store writes the computed address back
// into its base register. PowerPC marks the immediate form with a trailing "u".
func hasUpdate(op ppc64asm.Op) bool {
	name := opName(op)
	return len(name) > 2 && name[len(name)-1] == 'u' &&
		(strings.HasPrefix(name, "st") || strings.HasPrefix(name, "l"))
}

// branchConditionCode returns the comparison a branch tests, as the neutral
// condition code the SSA layer understands. The branch operand names the bit it
// tests and whether it branches on the bit or against it, so the mnemonic alias
// is not needed.
func branchConditionCode(ins instruction) (string, bool) {
	arguments := args(ins)
	if len(arguments) < 2 {
		return "", false
	}
	options, optionsOK := arguments[0].(ppc64asm.Imm)
	field, fieldOK := arguments[1].(ppc64asm.CondReg)
	if !optionsOK || !fieldOK {
		return "", false
	}
	// An options word without bit three takes the branch when the tested bit is
	// clear; with the bit, when it is set.
	if uint32(options)&0x10 != 0 && uint32(options)&0x08 == 0 {
		return "", false
	}
	negated := uint32(options)&0x08 == 0
	switch (int(field) - 1) % 4 {
	case 2:
		if negated {
			return "ne", true
		}
		return "eq", true
	case 0:
		if negated {
			return "ge", true
		}
		return "lt", true
	case 1:
		if negated {
			return "le", true
		}
		return "gt", true
	}
	return "", false
}

// unconditionalBranch reports whether a branch takes its target without reading a
// condition. The options word names the shapes; the plain mnemonics are the common
// spelling.
func unconditionalBranch(ins instruction, name string) bool {
	if name == "b" || name == "ba" {
		return true
	}
	arguments := args(ins)
	if len(arguments) == 0 {
		return false
	}
	options, ok := arguments[0].(ppc64asm.Imm)
	if !ok {
		return false
	}
	switch uint32(options) {
	case 18, 20:
		return true
	}
	return false
}

// moveRegister copies one register into another. It is the or rA, rS, rS form
// and the architected register move.
func (l *lifter) moveRegister(ins instruction, destination, source ppc64asm.Arg) (core.ValueID, bool) {
	name, ok := l.destinationName(destination)
	if !ok {
		return 0, false
	}
	value, ok := l.readOperand(ins, source)
	if !ok {
		return 0, false
	}
	l.writeRegister(ins.address, name, l.profile.Bits, value)
	return value, true
}
