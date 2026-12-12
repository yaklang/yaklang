package csource

import "fmt"

// An array subscript scales by the declared element size. Only use a
// recovered field when it also accounts for the entire displacement.
// Otherwise the memory operation determines the type of the access.
func (e *ssaEmitter) indexedMember(info addressInfo, typ, access *CType) (string, *CType, bool) {
	if typ == nil || (typ.Kind != TypePointer && typ.Kind != TypeArray) {
		return "", nil, false
	}
	elem := typ.Elem
	if elem == nil || elem.SizeBytes() != info.stride || info.disp < 0 || info.disp >= info.stride {
		return "", nil, false
	}
	if elem.Kind != TypeStruct {
		return "", elem, info.disp == 0 && elem.Kind != TypeArray && elem.SizeBytes() == access.SizeBytes()
	}
	suffix, field, ok := e.resolveMember(elem, info.disp)
	if !ok || field == nil || field.SizeBytes() != access.SizeBytes() {
		return "", nil, false
	}
	// resolveMember can identify an enclosing field even when the access
	// starts partway through it. That is not an exact typed subscript.
	for _, f := range e.structFields(elem) {
		if f.Offset == info.disp && f.Type == field {
			return suffix, field, true
		}
	}
	return "", nil, false
}

func (e *ssaEmitter) indexedLvalue(info addressInfo, base string, typ, access *CType) string {
	index := e.indexText(info.index)
	if suffix, _, ok := e.indexedMember(info, typ, access); ok {
		if typ.Kind == TypePointer && !e.declaredPointerMatches(base, typ) {
			base = castExpr(typ, base)
		}
		if info.stride > 1 {
			e.noteLine(fmt.Sprintf("stride 0x%x", info.stride))
		}
		return fmt.Sprintf("%s[%s]%s", base, index, suffix)
	}

	if typ != nil && (typ.Kind == TypePointer || typ.Kind == TypeArray) {
		// Use a typed subscript for whole elements even through a void base.
		// Apply the displacement once. It is a byte count, not an index.
		if width := access.SizeBytes(); width > 0 && info.stride == width && info.disp >= 0 && info.disp%width == 0 {
			index = offsetExpression(index, info.disp/width)
			return fmt.Sprintf("((%s *)(%s))[%s]", CTypeName(access), base, index)
		}
	}
	// The machine stride does not match the C element. Offset in bytes,
	// then dereference with the actual load or store width.
	scaled := index
	if info.stride > 1 {
		scaled = fmt.Sprintf("((%s) * %d)", index, info.stride)
		e.noteLine(fmt.Sprintf("stride 0x%x", info.stride))
	}
	addr := fmt.Sprintf("((uint8_t *)(%s) + (%s))", base, scaled)
	return e.derefAddress(access, offsetExpression(addr, info.disp))
}
