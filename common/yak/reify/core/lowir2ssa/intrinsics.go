package lowir2ssa

import (
	"fmt"
	"math/bits"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

// simdMoveWidth returns the byte width of a SIMD move that loads from or stores
// to memory. The names are the decoder spellings the generic lifter preserves.
func simdMoveWidth(name string) (int64, bool) {
	switch name {
	case "x86.movups", "x86.movupd", "x86.movdqu", "x86.movdqa", "x86.movaps", "x86.movapd":
		return 16, true
	case "x86.movsd_xmm", "x86.movlps", "x86.movhps", "x86.movq_xmm", "x86.movq":
		return 8, true
	case "x86.movss_xmm", "x86.movd_xmm", "x86.movd":
		return 4, true
	}
	return 0, false
}

// emitSIMDStore records the memory writes of a SIMD move. It returns false when
// the instruction is a load (the memory operand is not first).
func simdStoreWidth(name string) (int64, bool) { return simdMoveWidth(name) }

func (c *converter) emitSIMDStore(instruction core.Instruction, width int64) bool {
	if len(instruction.Operands) < 3 ||
		instruction.Operands[1].Kind != core.OperandValue ||
		instruction.Operands[2].Kind != core.OperandRegister {
		return false
	}
	address := c.operandValue(instruction.Operands[1])
	if address == nil {
		return false
	}
	// Invalidate all cached slots that may overlap the SIMD store byte range.
	key := c.addressMemoryKey(instruction.Operands[1])
	c.invalidateOverlappingSlotsForUnknownValue(key, instruction.Operands[1], width)
	// The layout needs the written byte ranges, so split the vector into
	// machine-word stores. A 16-byte zero fill covers two words; a member
	// table can then split each word at the member boundaries.
	c.recordVectorChunks(address, width, true)
	return true
}

// emitSIMDLoad records the memory reads of a SIMD move from memory into a
// vector register. The intrinsic still defines its opaque register result.
func (c *converter) emitSIMDLoad(instruction core.Instruction, width int64) bool {
	if len(instruction.Operands) < 3 ||
		instruction.Operands[1].Kind != core.OperandRegister ||
		instruction.Operands[2].Kind != core.OperandValue {
		return false
	}
	address := c.operandValue(instruction.Operands[2])
	if address == nil {
		return false
	}
	c.recordVectorChunks(address, width, false)
	return true
}

func (c *converter) recordVectorChunks(address ssa.Value, width int64, isStore bool) {
	c.recordVectorChunksFrom(address, 0, width, isStore)
}

func (c *converter) recordVectorChunksFrom(address ssa.Value, startOffset, width int64, isStore bool) {
	if address == nil || width <= startOffset {
		return
	}
	for offset := startOffset; offset < width; offset += 8 {
		target := address
		if offset > 0 {
			delta := c.builder.EmitConstInst(offset)
			if delta == nil {
				break
			}
			target = c.builder.EmitBinOp(ssa.OpAdd, address, delta)
			if target == nil {
				break
			}
		}
		chunk := width - offset
		if chunk > 8 {
			chunk = 8
		}
		if isStore {
			c.recordSIMDStore(target, chunk)
		} else {
			c.recordSIMDLoad(target, chunk)
		}
	}
}

func (c *converter) recordSIMDStore(target ssa.Value, width int64) {
	if target == nil {
		return
	}
	funcID, blockID, instOrder := ssa.InstructionCoordinates(c.anchor)
	facts := c.program.MemFacts()
	facts.RecordOp(ssadb.IrMemOp{
		SiteID:     target.GetId(),
		FuncID:     funcID,
		BlockID:    blockID,
		InstOrder:  instOrder,
		OpKind:     int64(ssadb.MemOpStore),
		ArgOrdinal: facts.NextOpOrdinal(target.GetId(), ssadb.MemOpStore),
		TargetID:   target.GetId(),
		ByteWidth:  width,
		Flags:      int64(ssadb.MemOpFlagIsWrite | ssadb.MemOpFlagVector),
	})
}

func (c *converter) recordSIMDLoad(target ssa.Value, width int64) {
	if target == nil {
		return
	}
	funcID, blockID, instOrder := ssa.InstructionCoordinates(c.anchor)
	facts := c.program.MemFacts()
	facts.RecordOp(ssadb.IrMemOp{
		SiteID:     target.GetId(),
		FuncID:     funcID,
		BlockID:    blockID,
		InstOrder:  instOrder,
		OpKind:     int64(ssadb.MemOpLoad),
		ArgOrdinal: facts.NextOpOrdinal(target.GetId(), ssadb.MemOpLoad),
		TargetID:   target.GetId(),
		ByteWidth:  width,
		Flags:      int64(ssadb.MemOpFlagVector),
	})
	c.markMemoryRead(target.GetId(), true)
}

// lowerIntrinsic translates architecture-specific data-processing intrinsics
// into ordinary YakSSA arithmetic and bitwise operations when the LowIR operands
// satisfy exact semantic preconditions. Unrecognized or unsound forms fall back
// to opaque intrinsic markers.
func (c *converter) lowerIntrinsic(name string, instruction core.Instruction) (ssa.Value, bool) {
	switch name {
	case "x86.rol":
		return c.lowerRotate(instruction, true)
	case "x86.ror", "arm64.ror", "arm64.rorv":
		return c.lowerRotate(instruction, false)
	case "x86.bswap", "arm64.rev", "arm64.rev32", "arm64.rev16":
		return c.lowerByteSwap(name, instruction)
	case "arm64.extr":
		return c.lowerARM64Extr(instruction)
	case "x86.div.quot":
		return c.lowerX86Div(instruction, false, false)
	case "x86.div.rem":
		return c.lowerX86Div(instruction, false, true)
	case "x86.idiv.quot":
		return c.lowerX86Div(instruction, true, false)
	case "x86.idiv.rem":
		return c.lowerX86Div(instruction, true, true)
	case "x86.mul.lo":
		return c.lowerWideMul(instruction, false, false)
	case "x86.mul.hi", "arm64.umulh", "riscv.mulhu", "loong64.mulh.du", "loong64.mulh.wu", "ppc.mulhdu", "ppc.mulhwu", "s390x.mulhu":
		return c.lowerWideMul(instruction, false, true)
	case "x86.imul.lo":
		return c.lowerWideMul(instruction, true, false)
	case "x86.imul.hi", "arm64.smulh", "riscv.mulh", "loong64.mulh.d", "loong64.mulh.w", "ppc.mulhd", "ppc.mulhw":
		return c.lowerWideMul(instruction, true, true)
	case "riscv.mulhsu":
		return c.lowerWideMulSignedUnsigned(instruction)
	case "arm64.ubfx", "arm64.ubfiz", "arm64.sbfx", "arm64.sbfiz":
		return c.lowerARM64Bitfield(name, instruction)
	case "ppc.rldic", "ppc.rldicr", "ppc.rldicl":
		return c.lowerPPCRotate(name, instruction)
	default:
		return nil, false
	}
}

func (c *converter) intrinsicBits(instruction core.Instruction) uint16 {
	if len(instruction.Results) > 0 && instruction.Results[0].Type.Bits > 0 {
		return instruction.Results[0].Type.Bits
	}
	if bits := c.instructionWidth(instruction); bits > 0 {
		return bits
	}
	return 64
}

func (c *converter) emitConstTyped(value uint64, typ ssa.Type) ssa.Value {
	constant := c.builder.EmitConstInst(int64(value))
	if constant != nil && typ != nil {
		constant.SetType(typ)
	}
	return constant
}

func (c *converter) emitMasked(value ssa.Value, bits uint16) ssa.Value {
	if value == nil || bits == 0 || bits >= 64 {
		return value
	}
	mask := (uint64(1) << bits) - 1
	utyp := c.typeFor(integerType(bits))
	return c.typedBinOp(ssa.OpAnd, c.normalizeUnsigned(value, bits), c.emitConstTyped(mask, utyp), integerType(bits))
}

func (c *converter) isUnresolvedValue(v ssa.Value) bool {
	return v == nil || (v.IsUndefined() && !c.isMemoryRead(v))
}

func (c *converter) lowerRotate(instruction core.Instruction, left bool) (ssa.Value, bool) {
	if len(instruction.Operands) < 3 {
		return nil, false
	}
	bits := c.intrinsicBits(instruction)
	if bits == 0 || bits > 64 || (bits&(bits-1)) != 0 {
		return nil, false
	}
	val := c.operandValue(instruction.Operands[1])
	count := c.operandValue(instruction.Operands[2])
	if c.isUnresolvedValue(val) || c.isUnresolvedValue(count) {
		return nil, false
	}
	return c.emitRotate(val, count, bits, left)
}

func (c *converter) lowerByteSwap(name string, instruction core.Instruction) (ssa.Value, bool) {
	if len(instruction.Operands) < 2 {
		return nil, false
	}
	bits := c.intrinsicBits(instruction)
	if bits != 16 && bits != 32 && bits != 64 {
		return nil, false
	}
	val := c.operandValue(instruction.Operands[1])
	if c.isUnresolvedValue(val) {
		return nil, false
	}
	vtype := integerType(bits)
	utyp := c.typeFor(vtype)
	maskAll := uint64(0xffffffffffffffff)
	if bits < 64 {
		maskAll = (uint64(1) << bits) - 1
	}

	// Constant-fold exact byte reversals.
	if rawInt, ok := constIntegerValue(val); ok {
		x := uint64(rawInt) & maskAll
		// Stage 1: swap adjacent bytes in every 16-bit halfword.
		x = ((x & 0x00ff00ff00ff00ff) << 8) | ((x >> 8) & 0x00ff00ff00ff00ff)
		x &= maskAll
		if name != "arm64.rev16" && bits >= 32 {
			// Stage 2: swap 16-bit halfwords in every 32-bit word.
			x = ((x & 0x0000ffff0000ffff) << 16) | ((x >> 16) & 0x0000ffff0000ffff)
			x &= maskAll
		}
		if name != "arm64.rev16" && name != "arm64.rev32" && bits == 64 {
			// Stage 3: swap 32-bit words.
			x = (x << 32) | (x >> 32)
		}
		return c.emitConstTyped(x&maskAll, utyp), true
	}

	cur := c.normalizeUnsigned(val, bits)
	swapStage := func(x ssa.Value, mask uint64, shift uint64) ssa.Value {
		m := c.emitConstTyped(mask&maskAll, utyp)
		sh := c.emitConstTyped(shift, utyp)
		lo := c.typedBinOp(ssa.OpShl, c.typedBinOp(ssa.OpAnd, x, m, vtype), sh, vtype)
		hi := c.typedBinOp(ssa.OpAnd, c.typedBinOp(ssa.OpShr, x, sh, vtype), m, vtype)
		return c.typedBinOp(ssa.OpOr, lo, hi, vtype)
	}
	// Stage 1: byte swap within 16-bit lanes.
	cur = swapStage(cur, 0x00ff00ff00ff00ff, 8)
	if cur == nil {
		return nil, false
	}
	if name == "arm64.rev16" || bits == 16 {
		return c.emitMasked(cur, bits), true
	}
	// Stage 2: halfword swap within 32-bit lanes.
	if bits == 32 {
		sh := c.emitConstTyped(16, utyp)
		lo := c.typedBinOp(ssa.OpShl, cur, sh, vtype)
		hi := c.typedBinOp(ssa.OpShr, cur, sh, vtype)
		cur = c.typedBinOp(ssa.OpOr, lo, hi, vtype)
		return c.emitMasked(cur, 32), cur != nil
	}
	cur = swapStage(cur, 0x0000ffff0000ffff, 16)
	if cur == nil {
		return nil, false
	}
	if name == "arm64.rev32" {
		return cur, true
	}
	// Stage 3: swap 32-bit halves for 64-bit bswap/rev.
	sh32 := c.emitConstTyped(32, utyp)
	lo := c.typedBinOp(ssa.OpShl, cur, sh32, vtype)
	hi := c.typedBinOp(ssa.OpShr, cur, sh32, vtype)
	cur = c.typedBinOp(ssa.OpOr, lo, hi, vtype)
	return cur, cur != nil
}

func (c *converter) lowerARM64Extr(instruction core.Instruction) (ssa.Value, bool) {
	// arm64.extr has [sym, rn, rm, lsb]; when rn == rm it is a pure rotate right by lsb.
	if len(instruction.Operands) < 4 || instruction.Operands[1].Kind != core.OperandValue || instruction.Operands[2].Kind != core.OperandValue {
		return nil, false
	}
	if instruction.Operands[1].Value != instruction.Operands[2].Value {
		return nil, false
	}
	bits := c.intrinsicBits(instruction)
	if bits == 0 || bits > 64 || (bits&(bits-1)) != 0 {
		return nil, false
	}
	val := c.operandValue(instruction.Operands[1])
	count := c.operandValue(instruction.Operands[3])
	if c.isUnresolvedValue(val) || c.isUnresolvedValue(count) {
		return nil, false
	}
	return c.emitRotate(val, count, bits, false)
}

func (c *converter) emitRotate(val, count ssa.Value, bits uint16, left bool) (ssa.Value, bool) {
	uval := c.normalizeUnsigned(val, bits)
	if uval == nil {
		return nil, false
	}
	utype := integerType(bits)
	ssaUType := c.typeFor(utype)
	mask := ^uint64(0)
	if bits < 64 {
		mask = (uint64(1) << bits) - 1
	}

	if countConst, ok := ssa.ToConstInst(count); ok {
		cval, ok := unsignedConstant(countConst, bits)
		if !ok {
			if raw, okRaw := constInteger(countConst); okRaw {
				cval, ok = uint64(raw), true
			}
		}
		if ok {
			shift := cval % uint64(bits)
			if shift == 0 {
				return uval, true
			}
			if valConst, okVal := ssa.ToConstInst(uval); okVal {
				if ua, okU := unsignedConstant(valConst, bits); okU {
					var res uint64
					if left {
						res = ((ua << shift) | (ua >> (uint64(bits) - shift))) & mask
					} else {
						res = ((ua >> shift) | (ua << (uint64(bits) - shift))) & mask
					}
					return c.emitConstTyped(res, ssaUType), true
				}
			}
			inv := uint64(bits) - shift
			s1, s2 := shift, inv
			if !left {
				s1, s2 = inv, shift
			}
			hi := c.typedBinOp(ssa.OpShl, uval, c.emitConstTyped(s1, ssaUType), utype)
			if bits < 64 {
				hi = c.emitMasked(hi, bits)
			}
			lo := c.typedBinOp(ssa.OpShr, uval, c.emitConstTyped(s2, ssaUType), utype)
			out := c.typedBinOp(ssa.OpOr, hi, lo, utype)
			return out, out != nil
		}
	}

	// Dynamic count: mask with (bits - 1) and use (-c) & (bits - 1) so count == 0 shifts by 0 without UB.
	shiftMask := uint64(bits - 1)
	ucount := c.typedBinOp(ssa.OpAnd, c.normalizeUnsigned(count, bits), c.emitConstTyped(shiftMask, ssaUType), utype)
	zero := c.emitConstTyped(0, ssaUType)
	negCount := c.typedBinOp(ssa.OpSub, zero, ucount, utype)
	invCount := c.typedBinOp(ssa.OpAnd, negCount, c.emitConstTyped(shiftMask, ssaUType), utype)
	lAmt, rAmt := ucount, invCount
	if !left {
		lAmt, rAmt = invCount, ucount
	}
	hi := c.typedBinOp(ssa.OpShl, uval, lAmt, utype)
	if bits < 64 {
		hi = c.emitMasked(hi, bits)
	}
	lo := c.typedBinOp(ssa.OpShr, uval, rAmt, utype)
	out := c.typedBinOp(ssa.OpOr, hi, lo, utype)
	return out, out != nil
}

func (c *converter) lowerX86Div(instruction core.Instruction, signed, remainder bool) (ssa.Value, bool) {
	// Operands: [symbol, high(dx/rdx), low(ax/rax), divisor].
	if len(instruction.Operands) < 4 {
		return nil, false
	}
	bits := c.intrinsicBits(instruction)
	if bits == 0 || bits > 64 {
		return nil, false
	}
	high := c.operandValue(instruction.Operands[1])
	low := c.operandValue(instruction.Operands[2])
	divisor := c.operandValue(instruction.Operands[3])
	if c.isUnresolvedValue(high) || c.isUnresolvedValue(low) || c.isUnresolvedValue(divisor) {
		return nil, false
	}
	emitWideDivCall := func() (ssa.Value, bool) {
		divOp := "div"
		var resultType ssa.Type
		if signed {
			divOp = "idiv"
			resultType = c.signedTypeFor(bits)
		} else {
			resultType = c.typeFor(integerType(bits))
		}
		kind := "quot"
		if remainder {
			kind = "rem"
		}
		calleeName := fmt.Sprintf("x86.%s.%s.%d", divOp, kind, bits)
		call := c.builder.EmitCall(c.builder.NewCall(c.externFunction(calleeName), []ssa.Value{high, low, divisor}))
		if call == nil {
			return nil, false
		}
		call.SetType(resultType)
		return call, true
	}
	if signed {
		if !c.isSignExtensionOf(high, low, bits) {
			return emitWideDivCall()
		}
	} else {
		if !c.isZeroConstantValue(high, bits) {
			return emitWideDivCall()
		}
	}
	var op ssa.BinaryOpcode = ssa.OpDiv
	if remainder {
		op = ssa.OpMod
	}
	var l, r ssa.Value
	var resultType ssa.Type
	if signed {
		l, r = c.normalizeSigned(low, bits), c.normalizeSigned(divisor, bits)
		resultType = c.signedTypeFor(bits)
	} else {
		l, r = c.normalizeUnsigned(low, bits), c.normalizeUnsigned(divisor, bits)
		resultType = c.typeFor(integerType(bits))
	}
	if lc, lok := ssa.ToConstInst(l); lok {
		if rc, rok := ssa.ToConstInst(r); rok {
			if folded, ok := orderedBinaryFolds(op, signed, lc, rc, bits); ok {
				folded = truncateSigned(folded, bits)
				res := c.builder.EmitConstInst(folded)
				if res != nil {
					res.SetType(resultType)
				}
				return res, res != nil
			}
		}
	}
	res := c.builder.EmitBinOp(op, l, r)
	if res == nil {
		return nil, false
	}
	res.SetType(resultType)
	// Even without a source map, the renderer must know when a quotient
	// and remainder are two results of the same trapping instruction.
	if c.skipInstructionSource && c.machine != nil && instruction.ID != 0 && instruction.Size != 0 {
		c.machine.InstructionSource[res.GetId()] = core.LocationOf(instruction)
	}
	return res, true
}

// lowerWideMul lowers widening multiplication intrinsics (such as x86 1-operand
// MUL/IMUL producing rdx:rax for compiler magic-multiplier division). For 64-bit
// high products it emits an exact, overflow-free 32-bit split schoolbook product
// in portable 64-bit SSA arithmetic so YakSSA and C99 require no 128-bit type.
func (c *converter) lowerWideMul(instruction core.Instruction, signed, high bool) (ssa.Value, bool) {
	if len(instruction.Operands) < 3 {
		return nil, false
	}
	width := c.intrinsicBits(instruction)
	if width == 0 || width > 64 || (width&(width-1)) != 0 {
		return nil, false
	}
	left := c.operandValue(instruction.Operands[1])
	right := c.operandValue(instruction.Operands[2])
	if c.isUnresolvedValue(left) || c.isUnresolvedValue(right) {
		return nil, false
	}

	uType := integerType(width)
	ssaUType := c.typeFor(uType)
	u64Type := integerType(64)
	ssaU64Type := c.typeFor(u64Type)

	// Constant fold when both operands are known integers.
	if lc, okL := constIntegerValue(c.unwrapCastsAndMask(left, width)); okL {
		if rc, okR := constIntegerValue(c.unwrapCastsAndMask(right, width)); okR {
			var out uint64
			if width < 64 {
				mask := (uint64(1) << width) - 1
				if signed {
					la := truncateSigned(lc, width)
					rb := truncateSigned(rc, width)
					prod := la * rb
					if high {
						out = uint64(prod>>width) & mask
					} else {
						out = uint64(prod) & mask
					}
				} else {
					prod := (uint64(lc) & mask) * (uint64(rc) & mask)
					if high {
						out = (prod >> width) & mask
					} else {
						out = prod & mask
					}
				}
			} else {
				hi, lo := bits.Mul64(uint64(lc), uint64(rc))
				if high {
					if signed {
						if lc < 0 {
							hi -= uint64(rc)
						}
						if rc < 0 {
							hi -= uint64(lc)
						}
					}
					out = hi
				} else {
					out = lo
				}
			}
			if signed {
				res := c.builder.EmitConstInst(truncateSigned(int64(out), width))
				if res != nil {
					res.SetType(c.signedTypeFor(width))
				}
				return res, res != nil
			}
			return c.emitConstTyped(out, ssaUType), true
		}
	}

	if !high {
		var l, r ssa.Value
		if signed {
			l, r = c.normalizeSigned(left, width), c.normalizeSigned(right, width)
			res := c.builder.EmitBinOp(ssa.OpMul, l, r)
			if res != nil {
				res.SetType(c.signedTypeFor(width))
			}
			return res, res != nil
		}
		l, r = c.normalizeUnsigned(left, width), c.normalizeUnsigned(right, width)
		res := c.typedBinOp(ssa.OpMul, l, r, uType)
		if width < 64 {
			res = c.emitMasked(res, width)
		}
		return res, res != nil
	}

	// Narrow high product (8/16/32-bit): widen to 64-bit, multiply, shift right by width.
	if width < 64 {
		if signed {
			s64Type := c.signedTypeFor(64)
			l := c.castType(c.normalizeSigned(left, width), s64Type)
			r := c.castType(c.normalizeSigned(right, width), s64Type)
			prod := c.builder.EmitBinOp(ssa.OpMul, l, r)
			if prod == nil {
				return nil, false
			}
			prod.SetType(s64Type)
			shifted := c.builder.EmitBinOp(ssa.OpShr, prod, c.emitConstTyped(uint64(width), s64Type))
			if shifted == nil {
				return nil, false
			}
			shifted.SetType(s64Type)
			res := c.castType(shifted, c.signedTypeFor(width))
			return res, res != nil
		}
		l := c.castType(c.normalizeUnsigned(left, width), ssaU64Type)
		r := c.castType(c.normalizeUnsigned(right, width), ssaU64Type)
		prod := c.typedBinOp(ssa.OpMul, l, r, u64Type)
		shifted := c.typedBinOp(ssa.OpShr, prod, c.emitConstTyped(uint64(width), ssaU64Type), u64Type)
		res := c.castType(c.emitMasked(shifted, width), ssaUType)
		return res, res != nil
	}

	// 64x64 -> high 64 bits via exact overflow-free 32-bit split:
	//   a = 2^32*a1 + a0, b = 2^32*b1 + b0
	//   p0 = a0*b0, p1 = a0*b1, p2 = a1*b0, p3 = a1*b1
	//   mid = (p0 >> 32) + (p1 & 0xffffffff) + (p2 & 0xffffffff)
	//   umulhi = p3 + (p1 >> 32) + (p2 >> 32) + (mid >> 32)
	a := c.normalizeUnsigned(left, 64)
	b := c.normalizeUnsigned(right, 64)
	mask32 := c.emitConstTyped(0xffffffff, ssaU64Type)
	sh32 := c.emitConstTyped(32, ssaU64Type)
	aLo := c.typedBinOp(ssa.OpAnd, a, mask32, u64Type)
	aHi := c.typedBinOp(ssa.OpShr, a, sh32, u64Type)
	bLo := c.typedBinOp(ssa.OpAnd, b, mask32, u64Type)
	bHi := c.typedBinOp(ssa.OpShr, b, sh32, u64Type)
	p0 := c.typedBinOp(ssa.OpMul, aLo, bLo, u64Type)
	p1 := c.typedBinOp(ssa.OpMul, aLo, bHi, u64Type)
	p2 := c.typedBinOp(ssa.OpMul, aHi, bLo, u64Type)
	p3 := c.typedBinOp(ssa.OpMul, aHi, bHi, u64Type)
	p0Hi := c.typedBinOp(ssa.OpShr, p0, sh32, u64Type)
	p1Lo := c.typedBinOp(ssa.OpAnd, p1, mask32, u64Type)
	p2Lo := c.typedBinOp(ssa.OpAnd, p2, mask32, u64Type)
	mid := c.typedBinOp(ssa.OpAdd, c.typedBinOp(ssa.OpAdd, p0Hi, p1Lo, u64Type), p2Lo, u64Type)
	p1Hi := c.typedBinOp(ssa.OpShr, p1, sh32, u64Type)
	p2Hi := c.typedBinOp(ssa.OpShr, p2, sh32, u64Type)
	midHi := c.typedBinOp(ssa.OpShr, mid, sh32, u64Type)
	hi := c.typedBinOp(ssa.OpAdd, c.typedBinOp(ssa.OpAdd, p3, p1Hi, u64Type), c.typedBinOp(ssa.OpAdd, p2Hi, midHi, u64Type), u64Type)
	if hi == nil {
		return nil, false
	}
	if !signed {
		return hi, true
	}
	// Signed high product: smulhi(a, b) = umulhi(a, b) - (((int64)a >> 63) & b) - (((int64)b >> 63) & a).
	s64Type := c.signedTypeFor(64)
	sh63 := c.emitConstTyped(63, s64Type)
	aSign := c.builder.EmitBinOp(ssa.OpShr, c.normalizeSigned(left, 64), sh63)
	bSign := c.builder.EmitBinOp(ssa.OpShr, c.normalizeSigned(right, 64), sh63)
	if aSign == nil || bSign == nil {
		return nil, false
	}
	aSign.SetType(s64Type)
	bSign.SetType(s64Type)
	adjA := c.typedBinOp(ssa.OpAnd, c.castType(aSign, ssaU64Type), b, u64Type)
	adjB := c.typedBinOp(ssa.OpAnd, c.castType(bSign, ssaU64Type), a, u64Type)
	shi := c.typedBinOp(ssa.OpSub, c.typedBinOp(ssa.OpSub, hi, adjA, u64Type), adjB, u64Type)
	if shi == nil {
		return nil, false
	}
	shi.SetType(s64Type)
	return shi, true
}

func (c *converter) lowerWideMulSignedUnsigned(instruction core.Instruction) (ssa.Value, bool) {
	if len(instruction.Operands) < 3 {
		return nil, false
	}
	width := c.intrinsicBits(instruction)
	left := c.operandValue(instruction.Operands[1])
	right := c.operandValue(instruction.Operands[2])
	if left == nil || right == nil {
		return nil, false
	}
	hi, ok := c.lowerWideMul(instruction, false, true)
	if !ok || hi == nil {
		return nil, false
	}
	if width != 64 {
		// For 32-bit: ((int64)(int32)left * (int64)(uint32)right) >> 32
		s64Type := c.signedTypeFor(64)
		a := c.castType(c.normalizeSigned(left, width), s64Type)
		b := c.castType(c.normalizeUnsigned(right, width), s64Type)
		prod := c.typedBinOp(ssa.OpMul, a, b, core.ValueType{Kind: core.TypeInteger, Bits: 64})
		shifted := c.typedBinOp(ssa.OpShr, prod, c.emitConstTyped(uint64(width), s64Type), core.ValueType{Kind: core.TypeInteger, Bits: 64})
		res := c.castType(shifted, c.signedTypeFor(width))
		return res, res != nil
	}
	// 64-bit mulhsu(a, b) = umulhi(a, b) - (((int64)a >> 63) & b).
	u64Type := core.ValueType{Kind: core.TypeInteger, Bits: 64}
	ssaU64Type := c.typeFor(u64Type)
	s64Type := c.signedTypeFor(64)
	sh63 := c.emitConstTyped(63, s64Type)
	aSign := c.builder.EmitBinOp(ssa.OpShr, c.normalizeSigned(left, 64), sh63)
	if aSign == nil {
		return nil, false
	}
	aSign.SetType(s64Type)
	b := c.normalizeUnsigned(right, 64)
	adjA := c.typedBinOp(ssa.OpAnd, c.castType(aSign, ssaU64Type), b, u64Type)
	shi := c.typedBinOp(ssa.OpSub, hi, adjA, u64Type)
	if shi == nil {
		return nil, false
	}
	shi.SetType(s64Type)
	return shi, true
}

func (c *converter) unwrapCastsAndMask(v ssa.Value, bits uint16) ssa.Value {
	fn := c.function
	for depth := 0; depth < 8 && v != nil; depth++ {
		if cast, ok := ssa.ToTypeCast(v); ok && cast != nil && cast.Value != 0 {
			if prev, exists := fn.GetValueById(cast.Value); exists && prev != nil {
				v = prev
				continue
			}
		}
		if bin, ok := ssa.ToBinOp(v); ok && bin.Op == ssa.OpAnd {
			mask := ^uint64(0)
			if bits > 0 && bits < 64 {
				mask = (uint64(1) << bits) - 1
			}
			lv, _ := fn.GetValueById(bin.X)
			rv, _ := fn.GetValueById(bin.Y)
			if rc, okC := ssa.ToConstInst(rv); okC {
				if cval, okU := constInteger(rc); okU && uint64(cval) == mask && lv != nil {
					v = lv
					continue
				}
			}
			if lc, okC := ssa.ToConstInst(lv); okC {
				if cval, okU := constInteger(lc); okU && uint64(cval) == mask && rv != nil {
					v = rv
					continue
				}
			}
		}
		break
	}
	return v
}

// unwrapPartialInsert recovers the inserted low bits from a partial-register write
// pattern: Or(AndNot(_, mask), And(inserted, mask)) -> inserted.
func (c *converter) unwrapPartialInsert(v ssa.Value) ssa.Value {
	bin, ok := ssa.ToBinOp(v)
	if !ok || bin.Op != ssa.OpOr {
		return v
	}
	fn := c.function
	right, okR := fn.GetValueById(bin.Y)
	if !okR || right == nil {
		return v
	}
	if masked, okAnd := ssa.ToBinOp(right); okAnd && masked.Op == ssa.OpAnd {
		if inner, okInner := fn.GetValueById(masked.X); okInner && inner != nil {
			return inner
		}
	}
	return v
}

func (c *converter) isZeroConstantValue(v ssa.Value, bits uint16) bool {
	v = c.unwrapCastsAndMask(c.unwrapPartialInsert(v), bits)
	if cnst, ok := ssa.ToConstInst(v); ok {
		if num, okI := constInteger(cnst); okI {
			if bits > 0 && bits < 64 {
				return (uint64(num) & ((uint64(1) << bits) - 1)) == 0
			}
			return num == 0
		}
	}
	if bin, ok := ssa.ToBinOp(v); ok && (bin.Op == ssa.OpXor || bin.Op == ssa.OpSub) {
		lv, okL := c.function.GetValueById(bin.X)
		rv, okR := c.function.GetValueById(bin.Y)
		if okL && okR && c.sameSourceValue(lv, rv, bits) {
			return true
		}
	}
	return false
}

// isSignExtensionOf verifies whether high equals low arithmetically shifted right
// by (bits - 1), matching CDQ/CQO/CWD or explicit sign extension of the low register.
func (c *converter) isSignExtensionOf(high, low ssa.Value, bits uint16) bool {
	if bits < 2 {
		return false
	}
	// Constant dividend check: compilers emit `xor edx, edx; idiv` (instead of
	// `cdq; idiv`) whenever the dividend is a non-negative constant such as
	// INT_MAX (0x7fffffff), or `mov edx, -1` for a negative constant.
	if lc, okL := ssa.ToConstInst(c.unwrapCastsAndMask(c.unwrapPartialInsert(low), bits)); okL {
		if sv, okS := signedConstant(lc, bits); okS {
			if sv >= 0 && c.isZeroConstantValue(high, bits) {
				return true
			}
			if sv < 0 {
				if hc, okH := ssa.ToConstInst(c.unwrapCastsAndMask(c.unwrapPartialInsert(high), bits)); okH {
					if hv, okHV := signedConstant(hc, bits); okHV && hv == -1 {
						return true
					}
				}
			}
		}
	}
	h := c.unwrapCastsAndMask(c.unwrapPartialInsert(high), bits)
	shiftBin, ok := ssa.ToBinOp(h)
	if !ok || shiftBin.Op != ssa.OpShr {
		return false
	}
	fn := c.function
	srcVal, okS := fn.GetValueById(shiftBin.X)
	amtVal, okA := fn.GetValueById(shiftBin.Y)
	if !okS || !okA || srcVal == nil || amtVal == nil {
		return false
	}
	if !isSignedIntegerType(srcVal.GetType()) {
		return false
	}
	amtConst, okC := ssa.ToConstInst(amtVal)
	if !okC {
		return false
	}
	amtNum, okN := constInteger(amtConst)
	if !okN || uint64(amtNum) != uint64(bits-1) {
		return false
	}
	return c.sameSourceValue(srcVal, low, bits)
}

func (c *converter) sameSourceValue(a, b ssa.Value, bits uint16) bool {
	ua := c.unwrapCastsAndMask(c.unwrapPartialInsert(a), bits)
	ub := c.unwrapCastsAndMask(c.unwrapPartialInsert(b), bits)
	if ua == nil || ub == nil {
		return false
	}
	if ua.GetId() == ub.GetId() {
		return true
	}
	return ua == ub
}

func (c *converter) lowerARM64Bitfield(name string, instruction core.Instruction) (ssa.Value, bool) {
	if len(instruction.Operands) < 4 {
		return nil, false
	}
	bits := c.intrinsicBits(instruction)
	if bits == 0 || bits > 64 {
		return nil, false
	}
	src := c.operandValue(instruction.Operands[1])
	lsbVal := c.operandValue(instruction.Operands[2])
	widthVal := c.operandValue(instruction.Operands[3])
	if c.isUnresolvedValue(src) || lsbVal == nil || widthVal == nil {
		return nil, false
	}
	lsbConst, okL := ssa.ToConstInst(lsbVal)
	widthConst, okW := ssa.ToConstInst(widthVal)
	if !okL || !okW {
		return nil, false
	}
	lsb, ok1 := constInteger(lsbConst)
	width, ok2 := constInteger(widthConst)
	if !ok1 || !ok2 || lsb < 0 || width <= 0 || uint64(lsb)+uint64(width) > uint64(bits) {
		return nil, false
	}
	lsbU := uint64(lsb)
	widthU := uint64(width)
	utype := integerType(bits)
	ssaUType := c.typeFor(utype)
	fullMask := ^uint64(0)
	if bits < 64 {
		fullMask = (uint64(1) << bits) - 1
	}

	switch strings.TrimPrefix(name, "arm64.") {
	case "ubfx":
		if sc, okS := ssa.ToConstInst(c.normalizeUnsigned(src, bits)); okS {
			if sv, okV := unsignedConstant(sc, bits); okV {
				res := (sv >> lsbU) & ((uint64(1)<<widthU - 1) | func() uint64 {
					if widthU == 64 {
						return ^uint64(0)
					}
					return 0
				}())
				return c.emitConstTyped(res, ssaUType), true
			}
		}
		v := c.normalizeUnsigned(src, bits)
		if lsbU > 0 {
			v = c.typedBinOp(ssa.OpShr, v, c.emitConstTyped(lsbU, ssaUType), utype)
		}
		if widthU < uint64(bits) {
			mask := (uint64(1) << widthU) - 1
			v = c.typedBinOp(ssa.OpAnd, v, c.emitConstTyped(mask, ssaUType), utype)
		}
		return v, v != nil

	case "ubfiz":
		v := c.normalizeUnsigned(src, bits)
		if widthU < uint64(bits) {
			mask := (uint64(1) << widthU) - 1
			v = c.typedBinOp(ssa.OpAnd, v, c.emitConstTyped(mask, ssaUType), utype)
		}
		if lsbU > 0 {
			v = c.typedBinOp(ssa.OpShl, v, c.emitConstTyped(lsbU, ssaUType), utype)
			if bits < 64 {
				v = c.emitMasked(v, bits)
			}
		}
		return v, v != nil

	case "sbfx":
		stype := c.signedTypeFor(bits)
		top := uint64(bits) - lsbU - widthU
		down := uint64(bits) - widthU
		v := c.normalizeUnsigned(src, bits)
		if top > 0 {
			v = c.typedBinOp(ssa.OpShl, v, c.emitConstTyped(top, ssaUType), utype)
			if bits < 64 {
				v = c.emitMasked(v, bits)
			}
		}
		sv := c.normalizeSigned(v, bits)
		if down > 0 {
			sv = c.builder.EmitBinOp(ssa.OpShr, sv, c.emitConstTyped(down, stype))
			if sv == nil {
				return nil, false
			}
			sv.SetType(stype)
		}
		return sv, sv != nil

	case "sbfiz":
		stype := c.signedTypeFor(bits)
		top := uint64(bits) - widthU
		v := c.normalizeUnsigned(src, bits)
		if top > 0 {
			v = c.typedBinOp(ssa.OpShl, v, c.emitConstTyped(top, ssaUType), utype)
			if bits < 64 {
				v = c.emitMasked(v, bits)
			}
		}
		sv := c.normalizeSigned(v, bits)
		if top > 0 {
			sv = c.builder.EmitBinOp(ssa.OpShr, sv, c.emitConstTyped(top, stype))
			if sv == nil {
				return nil, false
			}
			sv.SetType(stype)
		}
		if lsbU > 0 {
			uv := c.normalizeUnsigned(sv, bits)
			uv = c.typedBinOp(ssa.OpShl, uv, c.emitConstTyped(lsbU, ssaUType), utype)
			if bits < 64 {
				_ = fullMask
				uv = c.emitMasked(uv, bits)
			}
			sv = c.normalizeSigned(uv, bits)
		}
		return sv, sv != nil
	}
	return nil, false
}

// lowerPPCRotate folds the constant rotate-and-mask instructions. The ppc
// prologue and address arithmetic use rldic/rldicr/rldicl to scale stack
// offsets, so an opaque marker turns every frame address into a string add.
// The mask numbers bits from the most significant one, as the ISA does.
func (c *converter) lowerPPCRotate(name string, instruction core.Instruction) (ssa.Value, bool) {
	if len(instruction.Operands) < 4 {
		return nil, false
	}
	bits := c.intrinsicBits(instruction)
	if bits == 0 || bits > 64 || bits&(bits-1) != 0 {
		return nil, false
	}
	val := c.operandValue(instruction.Operands[1])
	shiftVal := c.operandValue(instruction.Operands[2])
	boundVal := c.operandValue(instruction.Operands[3])
	if c.isUnresolvedValue(val) || shiftVal == nil || boundVal == nil {
		return nil, false
	}
	shiftConst, okShift := ssa.ToConstInst(shiftVal)
	boundConst, okBound := ssa.ToConstInst(boundVal)
	if !okShift || !okBound {
		return nil, false
	}
	shiftInt, okShiftInt := constInteger(shiftConst)
	boundInt, okBoundInt := constInteger(boundConst)
	if !okShiftInt || !okBoundInt || shiftInt < 0 || boundInt < 0 {
		return nil, false
	}
	shift := uint64(shiftInt) % uint64(bits)
	bound := uint64(boundInt)
	if bound >= uint64(bits) {
		return nil, false
	}
	var first, last uint64
	switch strings.TrimPrefix(name, "ppc.") {
	case "rldicr":
		first, last = 0, bound
	case "rldicl":
		first, last = bound, uint64(bits)-1
	case "rldic":
		first, last = bound, uint64(bits)-1-shift
	default:
		return nil, false
	}
	if first > last || last >= uint64(bits) {
		return nil, false
	}
	utype := integerType(bits)
	ssaUType := c.typeFor(utype)
	rotated, ok := c.emitRotate(val, c.emitConstTyped(shift, ssaUType), bits, true)
	if !ok || rotated == nil {
		return nil, false
	}
	width := last - first + 1
	var mask uint64
	if width >= 64 {
		mask = ^uint64(0)
	} else {
		mask = ((uint64(1) << width) - 1) << (uint64(bits) - 1 - last)
	}
	if bits < 64 {
		mask &= (uint64(1) << bits) - 1
	}
	if mask == 0 {
		return c.emitConstTyped(0, ssaUType), true
	}
	return c.typedBinOp(ssa.OpAnd, rotated, c.emitConstTyped(mask, ssaUType), utype), true
}
