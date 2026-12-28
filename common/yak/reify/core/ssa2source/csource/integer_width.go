package csource

import (
	"fmt"
	"math/bits"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

// A narrowing cast or AND mask can only observe the low bits. Intermediate
// integer casts preserving all those bits have no effect on the result.
func (e *ssaEmitter) lowBitsSource(value ssa.Value, width int64) ssa.Value {
	for depth := 0; depth < maxInlineExprDepth; depth++ {
		cast, ok := ssa.ToTypeCast(value)
		if !ok || e.readsComputedName(value) || e.aliasIDs[value.GetId()] != 0 {
			break
		}
		t := e.cType(value.GetType())
		if t == nil || (t.Kind != TypeUInt && t.Kind != TypeInt) || t.Bits < width {
			break
		}
		next, ok := e.fn.GetValueById(cast.Value)
		if !ok || next == nil || next == value {
			break
		}
		value = next
	}
	return value
}

// Addition and subtraction commute with truncation. wrapWidth masks the
// result or proves only those bits are read. Keep a full unsigned operand
// so C does not promote the operation to signed arithmetic.
func (e *ssaEmitter) lowArithmeticOperand(v ssa.Value, width int64) ssa.Value {
	base := e.lowBitsSource(v, width)
	if base == v || e.inlineLoads[base.GetId()] || e.cType(v.GetType()).Kind != TypeUInt {
		return v
	}
	// Preserve constant interpretation at the operation's own width.
	if _, ok := ssa.ToConstInst(base); ok || !sameCType(e.exprCType(base), unsignedType(8)) {
		return v
	}
	return base
}

func maskWidth(mask ssa.Value) int64 {
	n, ok := constInt(mask)
	if !ok || n <= 0 {
		return 0
	}
	return int64(bits.Len64(uint64(n)))
}

// Merge adjacent masks before printing the expression. Stop at a named
// result so that no shared computation is evaluated a second time.
func (e *ssaEmitter) combinedMask(v, mask ssa.Value, depth int) (string, bool) {
	n, ok := constInt(mask)
	if !ok || n <= 0 || e.renderedPointer(mask) {
		return "", false
	}
	first := v
	for i := 0; i < maxInlineExprDepth; i++ {
		and, ok := ssa.ToBinOp(v)
		if !ok || and.Op != ssa.OpAnd || !e.inlineIDs[and.GetId()] || e.aliasIDs[and.GetId()] != 0 {
			break
		}
		rhs, _ := e.fn.GetValueById(and.Y)
		m, ok := constInt(rhs)
		if !ok || m <= 0 || e.renderedPointer(rhs) {
			break
		}
		lhs, ok := e.fn.GetValueById(and.X)
		if !ok || lhs == nil {
			break
		}
		v, n = lhs, n&m
	}
	if first == v && !e.readableC {
		return "", false
	}
	if n != 0 {
		v = e.lowBitsSource(v, int64(bits.Len64(uint64(n))))
	}
	text := e.integerOperandText(v, e.expressionAt(v, depth+1))
	if e.readableC {
		switch n {
		case 0xffffffff:
			return fmt.Sprintf("((uint32_t)(%s))", text), true
		case 0xffff:
			return fmt.Sprintf("((uint16_t)(%s))", text), true
		case 0xff:
			return fmt.Sprintf("((uint8_t)(%s))", text), true
		case 0:
			return "0", true
		}
	}
	return fmt.Sprintf("(%s & 0x%xULL)", text, n), true
}

func maskFits(value ssa.Value, target *CType) bool {
	op, ok := ssa.ToBinOp(value)
	if !ok || op.Op != ssa.OpAnd || target == nil || target.Kind != TypeUInt {
		return false
	}
	r, _ := op.GetValueById(op.Y)
	width := maskWidth(r)
	return width > 0 && width <= target.Bits
}

// An unsigned right shift of a zero-extended word cannot introduce
// high bits. Require the actual narrowing operation, not merely the
// SSA width of a register that may still contain unrelated high bits.
func (e *ssaEmitter) shiftFits(value ssa.Value, target *CType) bool {
	op, ok := ssa.ToBinOp(value)
	if !ok || op.Op != ssa.OpShr || target.Kind != TypeUInt || e.cType(op.GetType()).Kind != TypeUInt ||
		e.readsComputedName(value) || e.aliasIDs[op.GetId()] != 0 {
		return false
	}
	right, _ := e.fn.GetValueById(op.Y)
	n, ok := constInt(right)
	if !ok || n < 0 || n >= 64 || e.renderedPointer(right) {
		return false
	}
	left, _ := e.fn.GetValueById(op.X)
	cast, ok := ssa.ToTypeCast(left)
	if !ok || e.readsComputedName(left) || e.aliasIDs[op.X] != 0 {
		return false
	}
	t := e.cType(cast.GetType())
	return t.Kind == TypeUInt && t.Bits > n && t.Bits-n <= target.Bits
}

func integerComparison(v ssa.Value) bool {
	op, ok := ssa.ToBinOp(v)
	if ok {
		switch op.Op {
		case ssa.OpLt, ssa.OpGt, ssa.OpLtEq, ssa.OpGtEq, ssa.OpEq, ssa.OpNotEq:
			return true
		}
	}
	return false
}

// Assignment can absorb an integer conversion only if this does not
// discard an intermediate truncation or change an extension.
func absorbsCast(dst, target, src *CType) bool {
	if !implicitConversion(dst, target) || !implicitConversion(dst, src) {
		return false
	}
	if integerCType(target) && integerCType(dst) && dst.Bits > target.Bits {
		return integerCType(src) && (sameCType(src, target) ||
			src.Bits < target.Bits && (target.Signed || !src.Signed))
	}
	return true
}

// An unsigned suffix would make a signed negative operand compare as
// a large positive number.
func signedComparisonOperand(v ssa.Value, text string) string {
	if n, ok := constInt(v); ok && n >= -2147483648 && n <= 2147483647 {
		return strconv.FormatInt(n, 10)
	}
	return text
}

// A narrow unsigned value in a 64-bit register is its low bits, zero
// extended. State that operation once instead of nested narrowing and
// widening casts. Keep arithmetic on the carrier unsigned and 64 bits wide.
func (e *ssaEmitter) zeroExtendedText(value ssa.Value, text string) (string, bool) {
	cast, ok := ssa.ToTypeCast(value)
	if !ok || e.readsComputedName(value) {
		return "", false
	}
	t := e.cType(cast.GetType())
	if t.Kind != TypeUInt || t.Bits >= 64 {
		return "", false
	}
	arg, ok := strings.CutPrefix(text, "("+CTypeName(t)+")")
	if !ok {
		// The narrowing cast may have become a U suffix. Widen the
		// literal itself so the next shift still uses a full register.
		if t.Bits == 32 && strings.HasPrefix(text, "0x") && strings.HasSuffix(text, "U") {
			if _, err := strconv.ParseUint(text[2:len(text)-1], 16, 32); err == nil {
				return text + "LL", true
			}
		}
		// A fitting mask may already have replaced the narrowing cast.
		// Its ULL literal supplies the word width needed by a shift.
		base, _ := e.fn.GetValueById(cast.Value)
		if e.aliasIDs[value.GetId()] == 0 && maskFits(base, t) && sameCType(e.exprCType(base), unsignedType(8)) {
			return text, true
		}
		return "", false
	}
	if strings.ContainsAny(arg, `"'`) {
		return "", false
	}
	// A pointer is first converted to its address width. The 64-bit
	// operand conversion below performs that step for the masked form.
	if e.p != nil && e.p.pointerSize == 8 {
		arg = strings.TrimPrefix(arg, "(uintptr_t)")
	}
	inner := stripOuterParens(arg)
	if inner == arg || inner == "" {
		return "", false
	}
	base, _ := e.fn.GetValueById(cast.Value)
	base = e.lowBitsSource(base, t.Bits)
	if base == nil {
		return "", false
	}
	if e.shiftFits(base, t) {
		return inner, true
	}
	// A named unsigned load is already held in a full-width temporary.
	// Reuse it only when every live reader discards the high bits, so a
	// register join can share its name without dropping a truncation.
	if effect := e.loadResults[base.GetId()]; effect != nil && effect.Width != 0 && !effect.Signed &&
		int64(effect.Width) < t.Bits && (e.inlineLoads[base.GetId()] || inner == e.valueName(base.GetId())) &&
		sameCType(e.exprCType(base), unsignedType(8)) && e.onlyLowBitsRead(cast.GetId(), t.Bits) {
		return inner, true
	}
	if e.renderedPointer(base) {
		inner = e.integerOperandText(base, inner)
	}
	mask := uint64(1)<<t.Bits - 1
	// A coalesced phi can hide an existing zero extension. Accept only
	// an inline scalar expression with the very same unsigned mask.
	if anchor := e.resolveAlias(base.GetId()); anchor != base.GetId() &&
		e.aliasIDs[anchor] == 0 && !e.named[anchor] && maskedSlotRHS.MatchString(inner) &&
		strings.HasSuffix(inner, fmt.Sprintf(" & 0x%xULL)", mask)) {
		source, _ := e.fn.GetValueById(anchor)
		if source != nil && !e.readsComputedName(source) && maskFits(source, t) &&
			sameCType(e.exprCType(source), unsignedType(8)) {
			return inner, true
		}
	}
	if n, ok := constInt(base); ok {
		// Only a fitting, explicitly unsigned word can skip both casts.
		return inner, uint64(n) <= mask && strings.HasSuffix(inner, "ULL")
	}
	if e.readableC && t.Bits < 64 {
		cast := "uint32_t"
		if t.Bits == 8 {
			cast = "uint8_t"
		} else if t.Bits == 16 {
			cast = "uint16_t"
		}
		return fmt.Sprintf("((uint64_t)(%s)(%s))", cast, inner), true
	}
	return fmt.Sprintf("(%s & 0x%xULL)", inner, mask), true
}

// A register may be truncated, widened and then merged into a phi. Its
// original high bits are irrelevant when every consumer discards them.
func (e *ssaEmitter) onlyLowBitsRead(id, width int64) bool {
	queue := []int64{id}
	budget := maxInlineExprDepth // Stay conservative on cycles and large merges.
	for len(queue) != 0 {
		current := queue[0]
		queue = queue[1:]
		budget -= len(e.live[current])
		if len(e.live[current]) == 0 || budget < 0 {
			return false
		}
		for _, use := range e.live[current] {
			if use.effect {
				return false
			}
			user, _ := e.fn.GetInstructionById(use.at)
			switch u := user.(type) {
			case *ssa.BinOp:
				if u.Op == ssa.OpAnd && u.X == current {
					mask, _ := u.GetValueById(u.Y)
					if n := maskWidth(mask); n != 0 && n <= width {
						goto userOK
					}
				}
				if u.Op == ssa.OpAnd || u.Op == ssa.OpOr || u.Op == ssa.OpXor ||
					u.Op == ssa.OpAdd || u.Op == ssa.OpSub || u.Op == ssa.OpMul || u.Op == ssa.OpShl {
					ut := e.cType(u.GetType())
					if ut != nil && ut.Kind == TypeUInt && ut.Bits > 0 && ut.Bits <= width {
						goto userOK
					}
				}
				return false
			case *ssa.TypeCast:
				typ := e.cType(u.GetType())
				if integerCType(typ) && typ.Bits <= width {
					continue
				}
				if !integerCType(typ) && !pointerCType(typ) {
					return false
				}
			case *ssa.Phi:
			default:
				return false
			}
		userOK:
			queue = append(queue, use.at)
		}
	}
	return true
}

func (e *ssaEmitter) addressNeedsWidth(v ssa.Value) bool {
	t := e.cType(v.GetType())
	return integerCType(t) && t.Bits < e.p.pointerSize*8 && !e.onlyLowBitsRead(v.GetId(), t.Bits)
}

// Integer promotion can leave bits above a LowIR result's width. Preserve
// the wrap before a wider reader (including a zero extension) observes it.
func (e *ssaEmitter) wrapWidth(op *ssa.BinOp) int64 {
	switch op.Op {
	case ssa.OpAdd, ssa.OpSub, ssa.OpMul, ssa.OpShl:
	default:
		return 0
	}
	typ := e.cType(op.GetType())
	if typ.Kind != TypeUInt || typ.Bits < 8 || typ.Bits >= 64 || e.onlyLowBitsRead(op.GetId(), typ.Bits) {
		return 0
	}
	if e.wrapParent == uint16(typ.Bits) {
		return 0
	}
	return typ.Bits
}
