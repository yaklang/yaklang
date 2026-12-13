package ssa

import (
	"cmp"
	"fmt"
	"math"
	"strconv"
	"sync"
)

type Const struct {
	value any
	// only one type
	// typ Type
	str string
}

func (c *Const) GetRawValue() any {
	if c == nil || c.value == nil {
		return nil
	}
	return c.value
}

// // get type
// func (c *Const) GetType() Type {
// 	t := c.typ
// 	if t == nil {
// 		t = CreateAnyType()
// 	}
// 	return t
// }

// func (c *Const) SetType(ts Type) {
// 	// const don't need set type
// }

var (
	ConstMap      = make(map[any]*Const)
	ConstMapMutex = &sync.RWMutex{}
)

// constMapLimit bounds the process-wide constant table. Interning only saves a
// duplicate Const object; nothing depends on the same literal returning the same
// pointer. A yaklang scan folds millions of distinct constants through
// CalcConstBinary, and the table never released one of them: 1.5 GiB of the
// live heap at review 87% sat in allocations reached from this map. Past the
// limit the table restarts, so hot constants (0, 1, "", true, field names) are
// interned again after a few instructions and the table stays a few MB.
const constMapLimit = 1 << 16

// nilConst is the shared "nil" constant. It is re-seeded whenever the table is
// reset, so NewConst(nil) always returns the same object with its "nil" text.
var nilConst = &Const{
	value: nil,
	str:   "nil",
}

func init() {
	ConstMap[nil] = nilConst
}

func NewNil() *ConstInst {
	return NewConst(nil)
}

func NewAny() *ConstInst {
	return NewConst("")
}

// create const
func NewConstWithUnary(i any, un int) *ConstInst {
	c := NewConst(i)
	c.Unary = un
	return c
}

func NewConst(i any, isPlaceHolder ...bool) *ConstInst {
	placeHolder := false
	if len(isPlaceHolder) > 0 {
		placeHolder = isPlaceHolder[0]
	}

	ci := newConstInst(i, placeHolder)
	ci.SetType(GetType(i))
	return ci
}

func newConstInst(i any, placeHolder bool) *ConstInst {
	c := newConstByMap(i)
	if c == nil {
		c = newConstCreate(i)
	}
	ci := &ConstInst{
		Const:     c,
		Unary:     0,
		ConstType: ConstTypeNormal,
	}
	ci.initValue()
	if placeHolder {
		ci.ConstType = ConstTypePlaceholder
	}
	return ci
}

// maxInternedConstStringLen keeps large strings out of the process-wide table.
// The table is keyed by value, so a 384 KB generated fragment would be retained
// for the life of the process; strings past this size are still shared per
// program through the instruction itself.
const maxInternedConstStringLen = 256

type (
	float64ConstKey uint64
	float32ConstKey uint32
)

// constMapKey returns the interning key for i, or ok=false when i should not
// be interned. Floating-point values are keyed by IEEE-754 raw bit pattern so
// +0.0, -0.0, and distinct NaN payloads never collide in ConstMap.
func constMapKey(i any) (any, bool) {
	switch v := i.(type) {
	case string:
		if len(v) > maxInternedConstStringLen {
			return nil, false
		}
		return v, true
	case float64:
		return float64ConstKey(math.Float64bits(v)), true
	case float32:
		return float32ConstKey(math.Float32bits(v)), true
	default:
		return i, true
	}
}

func newConstCreate(i any) *Const {
	// The formatted text is computed by String when something reads it.
	// Keeping it here retained a copy of every distinct literal for the
	// whole process. One yaklang batch held 1.3GiB of these strings.
	c := &Const{
		value: i,
	}
	key, intern := constMapKey(i)
	if !intern {
		return c
	}
	ConstMapMutex.Lock()
	if len(ConstMap) >= constMapLimit {
		ConstMap = make(map[any]*Const, constMapLimit/8)
		ConstMap[nil] = nilConst
	}
	ConstMap[key] = c
	ConstMapMutex.Unlock()
	return c
}

func newConstByMap(i any) *Const {
	key, intern := constMapKey(i)
	if !intern {
		return nil
	}
	// after update i
	ConstMapMutex.RLock()
	defer ConstMapMutex.RUnlock()
	c, ok := ConstMap[key]
	if ok {
		return c
	} else {
		return nil
	}
}

func (c *ConstInst) GetTypeKind() TypeKind {
	if typ := c.GetType(); typ != nil {
		return typ.GetTypeKind()
	}
	return AnyTypeKind
}

// A declared bool can have a nil (or otherwise unknown) initializer.
// Its inferred type alone does not make it a foldable boolean literal.
func (c *ConstInst) IsBoolean() bool {
	if c == nil || c.Const == nil {
		return false
	}
	_, ok := c.value.(bool)
	return ok && c.GetTypeKind() == BooleanTypeKind
}

func (c *Const) Boolean() bool {
	return c.value.(bool)
}

// decodeInt normalizes any Go integer constant into its two's-complement bit
// pattern and sign flag so every integer accessor shares a single type switch.
// When ok is true:
//   - negative == true:  value is negative and int64(bits) < 0.
//   - negative == false: value is nonnegative and bits holds the exact uint64.
func (c *Const) decodeInt() (bits uint64, negative, ok bool) {
	if c == nil {
		return 0, false, false
	}
	switch v := c.value.(type) {
	case int:
		return uint64(v), v < 0, true
	case int8:
		return uint64(v), v < 0, true
	case int16:
		return uint64(v), v < 0, true
	case int32:
		return uint64(v), v < 0, true
	case int64:
		return uint64(v), v < 0, true
	case uint:
		return uint64(v), false, true
	case uint8:
		return uint64(v), false, true
	case uint16:
		return uint64(v), false, true
	case uint32:
		return uint64(v), false, true
	case uint64:
		return v, false, true
	case uintptr:
		return uint64(v), false, true
	default:
		return 0, false, false
	}
}

// IsInteger reports whether the constant holds any signed or unsigned integer.
func (c *Const) IsInteger() bool {
	_, _, ok := c.decodeInt()
	return ok
}

// Int64 returns the exact signed value of an integer constant when it fits.
func (c *Const) Int64() (int64, bool) {
	bits, negative, ok := c.decodeInt()
	if !ok || (!negative && bits > math.MaxInt64) {
		return 0, false
	}
	return int64(bits), true
}

// Uint64 returns the exact nonnegative value of an integer constant.
func (c *Const) Uint64() (uint64, bool) {
	bits, negative, ok := c.decodeInt()
	if !ok || negative {
		return 0, false
	}
	return bits, true
}

// Int returns the exact integer value when it fits in the host int range.
func (c *Const) Int() (int, bool) {
	value, ok := c.Int64()
	if !ok || value < math.MinInt || value > math.MaxInt {
		return 0, false
	}
	return int(value), true
}

// IntInRange returns the exact integer value as int when min <= value <= max.
func (c *Const) IntInRange(min, max int) (int, bool) {
	if min > max {
		return 0, false
	}
	value, ok := c.Int()
	if !ok || value < min || value > max {
		return 0, false
	}
	return value, true
}

// Index returns the exact integer value as int when 0 <= value < length.
func (c *Const) Index(length int) (int, bool) {
	if length <= 0 {
		return 0, false
	}
	return c.IntInRange(0, length-1)
}

// CompareInt compares two integer constants by exact mathematical value across
// all signed and unsigned Go integer types, returning -1, 0, or +1.
func (c *Const) CompareInt(other *Const) (int, bool) {
	lb, lneg, lok := c.decodeInt()
	rb, rneg, rok := other.decodeInt()
	if !lok || !rok {
		return 0, false
	}
	switch {
	case lneg && !rneg:
		return -1, true
	case !lneg && rneg:
		return 1, true
	case lneg:
		return cmp.Compare(int64(lb), int64(rb)), true
	default:
		return cmp.Compare(lb, rb), true
	}
}

// FormatInt returns the exact base-10 decimal text of any integer constant.
func (c *Const) FormatInt() (string, bool) {
	bits, negative, ok := c.decodeInt()
	if !ok {
		return "", false
	}
	if negative {
		return strconv.FormatInt(int64(bits), 10), true
	}
	return strconv.FormatUint(bits, 10), true
}

// IsNumber reports whether the constant is an integer of any signedness.
// An unsigned value that does not fit in int64 is still a number: Number()
// narrows it, but folding must see the original bits.
func (c *Const) IsNumber() bool {
	_, _, ok := c.decodeInt()
	return ok
}

// Number converts a constant to int64, wrapping unsigned values that do not
// fit and returning zero for non-integers.
//
// Deprecated: Use Int64, Uint64, Int, IntInRange, or Index to distinguish
// conversion failure and avoid silent wrapping or narrowing.
func (c *Const) Number() int64 {
	bits, _, ok := c.decodeInt()
	if !ok {
		return 0
	}
	return int64(bits)
}

func (c *ConstInst) IsFloat() bool {
	switch c.value.(type) {
	case float32:
		if typ := c.GetType(); typ != nil {
			return typ.GetTypeKind() == NumberTypeKind
		}
	case float64:
		if typ := c.GetType(); typ != nil {
			return typ.GetTypeKind() == NumberTypeKind
		}
	}
	return false
}

// Float64 converts a numeric constant (float or integer) to float64,
// preserving the sign of large unsigned integers.
func (c *Const) Float64() (float64, bool) {
	if c == nil {
		return 0, false
	}
	switch v := c.value.(type) {
	case float32:
		return float64(v), true
	case float64:
		return v, true
	}
	bits, negative, ok := c.decodeInt()
	if !ok {
		return 0, false
	}
	if negative {
		return float64(int64(bits)), true
	}
	return float64(bits), true
}

// Float converts a numeric constant to float64, returning zero for non-numbers.
//
// Deprecated: Use Float64 to distinguish zero from conversion failure.
func (c *Const) Float() float64 {
	value, _ := c.Float64()
	return value
}

func (c *ConstInst) IsString() bool {
	if typ := c.GetType(); typ != nil {
		return typ.GetTypeKind() == StringTypeKind
	}
	return false
}

func (c *Const) VarString() string {
	if c.value == nil {
		return ""
	}
	return fmt.Sprintf("%v", c.value)
}
