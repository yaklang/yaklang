package ssa

import (
	"math"
)

const (
	OpNone = ``
)

type BinaryOpcode string

const (
	OpLogicAnd = `LogicAnd`
	OpLogicOr  = `LogicOr`
	OpAnd      = `and`
	OpAndNot   = `and-not`
	OpOr       = `or`
	OpXor      = `xor`
	OpShl      = `shl`
	OpShr      = `shr`
	OpAdd      = `add`
	OpSub      = `sub`
	OpMod      = `mod`
	OpMul      = `mul`
	OpDiv      = `div`
	OpGt       = `gt`
	OpLt       = `lt`
	OpLtEq     = `ltEq`
	OpGtEq     = `gtEq`
	OpNotEq    = `neq`
	OpEq       = `eq`
	OpIn       = `in`
	OpSend     = `send`
	OpPow      = `pow`
	// OpStore writes the right operand to the memory the left operand addresses.
	// It produces no value of its own: a frontend that lifts machine code uses it
	// to keep a write in the instruction stream with both sides visible.
	OpStore = `store`
	// OpFieldAddr selects storage, not its contents. Y is a field name or an index.
	OpFieldAddr = `fieldaddr`
)

var CompareOpcode = []string{OpGt, OpLt, OpLtEq, OpGtEq, OpNotEq, OpEq}

func IsCompareOpcode(i BinaryOpcode) bool {
	for _, v := range CompareOpcode {
		if v == string(i) {
			return true
		}
	}
	return false
}

type UnaryOpcode string

const (
	OpNot        = `not`
	OpPlus       = `plus`
	OpNeg        = `neg`
	OpChan       = `chan`
	OpBitwiseNot = `bitwise-not`
	// OpLoad reads the memory the operand addresses. The result holds the loaded
	// value, and the operand stays in the use chain as the address.
	OpLoad = `load`
	// OpValueCopy snapshots a by-value aggregate (not the handle representing it).
	OpValueCopy = `value-copy`
	// OpSpill reads a slot of the current frame that no recorded write filled.
	// The read is still shown, but the value is the lifter's own scratch space,
	// so a caller cannot rely on it.
	OpSpill = `spill`
)

func HandlerBinOp(b *BinOp) (ret Value) {
	defer func() {
		if c, ok := ToConstInst(ret); ok {
			c.Origin = b.GetId()
		}
	}()

	x, ok := b.GetValueById(b.X)
	if !ok || x == nil {
		return CalcBinary(b)
	}
	y, ok := b.GetValueById(b.Y)
	if !ok || y == nil {
		return CalcBinary(b)
	}
	if cX, ok := ToConstInst(x); ok {
		if cY, ok := ToConstInst(y); ok {
			// both const
			if v := CalcConstBinary(cX, cY, b.Op); v != nil {
				return v
			}

		} else {
			// x const
			if v := CalcConstBinarySide(cX, y, b.Op); v != nil {
				return v
			}
		}
	}
	if c, ok := ToConstInst(y); ok {
		// y const
		if v := CalcConstBinarySide(c, x, b.Op); v != nil {
			return v
		}
	}

	// both not const

	return CalcBinary(b)
}

func HandlerUnOp(u *UnOp) (ret Value) {
	defer func() {
		if c, ok := ToConstInst(ret); ok {
			c.Origin = u.GetId()
		}
	}()

	x, ok := u.GetValueById(u.X)
	if !ok || x == nil {
		return u
	}
	if c, ok := ToConstInst(x); ok {
		if v := CalcConstUnary(c, u.Op); v != nil {
			return v
		}
	}
	return u
}

func CalcBinary(b *BinOp) Value {
	isNot := func(xid, yid int64) bool {
		x, ok := b.GetValueById(xid)
		if !ok || x == nil {
			return false
		}
		y, ok := b.GetValueById(yid)
		if !ok || y == nil {
			return false
		}
		if u, ok := x.(*UnOp); ok {
			if u.X == y.GetId() && u.Op == OpNot {
				return true
			}
		}
		return false
	}

	switch b.Op {
	case OpLogicOr:
		if isNot(b.X, b.Y) || isNot(b.Y, b.X) {
			// ~x || x
			return NewConst(true)
		}
	case OpLogicAnd:
		if isNot(b.X, b.Y) || isNot(b.Y, b.X) {
			// ~x && x
			return NewConst(false)
		}
	}
	return b
}

// maxFoldedConstStringLen bounds constant folding of string concatenation. It is
// far above any hand-written literal and far below the 100-384 KB generated
// sources whose prefixes dominated the live heap.
const maxFoldedConstStringLen = 8192

func CalcConstBinarySide(c *ConstInst, v Value, op BinaryOpcode) Value {
	switch op {
	case OpLogicAnd:
		if c.IsBoolean() {
			if c.Boolean() {
				// true & A => A
				return v
			} else {
				// false & A => false
				return c
			}
		}
	case OpLogicOr:
		if c.IsBoolean() {
			if c.Boolean() {
				// true || A => true
				return c
			} else {
				// false || A => A
				return v
			}
		}
	case OpMul:
		if value, ok := c.Int64(); ok && value == 1 {
			// A * 1 => A
			return v
		}
	}
	return nil
}

// ConstantBoolean recognizes a Boolean that cannot be replaced by a captured write.
func ConstantBoolean(value Value) (bool, bool) {
	if c, ok := ReachingConstant(value); ok {
		boolean, known := c.GetRawValue().(bool)
		return boolean, known
	}
	return false, false
}

// ReachingConstant returns a literal that can be used to select control flow.
func ReachingConstant(value Value) (*ConstInst, bool) {
	c, ok := ToConstInst(value)
	if !ok || c == nil || c.ConstType != ConstTypeNormal || c.IsExtern() || valueCapturedByClosure(value) {
		return nil, false
	}
	if !c.IsMember() {
		return c, true
	}
	// Fresh literal containers can supply a constant before the container
	// reaches an operation that could write to it or retain an alias.
	owners := c.GetObjectKeyPairs()
	if len(owners) != 1 {
		return nil, false
	}
	object, key := owners[0].Object, owners[0].Key
	if object.GetOpcode() != SSAOpcodeMake || object.IsExtern() || object.IsMember() ||
		object.GetBlock() != c.GetBlock() || object.HasUsers() || valueCapturedByClosure(object) {
		return nil, false
	}
	for _, pair := range object.GetMemberPairs() {
		if _, known := ToConstInst(pair.Key); !known {
			return nil, false
		}
	}
	current, ok := GetLatestMemberByKey(object, key)
	return c, ok && current == c
}

// foldableShift reports whether a shift count can be folded. Go requires a
// non-negative count, and a count of 64 or more has no single meaning across
// the machine widths Reify handles.
func foldableShift(count int64) bool {
	return count >= 0 && count < 64
}

func CalcConstBinary(x, y *ConstInst, op BinaryOpcode) *ConstInst {
	if x == nil || y == nil {
		return nil
	}
	left, leftInt := x.Int64()
	right, rightInt := y.Int64()
	switch op {
	case OpShl:
		if leftInt && rightInt {
			// A shift count outside [0, 63] cannot be folded: Go panics on a
			// negative count and the machine masks it. Leave the operation in
			// place instead of guessing a value.
			if !foldableShift(right) {
				return nil
			}
			return NewConst(left << right)
		}
	case OpPow:
		if leftInt && rightInt {
			return NewConst(math.Pow(float64(left), float64(right)))
		}
	case OpShr:
		if leftInt && rightInt {
			if !foldableShift(right) {
				return nil
			}
			return NewConst(left >> right)
		}
	case OpAnd, OpLogicAnd:
		if leftInt && rightInt {
			return NewConst(left & right)
		} else if x.IsBoolean() && y.IsBoolean() {
			return NewConst(x.Boolean() && y.Boolean())
		} else if x.IsBoolean() && rightInt {
			return NewConst(x.Boolean() && right != 0)
		} else if leftInt && y.IsBoolean() {
			return NewConst(left != 0 && y.Boolean())
		}
	case OpAndNot:

	case OpOr, OpLogicOr:
		if leftInt && rightInt {
			return NewConst(left | right)
		} else if x.IsBoolean() && y.IsBoolean() {
			return NewConst(x.Boolean() || y.Boolean())
		}
	case OpXor:
		if leftInt && rightInt {
			return NewConst(left ^ right)
		}
	case OpAdd:
		if x.IsFloat() && y.IsFloat() {
			xf, _ := x.Float64()
			yf, _ := y.Float64()
			return NewConst(xf + yf)
		}
		if leftInt && rightInt {
			return NewConst(left + right)
		}
		if x.IsString() && y.IsString() {
			// Folding builds a new string per concatenation. A yaklang scan folds
			// generated sources that concatenate hundreds of 1 KB fragments, so the
			// left-associative chain kept ~4000 prefixes of up to 384 KB: 1.45 GiB of
			// live heap, 13.5% of the whole scan. Bail out past the cap and the caller
			// keeps the BinOp instruction, which is what the IR needs anyway.
			xs, ys := x.VarString(), y.VarString()
			if len(xs)+len(ys) > maxFoldedConstStringLen {
				return nil
			}
			return NewConst(xs + ys)
		}
	case OpSub:
		if x.IsFloat() && y.IsFloat() {
			xf, _ := x.Float64()
			yf, _ := y.Float64()
			return NewConst(xf - yf)
		}
		if leftInt && rightInt {
			return NewConst(left - right)
		}
	case OpMul:
		if x.IsFloat() && y.IsFloat() {
			xf, _ := x.Float64()
			yf, _ := y.Float64()
			return NewConst(xf * yf)
		}
		if leftInt && rightInt {
			return NewConst(left * right)
		}
	case OpDiv:
		if x.IsFloat() && y.IsFloat() {
			xf, _ := x.Float64()
			yf, _ := y.Float64()
			if yf == 0 {
				return nil
			}
			return NewConst(xf / yf)
		}
		if leftInt && rightInt {
			if right == 0 {
				return nil
			}
			return NewConst(left / right)
		}
	case OpMod:
		if leftInt && rightInt {
			if right == 0 {
				return nil
			}
			return NewConst(left % right)
		}
	case OpGt:
		if order, ok := x.CompareInt(y.Const); ok {
			return NewConst(order > 0)
		}
	case OpLt:
		if order, ok := x.CompareInt(y.Const); ok {
			return NewConst(order < 0)
		}
	case OpGtEq:
		if order, ok := x.CompareInt(y.Const); ok {
			return NewConst(order >= 0)
		}
	case OpLtEq:
		if order, ok := x.CompareInt(y.Const); ok {
			return NewConst(order <= 0)
		}
	case OpEq:
		if equal, ok := constValuesEqual(x, y); ok {
			return NewConst(equal)
		}
	case OpNotEq:
		if equal, ok := constValuesEqual(x, y); ok {
			return NewConst(!equal)
		}
	}
	return nil
}

// constValuesEqual compares constants by their numeric, string, or boolean
// value. The same literal reaches the fold as different Go types (int from
// the parser, int64 from a previous fold such as 2*3). Interface equality
// would report 6 == 6 as false. ok is false when the two constants have no
// common comparison.
func constValuesEqual(x, y *ConstInst) (equal bool, ok bool) {
	if x == nil || y == nil {
		return false, false
	}
	if order, ok := x.CompareInt(y.Const); ok {
		return order == 0, true
	}
	if x.IsFloat() && y.IsFloat() {
		xf, _ := x.Float64()
		yf, _ := y.Float64()
		return xf == yf, true
	}
	if x.IsString() && y.IsString() {
		return x.VarString() == y.VarString(), true
	}
	if x.IsBoolean() && y.IsBoolean() {
		return x.Boolean() == y.Boolean(), true
	}
	if x.GetTypeKind() == y.GetTypeKind() {
		return x.value == y.value, true
	}
	return false, false
}

// OpNone UnaryOpcode = iota
// OpNot              // !
// OpPlus             // +
// OpNeg              // -
// OpChan             // ->
func CalcConstUnary(x *ConstInst, op UnaryOpcode) *ConstInst {
	if x == nil {
		return nil
	}
	value, isInt := x.Int64()
	switch op {
	case OpNone:
		return x
	case OpBitwiseNot:
		if isInt {
			return NewConst(^value)
		}
	case OpNot:
		if x.IsBoolean() {
			return NewConst(!x.Boolean())
		}
	case OpPlus:
		if isInt {
			return NewConst(+value)
		}
	case OpNeg:
		if isInt {
			return NewConst(-(value))
		}
	case OpChan:
	}

	return nil
}
