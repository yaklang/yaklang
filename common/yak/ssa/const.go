package ssa

import (
	"fmt"
	"math"
	"sync"
)

type Const struct {
	value any
	// only one type
	// typ Type
	str string
}

func (c *Const) GetRawValue() any {
	if c.value == nil {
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

func init() {
	// ConstMapMutex.Lock()
	// defer ConstMapMutex.Unlock()

	ConstMap[nil] = &Const{
		value: nil,
		// typ:   CreateNullType(),
		str: "nil",
	}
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
	ci.SetType(GetType(i))
	return ci
}

func newConstCreate(i any) *Const {
	// The formatted text is computed by String when something reads it.
	// Keeping it here retained a copy of every distinct literal for the
	// whole process. One yaklang batch held 1.3GiB of these strings.
	c := &Const{
		value: i,
	}
	ConstMapMutex.Lock()
	ConstMap[i] = c
	ConstMapMutex.Unlock()
	return c
}

func newConstByMap(i any) *Const {
	// after update i
	ConstMapMutex.RLock()
	defer ConstMapMutex.RUnlock()
	c, ok := ConstMap[i]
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

func (c *ConstInst) IsBoolean() bool {
	if typ := c.GetType(); typ != nil {
		return typ.GetTypeKind() == BooleanTypeKind
	}
	return false
}

func (c *Const) Boolean() bool {
	return c.value.(bool)
}

func (c *Const) IsNumber() bool {
	// Number exposes a signed value, so larger unsigned values must remain symbolic.
	switch value := c.value.(type) {
	case uint:
		return uint64(value) <= math.MaxInt64
	case uint64:
		return value <= math.MaxInt64
	case int, int8, int16, int32, int64, uint8, uint16, uint32:
		return true
	default:
		return false
	}
}

func (c *Const) Number() int64 {
	switch ret := c.value.(type) {
	case int:
		return int64(ret)
	case int8:
		return int64(ret)
	case int16:
		return int64(ret)
	case int32:
		return int64(ret)
	case int64:
		return ret
	case uint:
		return int64(ret)
	case uint8:
		return int64(ret)
	case uint16:
		return int64(ret)
	case uint32:
		return int64(ret)
	case uint64:
		return int64(ret)
	}
	return 0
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

func (c *Const) Float() float64 {
	switch ret := c.value.(type) {
	case float32:
		return float64(ret)
	case float64:
		return ret
	}
	return float64(c.Number())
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
