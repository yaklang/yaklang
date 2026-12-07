package structrecover

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

// RenderC renders recovered layouts as C declarations. Missing names are filled
// by the deterministic namer first, so the output is always valid C.
func RenderC(structs []*Struct) string {
	_ = HeuristicNamer{}.Name(context.Background(), structs)
	var out strings.Builder
	out.WriteString("/* Recovered from memory access facts. Offsets are exact; names are inferred. */\n")
	names := structNames(structs)
	for _, candidate := range structs {
		name := candidate.Name
		if name == "" {
			name = "struct_unknown"
		}
		fmt.Fprintf(&out, "\nstruct %s {\n", name)
		renderFields(&out, candidate, names)
		out.WriteString("};\n")
	}
	return out.String()
}

func structNames(structs []*Struct) map[int64]string {
	result := make(map[int64]string)
	for _, candidate := range structs {
		for _, member := range candidate.Members {
			result[member] = candidate.Name
		}
	}
	return result
}

type fieldSpan struct {
	offset int64
	size   int64
	fields []Field
}

// renderFields emits each field at its exact offset, inserting byte padding for
// gaps. Fields that overlap share one byte span and are reported as a comment,
// because C cannot place two members at the same address without a union.
func renderFields(out *strings.Builder, candidate *Struct, names map[int64]string) {
	fields := append([]Field(nil), candidate.Fields...)
	if candidate.Union {
		fields = append(fields, candidate.UnionMembers...)
	}
	sort.SliceStable(fields, func(i, j int) bool {
		if fields[i].Offset != fields[j].Offset {
			return fields[i].Offset < fields[j].Offset
		}
		return fields[i].Size < fields[j].Size
	})
	position := int64(0)
	for index := 0; index < len(fields); {
		field := fields[index]
		if field.Offset > position {
			fmt.Fprintf(out, "    uint8_t pad_%d[%d];\n", position, field.Offset-position)
			position = field.Offset
		}
		end := field.End()
		group := []Field{field}
		next := index + 1
		for next < len(fields) && fields[next].Offset < end {
			group = append(group, fields[next])
			if fields[next].End() > end {
				end = fields[next].End()
			}
			next++
		}
		if len(group) > 1 {
			comment := make([]string, 0, len(group))
			for _, member := range group {
				comment = append(comment, fmt.Sprintf("%d:%s", member.Offset, CTypeOf(member)))
			}
			fmt.Fprintf(out, "    uint8_t raw_%d[%d]; /* union: %s */\n", field.Offset, end-field.Offset, strings.Join(comment, ", "))
		} else {
			renderField(out, field, names)
		}
		position = end
		index = next
	}
	if candidate.Size > position {
		fmt.Fprintf(out, "    uint8_t pad_%d[%d];\n", position, candidate.Size-position)
	}
}

func renderField(out *strings.Builder, field Field, names map[int64]string) {
	name := field.Name
	if name == "" {
		name = fmt.Sprintf("field_%d", field.Offset)
	}
	switch field.Kind {
	case KindPointer:
		fmt.Fprintf(out, "    %s%s;\n", pointerType(field, names), name)
	case KindArray:
		count := field.Count
		if count <= 0 {
			count = 1
		}
		elem := scalarType(field.Size)
		if field.Unsigned {
			elem = unsignedType(field.Size)
		}
		if field.Char && field.Size == 1 {
			elem = "char"
		}
		fmt.Fprintf(out, "    %s %s[%d];\n", elem, name, count)
	case KindStruct:
		if field.Nested != nil {
			fmt.Fprintf(out, "    struct {\n")
			renderFields(out, field.Nested, names)
			fmt.Fprintf(out, "    } %s;\n", name)
			break
		}
		fmt.Fprintf(out, "    uint8_t %s[%d];\n", name, field.Size)
	default:
		kind := scalarType(field.Size)
		if field.Unsigned {
			kind = unsignedType(field.Size)
		}
		fmt.Fprintf(out, "    %s %s;\n", kind, name)
	}
}

// CTypeOf is the C spelling of one recovered field, used in comments and by
// callers that build their own declarations.
// pointerType spells a pointer field, including nested pointers and the char
// element used by strings and string arrays.
func pointerType(field Field, names map[int64]string) string {
	depth := field.PointerDepth
	if depth < 1 {
		depth = 1
	}
	base := "void"
	if field.Pointee != "" {
		base = field.Pointee
		if strings.Contains(base, "::") {
			base = "struct " + strings.ReplaceAll(base, "::", "_")
		}
	} else if field.CharPointer {
		base = "char"
	} else if names != nil {
		if target := names[field.PointerTo]; target != "" {
			base = "struct " + target
		}
	}
	return base + " " + strings.Repeat("*", depth)
}

func CTypeOf(field Field) string {
	switch field.Kind {
	case KindPointer:
		return pointerType(field, nil)
	case KindArray:
		count := field.Count
		if count <= 0 {
			count = 1
		}
		return fmt.Sprintf("%s[%d]", scalarType(field.Size), count)
	case KindStruct:
		return "struct"
	default:
		return scalarType(field.Size)
	}
}

func unsignedType(size int64) string {
	switch size {
	case 1:
		return "uint8_t"
	case 2:
		return "uint16_t"
	case 4:
		return "uint32_t"
	case 8:
		return "uint64_t"
	default:
		return scalarType(size)
	}
}

func scalarType(size int64) string {
	switch size {
	case 1:
		return "int8_t"
	case 2:
		return "int16_t"
	case 4:
		return "int32_t"
	case 8:
		return "int64_t"
	default:
		if size <= 0 {
			size = 8
		}
		return fmt.Sprintf("uint8_t /* %d bytes */", size)
	}
}
