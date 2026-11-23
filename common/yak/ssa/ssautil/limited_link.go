package ssautil

import (
	"github.com/yaklang/yaklang/common/utils/omap"
)

type node[T versionedValue] struct {
	// Newest -> oldest permits short-circuit reads without a full snapshot.
	previous *node[T]
	value    VersionedIF[T]
	ID       int64
}

func (n *node[T]) Append(val VersionedIF[T]) *node[T] {
	node := &node[T]{
		previous: n,
		value:    val,
		ID:       0,
	}
	if n != nil {
		node.ID = n.ID + 1
	}
	val.SetVersion(node.ID)
	return node
}

type linkNodeCallback[T versionedValue] func(i VersionedIF[T])

type LinkNode[T versionedValue] struct {
	last   *node[T]
	header *node[T]
}

func (n *LinkNode[T]) Append(val VersionedIF[T]) {
	n.last = n.last.Append(val)
	if n.header == nil {
		n.header = n.last
	}
}

func (n *LinkNode[T]) Last() VersionedIF[T] {
	if n == nil || n.last == nil {
		return nil
	}
	return n.last.value
}

func (n *LinkNode[T]) First() VersionedIF[T] {
	if n == nil || n.header == nil {
		return nil
	}
	return n.header.value
}

func (n *LinkNode[T]) All() []VersionedIF[T] {
	if n == nil || n.header == nil {
		return nil
	}

	length := 0
	if n.last != nil && n.last.ID >= 0 {
		length = int(n.last.ID + 1)
	}
	if length <= 0 {
		for current := n.last; current != nil; current = current.previous {
			length++
		}
	}

	ret := make([]VersionedIF[T], length)
	i := 0
	for current := n.last; current != nil; current = current.previous {
		if i < len(ret) {
			ret[i] = current.value
		} else {
			ret = append(ret, current.value)
		}
		i++
	}
	// Removals leave last.ID above the live node count. Drop that tail
	// instead of reporting nil holes as versions.
	return ret[:i]
}

// PruneHistory drops every version but the newest and reports how many it
// released. Compile-time history is only read while a unit is being built; a
// completed unit keeps the newest version so a name still resolves to its id.
func (n *LinkNode[T]) PruneHistory() int {
	if n == nil || n.last == nil {
		return 0
	}
	dropped := 0
	for n.last.previous != nil {
		if !n.Remove(n.last.previous.value) {
			break
		}
		dropped++
	}
	n.header = n.last
	return dropped
}

func (n *LinkNode[T]) Remove(target VersionedIF[T]) bool {
	if n == nil || n.last == nil || target == nil {
		return false
	}
	var newer *node[T]
	for current := n.last; current != nil; current = current.previous {
		if current.value == target {
			if newer == nil {
				n.last = current.previous
			} else {
				newer.previous = current.previous
			}
			if n.header == current {
				n.header = newer
			}
			current.previous = nil
			current.value = nil
			return true
		}
		newer = current
	}
	return false
}

func (n *LinkNode[T]) Find(match func(VersionedIF[T]) bool) VersionedIF[T] {
	if n == nil {
		return nil
	}
	for current := n.last; current != nil; current = current.previous {
		if match(current.value) {
			return current.value
		}
	}
	return nil
}

type linkNodeMap[T versionedValue] struct {
	val      *omap.OrderedMap[string, *LinkNode[T]]
	locals   map[string]map[int]struct{}
	callBack linkNodeCallback[T]
}

func newLinkNodeMap[T versionedValue](callback ...linkNodeCallback[T]) linkNodeMap[T] {
	cb := func(i VersionedIF[T]) {}
	if len(callback) > 0 {
		cb = callback[0]
	}
	return linkNodeMap[T]{
		val:      omap.NewEmptyOrderedMap[string, *LinkNode[T]](),
		callBack: cb,
	}
}

func (m linkNodeMap[T]) Get(key string) VersionedIF[T] {
	if v, ok := m.val.Get(key); ok {
		return v.Last()
	}
	return nil
}

func (m linkNodeMap[T]) GetAll(key string) []VersionedIF[T] {
	if v, ok := m.val.Get(key); ok {
		return v.All()
	}
	return nil
}

func (m linkNodeMap[T]) Find(key string, match func(VersionedIF[T]) bool) VersionedIF[T] {
	if v, ok := m.val.Get(key); ok {
		return v.Find(match)
	}
	return nil
}

func (m linkNodeMap[T]) GetHead(key string) VersionedIF[T] {
	if v, ok := m.val.Get(key); ok {
		return v.First()
	}
	return nil
}

func (m linkNodeMap[T]) Delete(key string) {
	if m.val == nil || key == "" {
		return
	}
	m.val.Delete(key)
	if m.locals != nil {
		delete(m.locals, key)
	}
}

func (m linkNodeMap[T]) ForEach(handler VariableHandler[T]) {
	m.val.ForEach(func(k string, v *LinkNode[T]) bool {
		handler(k, v.Last())
		return true
	})
}

// HasLocalWithIndex reports whether a local version with the given global
// index was appended under key. It backs the O(1) capture check in
// ScopedVersionedTable.AssignVariable, replacing a full version-chain scan.
// local and globalIndex are immutable after construction, so the set stays
// in sync with the chain; a name may hold several local versions, hence a
// set instead of a single index.
func (m linkNodeMap[T]) HasLocalWithIndex(key string, index int) bool {
	if m.locals == nil {
		return false
	}
	_, ok := m.locals[key][index]
	return ok
}

func (m *linkNodeMap[T]) Append(key string, val VersionedIF[T]) {
	ln, ok := m.val.Get(key)
	if !ok {
		ln = &LinkNode[T]{}
		m.val.Set(key, ln)
	}
	ln.Append(val)
	if val.GetLocal() {
		m.registerLocalIndex(key, val.GetGlobalIndex())
	}
	m.callBack(val)
}

// registerLocalIndex records a local version's global index for
// HasLocalWithIndex. A name may hold several local versions, hence the
// per-name set.
func (m *linkNodeMap[T]) registerLocalIndex(key string, index int) {
	if m.locals == nil {
		m.locals = make(map[string]map[int]struct{})
	}
	set, ok := m.locals[key]
	if !ok {
		set = make(map[int]struct{})
		m.locals[key] = set
	}
	set[index] = struct{}{}
}
