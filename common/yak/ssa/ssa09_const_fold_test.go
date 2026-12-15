package ssa

import (
	"math"
	"testing"
)

func TestSSA09FloatZeroAndNaNPoolBits(t *testing.T) {
	t.Run("float64_pos_then_neg_zero", func(t *testing.T) {
		p := NewConst(float64(0)).GetRawValue().(float64)
		n := NewConst(math.Copysign(0, -1)).GetRawValue().(float64)
		if math.Signbit(p) || !math.Signbit(n) {
			t.Fatalf("+0 and -0 merged: %016x %016x", math.Float64bits(p), math.Float64bits(n))
		}
	})
	t.Run("float64_neg_then_pos_zero", func(t *testing.T) {
		n := NewConst(math.Copysign(0, -1)).GetRawValue().(float64)
		p := NewConst(float64(0)).GetRawValue().(float64)
		if !math.Signbit(n) || math.Signbit(p) {
			t.Fatalf("-0 and +0 merged: %016x %016x", math.Float64bits(n), math.Float64bits(p))
		}
	})
	t.Run("float32_pos_and_neg_zero", func(t *testing.T) {
		p := NewConst(float32(0)).GetRawValue().(float32)
		n := NewConst(float32(math.Copysign(0, -1))).GetRawValue().(float32)
		if math.Float32bits(p) != 0x00000000 || math.Float32bits(n) != 0x80000000 {
			t.Fatalf("float32 zero bits got %08x %08x", math.Float32bits(p), math.Float32bits(n))
		}
	})
	t.Run("float64_nan_payloads_distinct", func(t *testing.T) {
		nan1 := math.Float64frombits(0x7ff8000000000001)
		nan2 := math.Float64frombits(0x7ff8000000000002)
		c1 := NewConst(nan1).GetRawValue().(float64)
		c2 := NewConst(nan2).GetRawValue().(float64)
		if math.Float64bits(c1) != 0x7ff8000000000001 || math.Float64bits(c2) != 0x7ff8000000000002 {
			t.Fatalf("NaN payloads altered: %016x %016x", math.Float64bits(c1), math.Float64bits(c2))
		}
	})
	t.Run("float64_infinities", func(t *testing.T) {
		posInf := NewConst(math.Inf(1)).GetRawValue().(float64)
		negInf := NewConst(math.Inf(-1)).GetRawValue().(float64)
		if !math.IsInf(posInf, 1) || !math.IsInf(negInf, -1) {
			t.Fatalf("infinities altered: %v %v", posInf, negInf)
		}
	})
}

func TestSSA09DivisionAndOverflowFolding(t *testing.T) {
	t.Run("unsigned_div_and_mod_by_zero_not_folded", func(t *testing.T) {
		for _, op := range []BinaryOpcode{OpDiv, OpMod} {
			if v := CalcConstBinary(NewConst(uint64(7)), NewConst(uint64(0)), op); v != nil {
				t.Fatalf("unsigned %s by zero folded to %v", op, v.GetRawValue())
			}
			if v := CalcConstBinary(NewConst(uint32(7)), NewConst(uint32(0)), op); v != nil {
				t.Fatalf("uint32 %s by zero folded to %v", op, v.GetRawValue())
			}
		}
	})
	t.Run("unsigned_div_control", func(t *testing.T) {
		q := CalcConstBinary(NewConst(uint64(7)), NewConst(uint64(2)), OpDiv)
		if q == nil || q.Number() != 3 {
			t.Fatalf("uint64 7/2 got %v", q)
		}
		r := CalcConstBinary(NewConst(uint64(7)), NewConst(uint64(2)), OpMod)
		if r == nil || r.Number() != 1 {
			t.Fatalf("uint64 7%%2 got %v", r)
		}
	})
	t.Run("signed_div_by_zero_and_minint_div_neg1_not_folded", func(t *testing.T) {
		if v := CalcConstBinary(NewConst(int64(7)), NewConst(int64(0)), OpDiv); v != nil {
			t.Fatalf("signed 7/0 folded to %v", v.GetRawValue())
		}
		if v := CalcConstBinary(NewConst(int64(math.MinInt64)), NewConst(int64(-1)), OpDiv); v != nil {
			t.Fatalf("MinInt64/-1 folded to %v", v.GetRawValue())
		}
		if v := CalcConstBinary(NewConst(int64(math.MinInt64)), NewConst(int64(-1)), OpMod); v != nil {
			t.Fatalf("MinInt64%%-1 folded to %v", v.GetRawValue())
		}
	})
}

func TestSSA09PlaceholderAndSideOriginIsolation(t *testing.T) {
	t.Run("placeholder_zero_not_equal_to_zero", func(t *testing.T) {
		_, b := newTestBuilder(t)
		ph := b.EmitConstInstPlaceholder(0)
		got := b.EmitBinOp(OpEq, ph, b.EmitConstInst(0))
		if c, ok := ConstantBoolean(got); ok {
			t.Fatalf("placeholder(0) == 0 folded to %t", c)
		}
		gotNeq := b.EmitBinOp(OpNotEq, ph, b.EmitConstInst(0))
		if c, ok := ConstantBoolean(gotNeq); ok {
			t.Fatalf("placeholder(0) != 0 folded to %t", c)
		}
	})
	t.Run("placeholder_bool_not_folded_in_logic_side", func(t *testing.T) {
		_, b := newTestBuilder(t)
		phFalse := b.EmitConstInstPlaceholder(false)
		dyn := b.EmitUndefined("dyn")
		got := b.EmitBinOp(OpLogicAnd, phFalse, dyn)
		if _, ok := ToConstInst(got); ok {
			t.Fatalf("placeholder(false) && dyn folded to const %v", got)
		}
	})
	t.Run("side_fold_does_not_overwrite_input_origin", func(t *testing.T) {
		_, b := newTestBuilder(t)
		cFalse := b.EmitConstInst(false)
		origOrigin := cFalse.Origin
		dyn := b.EmitUndefined("dyn")
		got := b.EmitBinOp(OpLogicAnd, cFalse, dyn)
		if got == nil {
			t.Fatal("expected folded result")
		}
		if cFalse.Origin != origOrigin {
			t.Fatalf("input const Origin mutated from %d to %d", origOrigin, cFalse.Origin)
		}
	})
	t.Run("literal_equality_control", func(t *testing.T) {
		_, b := newTestBuilder(t)
		got := b.EmitBinOp(OpEq, b.EmitConstInst(0), b.EmitConstInst(0))
		if c, ok := ConstantBoolean(got); !ok || !c {
			t.Fatalf("0 == 0 failed to fold to true: %v", got)
		}
	})
}
