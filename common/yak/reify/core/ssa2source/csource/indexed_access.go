package csource

import "fmt"

type elementUse struct {
	pointee    string
	count      int
	anyPointee string
}

// Record the actual accesses, even when the previous pass already
// removed their casts. Merely forming an address does not read memory.
func (e *ssaEmitter) memoryLvalue(info addressInfo, access *CType) string {
	if text, ok := e.frameElement(info, access); ok {
		return text
	}

	if info.isAbsolute || info.local != nil || (!integerCType(access) && !e.pointerArrayAccess(info, access)) || access.Kind == TypeBool {
		return e.lvalue(info, access)
	}
	base := info.base
	if base == "" {
		base = info.raw
	}
	if _, ok := parseValueName(base); ok {
		if e.elementUses == nil {
			e.elementUses = make(map[string]elementUse)
		}
		use := e.elementUses[base]
		typ := CTypeName(access)
		width := access.SizeBytes()
		aligned := width > 0 && info.disp%width == 0
		if aligned && !(info.index != "" && info.stride != width) {
			if use.anyPointee == "" || use.anyPointee == typ {
				use.anyPointee = typ
			} else {
				use.anyPointee = "!conflict"
			}
		}
		if !aligned || info.index != "" && info.stride != width || use.count > 0 && use.pointee != typ {
			typ = ""
		}
		use.pointee = typ
		use.count++
		e.elementUses[base] = use
	}
	return e.lvalue(info, access)
}

func (e *ssaEmitter) noteRawAccess(base string) {
	// A byte copy uses the raw address, even if we tried a typed lvalue
	// before choosing memcpy. Do not infer a pointee from that trial.
	if use, ok := e.elementUses[base]; ok {
		use.pointee = ""
		e.elementUses[base] = use
	}
}

// An array of pointers needs a pointer-to-pointer declaration.
// Leave recovered aggregates to the existing member lookup.
func (e *ssaEmitter) pointerArrayAccess(info addressInfo, t *CType) bool {
	if info.index == "" || info.disp < 0 || !isVoidPointerCType(t) || t.Alias != "" || e.p == nil || e.p.pointerSize != 8 ||
		info.stride != e.p.pointerSize || t.SizeBytes() != info.stride {
		return false
	}
	if e.model != nil && e.model.HasDWARF {
		return false
	}
	base := info.baseType
	if recovered := e.recoveredType(info.id); recovered != nil {
		base = recovered
	}
	elem := elemType(base)
	return elem == nil || elem.Kind != TypeStruct && elem.Kind != TypeArray
}

// elementAccess converts byte offsets only when the emitted declaration
// and the memory operation agree on the element type. A recovered aggregate
// still goes through member lookup, even when its first field has this width.
func (e *ssaEmitter) elementAccess(info addressInfo, base string, access *CType) (string, bool) {
	if access == nil || !validIdentifier(base) || (!integerCType(access) && access.Kind != TypePointer) {
		return "", false
	}
	decl := e.declNameTypes[base]
	if decl == nil || decl.Kind != TypePointer && decl.Kind != TypeArray {
		return "", false
	}
	width := access.SizeBytes()
	if width <= 0 || info.disp%width != 0 {
		return "", false
	}
	if decl.Kind == TypeArray {
		if decl.Elem == nil || decl.Elem.SizeBytes() != width || CTypeName(decl.Elem) != CTypeName(access) {
			return "", false
		}
	} else if CTypeName(decl) != CTypeName(access)+" *" {
		return "", false
	}
	offset := info.disp / width
	if info.index != "" {
		// Subtracting from an unsigned subscript can wrap before the
		// pointer addition. Keep that case on the byte-address path.
		if info.stride != width || offset < 0 {
			return "", false
		}
		return fmt.Sprintf("%s[%s]", base, offsetExpression(e.indexText(info.index), offset)), true
	}
	if offset == 0 {
		return "(*" + base + ")", true
	}
	return fmt.Sprintf("%s[%d]", base, offset), true
}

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
