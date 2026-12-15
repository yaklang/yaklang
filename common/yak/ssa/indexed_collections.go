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
	entries  *KnownMap
	mutable  bool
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
	if typ := result.GetType(); typ == nil || typ.GetTypeKind() == AnyTypeKind {
		result.SetType(NewSliceType(CreateAnyType()))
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
	if call, ok := ToCall(result); ok && len(keys) > 0 {
		call.IsSequenceFactory = true
		call.markPersistenceDirty()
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

// Length reports a complete positional shape registered with Bind.
func (c *IndexedCollections) Length(object Value) (int, bool) {
	if !c.Contains(object) {
		return 0, false
	}
	shape := c.objects[object.GetId()]
	return len(shape.keys), shape.complete
}

func (c *IndexedCollections) Read(b *FunctionBuilder, object, key Value) Value {
	if !c.Contains(object) {
		return b.ReadMemberCallValue(object, key)
	}
	shape := c.objects[object.GetId()]
	if shape.entries != nil {
		if value, ok := shape.entries.Read(b, key, nil); ok {
			return value
		}
	}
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
		if shape := c.objects[object.GetId()]; shape.entries != nil {
			if shape.mutable {
				if _, ok := shape.entries.Put(b, key, value); !ok {
					shape.entries.Invalidate()
				}
			}
			return
		}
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

// BindMap registers a known factory result without discarding the
// invocation. Every pair has already been evaluated by the frontend.
func (c *IndexedCollections) BindMap(b *FunctionBuilder, result Value, pairs [][2]Value, mutable bool) {
	if utils.IsNil(result) || len(pairs) > maxIndexedElements {
		return
	}
	entries := &KnownMap{}
	entries.Bind(result)
	if typ := result.GetType(); typ == nil || typ.GetTypeKind() == AnyTypeKind {
		result.SetType(NewMapType(CreateAnyType(), CreateAnyType()))
	}
	for _, pair := range pairs {
		if _, ok := entries.Put(b, pair[0], pair[1]); !ok {
			return
		}
	}
	if c.objects == nil {
		c.objects = make(map[int64]indexedShape)
	}
	c.objects[result.GetId()] = indexedShape{entries: entries, mutable: mutable}
}

// UnresolvedPath checks package identifiers, excluding a resolved
// declaration, parameter, or receiver that shadows a library.
func UnresolvedPath(v Value, parts ...string) bool {
	for i := len(parts) - 1; i >= 0; i-- {
		u, ok := ToUndefined(v)
		if !ok {
			return false
		}
		if i == 0 {
			return !u.IsMember() && u.GetName() == parts[0] && u.Kind == UndefinedValueInValid
		}
		pairs := u.GetObjectKeyPairs()
		if len(pairs) != 1 {
			return false
		}
		key, ok := ToConstInst(pairs[0].Key)
		if !ok || key.GetRawValue() != parts[i] {
			return false
		}
		v = pairs[0].Object
	}
	return false
}

func (c *IndexedCollections) MapMethod(callee Value) (*KnownMap, string, bool) {
	if len(c.objects) == 0 || utils.IsNil(callee) || callee.GetOpcode() != SSAOpcodeUndefined {
		return nil, "", false
	}
	pair, ok := GetLatestObjectKeyPair(callee)
	if !ok || utils.IsNil(pair.Object) {
		return nil, "", false
	}
	shape := c.objects[pair.Object.GetId()]
	if shape.entries == nil {
		return nil, "", false
	}
	key, ok := ToConstInst(pair.Key)
	if !ok || !key.IsString() {
		return nil, "", false
	}
	return shape.entries, key.VarString(), shape.mutable
}

// ReadSlice reads a constant index relative to a sequence pattern's
// remaining elements. A returned tail can project through a single
// unambiguous formal, just like a sub-slice. Only reads are translated:
// matching a pattern does not grant write access to the parent.
func (c *IndexedCollections) ReadSlice(b *FunctionBuilder, object, key Value) Value {
	pos, ok := sliceConstantIndex(key)
	if !ok || c.Contains(object) {
		return c.Read(b, object, key)
	}
	budget := memberCallReadMaxNodes
	root, index, translated := sliceLocation(object, pos, false, &budget, false)
	if budget < 0 {
		b.reportMemberLimit("sequence slice exceeded member budget")
	}
	if translated && root != nil {
		if index != pos {
			key = b.EmitConstInst(index)
		}
		return c.Read(b, root, key)
	}
	return c.Read(b, object, key)
}
