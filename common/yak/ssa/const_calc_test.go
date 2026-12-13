package ssa

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCalcConstBinaryComparesByValue(t *testing.T) {
	left := NewConst(6)
	right := NewConst(int64(6))

	eq := CalcConstBinary(left, right, OpEq)
	require.NotNil(t, eq)
	require.True(t, eq.Boolean())

	ne := CalcConstBinary(left, right, OpNotEq)
	require.NotNil(t, ne)
	require.False(t, ne.Boolean())

	different := CalcConstBinary(NewConst(6), NewConst(int64(7)), OpNotEq)
	require.NotNil(t, different)
	require.True(t, different.Boolean())

	sameText := CalcConstBinary(NewConst("a"), NewConst("a"), OpEq)
	require.NotNil(t, sameText)
	require.True(t, sameText.Boolean())
	differentText := CalcConstBinary(NewConst("a"), NewConst("b"), OpNotEq)
	require.NotNil(t, differentText)
	require.True(t, differentText.Boolean())
}

func TestConstFloatKeepsLargeUnsignedValuePositive(t *testing.T) {
	value := uint64(math.MaxUint64)
	require.Equal(t, float64(value), NewConst(value).Float())
	native := ^uint(0)
	require.Equal(t, float64(native), NewConst(native).Float())
	ptr := ^uintptr(0)
	require.Equal(t, float64(ptr), NewConst(ptr).Float())
}

func TestConstFloat64Checked(t *testing.T) {
	for _, tt := range []struct {
		name  string
		value any
		want  float64
		ok    bool
	}{
		{name: "float32", value: float32(1.5), want: 1.5, ok: true},
		{name: "float64", value: float64(2.5), want: 2.5, ok: true},
		{name: "negative int64", value: int64(-5), want: -5, ok: true},
		{name: "max uint64", value: uint64(math.MaxUint64), want: float64(uint64(math.MaxUint64)), ok: true},
		{name: "native max uint", value: ^uint(0), want: float64(^uint(0)), ok: true},
		{name: "native max uintptr", value: ^uintptr(0), want: float64(^uintptr(0)), ok: true},
		{name: "text", value: "0"},
		{name: "bool", value: true},
		{name: "nil", value: nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := NewConst(tt.value).Float64()
			require.Equal(t, tt.ok, ok)
			require.Equal(t, tt.want, got)
		})
	}

	var nilConst *Const
	got, ok := nilConst.Float64()
	require.False(t, ok)
	require.Zero(t, got)
}

func TestConstCheckedIntegerAccessors(t *testing.T) {
	for _, tt := range []struct {
		name       string
		value      any
		wantSigned int64
		signed     bool
		wantUint   uint64
		unsigned   bool
		isInteger  bool
	}{
		{name: "zero", value: 0, signed: true, unsigned: true, isInteger: true},
		{name: "minimum signed", value: int64(math.MinInt64), wantSigned: math.MinInt64, signed: true, isInteger: true},
		{name: "maximum signed as unsigned", value: uint64(math.MaxInt64), wantSigned: math.MaxInt64, signed: true, wantUint: math.MaxInt64, unsigned: true, isInteger: true},
		{name: "first unsigned above signed range", value: uint64(math.MaxInt64) + 1, wantUint: uint64(math.MaxInt64) + 1, unsigned: true, isInteger: true},
		{name: "maximum unsigned", value: uint64(math.MaxUint64), wantUint: math.MaxUint64, unsigned: true, isInteger: true},
		{name: "uintptr small", value: uintptr(42), wantSigned: 42, signed: true, wantUint: 42, unsigned: true, isInteger: true},
		{name: "negative", value: int8(-1), wantSigned: -1, signed: true, isInteger: true},
		{name: "text", value: "0"},
		{name: "float", value: float64(1)},
		{name: "nil", value: nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			constant := NewConst(tt.value)
			signed, signedOK := constant.Int64()
			require.Equal(t, tt.signed, signedOK)
			require.Equal(t, tt.wantSigned, signed)
			unsigned, unsignedOK := constant.Uint64()
			require.Equal(t, tt.unsigned, unsignedOK)
			require.Equal(t, tt.wantUint, unsigned)
			require.Equal(t, tt.isInteger, constant.IsInteger())
		})
	}

	for _, native := range []any{^uint(0), ^uintptr(0)} {
		constant := NewConst(native)
		unsigned, ok := constant.Uint64()
		require.True(t, ok)
		require.True(t, constant.IsInteger())
		_, signedOK := constant.Int64()
		require.Equal(t, unsigned <= math.MaxInt64, signedOK)
	}

	var nilConst *Const
	_, signedOK := nilConst.Int64()
	require.False(t, signedOK)
	_, unsignedOK := nilConst.Uint64()
	require.False(t, unsignedOK)
	require.False(t, nilConst.IsInteger())
	require.Equal(t, int64(-1), NewConst(uint64(math.MaxUint64)).Number())
}

func TestConstBoundedIntAccessors(t *testing.T) {
	v, ok := NewConst(math.MinInt).Int()
	require.True(t, ok)
	require.Equal(t, math.MinInt, v)

	v, ok = NewConst(uint64(math.MaxInt)).Int()
	require.True(t, ok)
	require.Equal(t, math.MaxInt, v)

	for _, invalid := range []any{
		uint64(math.MaxInt64) + 1,
		uint64(math.MaxUint64),
		float64(1),
		"1",
		nil,
	} {
		_, ok := NewConst(invalid).Int()
		require.False(t, ok, "Int() should reject %T(%v)", invalid, invalid)
	}

	v, ok = NewConst(uint64(256)).IntInRange(0, 256)
	require.True(t, ok)
	require.Equal(t, 256, v)

	v, ok = NewConst(int8(-5)).IntInRange(-10, -1)
	require.True(t, ok)
	require.Equal(t, -5, v)

	_, ok = NewConst(0).IntInRange(5, 1)
	require.False(t, ok)
	_, ok = NewConst(-1).IntInRange(0, 256)
	require.False(t, ok)
	_, ok = NewConst(257).IntInRange(0, 256)
	require.False(t, ok)
	_, ok = NewConst(uint64(math.MaxUint64)).IntInRange(0, 256)
	require.False(t, ok)

	idx, ok := NewConst(uint64(3)).Index(4)
	require.True(t, ok)
	require.Equal(t, 3, idx)

	for _, tc := range []struct {
		value  any
		length int
	}{
		{value: -1, length: 4},
		{value: 4, length: 4},
		{value: uint64(math.MaxInt64), length: 4},
		{value: uint64(math.MaxUint64), length: 4},
		{value: float64(1), length: 4},
		{value: "1", length: 4},
		{value: 0, length: 0},
		{value: 0, length: -1},
		{value: 0, length: math.MinInt},
	} {
		_, ok := NewConst(tc.value).Index(tc.length)
		require.False(t, ok, "Index(%d) should reject %T(%v)", tc.length, tc.value, tc.value)
	}

	var nilConst *Const
	_, ok = nilConst.Int()
	require.False(t, ok)
	_, ok = nilConst.IntInRange(0, 10)
	require.False(t, ok)
	_, ok = nilConst.Index(10)
	require.False(t, ok)
}

func TestCalcConstBinaryComparesLargeUnsignedByValue(t *testing.T) {
	maxU64 := NewConst(uint64(math.MaxUint64))
	nativeMaxUint := NewConst(^uint(0))
	nativeMaxPtr := NewConst(^uintptr(0))
	negOne := NewConst(int64(-1))
	minI64 := NewConst(int64(math.MinInt64))

	eqUint := CalcConstBinary(maxU64, nativeMaxUint, OpEq)
	require.NotNil(t, eqUint)
	require.Equal(t, uint64(^uint(0)) == math.MaxUint64, eqUint.Boolean())

	eqPtr := CalcConstBinary(maxU64, nativeMaxPtr, OpEq)
	require.NotNil(t, eqPtr)
	require.Equal(t, uint64(^uintptr(0)) == math.MaxUint64, eqPtr.Boolean())

	eqNeg := CalcConstBinary(maxU64, negOne, OpEq)
	require.NotNil(t, eqNeg)
	require.False(t, eqNeg.Boolean())

	neNeg := CalcConstBinary(maxU64, negOne, OpNotEq)
	require.NotNil(t, neNeg)
	require.True(t, neNeg.Boolean())

	gtNeg := CalcConstBinary(maxU64, negOne, OpGt)
	require.NotNil(t, gtNeg)
	require.True(t, gtNeg.Boolean())

	ltNeg := CalcConstBinary(negOne, maxU64, OpLt)
	require.NotNil(t, ltNeg)
	require.True(t, ltNeg.Boolean())

	order, ok := minI64.CompareInt(negOne.Const)
	require.True(t, ok)
	require.Equal(t, -1, order)

	order, ok = maxU64.CompareInt(NewConst(uint64(math.MaxInt64) + 1).Const)
	require.True(t, ok)
	require.Equal(t, 1, order)

	_, ok = maxU64.CompareInt(NewConst("1").Const)
	require.False(t, ok)

	text, ok := maxU64.FormatInt()
	require.True(t, ok)
	require.Equal(t, "18446744073709551615", text)

	text, ok = minI64.FormatInt()
	require.True(t, ok)
	require.Equal(t, "-9223372036854775808", text)

	_, ok = NewConst(float64(1.0)).FormatInt()
	require.False(t, ok)
}

func TestFormatConstMemberNameHandlesLargeUnsigned(t *testing.T) {
	require.Equal(t, "#7[-1]", formatConstMemberName(7, NewConst(int64(-1))))
	require.Equal(t, "#7[18446744073709551615]", formatConstMemberName(7, NewConst(uint64(math.MaxUint64))))
	require.Equal(t, "#7.foo", formatConstMemberName(7, NewConst("foo")))
}

func TestCalcConstBinaryDoesNotWrapUnsignedOperands(t *testing.T) {
	for _, operand := range []any{uint64(math.MaxUint64), ^uint(0)} {
		if value, ok := operand.(uint); ok && uint64(value) <= math.MaxInt64 {
			continue
		}
		gt := CalcConstBinary(NewConst(operand), NewConst(int64(0)), OpGt)
		require.NotNil(t, gt)
		require.Equal(t, true, gt.GetRawValue(), "comparison with %T(%v) should fold to true", operand, operand)
		require.Nil(t, CalcConstBinary(NewConst(operand), NewConst(int64(1)), OpAdd))
		require.Nil(t, CalcConstUnary(NewConst(operand), OpNeg))
	}

	result := CalcConstBinary(NewConst(uint64(math.MaxInt64)), NewConst(int64(0)), OpGt)
	require.NotNil(t, result)
	require.Equal(t, true, result.GetRawValue())
}

func TestConstUnsignedValueIsANumber(t *testing.T) {
	constant := NewConst(uint64(math.MaxUint64))
	require.True(t, constant.IsNumber())
	require.EqualValues(t, -1, constant.Number())
}

func TestCalcConstBinaryFoldsUnsignedTypes(t *testing.T) {
	// uint64 constants keep their Go type in the pool, so the fold sees the
	// unsigned value even though Number() narrows it to -1.
	allOnes := NewConst(uint64(math.MaxUint64))

	quotient := CalcConstBinary(allOnes, NewConst(uint64(2)), OpDiv)
	require.NotNil(t, quotient)
	require.EqualValues(t, math.MaxUint64/2, quotient.Number())

	remainder := CalcConstBinary(allOnes, NewConst(uint64(2)), OpMod)
	require.NotNil(t, remainder)
	require.EqualValues(t, 1, remainder.Number())

	shifted := CalcConstBinary(allOnes, NewConst(uint64(1)), OpShr)
	require.NotNil(t, shifted)
	require.EqualValues(t, math.MaxInt64, shifted.Number())

	require.True(t, CalcConstBinary(allOnes, NewConst(uint64(0)), OpGt).Boolean())
	require.False(t, CalcConstBinary(allOnes, NewConst(uint64(0)), OpLt).Boolean())

	// The signed control keeps arithmetic shift and signed division.
	signed := NewConst(int64(-1))
	require.EqualValues(t, -1, CalcConstBinary(signed, NewConst(1), OpShr).Number())
	require.EqualValues(t, 0, CalcConstBinary(signed, NewConst(2), OpDiv).Number())
	require.False(t, CalcConstBinary(signed, NewConst(0), OpGt).Boolean())
}

func TestReachingConstantNestedOwners(t *testing.T) {
	for _, tc := range []struct {
		name  string
		alter func(b *FunctionBuilder, outer, inner Value)
	}{
		{"fresh", nil},
		{"escaped root", func(b *FunctionBuilder, outer, inner Value) {
			b.EmitCall(b.NewCall(b.EmitUndefined("consume"), []Value{outer}))
		}},
		{"escaped child", func(b *FunctionBuilder, outer, inner Value) {
			b.EmitCall(b.NewCall(b.EmitUndefined("consume"), []Value{inner}))
		}},
		{"captured", func(b *FunctionBuilder, outer, inner Value) {
			markCapturedByClosure(outer)
		}},
		{"dynamic key", func(b *FunctionBuilder, outer, inner Value) {
			setMemberCallRelationship(outer, b.EmitUndefined("key"), b.EmitConstInst(0))
		}},
		{"multiple owners", func(b *FunctionBuilder, outer, inner Value) {
			setMemberCallRelationship(b.EmitEmptyContainer(), b.EmitConstInst("other"), inner)
		}},
		{"cycle", func(b *FunctionBuilder, outer, inner Value) {
			setMemberCallRelationship(inner, b.EmitConstInst("back"), outer)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, b := newTestBuilder(t)
			outer, inner := b.EmitEmptyContainer(), b.EmitEmptyContainer()
			literal := b.EmitConstInst(7)
			setMemberCallRelationship(inner, b.EmitConstInst(0), literal)
			setMemberCallRelationship(outer, b.EmitConstInst("items"), inner)
			if tc.alter != nil {
				tc.alter(b, outer, inner)
			}
			c, ok := ReachingConstant(literal)
			if tc.alter == nil {
				require.True(t, ok)
				require.Same(t, literal, c)
			} else {
				require.False(t, ok)
			}
		})
	}
}
