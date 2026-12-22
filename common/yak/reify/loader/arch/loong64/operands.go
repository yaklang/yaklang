package loong64

import (
	"strings"

	"golang.org/x/arch/loong64/loong64asm"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// load lifts one load: the destination is the first register and the base comes
// before the displacement, so the last three operands describe memory.
func (l *lifter) load(ins instruction) {
	operands := args(ins.inst)
	if len(operands) < 2 {
		l.unsupported(ins)
		return
	}
	destination, bits, ok := argRegister(operands[0])
	if !ok {
		l.unsupported(ins)
		return
	}
	pointer, ok := l.memoryPointer(ins, operands)
	if !ok {
		l.unsupported(ins)
		return
	}
	op := nameOf(ins.inst.Op)
	width := widthOf(op, bits)
	value := l.loadValue(ins.address, pointer, width)
	if width < bits {
		ext := core.OpZeroExtend
		if isSignExtendingLoad(op) {
			ext = core.OpSignExtend
		}
		value = l.operation(ins, ext, []core.Operand{l.value(value)}, bits, core.EffectNone)
	}
	l.writeRegister(ins.address, destination, bits, value)
}

func isSignExtendingLoad(name string) bool {
	switch name {
	case "ld.b", "ld.h", "ld.w", "ldx.b", "ldx.h", "ldx.w", "ldptr.w":
		return true
	}
	return false
}

// store lifts one store.
func (l *lifter) store(ins instruction) {
	operands := args(ins.inst)
	if len(operands) < 2 {
		l.unsupported(ins)
		return
	}
	source, bits, ok := argRegister(operands[0])
	if !ok {
		l.unsupported(ins)
		return
	}
	pointer, ok := l.memoryPointer(ins, operands)
	if !ok {
		l.unsupported(ins)
		return
	}
	value := l.readRegister(ins.address, source, bits)
	width := widthOf(nameOf(ins.inst.Op), bits)
	if width < bits {
		value = l.operation(ins, core.OpTruncate, []core.Operand{l.value(value)}, width, core.EffectNone)
	}
	l.storeValue(ins.address, pointer, value)
}

// memoryPointer builds the effective address of one load or store. LoongArch
// supports base + simm (ld.*/st.*) and base + index register (ldx.*/stx.*).
func (l *lifter) memoryPointer(ins instruction, operands []loong64asm.Arg) (core.ValueID, bool) {
	// First try immediate displacement form: [..., base, simm].
	for index := len(operands) - 1; index >= 1; index-- {
		displacement, ok := signedImmediate(operands[index])
		if !ok {
			continue
		}
		base, ok := operands[index-1].(loong64asm.Reg)
		if !ok {
			continue
		}
		baseName, _, ok := registerName(base)
		if !ok {
			continue
		}
		return l.addressFromBase(ins, baseName, displacement), true
	}
	// Register-indexed form (ldx.*/stx.*): operands[1] = rj (base), operands[2] = rk (index).
	if len(operands) >= 3 {
		base, baseOK := operands[1].(loong64asm.Reg)
		index, indexOK := operands[2].(loong64asm.Reg)
		if baseOK && indexOK {
			baseName, _, bOK := registerName(base)
			indexName, _, iOK := registerName(index)
			if bOK && iOK {
				basePtr := l.pointerFrom(ins.address, l.readRegister(ins.address, baseName, addressBits))
				idxVal := l.readRegister(ins.address, indexName, addressBits)
				return l.addAddress(ins, basePtr, idxVal), true
			}
		}
	}
	return 0, false
}

// memoryOperand returns the base register and the displacement of one load or
// store. The base is the register immediately before the signed immediate.
func memoryOperand(operands []loong64asm.Arg) (string, int64, bool) {
	for index := len(operands) - 1; index >= 1; index-- {
		displacement, ok := signedImmediate(operands[index])
		if !ok {
			continue
		}
		base, ok := operands[index-1].(loong64asm.Reg)
		if !ok {
			continue
		}
		name, _, ok := registerName(base)
		if !ok {
			continue
		}
		return name, displacement, true
	}
	// A register-offset form keeps the index in the last register.
	if len(operands) >= 3 {
		base, ok := operands[1].(loong64asm.Reg)
		index, indexOK := operands[2].(loong64asm.Reg)
		if ok && indexOK {
			baseName, _, baseOK := registerName(base)
			if _, _, nameOK := registerName(index); baseOK && nameOK {
				return baseName, 0, true
			}
		}
	}
	return "", 0, false
}

// widthOf returns the access width of one load or store.
func widthOf(name string, fallback uint16) uint16 {
	switch name {
	case "ld.b", "ld.bu", "ldx.b", "ldx.bu", "st.b", "stx.b":
		return 8
	case "ld.h", "ld.hu", "ldx.h", "ldx.hu", "st.h", "stx.h":
		return 16
	case "ld.w", "ld.wu", "ldx.w", "ldx.wu", "ldptr.w", "st.w", "stx.w", "stptr.w":
		return 32
	case "ld.d", "ldx.d", "ldptr.d", "st.d", "stx.d", "stptr.d":
		return 64
	}
	return fallback
}

// arithmetic lifts the integer ALU instructions. LoongArch writes the result
// into the first operand, and the shift forms keep the count in the third.
func (l *lifter) arithmetic(ins instruction) (core.ValueID, bool) {
	name := nameOf(ins.inst.Op)
	operands := args(ins.inst)
	bits := addressBits
	switch name {
	case "lu12i.w":
		// The signed immediate occupies the high twenty bits of a word.
		destination, _, ok := argRegister(operands[0])
		if !ok {
			return 0, false
		}
		immediate, ok := signedImmediate(operands[1])
		if !ok {
			return 0, false
		}
		value := l.constant(ins.address, uint64(immediate)<<12, bits)
		l.writeRegister(ins.address, destination, bits, value)
		return value, true
	case "lu32i.d":
		destination, _, ok := argRegister(operands[0])
		if !ok {
			return 0, false
		}
		immediate, ok := signedImmediate(operands[1])
		if !ok {
			return 0, false
		}
		// LU32I.D replaces the middle 32 bits of a 64-bit value.
		shifted := (uint64(immediate) & 0xffffffff) << 32
		source, ok := l.source(ins, operands[0], bits)
		if !ok {
			return 0, false
		}
		mask := l.constant(ins.address, 0xffffffff, bits)
		low := l.operation(ins, core.OpAnd, []core.Operand{l.value(source), l.value(mask)}, bits, core.EffectNone)
		high := l.constant(ins.address, shifted, bits)
		value := l.operation(ins, core.OpOr, []core.Operand{l.value(low), l.value(high)}, bits, core.EffectNone)
		l.writeRegister(ins.address, destination, bits, value)
		return value, true
	case "lu52i.d":
		destination, _, ok := argRegister(operands[0])
		if !ok {
			return 0, false
		}
		immediate, ok := signedImmediate(operands[2])
		if !ok {
			return 0, false
		}
		source, ok := l.source(ins, operands[1], bits)
		if !ok {
			return 0, false
		}
		mask := l.constant(ins.address, 0x000fffffffffffff, bits)
		low := l.operation(ins, core.OpAnd, []core.Operand{l.value(source), l.value(mask)}, bits, core.EffectNone)
		high := l.constant(ins.address, (uint64(immediate)&0x0fff)<<52, bits)
		value := l.operation(ins, core.OpOr, []core.Operand{l.value(low), l.value(high)}, bits, core.EffectNone)
		l.writeRegister(ins.address, destination, bits, value)
		return value, true
	case "lu12i.w.old":
		// The immediate is shifted into place.
		if len(operands) != 2 {
			return 0, false
		}
		destination, _, ok := argRegister(operands[0])
		if !ok {
			return 0, false
		}
		immediate, ok := signedImmediate(operands[1])
		if !ok {
			return 0, false
		}
		_ = destination
		_ = immediate
		return 0, false
	case "pcaddi", "pcaddu12i", "pcalau12i", "pcaddu18i":
		// The PC-relative forms add a scaled immediate to the instruction
		// address. They are how a position-independent function reaches its
		// literal pool and its globals.
		if len(operands) != 2 {
			return 0, false
		}
		destination, _, ok := argRegister(operands[0])
		if !ok {
			return 0, false
		}
		immediate, ok := signedImmediate(operands[1])
		if !ok {
			return 0, false
		}
		shift := uint(2)
		base := ins.address
		switch name {
		case "pcalau12i":
			// The page-address form starts from the page of the instruction, not
			// from the instruction address: the low twelve bits of the result are
			// zero, and the following addi supplies the offset inside the page.
			shift = 12
			base = ins.address &^ 0xfff
		case "pcaddu12i":
			shift = 12
		case "pcaddu18i":
			shift = 18
		}
		value := l.pointerConstant(ins.address, base+uint64(immediate<<shift))
		l.writeRegister(ins.address, destination, bits, value)
		return value, true
	case "ori", "andi", "xori":
		// The logical immediates are zero-extended.
		if len(operands) != 3 {
			return 0, false
		}
		destination, _, ok := argRegister(operands[0])
		if !ok {
			return 0, false
		}
		left, ok := l.source(ins, operands[1], bits)
		if !ok {
			return 0, false
		}
		immediate, ok := signedImmediate(operands[2])
		if !ok {
			return 0, false
		}
		kind := core.OpAnd
		switch name {
		case "ori":
			kind = core.OpOr
		case "xori":
			kind = core.OpXor
		}
		right := l.constant(ins.address, uint64(uint16(immediate)), bits)
		result := l.operation(ins, kind, []core.Operand{l.value(left), l.value(right)}, bits, core.EffectNone)
		l.writeRegister(ins.address, destination, bits, result)
		return result, true
	case "addi.w", "addi.d", "addi.du":
		if len(operands) != 3 {
			return 0, false
		}
		destination, _, ok := argRegister(operands[0])
		if !ok {
			return 0, false
		}
		left, ok := l.source(ins, operands[1], bits)
		if !ok {
			return 0, false
		}
		immediate, ok := signedImmediate(operands[2])
		if !ok {
			return 0, false
		}
		right := l.constant(ins.address, uint64(immediate), bits)
		result := l.operation(ins, core.OpAdd, []core.Operand{l.value(left), l.value(right)}, bits, core.EffectNone)
		l.writeRegister(ins.address, destination, bits, result)
		return result, true
	case "bstrpick.w", "bstrpick.d", "bstrins.w", "bstrins.d":
		if len(operands) != 4 {
			return 0, false
		}
		destination, dstBits, ok := argRegister(operands[0])
		if !ok {
			return 0, false
		}
		opBits := uint16(64)
		if strings.HasSuffix(name, ".w") {
			opBits = 32
		}
		src, ok := l.source(ins, operands[1], opBits)
		if !ok {
			return 0, false
		}
		msb, ok1 := signedImmediate(operands[2])
		lsb, ok2 := signedImmediate(operands[3])
		if !ok1 || !ok2 || lsb < 0 || msb < lsb || msb >= int64(opBits) {
			return 0, false
		}
		width := uint64(msb - lsb + 1)
		var mask uint64
		if width == 64 {
			mask = ^uint64(0)
		} else {
			mask = (uint64(1) << width) - 1
		}
		var result core.ValueID
		if strings.HasPrefix(name, "bstrpick.") {
			cur := src
			if lsb > 0 {
				cur = l.operation(ins, core.OpLShr, []core.Operand{
					l.value(cur), l.value(l.constant(ins.address, uint64(lsb), opBits)),
				}, opBits, core.EffectNone)
			}
			result = l.operation(ins, core.OpAnd, []core.Operand{
				l.value(cur), l.value(l.constant(ins.address, mask, opBits)),
			}, opBits, core.EffectNone)
		} else {
			oldDst := l.readRegister(ins.address, destination, opBits)
			fieldMask := mask << uint64(lsb)
			insVal := l.operation(ins, core.OpAnd, []core.Operand{
				l.value(src), l.value(l.constant(ins.address, mask, opBits)),
			}, opBits, core.EffectNone)
			if lsb > 0 {
				insVal = l.operation(ins, core.OpShl, []core.Operand{
					l.value(insVal), l.value(l.constant(ins.address, uint64(lsb), opBits)),
				}, opBits, core.EffectNone)
			}
			cleared := l.operation(ins, core.OpAnd, []core.Operand{
				l.value(oldDst), l.value(l.constant(ins.address, ^fieldMask, opBits)),
			}, opBits, core.EffectNone)
			result = l.operation(ins, core.OpOr, []core.Operand{
				l.value(cleared), l.value(insVal),
			}, opBits, core.EffectNone)
		}
		if dstBits > opBits {
			ext := l.newValue(core.TypeInteger, dstBits)
			l.emit(core.OpZeroExtend, []core.Operand{l.value(result)}, []core.Value{ext}, nil, core.EffectNone, ins.address)
			result = ext.ID
		}
		l.writeRegister(ins.address, destination, dstBits, result)
		return result, true
	case "slti", "sltui":
		if len(operands) != 3 {
			return 0, false
		}
		destination, _, ok := argRegister(operands[0])
		if !ok {
			return 0, false
		}
		left, ok := l.source(ins, operands[1], bits)
		if !ok {
			return 0, false
		}
		immediate, ok := signedImmediate(operands[2])
		if !ok {
			return 0, false
		}
		right := l.constant(ins.address, uint64(immediate), bits)
		kind := core.OpSLess
		if name == "sltui" {
			kind = core.OpULess
		}
		result := l.operation(ins, kind, []core.Operand{l.value(left), l.value(right)}, bits, core.EffectNone)
		l.writeRegister(ins.address, destination, bits, result)
		return result, true
	case "alsl.d":
		// ALSL.D computes (rj << sa) + rk; LLVM uses it for scaled
		// pointer arithmetic, so leaving it opaque loses address values.
		if len(operands) != 4 {
			return 0, false
		}
		destination, dstBits, ok := argRegister(operands[0])
		if !ok {
			return 0, false
		}
		left, ok := l.source(ins, operands[1], dstBits)
		if !ok {
			return 0, false
		}
		right, ok := l.source(ins, operands[2], dstBits)
		if !ok {
			return 0, false
		}
		shift, ok := signedImmediate(operands[3])
		if !ok || shift < 0 || shift >= int64(dstBits) {
			return 0, false
		}
		shifted := l.operation(ins, core.OpShl, []core.Operand{
			l.value(left), l.value(l.constant(ins.address, uint64(shift), dstBits)),
		}, dstBits, core.EffectNone)
		result := l.operation(ins, core.OpAdd, []core.Operand{
			l.value(shifted), l.value(right),
		}, dstBits, core.EffectNone)
		l.writeRegister(ins.address, destination, dstBits, result)
		return result, true
	}

	kind, ok := binaryOpcode(name)
	if !ok {
		if isUnary(name) {
			return l.unary(ins, operands, name)
		}
		return 0, false
	}
	if len(operands) < 2 {
		return 0, false
	}
	destination, destinationBits, ok := argRegister(operands[0])
	if !ok {
		return 0, false
	}
	left, ok := l.source(ins, operands[1], destinationBits)
	if !ok {
		return 0, false
	}
	var right core.ValueID
	if len(operands) >= 3 {
		right, ok = l.source(ins, operands[2], destinationBits)
		if !ok {
			return 0, false
		}
	} else {
		right = left
	}
	var result core.ValueID
	switch {
	case name == "alsl.d" || name == "alsl.w" || name == "alsl.wu":
		if len(operands) != 4 {
			return 0, false
		}
		// loong64asm already decodes the encoded sa2 as a shift of 1..4.
		shift, ok := signedImmediate(operands[3])
		if !ok || shift < 1 || shift > 4 {
			return 0, false
		}
		amount := l.constant(ins.address, uint64(shift), destinationBits)
		offset := l.operation(ins, core.OpShl, []core.Operand{l.value(left), l.value(amount)}, destinationBits, core.EffectNone)
		result = l.operation(ins, core.OpAdd, []core.Operand{l.value(right), l.value(offset)}, destinationBits, core.EffectNone)
		if name != "alsl.d" {
			word := l.operation(ins, core.OpTruncate, []core.Operand{l.value(result)}, 32, core.EffectNone)
			ext := core.OpSignExtend
			if name == "alsl.wu" {
				ext = core.OpZeroExtend
			}
			result = l.operation(ins, ext, []core.Operand{l.value(word)}, destinationBits, core.EffectNone)
		}
	case name == "andn":
		notRight := l.operation(ins, core.OpNot, []core.Operand{l.value(right)}, destinationBits, core.EffectNone)
		result = l.operation(ins, core.OpAnd, []core.Operand{l.value(left), l.value(notRight)}, destinationBits, core.EffectNone)
	case name == "orn":
		notRight := l.operation(ins, core.OpNot, []core.Operand{l.value(right)}, destinationBits, core.EffectNone)
		result = l.operation(ins, core.OpOr, []core.Operand{l.value(left), l.value(notRight)}, destinationBits, core.EffectNone)
	case kind == core.OpIntrinsic:
		result = l.operation(ins, core.OpIntrinsic, []core.Operand{
			symbolOperand("loong64." + name), l.value(left), l.value(right),
		}, destinationBits, core.EffectNone)
	default:
		result = l.operation(ins, kind, []core.Operand{l.value(left), l.value(right)}, destinationBits, core.EffectNone)
		if name == "nor" {
			result = l.operation(ins, core.OpNot, []core.Operand{l.value(result)}, destinationBits, core.EffectNone)
		}
	}
	l.writeRegister(ins.address, destination, destinationBits, result)
	return result, true
}

// unary lifts the single-source forms.
func (l *lifter) unary(ins instruction, operands []loong64asm.Arg, name string) (core.ValueID, bool) {
	if len(operands) < 2 {
		return 0, false
	}
	destination, bits, ok := argRegister(operands[0])
	if !ok {
		return 0, false
	}
	source, ok := l.source(ins, operands[1], bits)
	if !ok {
		return 0, false
	}
	result := l.operation(ins, core.OpIntrinsic, []core.Operand{
		symbolOperand("loong64." + name), l.value(source),
	}, bits, core.EffectNone)
	l.writeRegister(ins.address, destination, bits, result)
	return result, true
}

// isUnary reports whether the mnemonic transforms one register.
func isUnary(name string) bool {
	switch name {
	case "clz.w", "clz.d", "ctz.w", "ctz.d", "cto.w", "cto.d",
		"revb.2h", "revb.4h", "revb.2w", "revb.d", "ext.w.b", "ext.w.h",
		"movfcsr2gr", "movfr2gr.s", "movfr2gr.d", "movgr2fr.w", "movgr2fr.d",
		"movgr2frh.w", "movgr2cf", "movcf2gr", "movgr2fcsr", "move":
		return true
	}
	return false
}

// source materializes one operand as a value.
func (l *lifter) source(ins instruction, arg loong64asm.Arg, bits uint16) (core.ValueID, bool) {
	if name, width, ok := argRegister(arg); ok {
		if width == 0 {
			width = bits
		}
		return l.readRegister(ins.address, name, width), true
	}
	if value, ok := signedImmediate(arg); ok {
		return l.constant(ins.address, uint64(value), bits), true
	}
	return 0, false
}

// binaryOpcode maps one mnemonic to a LowIR opcode.
func binaryOpcode(name string) (core.Opcode, bool) {
	switch name {
	case "add.w", "add.d", "addi.w", "addi.d", "addu16i.d":
		return core.OpAdd, true
	case "sub.w", "sub.d":
		return core.OpSub, true
	case "mul.w", "mul.d":
		return core.OpMul, true
	case "mulh.w", "mulh.d", "mulh.wu", "mulh.du":
		return core.OpIntrinsic, true
	case "div.w", "div.d":
		return core.OpSDiv, true
	case "div.wu", "div.du":
		return core.OpUDiv, true
	case "mod.w", "mod.d", "mod.wu", "mod.du":
		return core.OpIntrinsic, true
	case "and", "andi":
		return core.OpAnd, true
	case "or", "ori", "nor":
		return core.OpOr, true
	case "xor", "xori":
		return core.OpXor, true
	case "sll.w", "sll.d", "slli.w", "slli.d":
		return core.OpShl, true
	case "srl.w", "srl.d", "srli.w", "srli.d":
		return core.OpLShr, true
	case "sra.w", "sra.d", "srai.w", "srai.d":
		return core.OpAShr, true
	case "rotri.w", "rotri.d", "rotri.b", "rotri.h":
		return core.OpIntrinsic, true
	case "slt", "slti":
		return core.OpSLess, true
	case "sltu", "sltui":
		return core.OpULess, true
	case "alsl.w", "alsl.d", "alsl.wu", "bytepick.w", "bytepick.d",
		"andn", "orn", "mulw.d.w", "mulw.d.wu":
		return core.OpIntrinsic, true
	}
	return "", false
}
