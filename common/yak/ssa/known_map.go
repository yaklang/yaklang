package ssa

import (
	"encoding/base64"
	"strconv"
	"strings"
)

// KnownMap records the keys of a fresh local collection. Keep their values
// in SSA member variables so aliases and control-flow joins see live writes.
// The frontend is responsible for invalidation if the collection escapes.
type KnownMap struct {
	object      Value
	slots       map[string]int
	keys        Values
	wildcard    Value
	invalidated bool
}

func (m *KnownMap) formal() bool {
	p, ok := ToParameter(m.object)
	return ok && !p.IsFreeValue
}

// AfterCall records the keys for which a helper emitted a write to this instance.
// Keep keys in declaration order for deterministic dynamic reads.
func (m *KnownMap) AfterCall(b *FunctionBuilder, call *Call) {
	for _, u := range call.GetUsers() {
		se, ok := ToSideEffect(u)
		if !ok || se.CallSite != call.GetId() {
			continue
		}
		pair, ok := GetLatestObjectKeyPair(se)
		if !ok || pair.Object == nil || m.object.GetId() != pair.Object.GetId() || !IsMapEntryKey(pair.Key) {
			continue
		}
		k, _ := ToConstInst(pair.Key)
		name, _ := k.GetRawValue().(string)
		switch name {
		case "@map:*":
			if len(m.keys) > maxIndexedElements {
				m.Invalidate()
				return
			}
			m.mergeUnknown(b, se)
		case "@map:reset":
			m.Clear(b)
		default:
			m.slot(b, name)
		}
	}
}

func (m *KnownMap) slot(b *FunctionBuilder, name string) Value {
	if i, ok := m.slots[name]; ok {
		return m.keys[i]
	}
	if m.slots == nil {
		m.slots = make(map[string]int)
	}
	k := b.EmitConstInstPlaceholder(name)
	m.slots[name] = len(m.keys)
	m.keys = append(m.keys, k)
	return k
}

func (m *KnownMap) Bind(object Value) { m.object = object }
func (m *KnownMap) Invalidate()       { *m = KnownMap{object: m.object, invalidated: true} }

// Keep only equality relations the frontend has preserved. In Java in
// particular, equal-looking Integer and Long keys do not compare equal.
func scalarMapKey(key Value) (string, bool) {
	c, ok := ReachingConstant(key)
	if !ok {
		return "", false
	}
	// Keys must match across functions regardless of insertion order.
	// Encode strings so dots, quotes and brackets stay inside one slot.
	switch x := c.GetRawValue().(type) {
	case string:
		return "@map:s:" + base64.RawURLEncoding.EncodeToString([]byte(x)), true
	case int:
		return "@map:i:" + strconv.Itoa(x), true
	case int64:
		return "@map:l:" + strconv.FormatInt(x, 10), true
	case bool:
		return "@map:b:" + strconv.FormatBool(x), true
	}
	return "", false
}

func (m *KnownMap) store(b *FunctionBuilder, slot, value Value) {
	b.AssignVariable(b.CreateMemberCallVariable(m.object, slot), value)
}

func (m *KnownMap) read(b *FunctionBuilder, slot Value) Value {
	v := b.ReadMemberCallValue(m.object, slot)
	if mapDeleted(v) {
		return nil
	}
	return v
}

func mapDeleted(current Value) bool {
	for depth := 0; depth < 8; depth++ {
		se, ok := ToSideEffect(current)
		if !ok {
			break
		}
		current, _ = se.GetValueById(se.Value)
	}
	c, ok := ToConstInst(current)
	return ok && c.ConstType == ConstTypePlaceholder && c.GetRawValue() == "@absent"
}

// A previously absent entry may arrive at a join as an undefined
// member. A removal has a separate marker so that stored null values
// remain distinguishable from a missing entry.
func mapMayBeAbsent(v Value, budget *int) bool {
	if v == nil || *budget <= 0 {
		return true
	}
	*budget--
	if v.GetOpcode() == SSAOpcodeUndefined {
		return true
	}
	if mapDeleted(v) {
		return true
	}
	if phi, ok := ToPhi(v); ok {
		for _, id := range phi.Edge {
			elem, _ := phi.GetValueById(id)
			if mapMayBeAbsent(elem, budget) {
				return true
			}
		}
	}
	return false
}

// Lookup returns the possible live value and whether presence/absence
// is certain. A nil result with uncertain presence means unknown state.
func (m *KnownMap) Lookup(b *FunctionBuilder, key Value) (Value, bool) {
	if name, known := scalarMapKey(key); known {
		if i, found := m.slots[name]; found {
			v := m.read(b, m.keys[i])
			budget := 32
			return v, v == nil || !mapMayBeAbsent(v, &budget)
		}
		if m.invalidated {
			if m.formal() {
				return b.ReadMemberCallValue(m.object, b.EmitConstInstPlaceholder(name)), false
			}
			return nil, false
		}
		if m.wildcard != nil {
			if v := m.read(b, m.wildcard); v != nil {
				return v, false
			}
		}
		return nil, true
	}
	if m.invalidated || len(m.keys) > maxIndexedElements {
		return nil, false
	}
	vals := make(Values, 0, len(m.keys)+1)
	for _, slot := range m.keys {
		if v := m.read(b, slot); v != nil {
			vals = append(vals, v)
		}
	}
	if m.wildcard != nil {
		if v := m.read(b, m.wildcard); v != nil {
			vals = append(vals, v)
		}
	}
	switch len(vals) {
	case 0:
		return nil, true
	case 1:
		return vals[0], false
	default:
		return b.EmitPhi("map value", vals), false
	}
}

// MapDefaultPhi is the join of a possibly missing entry and its fallback.
const MapDefaultPhi = "@map:default"

// MapDefaultInput resolves getOrDefault against the snapshot taken at
// the calling site. For an uncertain entry both inputs remain possible.
func MapDefaultInput(phi *Phi, call *Call) Value {
	if phi.GetName() != MapDefaultPhi || len(phi.Edge) != 2 || call == nil {
		return nil
	}
	left, _ := phi.GetValueById(phi.Edge[0])
	pm, ok := ToParameterMember(left)
	if !ok {
		return nil
	}
	key, _ := pm.GetValueById(pm.MemberCallKey)
	if !IsMapEntryKey(key) {
		return nil
	}
	current, ok := pm.GetActualCallParam(call)
	if !ok || current == nil || current.GetOpcode() == SSAOpcodeParameterMember {
		return nil
	}
	if mapDeleted(current) {
		fallback, _ := phi.GetValueById(phi.Edge[1])
		return fallback
	}
	budget := 32
	if !mapMayBeAbsent(current, &budget) {
		return left
	}
	return nil
}

func (m *KnownMap) Read(b *FunctionBuilder, key, fallback Value) (Value, bool) {
	v, known := m.Lookup(b, key)
	if v == nil && !known {
		return nil, false
	}
	if !known && fallback == nil && IsConstInst(v) {
		// One possible value does not imply a successful lookup. In
		// particular, a null coalescing expression may still use its RHS.
		fallback = b.EmitConstInstNil()
	}
	if !known && fallback != nil {
		return b.EmitPhi(MapDefaultPhi, Values{v, fallback}), true
	}
	if v != nil {
		return v, true
	}
	if fallback != nil {
		return fallback, true
	}
	return b.EmitConstInstNil(), true
}

func (m *KnownMap) mergeUnknown(b *FunctionBuilder, value Value) {
	merge := func(slot Value) {
		v := value
		if prev := b.ReadMemberCallValue(m.object, slot); prev != nil && prev.GetId() != value.GetId() {
			v = b.EmitPhi("map value", Values{prev, value})
		}
		m.store(b, slot, v)
	}
	for _, slot := range m.keys {
		merge(slot)
	}
	if m.wildcard == nil {
		m.wildcard = b.EmitConstInstPlaceholder("@map:*")
		m.store(b, m.wildcard, value)
	} else {
		merge(m.wildcard)
	}
}

func (m *KnownMap) Put(b *FunctionBuilder, key, value Value) (Value, bool) {
	if value == nil || key == nil {
		return nil, false
	}
	name, known := scalarMapKey(key)
	if !known {
		if len(m.keys) > maxIndexedElements || m.invalidated && !m.formal() {
			return nil, false
		}
		old, _ := m.Read(b, key, nil)
		m.mergeUnknown(b, value)
		return old, true
	}
	old, _ := m.Read(b, key, nil)
	m.store(b, m.slot(b, name), value)
	return old, true
}

func (m *KnownMap) Remove(b *FunctionBuilder, key Value) (Value, bool) {
	name, ok := scalarMapKey(key)
	if !ok {
		if len(m.keys) > maxIndexedElements || m.invalidated {
			return nil, false
		}
		old, _ := m.Read(b, key, nil)
		drop := func(slot Value) {
			if v := m.read(b, slot); v != nil {
				m.store(b, slot, b.EmitPhi("map remove", Values{v, b.EmitConstInstPlaceholder("@absent")}))
			}
		}
		for _, slot := range m.keys {
			drop(slot)
		}
		if m.wildcard != nil {
			drop(m.wildcard)
		}
		return old, true
	}
	old, handled := m.Read(b, key, nil)
	if !handled {
		return nil, false
	}
	m.store(b, m.slot(b, name), b.EmitConstInstPlaceholder("@absent"))
	return old, true
}

func (m *KnownMap) Clear(b *FunctionBuilder) {
	for _, slot := range m.keys {
		m.store(b, slot, b.EmitConstInstPlaceholder("@absent"))
	}
	if m.wildcard != nil {
		m.store(b, m.wildcard, b.EmitConstInstPlaceholder("@absent"))
	}
	if m.formal() {
		m.store(b, b.EmitConstInstPlaceholder("@map:reset"), b.EmitConstInstPlaceholder("@absent"))
	}
	m.invalidated = false
}

// IsMapEntryKey identifies internal slots, including when a user key
// would also be a valid method or field name.
func IsMapEntryKey(key Value) bool {
	k, ok := ToConstInst(key)
	if !ok || k.ConstType != ConstTypePlaceholder {
		return false
	}
	name, ok := k.GetRawValue().(string)
	return ok && strings.HasPrefix(name, "@map:")
}

// MapReceiverBinding marks a call whose map dependency is already
// represented by the reads and writes of individual slots.
const MapReceiverBinding = "@ssa.map-receiver"

// MapParameterUsesOnlySlots recognizes helpers whose only operations on the
// map parameter read or write named slots. Unknown callees and whole-map
// escapes must retain the ordinary object dependency.
func MapParameterUsesOnlySlots(param Value) bool {
	budget := 64
	return param != nil && mapParameterUsesOnlySlots(param, &budget)
}

func mapParameterUsesOnlySlots(param Value, budget *int) bool {
	for _, u := range param.GetUsers() {
		if *budget <= 0 {
			return false
		}
		*budget--
		call, ok := ToCall(u)
		if !ok {
			return false
		}
		if call.Binding[MapReceiverBinding] == param.GetId() {
			continue
		}
		method, _ := call.GetValueById(call.Method)
		fn, ok := ToFunction(method)
		if !ok || len(fn.Blocks) == 0 {
			return false
		}
		for i, id := range call.Args {
			if id != param.GetId() {
				continue
			}
			if i >= len(fn.Params) {
				return false
			}
			next, _ := fn.GetValueById(fn.Params[i])
			if next == nil || !mapParameterUsesOnlySlots(next, budget) {
				return false
			}
		}
	}
	return true
}

// Accessor handles the Java and Kotlin map methods with identical semantics.
// Mutating calls yield the previous entry, including null on a fresh slot.
func (m *KnownMap) Accessor(b *FunctionBuilder, method string, args []Value, mutable bool) (Value, bool) {
	switch {
	case method == "get" && len(args) == 1:
		return m.Read(b, args[0], nil)
	case method == "getOrDefault" && len(args) == 2:
		return m.Read(b, args[0], args[1])
	case mutable && method == "put" && len(args) == 2:
		return m.Put(b, args[0], args[1])
	case mutable && method == "remove" && len(args) == 1:
		return m.Remove(b, args[0])
	case mutable && method == "clear" && len(args) == 0:
		m.Clear(b)
		return nil, true
	}
	return nil, false
}
