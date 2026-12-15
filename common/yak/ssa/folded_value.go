package ssa

import (
	"slices"

	"github.com/yaklang/yaklang/common/utils"
)

// Labels, branch bodies and lexical slots may retain a value before a loop
// is closed but emit its uses afterwards. Keep the forwarding link only on
// the removed placeholder. IDs remain stable for deletion and cache lookups.
func liveOperand(v Value) Value {
	for !utils.IsNil(v) {
		a := v.getAnValue()
		if a == nil || !a.removed.Load() {
			break
		}
		next := a.snapshotLinks().folded
		if next == nil {
			break
		}
		v = next
	}
	return v
}

func retireFoldedValue(v, to Value) {
	dest := liveOperand(to)
	if dest == nil || dest.GetId() == v.GetId() {
		return
	}
	a := v.getAnValue()
	a.relationsMu.Lock()
	links := a.linksLocked()
	links.folded = dest
	pending := links.metadata
	links.metadata = nil
	a.removed.Store(true)
	a.relationsMu.Unlock()
	for _, id := range pending {
		if use, ok := v.GetValueById(id); ok {
			if rebindFoldMetadata(use, v.GetId(), dest.GetId()) {
				rememberFoldMetadata(dest, id)
			}
		}
	}
	DeleteInst(v)
}

func livePhiInputs(inputs Values) Values {
	out := inputs
	changed := false
	for i, v := range inputs {
		if cur := liveOperand(v); cur != v {
			if !changed {
				out = slices.Clone(inputs)
				changed = true
			}
			out[i] = cur
		}
	}
	return out
}

func (n *anValue) removePointer(id int64) {
	n = n.relationOwner(true)
	if n == nil {
		return
	}
	n.relationsMu.Lock()
	defer n.relationsMu.Unlock()
	if n.links == nil || !slices.Contains(n.links.pointer, id) {
		return
	}
	n.links.pointer = slices.DeleteFunc(slices.Clone(n.links.pointer), func(v int64) bool { return v == id })
	n.markPersistenceDirty()
}

func (n *anValue) removeOccultation(id int64) {
	n = n.relationOwner(true)
	if n == nil {
		return
	}
	n.relationsMu.Lock()
	defer n.relationsMu.Unlock()
	if n.links == nil || !slices.Contains(n.links.occultation, id) {
		return
	}
	n.links.occultation = slices.DeleteFunc(slices.Clone(n.links.occultation), func(v int64) bool { return v == id })
	n.markPersistenceDirty()
}

// Closure masks, member owners and the keys of formal projections contain a value ID but
// aren't ordinary data operands. Updating them must not add a new data flow.
func rememberFoldMetadata(v Value, id int64) {
	if id <= 0 || v == nil {
		return
	}
	switch v.GetOpcode() {
	case SSAOpcodePhi, SSAOpcodeUndefined:
	default:
		return
	}
	a := v.getAnValue()
	if a == nil {
		return
	}
	a.relationsMu.Lock()
	list := a.linksLocked()
	if !slices.Contains(list.metadata, id) {
		list.metadata = append(list.metadata, id)
	}
	a.relationsMu.Unlock()
}

func rebindFoldMetadata(use Value, from, to int64) bool {
	changed := false
	if pm, ok := ToParameterMember(use); ok && pm.parameterMemberInner != nil && pm.MemberCallKey == from {
		pm.MemberCallKey = to
		pm.markPersistenceDirty()
		changed = true
	}
	n := use.getAnValue()
	if n == nil {
		return changed
	}
	n.relationsMu.Lock()
	defer n.relationsMu.Unlock()
	if n.owners != nil && slices.ContainsFunc(n.owners.pairs, func(p ownerPairRecord) bool { return p.object == from || p.key == from }) {
		var next anValue
		for _, p := range n.owners.pairs {
			if p.object == from {
				p.object = to
			}
			if p.key == from {
				p.key = to
			}
			next.appendOwnerPairIDs(p.object, p.key)
		}
		n.owners = next.owners
		n.markPersistenceDirty()
		changed = true
	}
	if m := n.mask.Load(); m != nil && slices.Contains(m.keys, from) {
		next := new(valueMaskMap)
		for _, key := range m.keys {
			if key == from {
				key = to
			}
			next.Set(key, key)
		}
		n.mask.Store(next)
		n.markPersistenceDirty()
		changed = true
	}
	return changed
}
