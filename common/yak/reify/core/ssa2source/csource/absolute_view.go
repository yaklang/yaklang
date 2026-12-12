package csource

import (
	"fmt"
	"sort"
)

// Key a data address by its access type as well. A write of a machine
// word must not change the type of a pointer read from the same address.
type absoluteAccess struct {
	addr uint64
	typ  string
}

func (e *ssaEmitter) absoluteElement(addr, remaining uint64, t *CType) (string, bool) {
	if e.p == nil || e.p.pointerSize <= 0 || e.p.pointerSize > 8 || t == nil || t.Alias != "" || addr == 0 {
		return "", false
	}
	width := t.SizeBytes()
	if t.Kind == TypeUInt || t.Kind == TypeInt {
		if (width != 1 && width != 2 && width != 4 && width != 8) || t.Bits != 8*width {
			return "", false
		}
	} else if !isVoidPointerCType(t) || width != e.p.pointerSize {
		return "", false
	}
	if uint64(width) > remaining || addr%uint64(width) != 0 || (e.p.pointerSize < 8 && addr >= 1<<(8*e.p.pointerSize)) {
		return "", false
	}
	access := absoluteAccess{addr, CTypeName(t)}
	if name := e.absoluteNames[access]; name != "" {
		return "(*" + name + ")", true
	}
	if e.absoluteUses != nil {
		e.absoluteUses[access]++
	}
	return "", false
}

// Only cache addresses. Each dereference remains at its original use,
// including repeated reads across calls. A declaration for just two uses
// typically makes the result longer than the original pair.
func (e *ssaEmitter) planAbsoluteViews() {
	var used map[string]bool
	var selected map[uint64]absoluteAccess
	for a, n := range e.absoluteUses {
		if n < 3 {
			continue
		}
		if used == nil {
			used = bodyIdentifiers(e.body.String())
			selected = make(map[uint64]absoluteAccess)
		}
		if b, ok := selected[a.addr]; ok {
			if n < e.absoluteUses[b] || n == e.absoluteUses[b] && b.typ < a.typ {
				continue
			}
			delete(e.absoluteNames, b)
		}
		name := fmt.Sprintf("p_%x", a.addr)
		if used[name] || e.names[name] != 0 || e.isParamName(name) {
			continue
		}
		if e.absoluteNames == nil {
			e.absoluteNames = make(map[absoluteAccess]string)
		}
		selected[a.addr] = a
		e.absoluteNames[a] = name
	}
	e.absoluteUses = nil
}

func (e *ssaEmitter) writeAbsoluteViews(used map[string]bool) {
	if len(e.absoluteNames) == 0 {
		return
	}
	var keys []absoluteAccess
	for a, name := range e.absoluteNames {
		if used[name] {
			keys = append(keys, a)
		}
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].addr < keys[j].addr })
	for _, a := range keys {
		fmt.Fprintf(&e.out, "    %s *const %s = (%s *)(0x%xULL);\n", a.typ, e.absoluteNames[a], a.typ, a.addr)
	}
}
