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
	locals *localIndexes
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

	// Settlement can remove arbitrary versions without renumbering the
	// survivors. Size the detached snapshot by its live nodes. Singletons
	// are the common case after trimming.
	if n.header == n.last {
		return []VersionedIF[T]{n.last.value}
	}
	count := 0
	for cur := n.last; cur != nil; cur = cur.previous {
		count++
	}
	result := make([]VersionedIF[T], 0, count)
	for cur := n.last; cur != nil; cur = cur.previous {
		result = append(result, cur.value)
	}
	return result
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
	callBack linkNodeCallback[T]
}

func newLinkNodeMap[T versionedValue](callback ...linkNodeCallback[T]) linkNodeMap[T] {
	cb := func(i VersionedIF[T]) {}
	if len(callback) > 0 {
		cb = callback[0]
	}
	return linkNodeMap[T]{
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
}

func (m *linkNodeMap[T]) dropNames(names map[string]struct{}) {
	kept := omap.NewEmptyOrderedMap[string, *LinkNode[T]]()
	for _, key := range m.val.Keys() {
		if _, drop := names[key]; drop && key != "" {
			continue
		}
		if chain, ok := m.val.Get(key); ok {
			kept.Set(key, chain)
		}
	}
	m.val = kept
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
// Remember indices even after settlement unlinks an older version. Dropping
// the whole name discards its chain and all its capture metadata together.
func (m linkNodeMap[T]) HasLocalWithIndex(key string, index int) bool {
	ln, ok := m.val.Get(key)
	if !ok || ln.locals == nil {
		return false
	}
	if ln.locals.first == index {
		return true
	}
	_, ok = ln.locals.more[index]
	return ok
}

// The usual declaration introduces a single local index. Only redeclarations
// of the same name in this scope need a set.
type localIndexes struct {
	first int
	more  map[int]struct{}
}

func (m *linkNodeMap[T]) Append(key string, val VersionedIF[T]) {
	if m.val == nil {
		m.val = omap.NewEmptyOrderedMap[string, *LinkNode[T]]()
	}
	ln, ok := m.val.Get(key)
	if !ok {
		ln = &LinkNode[T]{}
		m.val.Set(key, ln)
	}
	ln.Append(val)
	if val.GetLocal() {
		index := val.GetGlobalIndex()
		if ln.locals == nil {
			ln.locals = &localIndexes{first: index}
		} else if ln.locals.first != index {
			if ln.locals.more == nil {
				ln.locals.more = make(map[int]struct{})
			}
			ln.locals.more[index] = struct{}{}
		}
	}
	m.callBack(val)
}
