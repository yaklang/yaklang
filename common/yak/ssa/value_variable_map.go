package ssa

// valueVariableMap is a compact ordered map for the variables attached to one
// value. A value usually owns one or two variables, but the ordered map it used
// to hold costs a lock, a map and two slices per value: a yaklang-sized
// program kept 7.7M of them alive (660MB of map headers plus 1.6GB of bucket
// sets) and every one of those objects made the collector walk more heap.
//
// The order is part of the API (GetLastVariable), so entries live in insertion
// order and a rewrite keeps the original position, matching OrderedMap.Set.
type valueVariableMap struct {
	keys []string
	vars []*Variable
}

func (m *valueVariableMap) Get(name string) (*Variable, bool) {
	if m == nil {
		return nil, false
	}
	for i, key := range m.keys {
		if key == name {
			return m.vars[i], true
		}
	}
	return nil, false
}

func (m *valueVariableMap) Set(name string, v *Variable) {
	for i, key := range m.keys {
		if key == name {
			m.vars[i] = v
			return
		}
	}
	m.keys = append(m.keys, name)
	m.vars = append(m.vars, v)
}

func (m *valueVariableMap) Len() int {
	if m == nil {
		return 0
	}
	return len(m.keys)
}

func (m *valueVariableMap) Last() *Variable {
	if m == nil || len(m.vars) == 0 {
		return nil
	}
	return m.vars[len(m.vars)-1]
}

// BringToLast moves name to the end of the order, matching
// omap.BringKeyToLastOne.
func (m *valueVariableMap) BringToLast(name string) {
	if m == nil {
		return
	}
	for i, key := range m.keys {
		if key != name {
			continue
		}
		last := len(m.keys) - 1
		if i == last {
			return
		}
		keyValue, varValue := m.keys[i], m.vars[i]
		copy(m.keys[i:], m.keys[i+1:])
		copy(m.vars[i:], m.vars[i+1:])
		m.keys[last], m.vars[last] = keyValue, varValue
		return
	}
}

func (m *valueVariableMap) Values() []*Variable {
	if m == nil {
		return nil
	}
	return m.vars
}

// ForEach visits the entries in order, matching OrderedMap.ForEach.
func (m *valueVariableMap) ForEach(fn func(string, *Variable) bool) {
	if m == nil {
		return
	}
	for i, key := range m.keys {
		if !fn(key, m.vars[i]) {
			return
		}
	}
}

// AsMap copies the entries into a plain map, matching omap.GetMap.
func (m *valueVariableMap) AsMap() map[string]*Variable {
	result := make(map[string]*Variable, m.Len())
	if m == nil {
		return result
	}
	for i, key := range m.keys {
		result[key] = m.vars[i]
	}
	return result
}

// valueMaskMap is the same compact store for anValue.mask, keyed by value id.
type valueMaskMap struct {
	keys []int64
	vals []int64
}

func (m *valueMaskMap) Set(key, value int64) {
	for i, existing := range m.keys {
		if existing == key {
			m.vals[i] = value
			return
		}
	}
	m.keys = append(m.keys, key)
	m.vals = append(m.vals, value)
}

func (m *valueMaskMap) Len() int {
	if m == nil {
		return 0
	}
	return len(m.keys)
}

// ForEach visits the entries in order, matching OrderedMap.ForEach.
func (m *valueMaskMap) ForEach(fn func(int64, int64) bool) {
	if m == nil {
		return
	}
	for i, key := range m.keys {
		if !fn(key, m.vals[i]) {
			return
		}
	}
}

func (m *valueMaskMap) Values() []int64 {
	if m == nil {
		return nil
	}
	return m.vals
}
