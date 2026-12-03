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
		if c.IsNumber() && c.Number() == 1 {
			// A * 1 => A
			return v
		}
	}
	return nil
}

// foldableShift reports whether a shift count can be folded. Go requires a
// non-negative count, and a count of 64 or more has no single meaning across
// the machine widths Reify handles.
func foldableShift(count int64) bool {
	return count >= 0 && count < 64
}

func CalcConstBinary(x, y *ConstInst, op BinaryOpcode) *ConstInst {
	switch op {
	case OpShl:
		if x.IsNumber() && y.IsNumber() {
			// A shift count outside [0, 63] cannot be folded: Go panics on a
			// negative count and the machine masks it. Leave the operation in
			// place instead of guessing a value.
			if !foldableShift(y.Number()) {
				return nil
			}
			return NewConst(x.Number() << y.Number())
		}
	case OpPow:
		if x.IsNumber() && y.IsNumber() {
			return NewConst(math.Pow(float64(x.Number()), float64(y.Number())))
		}
	case OpShr:
		if x.IsNumber() && y.IsNumber() {
			if !foldableShift(y.Number()) {
				return nil
			}
			return NewConst(x.Number() >> y.Number())
		}
	case OpAnd, OpLogicAnd:
		if x.IsNumber() && y.IsNumber() {
			return NewConst(x.Number() & y.Number())
		} else if x.IsBoolean() && y.IsBoolean() {
			return NewConst(x.Boolean() && y.Boolean())
		} else if x.IsBoolean() && y.IsNumber() {
			return NewConst(x.Boolean() && y.Number() != 0)
		} else if x.IsNumber() && y.IsBoolean() {
			return NewConst(x.Number() != 0 && y.Boolean())
		}
	case OpAndNot:

	case OpOr, OpLogicOr:
		if x.IsNumber() && y.IsNumber() {
			return NewConst(x.Number() | y.Number())
		} else if x.IsBoolean() && y.IsBoolean() {
			return NewConst(x.Boolean() || y.Boolean())
		}
	case OpXor:
		if x.IsNumber() && y.IsNumber() {
			return NewConst(x.Number() ^ y.Number())
		}
	case OpAdd:
		if x.IsFloat() && y.IsFloat() {
			return NewConst(x.Float() + y.Float())
		}
		if x.IsNumber() && y.IsNumber() {
			return NewConst(x.Number() + y.Number())
		}
		if x.IsString() && y.IsString() {
			return NewConst(x.VarString() + y.VarString())
		}
	case OpSub:
		if x.IsFloat() && y.IsFloat() {
			return NewConst(x.Float() - y.Float())
		}
		if x.IsNumber() && y.IsNumber() {
			return NewConst(x.Number() - y.Number())
		}
	case OpMul:
		if x.IsFloat() && y.IsFloat() {
			return NewConst(x.Float() * y.Float())
		}
		if x.IsNumber() && y.IsNumber() {
			return NewConst(x.Number() * y.Number())
		}
	case OpDiv:
		if x.IsFloat() && y.IsFloat() {
			if x.Float() == 0 || y.Float() == 0 {
				return NewConst(0)
			}
			return NewConst(x.Float() / y.Float())
		}
		if x.IsNumber() && y.IsNumber() {
			if x.Number() == 0 || y.Number() == 0 {
				return NewConst(0)
			}
			return NewConst(x.Number() / y.Number())
		}
	case OpMod:
		if x.IsNumber() && y.IsNumber() {
			if y.Number() == 0 {
				return NewConst(0)
			}
			return NewConst(x.Number() % y.Number())
		}
	case OpGt:
		if x.IsNumber() && y.IsNumber() {
			return NewConst(x.Number() > y.Number())
		}
	case OpLt:
		if x.IsNumber() && y.IsNumber() {
			return NewConst(x.Number() < y.Number())
		}
	case OpGtEq:
		if x.IsNumber() && y.IsNumber() {
			return NewConst(x.Number() >= y.Number())
		}
	case OpLtEq:
		if x.IsNumber() && y.IsNumber() {
			return NewConst(x.Number() <= y.Number())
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
	if x.IsNumber() && y.IsNumber() {
		return x.Number() == y.Number(), true
	}
	if x.IsFloat() && y.IsFloat() {
		return x.Float() == y.Float(), true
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
	switch op {
	case OpNone:
		return x
	case OpBitwiseNot:
		if x.IsNumber() {
			return NewConst(^x.Number())
		}
	case OpNot:
		if x.IsBoolean() {
			return NewConst(!x.Boolean())
		}
	case OpPlus:
		if x.IsNumber() {
			return NewConst(+x.Number())
		}
	case OpNeg:
		if x.IsNumber() {
			return NewConst(-(x.Number()))
		}
	case OpChan:
	}

	return nil
}
