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
	if !isVoidPointerCType(src) || src.Size != e.p.pointerSize || src.Alias != "" {
		return "", false
	}
	if info.local != nil || info.isAbsolute || info.index != "" || !isVoidPointerCType(info.baseType) {
		return "", false
	}
	if info.baseType.Alias != "" || e.model != nil && e.model.Recovered[info.id] != nil {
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
	return fmt.Sprintf("memcpy(%s, (void *[]){ %s }, sizeof %s);", offsetExpression(base, info.disp), value, value), true
}
