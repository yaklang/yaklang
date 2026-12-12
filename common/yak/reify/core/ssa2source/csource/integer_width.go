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

func maskWidth(mask ssa.Value) int64 {
	n, ok := constInt(mask)
	if !ok || n <= 0 {
		return 0
	}
	return int64(bits.Len64(uint64(n)))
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
	if !ok || strings.ContainsAny(arg, `"'`) {
		return "", false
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
	if e.renderedPointer(base) {
		inner = e.integerOperandText(base, inner)
	}
	if _, ok := constInt(base); ok {
		return "", false
	}
	return fmt.Sprintf("(%s & 0x%xULL)", inner, (uint64(1)<<t.Bits)-1), true
}
