package csource

import "fmt"

// Copy a pointer's representation into untyped storage. The target need
// not be aligned or have pointer effective type. A compound literal
// snapshots the value before copying, even if its storage overlaps dst.
func (e *ssaEmitter) rawPointerStore(info addressInfo, value string, bits uint16) (string, bool) {
	if bits == 0 || int64(bits) != 8*e.p.pointerSize || !validIdentifier(value) {
		return "", false
	}
	src := e.declNameTypes[value]
	if src == nil || src.Kind != TypePointer || src.Size != e.p.pointerSize || src.Alias != "" {
		return "", false
	}
	// A recovered record pointer can be saved in a link of unknown
	// alignment. Snapshot its own representation without passing through
	// an integer or changing the pointee type.
	if !isVoidPointerCType(src) && (src.Elem.Kind != TypeStruct || src.Elem.Alias != "" || !validIdentifier(src.Elem.Name)) {
		return "", false
	}
	if info.local != nil || info.isAbsolute || info.index != "" || !isVoidPointerCType(info.baseType) {
		return "", false
	}
	if info.baseType.Alias != "" || e.recoveredType(info.id) != nil {
		return "", false
	}
	base := info.base
	if base == "" {
		base = info.raw
	}
	if base != "frame" {
		dst := e.declNameTypes[base]
		if !isVoidPointerCType(dst) || dst.Alias != "" || dst.Size != e.p.pointerSize {
			return "", false
		}
	}
	e.noteRawAccess(base)
	if e.readableC && e.p.bits == 64 && !e.isBigEndian() && info.index == "" && info.disp%int64(e.p.pointerSize) == 0 {
		if ref, ok := e.frameElement(info, &CType{Kind: TypePointer, Elem: &CType{Kind: TypeVoid}}); ok {
			return fmt.Sprintf("%s = %s;", ref, value), true
		}
		return fmt.Sprintf("__reify_ptr_store(%s, %s);", offsetExpression(base, info.disp), value), true
	}
	return fmt.Sprintf("memcpy(%s, (%s[]){ %s }, sizeof %s);", offsetExpression(base, info.disp), CTypeName(src), value, value), true
}
