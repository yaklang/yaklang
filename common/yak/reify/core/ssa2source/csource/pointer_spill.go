package csource

// A spill preserves a pointer across calls. Only its storage type
// changes. Address recovery still uses the original slot and a load
// still captures its own value even if the slot is overwritten later.
type pointerSpill struct {
	reads, writes int
	active        bool
}

func (s *ssaLocal) declarationType() *CType {
	if s.spill.active {
		return voidPointerCType()
	}
	return s.Local.Type
}

func (s *ssaLocal) noteSpill(info addressInfo, width uint16, t *CType, store bool) {
	if width != 64 || info.index != "" || info.disp != s.Offset || !isVoidPointerCType(t) || t.Size != 8 || t.Alias != "" {
		return
	}
	if store {
		s.spill.writes++
	} else {
		s.spill.reads++
	}
}

// Require every occurrence to match a full pointer read or write.
// Address-taking, partial accesses and mixed uses leave the slot alone.
func (e *ssaEmitter) planPointerSpills(counts map[string]*valueNameUse) {
	if e.p == nil || e.p.pointerSize != 8 || e.model == nil || e.model.HasDWARF {
		return
	}
	for _, slot := range e.locals {
		s := &slot.spill
		if s.active || s.reads == 0 || s.writes == 0 || slot.Local.Size != 8 || !sameCType(slot.Local.Type, signedType(8)) || slot.Local.Type.Alias != "" {
			continue
		}
		if n := counts[slot.Name]; n != nil && n.writes == s.writes && n.pointer == s.reads && n.all == s.writes+s.reads {
			s.active = true
		}
	}
}
