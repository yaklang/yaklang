package ssa

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/yaklang/yaklang/common/yak/ssa/alias"
	"github.com/yaklang/yaklang/common/yak/ssa/memory"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// HeapAllocVerbosePrefix marks pointer values created by heap allocation
// wrappers. It remains a fallback for databases compiled before memory facts
// were persisted.
const HeapAllocVerbosePrefix = "__HeapAlloc__"

// Memory returns the memory fact store for this program.
func (p *Program) Memory() *memory.Store {
	if p == nil {
		return nil
	}
	p.memOnce.Do(func() {
		p.memStore = memory.NewStore()
	})
	return p.memStore
}

// Alias returns the alias fact store for this program.
func (p *Program) Alias() *alias.Store {
	if p == nil {
		return nil
	}
	p.aliasOnce.Do(func() {
		p.aliasStore = alias.NewStore()
	})
	return p.aliasStore
}

// ExportMemoryFacts serializes the memory and alias stores. The SSA database
// stores the result next to the program metadata; facts are not re-derived by
// loading every instruction.
func (p *Program) ExportMemoryFacts() (memoryJSON, aliasJSON []byte, err error) {
	if p == nil {
		return nil, nil, fmt.Errorf("nil program")
	}
	memoryJSON, err = json.Marshal(p.Memory().Snapshot())
	if err != nil {
		return nil, nil, fmt.Errorf("marshal memory facts: %w", err)
	}
	aliasJSON, err = json.Marshal(p.Alias().Snapshot())
	if err != nil {
		return nil, nil, fmt.Errorf("marshal alias facts: %w", err)
	}
	return memoryJSON, aliasJSON, nil
}

// RestoreMemoryFacts replaces the process-local stores from database blobs.
// Empty blobs leave the stores untouched so old databases keep loading.
func (p *Program) RestoreMemoryFacts(memoryJSON, aliasJSON []byte) error {
	if p == nil {
		return fmt.Errorf("nil program")
	}
	if len(memoryJSON) > 0 {
		var snapshot memory.Snapshot
		if err := json.Unmarshal(memoryJSON, &snapshot); err != nil {
			return fmt.Errorf("unmarshal memory facts: %w", err)
		}
		p.Memory().Restore(snapshot)
	}
	if len(aliasJSON) > 0 {
		var snapshot alias.Snapshot
		if err := json.Unmarshal(aliasJSON, &snapshot); err != nil {
			return fmt.Errorf("unmarshal alias facts: %w", err)
		}
		p.Alias().Restore(snapshot)
	}
	return nil
}

// MarkHeapAlloc records v as a heap allocation. Frontends call this while
// converting an allocation expression; no analysis runs here.
func MarkHeapAlloc(v Value) {
	if v == nil || v.GetId() <= 0 {
		return
	}
	prog := v.GetProgram()
	if prog == nil {
		return
	}
	typeName := ""
	if typ := v.GetType(); typ != nil {
		typeName = typ.String()
	}
	prog.Memory().NewObject(v.GetId(), memory.ObjectHeap, 0, typeName)
	prog.Memory().MarkAlloc(v.GetId(), v.GetId())
	syncObjectLayout(prog, v)
	if prog.Language != ssaconfig.JAVA {
		if vn := v.GetVerboseName(); vn == "" || !strings.HasPrefix(vn, HeapAllocVerbosePrefix) {
			v.SetVerboseName(HeapAllocVerbosePrefix + fmt.Sprintf("%d", v.GetId()))
		}
	}
}

// MarkPointerLike marks a value whose Go address expression lost its pointer
// type. Pointer copies then keep one object identity.
func MarkPointerLike(v Value) {
	if v == nil || v.GetId() <= 0 {
		return
	}
	if prog := v.GetProgram(); prog != nil {
		prog.Alias().MarkPointerLike(v.GetId())
	}
}

// MarkFree records that call releases the given pointer arguments.
func MarkFree(call Value, args ...Value) {
	if call == nil || call.GetId() <= 0 {
		return
	}
	prog := call.GetProgram()
	if prog == nil {
		return
	}
	ids := make([]int64, 0, len(args))
	for _, arg := range args {
		if arg != nil && arg.GetId() > 0 {
			ids = append(ids, arg.GetId())
		}
	}
	prog.Memory().MarkFree(call.GetId(), ids...)
	for _, id := range ids {
		if ptr, ok := prog.GetInstructionById(id); ok {
			if value, ok := ToValue(ptr); ok && value != nil {
				recordMemoryAccess(prog, memory.AccessFree, call.GetId(), value)
			}
		}
	}
}

// MarkDeref records an explicit pointer dereference site.
func MarkDeref(site, ptr Value) {
	if site == nil || ptr == nil || site.GetId() <= 0 || ptr.GetId() <= 0 {
		return
	}
	prog := site.GetProgram()
	if prog == nil {
		prog = ptr.GetProgram()
	}
	if prog == nil {
		return
	}
	prog.Memory().MarkDeref(site.GetId(), ptr.GetId())
	recordMemoryAccess(prog, memory.AccessDeref, site.GetId(), ptr)
}

func layoutForType(typ Type) *memory.Layout { return layoutForTypeDepth(typ, 0) }

func layoutForTypeDepth(typ Type, depth int) *memory.Layout {
	if depth > 8 {
		return nil
	}
	if blueprint, ok := ToBluePrintType(typ); ok && blueprint != nil {
		layout := &memory.Layout{}
		var offset int64
		blueprint.NormalMember.ForEach(func(name string, values []Value) bool {
			if name == "" || len(values) == 0 {
				return true
			}
			member := values[len(values)-1]
			size := int64(8)
			typeName := ""
			if member != nil && member.GetType() != nil {
				typeName = member.GetType().String()
				if width := typeWidthDepth(member.GetType(), depth+1); width > 0 {
					size = width
				}
			}
			layout.Fields = append(layout.Fields, memory.Field{Name: name, Offset: offset, Size: size, TypeName: typeName})
			offset += size
			return true
		})
		layout.Size = offset
		return layout
	}
	objectType, ok := ToObjectType(typ)
	if !ok || objectType == nil {
		return nil
	}
	layout := &memory.Layout{}
	var offset int64
	for index, key := range objectType.Keys {
		if key == nil {
			continue
		}
		name := key.String()
		if name == "" {
			name = key.GetVerboseName()
		}
		var fieldType Type
		if index < len(objectType.FieldTypes) {
			fieldType = objectType.FieldTypes[index]
		}
		size := typeWidthDepth(fieldType, depth+1)
		if size <= 0 {
			size = 8
		}
		typeName := ""
		if fieldType != nil {
			typeName = fieldType.String()
		}
		layout.Fields = append(layout.Fields, memory.Field{
			Name:     name,
			Offset:   offset,
			Size:     size,
			TypeName: typeName,
		})
		offset += size
	}
	layout.Size = offset
	return layout
}

func typeWidth(typ Type) int64 { return typeWidthDepth(typ, 0) }

func typeWidthDepth(typ Type, depth int) int64 {
	if depth > 8 {
		return 8
	}
	if typ == nil {
		return 0
	}
	switch typ.GetTypeKind() {
	case BooleanTypeKind, ByteTypeKind:
		return 1
	case StringTypeKind:
		return 16
	case PointerKind, ChanTypeKind, FunctionTypeKind, MapTypeKind, SliceTypeKind:
		return 8
	case NumberTypeKind:
		name := typ.String()
		switch {
		case strings.Contains(name, "8"):
			return 1
		case strings.Contains(name, "16"):
			return 2
		case strings.Contains(name, "32"), strings.Contains(name, "float"):
			return 4
		default:
			return 8
		}
	case StructTypeKind, ObjectTypeKind, TupleTypeKind, InterfaceTypeKind, ClassBluePrintTypeKind:
		if layout := layoutForTypeDepth(typ, depth+1); layout != nil && layout.Size > 0 {
			return layout.Size
		}
		return 8
	default:
		return 8
	}
}

func pointerTargetType(prog *Program, object Value) Type {
	if object == nil {
		return nil
	}
	typ := object.GetType()
	if typ == nil || typ.GetTypeKind() != PointerKind {
		return typ
	}
	if value, ok := object.GetStringMember("@value"); ok && value != nil && value.GetType() != nil {
		return value.GetType()
	}
	if prog != nil {
		if ref, ok := prog.Memory().Reference(object.GetId()); ok {
			if inst, ok := prog.GetInstructionById(ref); ok {
				if resolved, ok := ToValue(inst); ok && resolved.GetType() != nil {
					return resolved.GetType()
				}
			}
		}
	}
	return typ
}

func fieldForValue(prog *Program, object, key Value) memory.Field {
	field := memory.Field{}
	if key != nil {
		field.Name = key.String()
	}
	if field.Name == "" && key != nil {
		field.Name = key.GetVerboseName()
	}
	if object == nil || prog == nil {
		return field
	}
	layout := layoutForType(pointerTargetType(prog, object))
	if layout != nil {
		for _, candidate := range layout.Fields {
			if candidate.Name == field.Name {
				return candidate
			}
		}
	}
	if member, ok := prog.Memory().GetMember(object.GetId(), field.Name); ok {
		return member.Field
	}
	return field
}

func syncObjectLayout(prog *Program, object Value) {
	if prog == nil || object == nil || object.GetId() <= 0 {
		return
	}
	typ := pointerTargetType(prog, object)
	layout := layoutForType(typ)
	if layout == nil {
		return
	}
	prog.Memory().SetObjectLayout(object.GetId(), layout)
	if typeName := typ.String(); typeName != "" {
		prog.Memory().SetTypeLayout(typeName, layout)
	}
	zeroInitialized := prog.Language == ssaconfig.GO || prog.Language == ssaconfig.JAVA
	for _, field := range layout.Fields {
		prog.Memory().SetMember(object.GetId(), field.Name, 0, field, zeroInitialized, 0)
	}
}

func recordMemberAlias(object, key, member Value) {
	if object == nil || key == nil || member == nil || member.GetId() <= 0 {
		return
	}
	prog := member.GetProgram()
	if prog == nil {
		prog = object.GetProgram()
	}
	if prog == nil {
		return
	}
	field := fieldForValue(prog, object, key)
	prog.Alias().Member(member.GetId(), object.GetId(), field.Name, field.Offset, field.Size, true)
}

func recordMemberStore(object, key, value Value) {
	if object == nil || key == nil || value == nil || object.GetId() <= 0 || value.GetId() <= 0 {
		return
	}
	if value.IsUndefined() {
		return
	}
	if valueRange, objectRange := value.GetRange(), object.GetRange(); valueRange != nil && objectRange != nil {
		if valueRange.GetStartOffset() == objectRange.GetStartOffset() && valueRange.GetEndOffset() == objectRange.GetEndOffset() {
			// The frontend fills an uninitialized C member with a zero constant
			// carrying the declaration range. That is a default value, not a
			// source-level store.
			return
		}
	}
	prog := object.GetProgram()
	if prog == nil {
		prog = value.GetProgram()
	}
	if prog == nil {
		return
	}
	field := fieldForValue(prog, object, key)
	prog.Alias().Member(value.GetId(), object.GetId(), field.Name, field.Offset, field.Size, true)
	prog.Memory().SetMember(object.GetId(), field.Name, value.GetId(), field, true, value.GetId())
	if prog.Language != ssaconfig.C {
		recordMemoryAccess(prog, memory.AccessStore, value.GetId(), value)
	}
}

func recordMemberRead(object, key, value Value) {
	if object == nil || key == nil || value == nil || value.GetId() <= 0 {
		return
	}
	if typ := value.GetType(); typ != nil && typ.GetTypeKind() == FunctionTypeKind {
		return
	}
	prog := value.GetProgram()
	if prog == nil {
		prog = object.GetProgram()
	}
	if prog == nil {
		return
	}
	field := fieldForValue(prog, object, key)
	prog.Alias().Member(value.GetId(), object.GetId(), field.Name, field.Offset, field.Size, true)
	if prog.Language != ssaconfig.C {
		recordMemoryAccess(prog, memory.AccessLoad, value.GetId(), value)
	}
}

func recordMemoryAccess(prog *Program, kind memory.AccessKind, site int64, ptr Value) {
	if prog == nil || site <= 0 || ptr == nil {
		return
	}
	place, known := prog.Alias().PlaceOf(prog.Memory(), ptr.GetId())
	width := int64(0)
	if known {
		for index := len(place.Path) - 1; index >= 0; index-- {
			if place.Path[index].Size > 0 {
				width = place.Path[index].Size
				break
			}
		}
	}
	if width == 0 {
		if field := fieldForValue(prog, ptr, nil); field.Size > 0 {
			width = field.Size
		}
	}
	prog.Memory().RecordAccess(memory.Access{
		Kind:  kind,
		Site:  site,
		Ptr:   ptr.GetId(),
		Place: place,
		Width: width,
		Known: known,
	})
}

func markValueEscape(prog *Program, value Value, level memory.EscapeLevel) {
	if prog == nil || value == nil || value.GetId() <= 0 {
		return
	}
	for objectID := range prog.Alias().PointsTo(prog.Memory(), value.GetId()) {
		prog.Memory().SetEscape(objectID, level)
	}
}
