package ssa

import "github.com/yaklang/yaklang/common/utils"

// IndexedCollections tracks the shape of factory results for frontends where
// a call constructs a sequence. The actual elements live in ordinary SSA
// member variables so aliases and control-flow joins see the latest writes.
type IndexedCollections struct {
	objects map[int64]indexedShape
}

type indexedShape struct {
	keys     Values
	complete bool
}

// Bound the work of a dynamic access even for generated array initializers.
const maxIndexedElements = 128

// Bind records positional elements up to the first unknown-length spread.
// The factory call remains visible to SyntaxFlow.
func (c *IndexedCollections) Bind(b *FunctionBuilder, result Value, elements []Value, complete bool) {
	if utils.IsNil(result) || len(elements) == 0 || len(elements) > maxIndexedElements {
		return
	}
	keys := make(Values, 0, len(elements))
	for i, value := range elements {
		if utils.IsNil(value) {
			complete = false
			break
		}
		key := b.EmitConstInst(int64(i))
		b.AssignVariable(b.CreateMemberCallVariable(result, key), value)
		keys = append(keys, key)
	}
	if c.objects == nil {
		c.objects = make(map[int64]indexedShape)
	}
	c.objects[result.GetId()] = indexedShape{keys: keys, complete: complete}
}

func (c *IndexedCollections) Contains(object Value) bool {
	if len(c.objects) == 0 || utils.IsNil(object) {
		return false
	}
	_, ok := c.objects[object.GetId()]
	return ok
}

func (c *IndexedCollections) Read(b *FunctionBuilder, object, key Value) Value {
	if !c.Contains(object) {
		return b.ReadMemberCallValue(object, key)
	}
	shape := c.objects[object.GetId()]
	if _, known := ReachingConstant(key); known || !shape.complete {
		return b.ReadMemberCallValue(object, key)
	}
	// A runtime index may select any current element. Walking the original
	// factory arguments here would resurrect overwritten values.
	values := make(Values, 0, len(shape.keys))
	for _, slot := range shape.keys {
		if v := b.ReadMemberCallValue(object, slot); !utils.IsNil(v) {
			values = append(values, v)
		}
	}
	switch len(values) {
	case 0:
		return b.ReadMemberCallValue(object, key)
	case 1:
		return values[0]
	default:
		return b.EmitPhi("index", values)
	}
}

func (c *IndexedCollections) Write(b *FunctionBuilder, object, key, value Value) {
	if utils.IsNil(object) || utils.IsNil(key) || utils.IsNil(value) {
		return
	}
	if c.Contains(object) {
		if _, known := ReachingConstant(key); !known {
			// A dynamic store may change each slot, but cannot kill its
			// previous definition unconditionally.
			for _, slot := range c.objects[object.GetId()].keys {
				old := b.ReadMemberCallValue(object, slot)
				if utils.IsNil(old) || old.GetId() == value.GetId() {
					continue
				}
				merged := b.EmitPhi("index", Values{old, value})
				b.AssignVariable(b.CreateMemberCallVariable(object, slot), merged)
			}
		}
	}
	b.AssignVariable(b.CreateMemberCallVariable(object, key), value)
}

// Accessor handles an explicit getter or setter only on a known result.
// The caller emits the original method call even when its result is refined.
func (c *IndexedCollections) Accessor(b *FunctionBuilder, callee Value, args []Value, get, set string) Value {
	if len(c.objects) == 0 || utils.IsNil(callee) || callee.GetOpcode() != SSAOpcodeUndefined {
		return nil
	}
	pair, ok := GetLatestObjectKeyPair(callee)
	if !ok || !c.Contains(pair.Object) {
		return nil
	}
	object := pair.Object
	method, ok := ToConstInst(pair.Key)
	if !ok || !method.IsString() {
		return nil
	}
	switch method.VarString() {
	case get:
		if len(args) == 1 {
			return c.Read(b, object, args[0])
		}
	case set:
		if len(args) == 2 {
			c.Write(b, object, args[0], args[1])
		}
	}
	return nil
}
