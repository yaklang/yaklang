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
	OpUShr     = `ushr`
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
)

// foldableConstOperand guards constant arithmetic/comparison folding so
// placeholder, extern, closure-captured, or mutated/stale member constants
// are never folded, while still permitting ordinary local struct/field literals
// whose owning object has benign read/by-value users.
func foldableConstOperand(v Value) (*ConstInst, bool) {
	c, ok := ToConstInst(v)
	if !ok || c == nil || c.ConstType != ConstTypeNormal || c.IsExtern() || valueCapturedByClosure(v) {
		return nil, false
	}
	var child Value = c
	for depth := 0; child.IsMember(); depth++ {
		if depth >= 16 {
			return nil, false
		}
		owners := child.GetObjectKeyPairs()
		if len(owners) == 0 {
			break
		}
		if len(owners) > 1 {
			for _, pair := range owners {
				if pair.Object != nil && (pair.Object.IsExtern() || pair.Object.Masked() || valueCapturedByClosure(pair.Object)) {
					return nil, false
				}
			}
			break
		}
		object, key := owners[0].Object, owners[0].Key
		if object.IsExtern() || object.Masked() || valueCapturedByClosure(object) {
			return nil, false
		}
		if current, ok := GetLatestMemberByKey(object, key); ok && current != child && (child.GetId() <= 0 || current.GetId() != child.GetId()) {
			return nil, false
		}
		child = object
	}
	return c, true
}

func HandlerBinOp(b *BinOp) (ret Value) {
	x, ok := b.GetValueById(b.X)
	if !ok || x == nil {
		return CalcBinary(b)
	}
	y, ok := b.GetValueById(b.Y)
	if !ok || y == nil {
		return CalcBinary(b)
	}
	defer func() {
		if ret == nil || ret == x || ret == y {
			return
		}
		if c, ok := ToConstInst(ret); ok {
			c.Origin = b.GetId()
		}
	}()

	if cX, ok := foldableConstOperand(x); ok {
		if cY, ok := foldableConstOperand(y); ok {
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
	if c, ok := foldableConstOperand(y); ok {
		// y const
		if v := CalcConstBinarySide(c, x, b.Op); v != nil {
			return v
		}
	}

	// both not const

	return CalcBinary(b)
}

func HandlerUnOp(u *UnOp) (ret Value) {
	x, ok := u.GetValueById(u.X)
	if !ok || x == nil {
		return u
	}
	defer func() {
		if ret == nil || ret == x {
			return
		}
		if c, ok := ToConstInst(ret); ok {
			c.Origin = u.GetId()
		}
	}()

	if c, ok := foldableConstOperand(x); ok {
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
	if c == nil || c.ConstType != ConstTypeNormal {
		return nil
	}
	switch op {
	case OpLogicAnd:
		if c.IsBoolean() {
			if c.Boolean() {
				// true & A => A
				return v
			} else {
				// false & A => false (fresh ConstInst so input Origin is untouched)
				return NewConst(false)
			}
		}
	case OpLogicOr:
		if c.IsBoolean() {
			if c.Boolean() {
				// true || A => true (fresh ConstInst so input Origin is untouched)
				return NewConst(true)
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
	// A literal nested in a fresh container is still known only if every
	// owner along the path is unambiguous and has not escaped. Bound the walk
	// for recursive containers and adversarially deep expressions.
	var child Value = c
	for depth := 0; child.IsMember(); depth++ {
		if depth >= 16 {
			return nil, false
		}
		owners := child.GetObjectKeyPairs()
		if len(owners) != 1 {
			return nil, false
		}
		object, key := owners[0].Object, owners[0].Key
		if object.GetOpcode() != SSAOpcodeMake || object.IsExtern() ||
			object.GetBlock() != c.GetBlock() || object.HasUsers() || valueCapturedByClosure(object) {
			return nil, false
		}
		for _, pair := range object.GetMemberPairs() {
			if _, known := ToConstInst(pair.Key); !known {
				return nil, false
			}
		}
		current, ok := GetLatestMemberByKey(object, key)
		// A spilled member is resolved through its owning object's store as a
		// LazyInstruction. Compare its identity, not the wrapper with its payload.
		if !ok || current != child && (child.GetId() <= 0 || current.GetId() != child.GetId()) {
			return nil, false
		}
		child = object
	}
	return c, true
}

// foldableShift reports whether a shift count can be folded. Go requires a
// non-negative count, and a count of 64 or more has no single meaning across
// the machine widths Reify handles.
func foldableShift(count int64) bool {
	return count >= 0 && count < 64
}

// unsignedConstantValue returns the value of an unsigned integer constant and
// the width its type declares, zero when the type has no width. The dynamic Go
// type and the iN type spelling both carry unsignedness; a plain number type
// does not.
func unsignedConstantValue(constant *ConstInst) (uint64, uint16, bool) {
	if constant == nil {
		return 0, 0, false
	}
	bits := uint16(0)
	if typ := constant.GetType(); typ != nil {
		if width := unsignedTypeWidth(typ.String()); width > 0 {
			bits = width
		}
	}
	var value uint64
	switch raw := constant.value.(type) {
	case uint:
		value = uint64(raw)
	case uint8:
		value = uint64(raw)
	case uint16:
		value = uint64(raw)
	case uint32:
		value = uint64(raw)
	case uint64:
		value = raw
	default:
		if bits == 0 {
			return 0, 0, false
		}
		value = uint64(constant.Number())
	}
	if bits > 0 && bits < 64 {
		value &= (uint64(1) << bits) - 1
	}
	return value, bits, true
}

// unsignedTypeWidth reads the width from the unsigned integer type spelling iN.
func unsignedTypeWidth(name string) uint16 {
	if len(name) < 2 || name[0] != 'i' {
		return 0
	}
	width := 0
	for _, char := range name[1:] {
		if char < '0' || char > '9' {
			return 0
		}
		width = width*10 + int(char-'0')
	}
	if width <= 0 || width > 64 {
		return 0
	}
	return uint16(width)
}

// foldUnsigned applies an operation with unsigned semantics. It returns nil
// when the operation is not one whose result depends on signedness, or when the
// operands are not both numbers.
func foldUnsigned(x, y *ConstInst, op BinaryOpcode) *ConstInst {
	left, leftBits, leftUnsigned := unsignedConstantValue(x)
	right, rightBits, rightUnsigned := unsignedConstantValue(y)
	if !leftUnsigned && !rightUnsigned {
		return nil
	}
	// C converts both operands to the unsigned type, so a plain literal takes
	// the unsigned width of the other side.
	bits := leftBits
	if rightBits > bits {
		bits = rightBits
	}
	if !leftUnsigned {
		if !x.IsNumber() {
			return nil
		}
		left = uint64(x.Number())
	}
	if !rightUnsigned {
		if !y.IsNumber() {
			return nil
		}
		right = uint64(y.Number())
	}
	mask := func(value uint64) uint64 {
		if bits > 0 && bits < 64 {
			return value & ((uint64(1) << bits) - 1)
		}
		return value
	}
	left, right = mask(left), mask(right)
	var folded *ConstInst
	switch op {
	case OpDiv:
		if right == 0 {
			return nil
		}
		folded = NewConst(mask(left / right))
	case OpMod:
		if right == 0 {
			return nil
		}
		folded = NewConst(mask(left % right))
	case OpShr:
		if !foldableShift(int64(right)) {
			return nil
		}
		folded = NewConst(mask(left >> right))
	case OpGt:
		folded = NewConst(left > right)
	case OpLt:
		folded = NewConst(left < right)
	case OpGtEq:
		folded = NewConst(left >= right)
	case OpLtEq:
		folded = NewConst(left <= right)
	default:
		return nil
	}
	if folded != nil && folded.IsNumber() {
		if typ := x.GetType(); typ != nil && leftUnsigned {
			folded.SetType(typ)
		} else if typ := y.GetType(); typ != nil && rightUnsigned {
			folded.SetType(typ)
		}
	}
	return folded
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
	case OpUShr:
		// A logical shift of a negative operand depends on the source
		// integer width. Keep that operation in SSA when width is unknown.
		if n, ok := x.Uint64(); ok && rightInt && right >= 0 && right < 32 {
			return NewConst(n >> right)
		}
	case OpShr:
		if folded := foldUnsigned(x, y, op); folded != nil {
			return folded
		}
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
		if folded := foldUnsigned(x, y, op); folded != nil {
			return folded
		}
		if leftInt && rightInt {
			if right == 0 || (left == math.MinInt64 && right == -1) {
				return nil
			}
			return NewConst(left / right)
		}
	case OpMod:
		if folded := foldUnsigned(x, y, op); folded != nil {
			return folded
		}
		if leftInt && rightInt {
			if right == 0 || (left == math.MinInt64 && right == -1) {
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
	if x.GetTypeKind() == BooleanTypeKind || y.GetTypeKind() == BooleanTypeKind {
		if !x.IsBoolean() || !y.IsBoolean() {
			return false, false
		}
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
