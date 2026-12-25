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
	e.selectAbsoluteViews(bodyIdentifiers(e.body.String()))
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
