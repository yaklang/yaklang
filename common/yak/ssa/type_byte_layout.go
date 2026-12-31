package ssa

import "strings"

// FieldByteLayout describes one field's byte interval inside an aggregate type.
type FieldByteLayout struct {
	Name   string `json:"name"`
	Offset int64  `json:"offset"`
	Size   int64  `json:"size"`
}

// TypeByteLayout describes the byte-level memory layout of a struct, union,
// class blueprint, or fixed-extent array type.
type TypeByteLayout struct {
	IsUnion   bool              `json:"isUnion,omitempty"`
	ByteSize  int64             `json:"byteSize,omitempty"`
	ElemSize  int64             `json:"elemSize,omitempty"`
	ElemCount int64             `json:"elemCount,omitempty"`
	Fields    []FieldByteLayout `json:"fields,omitempty"`
}

// LookupField returns the byte layout of a named field when present.
func (l *TypeByteLayout) LookupField(name string) (FieldByteLayout, bool) {
	if l == nil || name == "" {
		return FieldByteLayout{}, false
	}
	for _, f := range l.Fields {
		if f.Name == name {
			return f, true
		}
	}
	return FieldByteLayout{}, false
}

// OverlappingFields returns field names whose [Offset, Offset+Size) interval
// overlaps [offset, offset+width). When width <= 0, 1 byte is assumed.
func (l *TypeByteLayout) OverlappingFields(offset, width int64) []FieldByteLayout {
	if l == nil || len(l.Fields) == 0 || offset < 0 {
		return nil
	}
	if width <= 0 {
		width = 1
	}
	end := offset + width
	var out []FieldByteLayout
	for _, f := range l.Fields {
		fSize := f.Size
		if fSize <= 0 {
			fSize = 1
		}
		if f.Offset < end && offset < f.Offset+fSize {
			out = append(out, f)
		}
	}
	return out
}

// ComputeTypeByteWidth returns the byte width of typ (0 when unknown).
func ComputeTypeByteWidth(typ Type) int64 {
	return computeTypeByteWidthDepth(typ, 0)
}

func computeTypeByteWidthDepth(typ Type, depth int) int64 {
	if typ == nil || depth > 8 {
		return 0
	}
	switch typ.GetTypeKind() {
	case BooleanTypeKind, ByteTypeKind:
		return 1
	case StringTypeKind:
		return 16
	case PointerKind, ChanTypeKind, FunctionTypeKind, MapTypeKind:
		return 8
	case SliceTypeKind:
		if obj, ok := ToObjectType(typ); ok && obj != nil {
			if obj.byteLayout != nil && obj.byteLayout.ByteSize > 0 {
				return obj.byteLayout.ByteSize
			}
			elemWidth := computeTypeByteWidthDepth(obj.FieldType, depth+1)
			if elemWidth <= 0 {
				elemWidth = 8
			}
			if obj.Len > 0 {
				return elemWidth * int64(obj.Len)
			}
		}
		return 8
	case NumberTypeKind:
		name := strings.ToLower(typ.String())
		switch {
		case name == "i1", name == "i8", name == "u8", strings.Contains(name, "int8"), strings.Contains(name, "uint8"), name == "char", name == "signed char", name == "unsigned char", name == "byte":
			return 1
		case strings.Contains(name, "16"), strings.Contains(name, "short"):
			return 2
		case name == "f32", name == "ptr32", strings.Contains(name, "32"), strings.Contains(name, "float") && !strings.Contains(name, "64"), name == "int", name == "unsigned", name == "unsigned int":
			return 4
		case name == "v128":
			return 16
		case name == "i64", name == "u64", name == "f64", name == "ptr64":
			return 8
		default:
			return 8
		}
	case StructTypeKind, ObjectTypeKind, TupleTypeKind, InterfaceTypeKind, ClassBluePrintTypeKind:
		if width, _ := computeTypeByteLayoutDepth(typ, depth+1, false); width > 0 {
			return width
		}
		return 8
	default:
		return 8
	}
}

// ComputeTypeByteLayout computes (or returns the restored DB layout of) typ.
func ComputeTypeByteLayout(typ Type) *TypeByteLayout {
	_, layout := computeTypeByteLayoutDepth(typ, 0, true)
	return layout
}

func blueprintMemberByteWidth(member Value, depth int) int64 {
	if member != nil {
		if width := computeTypeByteWidthDepth(member.GetType(), depth+1); width > 0 {
			return width
		}
	}
	return 8
}

// A nested field contributes its width only. Rebuilding the names and
// offsets of every descendant for each enclosing type allocates entire
// intermediate layouts that the caller immediately discards.
func computeTypeByteLayoutDepth(typ Type, depth int, fields bool) (int64, *TypeByteLayout) {
	if typ == nil || depth > 8 {
		return 0, nil
	}
	if blueprint, ok := ToBluePrintType(typ); ok && blueprint != nil {
		var offset int64
		if !fields {
			blueprint.NormalMember.forEachLatestNamed(func(member Value) {
				offset += blueprintMemberByteWidth(member, depth)
			})
			return offset, nil
		}
		var members []FieldByteLayout
		blueprint.NormalMember.ForEach(func(name string, values []Value) bool {
			if name == "" || len(values) == 0 {
				return true
			}
			size := blueprintMemberByteWidth(values[len(values)-1], depth)
			members = append(members, FieldByteLayout{
				Name:   name,
				Offset: offset,
				Size:   size,
			})
			offset += size
			return true
		})
		if offset == 0 {
			return offset, nil
		}
		return offset, &TypeByteLayout{ByteSize: offset, Fields: members}
	}

	obj, ok := ToObjectType(typ)
	if !ok || obj == nil {
		return 0, nil
	}
	if obj.byteLayout != nil && (len(obj.Keys) == 0 && obj.FieldType == nil) {
		// Restored from IrType in database-read mode.
		return obj.byteLayout.ByteSize, obj.byteLayout
	}
	if obj.Kind == SliceTypeKind {
		elemSize := computeTypeByteWidthDepth(obj.FieldType, depth+1)
		if elemSize <= 0 {
			elemSize = 8
		}
		var byteSize int64
		if obj.Len > 0 {
			byteSize = elemSize * int64(obj.Len)
		}
		if obj.Len <= 0 && obj.FieldType == nil {
			return 0, nil
		}
		return byteSize, &TypeByteLayout{
			ByteSize:  byteSize,
			ElemSize:  elemSize,
			ElemCount: int64(obj.Len),
		}
	}
	if len(obj.Keys) == 0 {
		if obj.byteLayout == nil {
			return 0, nil
		}
		return obj.byteLayout.ByteSize, obj.byteLayout
	}

	var members []FieldByteLayout
	var offset int64
	var maxSize int64
	for idx, key := range obj.Keys {
		if key == nil {
			continue
		}
		var fieldType Type
		if idx < len(obj.FieldTypes) {
			fieldType = obj.FieldTypes[idx]
		}
		size := computeTypeByteWidthDepth(fieldType, depth+1)
		if size <= 0 {
			size = 8
		}
		fieldOffset := offset
		if obj.IsUnion {
			fieldOffset = 0
			if size > maxSize {
				maxSize = size
			}
		} else {
			offset += size
		}
		if fields {
			name := key.String()
			if name == "" {
				name = key.GetVerboseName()
			}
			if members == nil {
				members = make([]FieldByteLayout, 0, len(obj.Keys))
			}
			members = append(members, FieldByteLayout{
				Name:   name,
				Offset: fieldOffset,
				Size:   size,
			})
		}
	}
	if obj.IsUnion {
		offset = maxSize
	}
	if !fields {
		return offset, nil
	}
	return offset, &TypeByteLayout{IsUnion: obj.IsUnion, ByteSize: offset, Fields: members}
}
