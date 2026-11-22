package ssa

import "sync"

// variableEntry is one (name, variable) pair of a value's variable table.
type variableEntry struct {
	name     string
	variable *Variable
}

// variableTable is the insertion-ordered name->Variable table of one value.
//
// It exists because a value owns one or two variables, and the generic ordered
// map it replaced cost far more than the data: one allocation for the map, one
// for its bucket array, one for the key chain and one for the mutex. Measured
// on the yaklang batch-6 peak (heap-02-t060s.prof): 3.2M values held 6.17M
// ordered maps, 1.26 GB live heap and 12.6M live objects. A one-entry table
// here is a 32-byte header plus a 24-byte entry allocation.
//
// Ordering is insertion order, matching the map it replaced: Set on a new name
// appends, Set on a known name keeps its position, and BringKeyToLastOne moves
// it to the end. Reads take the mutex for the same reason the ordered map did:
// compile goroutines add variables while query goroutines read them.
type variableTable struct {
	mu      sync.Mutex
	entries []variableEntry
}

func newVariableTable() *variableTable { return &variableTable{} }

func (t *variableTable) index(name string) int {
	for i := range t.entries {
		if t.entries[i].name == name {
			return i
		}
	}
	return -1
}

func (t *variableTable) Len() int {
	if t == nil {
		return 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.entries)
}

func (t *variableTable) Get(name string) (*Variable, bool) {
	if t == nil {
		return nil, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if i := t.index(name); i >= 0 {
		return t.entries[i].variable, true
	}
	return nil, false
}

func (t *variableTable) Set(name string, v *Variable) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if i := t.index(name); i >= 0 {
		t.entries[i].variable = v
		return
	}
	t.entries = append(t.entries, variableEntry{name: name, variable: v})
}

// BringKeyToLastOne moves an existing name to the end of the order. A missing
// name is a no-op, matching the ordered map it replaced.
func (t *variableTable) BringKeyToLastOne(name string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	i := t.index(name)
	if i < 0 {
		return
	}
	entry := t.entries[i]
	copy(t.entries[i:], t.entries[i+1:])
	t.entries[len(t.entries)-1] = entry
}

func (t *variableTable) Last() (string, *Variable, bool) {
	if t == nil {
		return "", nil, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.entries) == 0 {
		return "", nil, false
	}
	last := t.entries[len(t.entries)-1]
	return last.name, last.variable, true
}

func (t *variableTable) Keys() []string {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	keys := make([]string, 0, len(t.entries))
	for i := range t.entries {
		keys = append(keys, t.entries[i].name)
	}
	return keys
}

// GetMap returns a copy: callers own the result and must not be able to mutate
// the table through it.
func (t *variableTable) GetMap() map[string]*Variable {
	if t == nil {
		return make(map[string]*Variable)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make(map[string]*Variable, len(t.entries))
	for i := range t.entries {
		out[t.entries[i].name] = t.entries[i].variable
	}
	return out
}

// ForEach visits entries in insertion order. The callback runs under the
// table lock, as it did on the ordered map it replaced: it must not call back
// into this table.
func (t *variableTable) ForEach(f func(string, *Variable) bool) {
	if t == nil || f == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for i := range t.entries {
		if !f(t.entries[i].name, t.entries[i].variable) {
			return
		}
	}
}