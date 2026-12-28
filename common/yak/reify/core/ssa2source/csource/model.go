// Package csource renders Reify LowIR as compilable C.
//
// The renderer keeps the machine state explicit: registers live in one global
// structure and the machine stack is a byte buffer. Debug information, when the
// input carries it, supplies structure layouts, local variable names and
// function signatures. Memory accesses are printed through those named
// variables and structure fields instead of raw pointer arithmetic.
package csource

import (
	"context"
	"debug/dwarf"
	"encoding/binary"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/structrecover"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// TypeKind is the C type category used by the renderer.
type TypeKind int

const (
	TypeVoid TypeKind = iota
	TypeInt
	TypeUInt
	TypeFloat
	TypeBool
	TypeChar
	TypePointer
	TypeStruct
	TypeArray
	TypeFunc
	TypeVec128
)

// CType is one C type. Structure types are references by name; the definition
// lives in Model.Structs.
type CType struct {
	Kind   TypeKind
	Name   string // structure or union name
	Elem   *CType
	Len    int64
	Bits   int64
	Signed bool
	Size   int64
	// Alias is the spelling a declaration of this type uses. The integer view
	// of an address names uintptr_t: the width and the meaning, in the one C
	// type that states both.
	Alias string
	// Union reports a union definition for TypeStruct.
	Union bool
}

// Field is one structure member.
type Field struct {
	Name   string
	Offset int64
	Size   int64
	Type   *CType
}

// StructDef is one structure or union definition.
type StructDef struct {
	Name   string
	Size   int64
	Union  bool
	Offset uint64
	Fields []Field
}

// Local is one named stack variable. Base names the register its address is
// relative to, because a location expression is not always frame-pointer
// relative: one target records fbreg against the frame pointer, another records
// breg against the stack pointer. An empty Base means the location is relative
// to the call frame address and the renderer resolves it per function.
type Local struct {
	Name   string
	Type   *CType
	Base   string
	Offset int64
	// AltBase and AltOffset describe the same slot through the other frame
	// register. A compiler may describe a slot relative to the stack pointer
	// and then address it through the frame pointer, or the reverse. The
	// renderer records both forms so either access finds the name.
	AltBase   string
	AltOffset int64
	Size      int64
	Param     bool
	Register  string
}

// Function is one recovered function signature.
type Function struct {
	Name     string
	Return   *CType
	Params   []*Local
	Locals   []*Local
	Address  uint64
	Extern   bool
	Variadic bool
}

// Model is the type and symbol information used to render C.
type Model struct {
	Structs   map[string]*StructDef
	Functions map[string]*Function
	Externs   map[string]*Function
	// Order lists structure definitions in dependency order.
	Order []string
	// HasDWARF reports whether names and types came from debug information.
	HasDWARF bool
	// Recovered maps an SSA value used as an address to a pointer to the
	// aggregate recovered from its accesses. It is populated only without
	// debug information.
	Recovered map[int64]*CType
	// RecoveredStack holds frame locals recovered from access facts, keyed by
	// function id.
	RecoveredStack map[int64][]*RecoveredStackLocal
}

// RecoveredStackLocal is one frame slot rendered as an ordinary C local.
type RecoveredStackLocal struct {
	Name      string
	Offset    int64
	Size      int64
	Type      *CType
	Aggregate bool
}

// LoadModel builds the type model. DWARF is used when present. Without it the
// model still names functions and stack slots by their machine role, but
// structure and local names are synthesized.
func LoadModel(ctx context.Context, artifact *core.Artifact, ir *core.LowIR, p *platform, program *ssa.Program) *Model {
	model := &Model{
		Structs:        make(map[string]*StructDef),
		Functions:      make(map[string]*Function),
		Externs:        make(map[string]*Function),
		Recovered:      make(map[int64]*CType),
		RecoveredStack: make(map[int64][]*RecoveredStackLocal),
	}
	if artifact != nil && artifact.DWARF != nil {
		if err := model.loadDWARF(artifact, p); err == nil && len(model.Functions) > 0 {
			model.HasDWARF = true
		}
	}
	if !model.HasDWARF {
		model.loadFallback(ir, p)
		language := ""
		if artifact != nil && artifact.Language != nil {
			language = string(artifact.Language.Language)
		}
		if language == "go" {
			language = "golang"
		}
		model.loadRecovered(ctx, artifact, ir, program, p, language)
	}
	model.finishOrder()
	return model
}

// loadRecovered installs the aggregate layouts recovered from memory facts.
// A candidate is usable only when it has no overlapping members.
func (m *Model) loadRecovered(ctx context.Context, artifact *core.Artifact, ir *core.LowIR, program *ssa.Program, p *platform, language string) {
	if program == nil || p == nil {
		return
	}
	// A render is a command-line path too: bound the recovery and let the
	// caller cancel it. Without a context a signal waited for the recovery
	// to finish, which is minutes on a large function.
	options := []structrecover.Option{
		structrecover.WithPointerSize(p.pointerSize),
		structrecover.WithLanguage(language),
		structrecover.WithContext(ctx),
		structrecover.WithBudget(structrecover.DefaultBudget()),
	}
	if artifact != nil && artifact.Image != nil {
		image := artifact.Image
		options = append(options, structrecover.WithAddressBase(func(address uint64) (uint64, uint64, bool) {
			entry, ok := image.SymbolAt(address)
			if !ok || entry.Imported || entry.Address == 0 || entry.Kind != symbol.SymbolObject {
				return 0, 0, false
			}
			return entry.Address, entry.Size, true
		}))
		var hints []structrecover.RelocationHint
		if len(image.Relocations) > 2048 && ir != nil && len(ir.Functions) > 0 && len(ir.Functions) <= 64 {
			type relSpan struct{ lo, hi uint64 }
			var spans []relSpan
			for _, fn := range ir.Functions {
				if fn.Address != 0 && fn.Size > 0 {
					spans = append(spans, relSpan{lo: fn.Address, hi: fn.Address + fn.Size})
				}
				for _, blk := range fn.Blocks {
					for _, inst := range blk.Instructions {
						for _, op := range inst.Operands {
							if op.Kind == core.OperandConstant && len(op.Literal) > 0 {
								if addr := literalUint64(op.Literal); addr >= 0x1000 {
									base := addr &^ 0xfff
									spans = append(spans, relSpan{lo: base, hi: base + 0x2000})
								}
							}
						}
					}
				}
			}
			if len(spans) > 0 {
				sort.Slice(spans, func(i, j int) bool {
					if spans[i].lo != spans[j].lo {
						return spans[i].lo < spans[j].lo
					}
					return spans[i].hi < spans[j].hi
				})
				merged := spans[:0]
				for _, sp := range spans {
					if len(merged) == 0 || sp.lo > merged[len(merged)-1].hi {
						merged = append(merged, sp)
					} else if sp.hi > merged[len(merged)-1].hi {
						merged[len(merged)-1].hi = sp.hi
					}
				}
				for _, sp := range merged {
					for _, relocation := range image.RelocationsInRange(sp.lo, sp.hi) {
						hints = append(hints, structrecover.RelocationHint{Address: relocation.Address, Value: relocation.Value})
					}
				}
			}
		} else {
			hints = make([]structrecover.RelocationHint, 0, len(image.Relocations))
			for _, relocation := range image.Relocations {
				hints = append(hints, structrecover.RelocationHint{Address: relocation.Address, Value: relocation.Value})
			}
		}
		if artifact.Hints != nil {
			for slot, target := range artifact.Hints.GOTRelocs {
				hints = append(hints, structrecover.RelocationHint{Address: slot, Value: target})
			}
		}
		options = append(options, structrecover.WithRelocationHints(hints))
		typeInfo := structrecover.TypeInfoScopes(artifact)
		basesCache := make(map[string][]structrecover.ClassBase)
		options = append(options, structrecover.WithClassBases(func(class string) []structrecover.ClassBase {
			if bases, ok := basesCache[class]; ok {
				return bases
			}
			bases := structrecover.ClassBases(artifact, class)
			if len(bases) == 0 && !typeInfo[class] {
				// RTTI is authoritative: a class with typeinfo keeps exactly the
				// bases the typeinfo names, and a leaf keeps none.
				bases = structrecover.ClassBasesFromIR(ir, class)
			}
			basesCache[class] = bases
			return bases
		}))
		options = append(options, structrecover.WithHasTypeInfo(func(class string) bool {
			return typeInfo[class]
		}))
		vtableIndex := structrecover.NewVTableIndex(artifact)
		vtableCache := make(map[string]structrecover.VTableInfo)
		options = append(options, structrecover.WithVTableInfo(func(class string) structrecover.VTableInfo {
			if info, ok := vtableCache[class]; ok {
				return info
			}
			info := vtableIndex.InfoOf(class)
			vtableCache[class] = info
			return info
		}))
		knownClasses := symbol.KnownClassScopes(image.Symbols)
		options = append(options, structrecover.WithKnownClass(func(scope string) bool {
			return knownClasses[scope]
		}))
	}
	result, err := structrecover.RecoverDetailed(program, options...)
	if err != nil || result == nil || len(result.Structs) == 0 {
		return
	}
	type installed struct {
		candidate  *structrecover.Struct
		structDef  *StructDef
		structType *CType
	}
	var entries []*installed
	byObject := make(map[int64]*CType)
	usedStructNames := make(map[string]bool)
	for index, candidate := range result.Structs {
		if candidate == nil || candidate.Stack || candidate.Union || len(candidate.Fields) == 0 {
			continue
		}
		if len(candidate.Fields) < 2 && candidate.Fields[0].Kind != structrecover.KindPointer {
			continue
		}
		name := recoveredStructName(candidate, index+1, usedStructNames)
		typ := &CType{Kind: TypeStruct, Name: name, Size: candidate.Size}
		entries = append(entries, &installed{
			candidate:  candidate,
			structDef:  &StructDef{Name: name, Size: candidate.Size},
			structType: typ,
		})
		for _, member := range candidate.Members {
			byObject[member] = typ
		}
	}
	for _, entry := range entries {
		for _, field := range entry.candidate.Fields {
			typ := m.recoveredFieldType(field, byObject, p)
			if field.Kind == structrecover.KindStruct && field.Nested != nil {
				typ = m.installNestedStruct(
					fmt.Sprintf("%s_%d", entry.structDef.Name, field.Offset),
					field.Nested, byObject, p,
				)
			}
			entry.structDef.Fields = append(entry.structDef.Fields, Field{
				Name:   recoveredFieldName(field, typ),
				Offset: field.Offset,
				Size:   field.End() - field.Offset,
				Type:   typ,
			})
		}
		m.Structs[entry.structDef.Name] = entry.structDef
	}
	if len(result.Stack) > 0 {
		m.loadRecoveredStack(result.Stack, byObject, p)
	}
	roStringIDs := collectROStringConstantIDs(artifact, program)
	pointerOf := func(typ *CType) *CType {
		return &CType{Kind: TypePointer, Elem: typ, Size: p.pointerSize}
	}
	for object, typ := range byObject {
		if roStringIDs[object] {
			continue
		}
		m.Recovered[object] = pointerOf(typ)
	}
	for id, object := range result.BaseOf {
		if result.LoadResults[id] || roStringIDs[id] || roStringIDs[object] {
			continue
		}
		if typ := byObject[object]; typ != nil {
			m.Recovered[id] = pointerOf(typ)
		}
	}
	// String evidence wins over a layout: a value passed to strlen is a char
	// pointer even when its address also looks like a member of an aggregate.
	if len(result.StringValues) > 0 {
		charPointer := &CType{Kind: TypePointer, Elem: &CType{Kind: TypeChar}, Size: p.pointerSize}
		for id := range result.StringValues {
			m.Recovered[id] = charPointer
		}
	}
}

func (m *Model) loadRecoveredStack(stack []*structrecover.StackVar, byObject map[int64]*CType, p *platform) {
	next := 0
	usedStackNames := make(map[string]bool)
	var stackDefs []*StructDef
	for _, variable := range stack {
		if variable == nil || variable.Size <= 0 {
			continue
		}
		entry := &RecoveredStackLocal{Offset: variable.Offset, Size: variable.Size, Aggregate: variable.Aggregate}
		if variable.Aggregate && len(variable.Fields) > 0 {
			def := &StructDef{Size: variable.Size}
			for _, field := range variable.Fields {
				typ := m.recoveredFieldType(field, byObject, p)
				def.Fields = append(def.Fields, Field{
					Name:   fmt.Sprintf("field_0x%x_%s", field.Offset, fieldTypeSuffix(typ)),
					Offset: field.Offset,
					Size:   field.End() - field.Offset,
					Type:   typ,
				})
			}
			if existing := m.matchingStackStruct(def, stackDefs, nil); existing != nil {
				entry.Name = existing.Name
				entry.Type = &CType{Kind: TypeStruct, Name: existing.Name, Size: existing.Size}
				m.RecoveredStack[variable.FuncID] = append(m.RecoveredStack[variable.FuncID], entry)
				continue
			}
			next++
			name := fmt.Sprintf("recovered_stack_0x%x", variable.Size)
			if usedStackNames[name] {
				name = fmt.Sprintf("%s_%d", name, next)
			}
			usedStackNames[name] = true
			def.Name = name
			stackDefs = append(stackDefs, def)
			entry.Name = name
			entry.Type = &CType{Kind: TypeStruct, Name: name, Size: variable.Size}
			m.Structs[name] = def
		} else {
			entry.Name = fmt.Sprintf("slot_%x", uint64(-variable.Offset))
			entry.Type = scalarType(variable.Size)
			if variable.Object != 0 && variable.Size == p.pointerSize {
				if target := byObject[variable.Object]; target != nil {
					entry.Type = &CType{Kind: TypePointer, Elem: target, Size: p.pointerSize}
				}
			}
		}
		m.RecoveredStack[variable.FuncID] = append(m.RecoveredStack[variable.FuncID], entry)
	}
}

// matchingStackStruct returns an already emitted recovered stack definition
// with the same layout. Reusing one avoids dozens of identical struct types
// when different functions spill the same frame aggregate.
func (m *Model) matchingStackStruct(def *StructDef, candidates []*StructDef, seen map[[2]string]bool) *StructDef {
	for _, existing := range candidates {
		if sameStructLayout(m, existing, def, seen) {
			return existing
		}
	}
	return nil
}

func sameStructLayout(m *Model, a, b *StructDef, seen map[[2]string]bool) bool {
	if a == nil || b == nil || a.Size != b.Size || a.Union != b.Union || len(a.Fields) != len(b.Fields) {
		return false
	}
	if seen == nil {
		seen = make(map[[2]string]bool)
	}
	if a.Name != "" && b.Name != "" {
		key := [2]string{a.Name, b.Name}
		if seen[key] {
			return true
		}
		seen[key] = true
	}
	for i := range a.Fields {
		af, bf := a.Fields[i], b.Fields[i]
		if af.Offset != bf.Offset || af.Size != bf.Size || af.Name != bf.Name || !sameCTypeLayout(m, af.Type, bf.Type, seen) {
			return false
		}
	}
	return true
}

func sameCTypeLayout(m *Model, a, b *CType, seen map[[2]string]bool) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.Kind != b.Kind || a.Bits != b.Bits || a.Len != b.Len || a.Size != b.Size || a.Signed != b.Signed || a.Union != b.Union {
		return false
	}
	if a.Kind == TypeStruct {
		ad, bd := m.Structs[a.Name], m.Structs[b.Name]
		if ad != nil && bd != nil {
			if ad == bd || (a.Name == b.Name && a.Size == b.Size) {
				return true
			}
			return sameStructLayout(m, ad, bd, seen)
		}
		return a.Name == b.Name
	}
	return sameCTypeLayout(m, a.Elem, b.Elem, seen)
}

// recoveredStructName names a layout from its recovered class or allocation
// symbol. A layout without one is named by its size, so two runs over one
// image produce the same name and a caller can map an offset to a struct.
// Collisions get a numeric suffix; the layout itself never changes.
func recoveredStructName(candidate *structrecover.Struct, index int, used map[string]bool) string {
	base := ""
	if candidate != nil {
		base = sanitizeCIdentifier(candidate.Name)
	}
	if base == "" && candidate != nil {
		base = fmt.Sprintf("recovered_0x%x", candidate.Size)
	}
	if base == "" {
		base = fmt.Sprintf("recovered_%d", index)
	}
	name := base
	for suffix := 2; used[name]; suffix++ {
		name = fmt.Sprintf("%s_%d", base, suffix)
	}
	used[name] = true
	return name
}

// recoveredFieldName keeps a DWARF name when one exists and otherwise encodes
// the offset plus the storage class: field_0x220_u64, field_0x80_char_ptr,
// field_0x18_sub. Two structs can share an offset, but no field name hides
// whether it is a pointer, an integer or an aggregate.
func recoveredFieldName(field structrecover.Field, typ *CType) string {
	if name := sanitizeCIdentifier(field.Name); name != "" {
		return name
	}
	return fmt.Sprintf("field_0x%x_%s", field.Offset, fieldTypeSuffix(typ))
}

func collectROStringConstantIDs(artifact *core.Artifact, program *ssa.Program) map[int64]bool {
	if artifact == nil || artifact.Image == nil || program == nil {
		return nil
	}
	roIDs := make(map[int64]bool)
	program.Funcs.ForEach(func(_ string, fn *ssa.Function) bool {
		if fn == nil || fn.IsExtern() {
			return true
		}
		for _, blockID := range fn.Blocks {
			block, ok := fn.GetBasicBlockByID(blockID)
			if !ok || block == nil {
				continue
			}
			for _, id := range block.Insts {
				val, ok := fn.GetValueById(id)
				if !ok || val == nil {
					continue
				}
				if constant, ok := ssa.ToConstInst(val); ok && constant != nil {
					if addr, ok := constAddress(constant); ok && addr != 0 {
						if sec, ok := artifact.Image.SectionAt(addr); ok && !sec.Writable && sec.VirtualAddress != 0 && !isExecutableArtifactAddress(artifact, addr) && !isNonUserDataSection(sec.Name) {
							if _, ok := artifact.StringAt(addr, 256); ok {
								roIDs[val.GetId()] = true
							}
						}
					}
					continue
				}
				if cast, ok := ssa.ToTypeCast(val); ok && cast != nil && roIDs[cast.Value] {
					roIDs[val.GetId()] = true
				}
			}
		}
		return true
	})
	return roIDs
}

// fieldTypeSuffix is the short storage-class tag in a generated field name.
func fieldTypeSuffix(typ *CType) string {
	if typ == nil {
		return "v"
	}
	switch typ.Kind {
	case TypePointer:
		if typ.Elem != nil && typ.Elem.Kind == TypeChar {
			return "char_ptr"
		}
		return "ptr"
	case TypeArray:
		return "arr"
	case TypeStruct:
		return "sub"
	case TypeChar:
		return "char"
	case TypeFloat:
		if typ.Bits > 0 {
			return fmt.Sprintf("f%d", typ.Bits)
		}
		return "float"
	case TypeInt, TypeUInt:
		bits := typ.Bits
		if bits == 0 {
			bits = typ.Size * 8
		}
		sign := "i"
		if typ.Kind == TypeUInt || !typ.Signed {
			sign = "u"
		}
		return fmt.Sprintf("%s%d", sign, bits)
	}
	return "v"
}

// sanitizeCIdentifier turns a symbol or DWARF name into a C identifier. An
// empty result means no usable name.
func sanitizeCIdentifier(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	result := strings.Trim(b.String(), "_")
	if result == "" {
		return ""
	}
	if result[0] >= '0' && result[0] <= '9' {
		result = "s_" + result
	}
	return result
}

var (
	cTypeVoid     = &CType{Kind: TypeVoid}
	cTypeVoidPtr4 = &CType{Kind: TypePointer, Elem: cTypeVoid, Size: 4}
	cTypeVoidPtr8 = &CType{Kind: TypePointer, Elem: cTypeVoid, Size: 8}
	cTypeI8       = &CType{Kind: TypeInt, Bits: 8, Size: 1, Signed: true}
	cTypeI16      = &CType{Kind: TypeInt, Bits: 16, Size: 2, Signed: true}
	cTypeI32      = &CType{Kind: TypeInt, Bits: 32, Size: 4, Signed: true}
	cTypeI64      = &CType{Kind: TypeInt, Bits: 64, Size: 8, Signed: true}
	cTypeU8       = &CType{Kind: TypeUInt, Bits: 8, Size: 1}
	cTypeU16      = &CType{Kind: TypeUInt, Bits: 16, Size: 2}
	cTypeU32      = &CType{Kind: TypeUInt, Bits: 32, Size: 4}
	cTypeU64      = &CType{Kind: TypeUInt, Bits: 64, Size: 8}
	cTypeBool     = &CType{Kind: TypeBool, Bits: 1, Size: 1}
	cTypeChar     = &CType{Kind: TypeChar, Bits: 8, Size: 1, Signed: true}
	cTypeUChar    = &CType{Kind: TypeChar, Bits: 8, Size: 1}
	cTypeByte     = &CType{Kind: TypeChar, Bits: 8, Size: 1}
	cTypeCharPtr4 = &CType{Kind: TypePointer, Elem: cTypeChar, Size: 4}
	cTypeCharPtr8 = &CType{Kind: TypePointer, Elem: cTypeChar, Size: 8}
	cTypeBytePtr4 = &CType{Kind: TypePointer, Elem: cTypeByte, Size: 4}
	cTypeBytePtr8 = &CType{Kind: TypePointer, Elem: cTypeByte, Size: 8}
	cTypeF32      = &CType{Kind: TypeFloat, Bits: 32, Size: 4}
	cTypeF64      = &CType{Kind: TypeFloat, Bits: 64, Size: 8}
	cTypeVec128   = &CType{Kind: TypeVec128, Bits: 128, Size: 16}
)

func scalarType(size int64) *CType {
	switch size {
	case 1:
		return cTypeI8
	case 2:
		return cTypeI16
	case 4:
		return cTypeI32
	default:
		return cTypeI64
	}
}

// installNestedStruct adds one embedded aggregate definition and returns a
// named struct type for the outer field. Names are synthetic; offsets stay
// relative to the embedded aggregate.
func (m *Model) installNestedStruct(name string, nested *structrecover.Struct, byObject map[int64]*CType, p *platform) *CType {
	if nested == nil {
		return &CType{Kind: TypeStruct, Name: name, Size: 0}
	}
	if existing := m.Structs[name]; existing != nil {
		return &CType{Kind: TypeStruct, Name: name, Size: existing.Size}
	}
	def := &StructDef{Name: name, Size: nested.Size}
	m.Structs[name] = def
	for _, field := range nested.Fields {
		typ := m.recoveredFieldType(field, byObject, p)
		if field.Kind == structrecover.KindStruct && field.Nested != nil {
			typ = m.installNestedStruct(name+"_"+fmt.Sprint(field.Offset), field.Nested, byObject, p)
		}
		def.Fields = append(def.Fields, Field{
			Name:   recoveredFieldName(field, typ),
			Offset: field.Offset,
			Size:   field.End() - field.Offset,
			Type:   typ,
		})
	}
	return &CType{Kind: TypeStruct, Name: name, Size: nested.Size}
}

func (m *Model) recoveredFieldType(field structrecover.Field, byObject map[int64]*CType, p *platform) *CType {
	switch field.Kind {
	case structrecover.KindPointer:
		elem := &CType{Kind: TypeVoid}
		if field.CharPointer {
			elem = &CType{Kind: TypeChar}
		} else if typ := byObject[field.PointerTo]; typ != nil {
			elem = typ
		}
		depth := field.PointerDepth
		if depth < 1 {
			depth = 1
		}
		typ := elem
		for index := 0; index < depth; index++ {
			typ = &CType{Kind: TypePointer, Elem: typ, Size: p.pointerSize}
		}
		return typ
	case structrecover.KindArray:
		count := field.Count
		if count <= 0 {
			count = 1
		}
		elem := &CType{Kind: TypeInt, Bits: field.Size * 8, Size: field.Size, Signed: true}
		if field.Char && field.Size == 1 {
			elem = &CType{Kind: TypeChar}
		}
		return &CType{Kind: TypeArray, Elem: elem, Len: count, Size: field.Size * count}
	default:
		if field.Size == 1 {
			return &CType{Kind: TypeUInt, Bits: 8, Size: 1}
		}
		return &CType{Kind: TypeInt, Bits: field.Size * 8, Size: field.Size, Signed: field.Kind != structrecover.KindUInt}
	}
}

const maxDWARFTypeDepth = 128

type dwarfLoader struct {
	data       *dwarf.Data
	model      *Model
	p          *platform
	types      map[dwarf.Offset]*CType
	byType     map[dwarf.Type]*CType
	inProgress map[dwarf.Type]*CType
	anonNames  map[*dwarf.StructType]string
	structOrig map[string]*dwarf.StructType
	building   map[dwarf.Offset]bool
	nextAnon   int
}

func (m *Model) loadDWARF(artifact *core.Artifact, p *platform) error {
	data := artifact.DWARF
	loader := &dwarfLoader{
		data:       data,
		model:      m,
		p:          p,
		types:      make(map[dwarf.Offset]*CType),
		byType:     make(map[dwarf.Type]*CType),
		inProgress: make(map[dwarf.Type]*CType),
		anonNames:  make(map[*dwarf.StructType]string),
		structOrig: make(map[string]*dwarf.StructType),
		building:   make(map[dwarf.Offset]bool),
	}
	reader := data.Reader()
	for {
		entry, err := reader.Next()
		if err != nil {
			return err
		}
		if entry == nil {
			break
		}
		switch entry.Tag {
		case dwarf.TagStructType, dwarf.TagUnionType, dwarf.TagTypedef:
			if _, err := loader.typeAt(entry.Offset); err != nil {
				return err
			}
		case dwarf.TagSubprogram:
			loader.readSubprogram(reader, entry)
		}
	}
	return nil
}

func (l *dwarfLoader) readSubprogram(reader *dwarf.Reader, entry *dwarf.Entry) {
	name, _ := entry.Val(dwarf.AttrName).(string)
	if name == "" {
		return
	}
	lowpc, _ := entry.Val(dwarf.AttrLowpc).(uint64)
	// A declaration carries no children; a definition does. An object file
	// keeps section-relative addresses, so low_pc is zero for every function
	// there and only the presence of children separates a definition from a
	// declaration.
	function := &Function{Name: name, Address: lowpc, Extern: !entry.Children && lowpc == 0}
	if offset, ok := entry.Val(dwarf.AttrType).(dwarf.Offset); ok {
		if typ, err := l.typeAt(offset); err == nil {
			function.Return = typ
		}
	}
	if !entry.Children {
		if function.Extern {
			l.model.Externs[name] = function
		} else {
			l.model.Functions[name] = function
		}
		return
	}
	// Read the whole subtree first. The frame base is an attribute of the
	// subprogram, and a location can only be decoded after it is known.
	type childEntry struct {
		tag   dwarf.Tag
		attrs []dwarf.Field
	}
	base := parseFrameBase(entry.Val(dwarf.AttrFrameBase), l.p)
	var children []childEntry
	depth := 0
	for {
		child, err := reader.Next()
		if err != nil || child == nil {
			break
		}
		if child.Tag == 0 {
			if depth == 0 {
				break
			}
			depth--
			continue
		}
		childDepth := depth
		if child.Children {
			depth++
		}
		if child.Tag == dwarf.TagFormalParameter {
			if childDepth != 0 {
				continue
			}
		} else if child.Tag != dwarf.TagVariable {
			continue
		}
		children = append(children, childEntry{tag: child.Tag, attrs: child.Field})
	}
	paramIndex := 0
	for _, child := range children {
		local := l.readLocal(child.attrs, base, child.tag)
		if local == nil {
			continue
		}
		if child.tag == dwarf.TagFormalParameter {
			if local.Name == "" {
				local.Name = fmt.Sprintf("p%d", paramIndex)
			}
			paramIndex++
			function.Params = append(function.Params, local)
		} else {
			function.Locals = append(function.Locals, local)
		}
	}
	sort.SliceStable(function.Locals, func(i, j int) bool { return function.Locals[i].Offset < function.Locals[j].Offset })
	if function.Extern {
		l.model.Externs[name] = function
	} else {
		l.model.Functions[name] = function
	}
}

func (l *dwarfLoader) readLocal(fields []dwarf.Field, base frameBase, tag dwarf.Tag) *Local {
	var name, locationVal, typeOffset any
	for _, field := range fields {
		switch field.Attr {
		case dwarf.AttrName:
			name = field.Val
		case dwarf.AttrLocation:
			locationVal = field.Val
		case dwarf.AttrType:
			typeOffset = field.Val
		}
	}
	display, _ := name.(string)
	if display == "" && tag != dwarf.TagFormalParameter {
		return nil
	}
	offset, ok := typeOffset.(dwarf.Offset)
	if !ok {
		return nil
	}
	typ, err := l.typeAt(offset)
	if err != nil || typ == nil {
		return nil
	}
	loc, ok := parseLocation(locationVal, base, l.p)
	if !ok {
		if tag != dwarf.TagFormalParameter {
			return nil
		}
		loc = location{}
	}
	size := typ.Size
	if size == 0 && typ.Kind == TypePointer {
		size = l.p.pointerSize
	}
	return &Local{
		Name:     sanitize(display),
		Type:     typ,
		Base:     loc.base,
		Offset:   loc.offset,
		Size:     size,
		Param:    tag == dwarf.TagFormalParameter,
		Register: loc.register,
	}
}

// frameBase is the decoded DW_AT_frame_base expression. A register base is the
// value of that register; cfa marks the call frame address, which needs the
// per-function frame distance to become a register offset.
type frameBase struct {
	register string
	offset   int64
	cfa      bool
	ok       bool
}

// location is one decoded DW_AT_location. A variable either lives in a
// register or in memory at register+offset.
type location struct {
	base     string
	offset   int64
	register string
}

func parseFrameBase(value any, p *platform) frameBase {
	block, ok := value.([]byte)
	if !ok || len(block) == 0 {
		return frameBase{}
	}
	opcode := block[0]
	switch {
	case opcode == 0x9c: // DW_OP_call_frame_cfa
		return frameBase{cfa: true, ok: true}
	case opcode >= 0x50 && opcode <= 0x6f: // DW_OP_reg0..reg31
		return frameBase{register: p.dwarfRegister(uint64(opcode - 0x50)), ok: true}
	case opcode >= 0x70 && opcode <= 0x8f: // DW_OP_breg0..breg31
		offset, ok := sleb128(block[1:])
		if !ok {
			return frameBase{}
		}
		return frameBase{register: p.dwarfRegister(uint64(opcode - 0x70)), offset: offset, ok: true}
	case opcode == 0x90: // DW_OP_regx
		number, _, ok := uleb128(block[1:])
		if !ok {
			return frameBase{}
		}
		return frameBase{register: p.dwarfRegister(number), ok: true}
	case opcode == 0x92: // DW_OP_bregx
		number, rest, ok := uleb128(block[1:])
		if !ok {
			return frameBase{}
		}
		offset, ok := sleb128(rest)
		if !ok {
			return frameBase{}
		}
		return frameBase{register: p.dwarfRegister(number), offset: offset, ok: true}
	}
	return frameBase{}
}

func parseLocation(value any, base frameBase, p *platform) (location, bool) {
	block, ok := value.([]byte)
	if !ok || len(block) == 0 {
		return location{}, false
	}
	opcode := block[0]
	switch {
	case opcode == 0x91: // DW_OP_fbreg
		offset, ok := sleb128(block[1:])
		if !ok {
			return location{}, false
		}
		if base.cfa {
			// The caller resolves the call frame address against the frame
			// pointer once it has measured the function prologue.
			return location{base: "", offset: offset}, true
		}
		if !base.ok || base.register == "" {
			return location{}, false
		}
		return location{base: base.register, offset: base.offset + offset}, true
	case opcode >= 0x50 && opcode <= 0x6f: // DW_OP_reg0..reg31
		return location{register: p.dwarfRegister(uint64(opcode - 0x50))}, true
	case opcode >= 0x70 && opcode <= 0x8f: // DW_OP_breg0..breg31
		offset, ok := sleb128(block[1:])
		if !ok {
			return location{}, false
		}
		return location{base: p.dwarfRegister(uint64(opcode - 0x70)), offset: offset}, true
	case opcode == 0x90: // DW_OP_regx
		number, _, ok := uleb128(block[1:])
		if !ok {
			return location{}, false
		}
		return location{register: p.dwarfRegister(number)}, true
	case opcode == 0x92: // DW_OP_bregx
		number, rest, ok := uleb128(block[1:])
		if !ok {
			return location{}, false
		}
		offset, ok := sleb128(rest)
		if !ok {
			return location{}, false
		}
		return location{base: p.dwarfRegister(number), offset: offset}, true
	}
	return location{}, false
}

func uleb128(data []byte) (uint64, []byte, bool) {
	var result uint64
	var shift uint
	for index, b := range data {
		result |= uint64(b&0x7f) << shift
		shift += 7
		if b&0x80 == 0 {
			return result, data[index+1:], true
		}
		if index > 9 {
			break
		}
	}
	return 0, nil, false
}

func sleb128(data []byte) (int64, bool) {
	var result int64
	var shift uint
	for index, b := range data {
		result |= int64(b&0x7f) << shift
		shift += 7
		if b&0x80 == 0 {
			if shift < 64 && b&0x40 != 0 {
				result |= -1 << shift
			}
			return result, true
		}
		if index > 9 {
			break
		}
	}
	return 0, false
}

func (l *dwarfLoader) typeAt(offset dwarf.Offset) (*CType, error) {
	if typ, ok := l.types[offset]; ok {
		return typ, nil
	}
	if l.building[offset] {
		// A recursive structure reference is resolved by name below.
		if def := l.model.Structs[l.anonymousName(offset)]; def != nil {
			return &CType{Kind: TypeStruct, Name: def.Name, Size: def.Size, Union: def.Union}, nil
		}
	}
	raw, err := l.data.Type(offset)
	if err != nil {
		return nil, err
	}
	typ := l.convert(raw, offset)
	l.types[offset] = typ
	return typ, nil
}

func (l *dwarfLoader) anonymousName(offset dwarf.Offset) string {
	// Only called while a named structure is being built; the name is already
	// registered in that case. Anonymous structures get a sequence number.
	for name, def := range l.model.Structs {
		if def.Offset == uint64(offset) {
			return name
		}
	}
	return ""
}

func (l *dwarfLoader) convert(raw dwarf.Type, offset dwarf.Offset) *CType {
	return l.convertDepth(raw, offset, 0)
}

func (l *dwarfLoader) convertDepth(raw dwarf.Type, offset dwarf.Offset, depth int) *CType {
	if raw == nil {
		return &CType{Kind: TypeVoid}
	}
	if depth > maxDWARFTypeDepth {
		size := int64(raw.Size())
		if size <= 0 {
			return &CType{Kind: TypeVoid}
		}
		return &CType{Kind: TypeUInt, Bits: size * 8, Size: size}
	}
	if cached, ok := l.byType[raw]; ok {
		return cached
	}
	if stub, ok := l.inProgress[raw]; ok {
		return stub
	}
	switch value := raw.(type) {
	case *dwarf.TypedefType:
		placeholder := &CType{Kind: TypeVoid}
		l.inProgress[raw] = placeholder
		res := l.convertDepth(value.Type, 0, depth+1)
		delete(l.inProgress, raw)
		l.byType[raw] = res
		return res
	case *dwarf.QualType:
		placeholder := &CType{Kind: TypeVoid}
		l.inProgress[raw] = placeholder
		res := l.convertDepth(value.Type, 0, depth+1)
		delete(l.inProgress, raw)
		l.byType[raw] = res
		return res
	case *dwarf.PtrType:
		ptr := &CType{Kind: TypePointer, Size: int64(value.Size())}
		l.inProgress[raw] = ptr
		ptr.Elem = l.convertDepth(value.Type, 0, depth+1)
		delete(l.inProgress, raw)
		l.byType[raw] = ptr
		return ptr
	case *dwarf.ArrayType:
		count := value.Count
		if count < 0 {
			// A flexible array member reports -1. C accepts an incomplete
			// array only as [], which the declaration emits for a zero count.
			count = 0
		}
		arr := &CType{Kind: TypeArray, Len: count, Size: int64(value.Size())}
		l.inProgress[raw] = arr
		arr.Elem = l.convertDepth(value.Type, 0, depth+1)
		delete(l.inProgress, raw)
		l.byType[raw] = arr
		return arr
	case *dwarf.StructType:
		return l.structTypeDepth(value, offset, depth)
	case *dwarf.IntType:
		return signedType(int64(value.Size()))
	case *dwarf.UintType:
		return unsignedType(int64(value.Size()))
	case *dwarf.CharType:
		return cTypeChar
	case *dwarf.UcharType:
		return cTypeUChar
	case *dwarf.BoolType:
		return cTypeBool
	case *dwarf.FloatType:
		size := int64(value.Size())
		if size == 4 {
			return cTypeF32
		}
		return cTypeF64
	case *dwarf.VoidType:
		return cTypeVoid
	case *dwarf.FuncType:
		return &CType{Kind: TypeFunc, Size: l.p.pointerSize}
	case *dwarf.AddrType:
		return unsignedType(l.p.pointerSize)
	default:
		size := int64(raw.Size())
		if size <= 0 {
			return cTypeU64
		}
		return &CType{Kind: TypeUInt, Bits: size * 8, Size: size}
	}
}

func signedType(size int64) *CType {
	switch size {
	case 1:
		return cTypeI8
	case 2:
		return cTypeI16
	case 4:
		return cTypeI32
	default:
		return cTypeI64
	}
}

func unsignedType(size int64) *CType {
	switch size {
	case 1:
		return cTypeU8
	case 2:
		return cTypeU16
	case 4:
		return cTypeU32
	default:
		return cTypeU64
	}
}

func (l *dwarfLoader) structType(value *dwarf.StructType, offset dwarf.Offset) *CType {
	return l.structTypeDepth(value, offset, 0)
}

func (l *dwarfLoader) structTypeDepth(value *dwarf.StructType, offset dwarf.Offset, depth int) *CType {
	if cached, ok := l.byType[value]; ok {
		return cached
	}
	if stub, ok := l.inProgress[value]; ok {
		return stub
	}
	name := sanitize(value.StructName)
	if name == "" {
		if existing, ok := l.anonNames[value]; ok {
			name = existing
		} else {
			l.nextAnon++
			name = fmt.Sprintf("anonymous_%d", l.nextAnon)
			l.anonNames[value] = name
		}
	}
	if def, ok := l.model.Structs[name]; ok {
		orig := l.structOrig[name]
		// Reuse an existing struct definition when it represents the same type
		// or an identical layout (e.g. forward declaration / identical header
		// across CUs). Disambiguate when two CUs define different layouts under
		// the same struct tag name.
		if orig == nil || orig == value || (def.Size == int64(value.Size()) && len(def.Fields) == len(value.Field)) || len(value.Field) == 0 {
			res := &CType{Kind: TypeStruct, Name: def.Name, Size: def.Size, Union: def.Union}
			l.byType[value] = res
			return res
		}
		base := name
		for suffix := 2; ; suffix++ {
			candidate := fmt.Sprintf("%s_%d", base, suffix)
			if _, exists := l.model.Structs[candidate]; !exists {
				name = candidate
				break
			}
		}
	}
	def := &StructDef{Name: name, Size: int64(value.Size()), Union: value.Kind == "union", Offset: uint64(offset)}
	res := &CType{Kind: TypeStruct, Name: def.Name, Size: def.Size, Union: def.Union}
	l.model.Structs[name] = def
	l.structOrig[name] = value
	l.inProgress[value] = res
	l.byType[value] = res
	if offset != 0 {
		l.building[offset] = true
	}
	used := make(map[string]bool, len(value.Field))
	for _, field := range value.Field {
		fieldType := l.convertDepth(field.Type, 0, depth+1)
		fieldName := sanitize(field.Name)
		// Go blank fields share the name "_", which C rejects. Give every
		// member a unique name in the same vocabulary as recovered layouts.
		if fieldName == "" || fieldName == "_" || used[fieldName] {
			base := fmt.Sprintf("field_0x%x_%s", field.ByteOffset, fieldTypeSuffix(fieldType))
			fieldName = base
			for suffix := 2; used[fieldName]; suffix++ {
				fieldName = fmt.Sprintf("%s_%d", base, suffix)
			}
		}
		used[fieldName] = true
		size := fieldType.Size
		if size <= 0 && field.Type != nil {
			size = int64(field.Type.Size())
		}
		def.Fields = append(def.Fields, Field{
			Name:   fieldName,
			Offset: field.ByteOffset,
			Size:   size,
			Type:   fieldType,
		})
	}
	if offset != 0 {
		delete(l.building, offset)
	}
	delete(l.inProgress, value)
	sort.SliceStable(def.Fields, func(i, j int) bool { return def.Fields[i].Offset < def.Fields[j].Offset })
	return res
}

var cReserved = map[string]bool{
	"auto": true, "break": true, "case": true, "char": true, "const": true,
	"continue": true, "default": true, "do": true, "double": true, "else": true,
	"enum": true, "extern": true, "float": true, "for": true, "goto": true,
	"if": true, "inline": true, "int": true, "long": true, "register": true,
	"bool": true, "_IO_FILE": true, "_IO_marker": true,
	"restrict": true, "return": true, "short": true, "signed": true, "sizeof": true,
	"static": true, "struct": true, "switch": true, "typedef": true, "union": true,
	"unsigned": true, "void": true, "volatile": true, "while": true,
	"_Alignas": true, "_Alignof": true, "_Atomic": true, "_Bool": true,
	"_Complex": true, "_Generic": true, "_Imaginary": true, "_Noreturn": true,
	"_Static_assert": true, "_Thread_local": true,
	"__func__": true, "__FUNCTION__": true, "__PRETTY_FUNCTION__": true,
	"__VA_ARGS__": true,
	// Compiler-builtin types and keywords on MSVC/Clang/GCC (e.g. Go slice
	// "[]int32" sanitizes to "__int32", which is a builtin keyword on Windows).
	"__int8": true, "__int16": true, "__int32": true, "__int64": true,
	"__int128": true, "__int128_t": true, "__uint128_t": true,
	"_int8": true, "_int16": true, "_int32": true, "_int64": true,
	"__float128": true, "__fp16": true, "__bf16": true, "__wchar_t": true,
	"__declspec": true, "__stdcall": true, "__cdecl": true, "__fastcall": true,
	"__thiscall": true, "__vectorcall": true, "__inline": true, "__forceinline": true,
	"__restrict": true, "__signed": true, "__unsigned": true, "__volatile": true,
	"__asm": true, "__typeof": true, "__attribute": true, "__extension__": true,
	"__null": true, "__ptr32": true, "__ptr64": true, "__unaligned": true,
	"__w64": true, "__sptr": true, "__uptr": true,
	// Macros from the included headers expand in a member declaration.
	"EOF": true, "NULL": true, "BUFSIZ": true, "FILENAME_MAX": true,
	"FOPEN_MAX": true, "TMP_MAX": true, "L_tmpnam": true, "SEEK_SET": true,
	"SEEK_CUR": true, "SEEK_END": true, "EXIT_SUCCESS": true, "EXIT_FAILURE": true,
	"RAND_MAX": true, "errno": true, "true": true, "false": true,
}

func sanitize(name string) string {
	if name == "" {
		return ""
	}
	var b strings.Builder
	for index, r := range name {
		if r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (index > 0 && r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	result := b.String()
	if result == "" || (result[0] >= '0' && result[0] <= '9') {
		return "_" + result
	}
	if cReserved[result] {
		// A tag or member cannot use a C keyword, and clang rejects __func__
		// and MSVC builtin types (__int32) as tags as well.
		if strings.HasPrefix(result, "__") {
			return "s_" + result
		}
		return "_" + result
	}
	return result
}

// loadFallback builds a model without debug information. Functions and stack
// slots keep machine names; structure definitions cannot be recovered from
// access patterns alone and are left empty.
func (m *Model) loadFallback(ir *core.LowIR, p *platform) {
	if ir == nil {
		return
	}
	for _, function := range ir.Functions {
		name := function.Name
		if name == "" {
			name = fmt.Sprintf("sub_%x", function.Address)
		}
		m.Functions[name] = &Function{Name: name, Address: function.Address}
	}
	// A small table keeps the generated C compilable when a call target has no
	// DWARF declaration.
	for name, params := range p.newFallbackExterns() {
		m.Externs[name] = &Function{Name: name, Extern: true, Params: params}
	}
	m.Externs["reallocarray"].Return = p.pointerType()
	for _, name := range []string{"strdup", "strndup", "strchr", "strrchr", "strcasestr", "fgets_unlocked", "basename"} {
		m.Externs[name].Return = &CType{Kind: TypePointer, Elem: &CType{Kind: TypeChar}, Size: p.pointerSize}
	}
	for _, name := range []string{"fopen64", "rawmemchr"} {
		m.Externs[name].Return = p.pointerType()
	}
	for _, name := range []string{"strcmp", "strncmp", "strcasecmp", "memcmp", "fflush", "setvbuf", "fchown", "chdir", "access"} {
		m.Externs[name].Return = signedType(4)
	}
	if m.Externs["geteuid"] != nil {
		m.Externs["geteuid"].Return = unsignedType(4)
	}
	if m.Externs["syscall"] != nil {
		m.Externs["syscall"].Return = signedType(8)
	}
	for _, name := range []string{"strlcpy", "fread", "fwrite"} {
		m.Externs[name].Return = unsignedType(p.pointerSize)
	}
	for _, name := range []string{"pwrite64", "write"} {
		if m.Externs[name] != nil {
			m.Externs[name].Return = signedType(p.pointerSize * 8)
		}
	}
}

// fallbackExterns describes the C library calls the examples use when the input
// carries no declaration. The pointer width comes from the target, because a
// 32-bit ABI passes every argument in four bytes.
func (p *platform) fallbackExterns() map[string][]*Local {
	p.fallbackOnce.Do(func() {
		p.fallbackCache = p.newFallbackExterns()
	})
	return p.fallbackCache
}

// The model owns mutable declarations. Keep them separate from lookups
// used to fill gaps in a partial signature.
func (p *platform) newFallbackExterns() map[string][]*Local {
	charPointer := func() *CType { return &CType{Kind: TypePointer, Elem: &CType{Kind: TypeChar}, Size: p.pointerSize} }
	charPointerPointer := func() *CType {
		return &CType{Kind: TypePointer, Elem: &CType{Kind: TypePointer, Elem: &CType{Kind: TypeChar}, Size: p.pointerSize}, Size: p.pointerSize}
	}
	voidPointer := func() *CType { return p.pointerType() }
	stream := func() *CType {
		return &CType{Kind: TypePointer, Elem: &CType{Kind: TypeStruct, Name: "FILE"}, Alias: "FILE *", Size: p.pointerSize}
	}
	size := func() *CType { return unsignedType(p.pointerSize) }
	i32 := func() *CType { return signedType(4) }
	u32 := func() *CType { return unsignedType(4) }
	i64 := func() *CType { return signedType(8) }
	longType := func() *CType { return signedType(p.pointerSize) }
	return map[string][]*Local{
		// <stdlib.h> prelude prototypes
		"malloc":  {{Name: "size", Type: size()}},
		"calloc":  {{Name: "count", Type: size()}, {Name: "size", Type: size()}},
		"realloc": {{Name: "ptr", Type: voidPointer()}, {Name: "size", Type: size()}},
		"reallocarray": {
			{Name: "ptr", Type: voidPointer()}, {Name: "count", Type: size()}, {Name: "size", Type: size()},
		},
		"free":     {{Name: "ptr", Type: voidPointer()}},
		"abort":    {},
		"exit":     {{Name: "code", Type: i32()}},
		"_exit":    {{Name: "code", Type: i32()}},
		"strtol":   {{Name: "s", Type: charPointer()}, {Name: "end", Type: voidPointer()}, {Name: "base", Type: i32()}},
		"strtoul":  {{Name: "s", Type: charPointer()}, {Name: "end", Type: voidPointer()}, {Name: "base", Type: i32()}},
		"strtoll":  {{Name: "s", Type: charPointer()}, {Name: "end", Type: voidPointer()}, {Name: "base", Type: i32()}},
		"strtoull": {{Name: "s", Type: charPointer()}, {Name: "end", Type: voidPointer()}, {Name: "base", Type: i32()}},
		"strtod":   {{Name: "s", Type: charPointer()}, {Name: "end", Type: voidPointer()}},
		"strtof":   {{Name: "s", Type: charPointer()}, {Name: "end", Type: voidPointer()}},
		"atoi":     {{Name: "s", Type: charPointer()}},
		"atol":     {{Name: "s", Type: charPointer()}},
		"atoll":    {{Name: "s", Type: charPointer()}},
		"getenv":   {{Name: "name", Type: charPointer()}},
		"system":   {{Name: "cmd", Type: charPointer()}},
		"qsort":    {{Name: "base", Type: voidPointer()}, {Name: "nmemb", Type: size()}, {Name: "size", Type: size()}, {Name: "compar", Type: voidPointer()}},
		"bsearch":  {{Name: "key", Type: voidPointer()}, {Name: "base", Type: voidPointer()}, {Name: "nmemb", Type: size()}, {Name: "size", Type: size()}, {Name: "compar", Type: voidPointer()}},
		"rand":     {},
		"srand":    {{Name: "seed", Type: u32()}},
		"abs":      {{Name: "n", Type: i32()}},
		"labs":     {{Name: "n", Type: longType()}},
		"llabs":    {{Name: "n", Type: i64()}},
		// runtime
		"__stack_chk_fail":             {},
		"__local_stdio_printf_options": {},
		"__local_stdio_scanf_options":  {},
		// <stdio.h>
		"printf":         {{Name: "format", Type: charPointer()}},
		"fprintf":        {{Name: "stream", Type: voidPointer()}, {Name: "format", Type: charPointer()}},
		"sprintf":        {{Name: "dst", Type: charPointer()}, {Name: "format", Type: charPointer()}},
		"snprintf":       {{Name: "dst", Type: charPointer()}, {Name: "n", Type: size()}, {Name: "format", Type: charPointer()}},
		"_snprintf":      {{Name: "dst", Type: charPointer()}, {Name: "n", Type: size()}, {Name: "format", Type: charPointer()}},
		"vprintf":        {{Name: "format", Type: charPointer()}, {Name: "ap", Type: voidPointer()}},
		"vfprintf":       {{Name: "stream", Type: voidPointer()}, {Name: "format", Type: charPointer()}, {Name: "ap", Type: voidPointer()}},
		"vsprintf":       {{Name: "dst", Type: charPointer()}, {Name: "format", Type: charPointer()}, {Name: "ap", Type: voidPointer()}},
		"vsnprintf":      {{Name: "dst", Type: charPointer()}, {Name: "n", Type: size()}, {Name: "format", Type: charPointer()}, {Name: "ap", Type: voidPointer()}},
		"_vsnprintf":     {{Name: "dst", Type: charPointer()}, {Name: "n", Type: size()}, {Name: "format", Type: charPointer()}, {Name: "ap", Type: voidPointer()}},
		"vsnwprintf":     {{Name: "dst", Type: voidPointer()}, {Name: "n", Type: size()}, {Name: "format", Type: voidPointer()}, {Name: "ap", Type: voidPointer()}},
		"_vsnwprintf":    {{Name: "dst", Type: voidPointer()}, {Name: "n", Type: size()}, {Name: "format", Type: voidPointer()}, {Name: "ap", Type: voidPointer()}},
		"vswprintf":      {{Name: "dst", Type: voidPointer()}, {Name: "n", Type: size()}, {Name: "format", Type: voidPointer()}, {Name: "ap", Type: voidPointer()}},
		"_vswprintf":     {{Name: "dst", Type: voidPointer()}, {Name: "format", Type: voidPointer()}, {Name: "ap", Type: voidPointer()}},
		"swprintf":       {{Name: "dst", Type: voidPointer()}, {Name: "n", Type: size()}, {Name: "format", Type: voidPointer()}},
		"_swprintf":      {{Name: "dst", Type: voidPointer()}, {Name: "format", Type: voidPointer()}},
		"fwprintf":       {{Name: "stream", Type: voidPointer()}, {Name: "format", Type: voidPointer()}},
		"wprintf":        {{Name: "format", Type: voidPointer()}},
		"scanf":          {{Name: "format", Type: charPointer()}},
		"fscanf":         {{Name: "stream", Type: voidPointer()}, {Name: "format", Type: charPointer()}},
		"sscanf":         {{Name: "src", Type: charPointer()}, {Name: "format", Type: charPointer()}},
		"puts":           {{Name: "text", Type: charPointer()}},
		"fputs":          {{Name: "text", Type: charPointer()}, {Name: "stream", Type: voidPointer()}},
		"fputws":         {{Name: "text", Type: voidPointer()}, {Name: "stream", Type: voidPointer()}},
		"fgets":          {{Name: "dst", Type: charPointer()}, {Name: "n", Type: i32()}, {Name: "stream", Type: voidPointer()}},
		"fchown":         {{Name: "fd", Type: i32()}, {Name: "owner", Type: u32()}, {Name: "group", Type: u32()}},
		"pwrite64":       {{Name: "fd", Type: i32()}, {Name: "buffer", Type: voidPointer()}, {Name: "size", Type: size()}, {Name: "offset", Type: longType()}},
		"chdir":          {{Name: "path", Type: charPointer()}},
		"write":          {{Name: "fd", Type: i32()}, {Name: "buffer", Type: voidPointer()}, {Name: "size", Type: size()}},
		"geteuid":        {},
		"syscall":        {{Name: "number", Type: longType()}},
		"fgets_unlocked": {{Name: "buffer", Type: charPointer()}, {Name: "size", Type: i32()}, {Name: "stream", Type: stream()}},
		"fgetws":         {{Name: "dst", Type: voidPointer()}, {Name: "n", Type: i32()}, {Name: "stream", Type: voidPointer()}},
		"fputc":          {{Name: "ch", Type: i32()}, {Name: "stream", Type: voidPointer()}},
		"fgetc":          {{Name: "stream", Type: voidPointer()}},
		"putc":           {{Name: "ch", Type: i32()}, {Name: "stream", Type: voidPointer()}},
		"getc":           {{Name: "stream", Type: voidPointer()}},
		"putchar":        {{Name: "ch", Type: i32()}},
		"getchar":        {},
		"ungetc":         {{Name: "ch", Type: i32()}, {Name: "stream", Type: voidPointer()}},
		"fopen":          {{Name: "path", Type: charPointer()}, {Name: "mode", Type: charPointer()}},
		"fopen64":        {{Name: "path", Type: charPointer()}, {Name: "mode", Type: charPointer()}},
		"_wfopen":        {{Name: "path", Type: voidPointer()}, {Name: "mode", Type: voidPointer()}},
		"fclose":         {{Name: "stream", Type: voidPointer()}},
		"fread":          {{Name: "buf", Type: voidPointer()}, {Name: "size", Type: size()}, {Name: "count", Type: size()}, {Name: "stream", Type: stream()}},
		"fwrite":         {{Name: "buf", Type: voidPointer()}, {Name: "size", Type: size()}, {Name: "count", Type: size()}, {Name: "stream", Type: stream()}},
		"fflush":         {{Name: "stream", Type: stream()}},
		"fseek":          {{Name: "stream", Type: voidPointer()}, {Name: "off", Type: longType()}, {Name: "whence", Type: i32()}},
		"ftell":          {{Name: "stream", Type: voidPointer()}},
		"rewind":         {{Name: "stream", Type: voidPointer()}},
		"feof":           {{Name: "stream", Type: voidPointer()}},
		"ferror":         {{Name: "stream", Type: voidPointer()}},
		"clearerr":       {{Name: "stream", Type: voidPointer()}},
		"remove":         {{Name: "path", Type: charPointer()}},
		"rename":         {{Name: "oldpath", Type: charPointer()}, {Name: "newpath", Type: charPointer()}},
		"tmpfile":        {},
		"setbuf":         {{Name: "stream", Type: voidPointer()}, {Name: "buf", Type: charPointer()}},
		"setvbuf":        {{Name: "stream", Type: stream()}, {Name: "buf", Type: charPointer()}, {Name: "mode", Type: signedType(4)}, {Name: "size", Type: size()}},
		"setbuffer":      {{Name: "stream", Type: stream()}, {Name: "buf", Type: charPointer()}, {Name: "size", Type: size()}},
		"fmemopen":       {{Name: "buf", Type: voidPointer()}, {Name: "size", Type: size()}, {Name: "mode", Type: charPointer()}},
		"perror":         {{Name: "s", Type: charPointer()}},
		"fileno":         {{Name: "stream", Type: voidPointer()}},
		"_fileno":        {{Name: "stream", Type: voidPointer()}},
		"__getdelim":     {{Name: "lineptr", Type: voidPointer()}, {Name: "n", Type: voidPointer()}, {Name: "delim", Type: i32()}, {Name: "stream", Type: voidPointer()}},
		"getdelim":       {{Name: "lineptr", Type: voidPointer()}, {Name: "n", Type: voidPointer()}, {Name: "delim", Type: i32()}, {Name: "stream", Type: voidPointer()}},
		"getline":        {{Name: "lineptr", Type: voidPointer()}, {Name: "n", Type: voidPointer()}, {Name: "stream", Type: voidPointer()}},
		"dprintf":        {{Name: "fd", Type: i32()}, {Name: "format", Type: charPointer()}},
		"vdprintf":       {{Name: "fd", Type: i32()}, {Name: "format", Type: charPointer()}, {Name: "ap", Type: voidPointer()}},
		"asprintf":       {{Name: "strp", Type: voidPointer()}, {Name: "format", Type: charPointer()}},
		"vasprintf":      {{Name: "strp", Type: voidPointer()}, {Name: "format", Type: charPointer()}, {Name: "ap", Type: voidPointer()}},
		"fdopen":         {{Name: "fd", Type: i32()}, {Name: "mode", Type: charPointer()}},
		"fseeko":         {{Name: "stream", Type: voidPointer()}, {Name: "off", Type: i64()}, {Name: "whence", Type: i32()}},
		"ftello":         {{Name: "stream", Type: voidPointer()}},
		"popen":          {{Name: "command", Type: charPointer()}, {Name: "type", Type: charPointer()}},
		"pclose":         {{Name: "stream", Type: voidPointer()}},
		"_vscprintf":     {{Name: "format", Type: charPointer()}, {Name: "ap", Type: voidPointer()}},
		"_vscwprintf":    {{Name: "format", Type: voidPointer()}, {Name: "ap", Type: voidPointer()}},
		// <string.h>
		"strlen":     {{Name: "s", Type: charPointer()}},
		"strnlen":    {{Name: "s", Type: charPointer()}, {Name: "maxlen", Type: size()}},
		"strcpy":     {{Name: "dst", Type: charPointer()}, {Name: "src", Type: charPointer()}},
		"strncpy":    {{Name: "dst", Type: charPointer()}, {Name: "src", Type: charPointer()}, {Name: "count", Type: size()}},
		"strcat":     {{Name: "dst", Type: charPointer()}, {Name: "src", Type: charPointer()}},
		"strncat":    {{Name: "dst", Type: charPointer()}, {Name: "src", Type: charPointer()}, {Name: "count", Type: size()}},
		"strcmp":     {{Name: "left", Type: charPointer()}, {Name: "right", Type: charPointer()}},
		"strncmp":    {{Name: "left", Type: charPointer()}, {Name: "right", Type: charPointer()}, {Name: "count", Type: size()}},
		"stricmp":    {{Name: "left", Type: charPointer()}, {Name: "right", Type: charPointer()}},
		"_stricmp":   {{Name: "left", Type: charPointer()}, {Name: "right", Type: charPointer()}},
		"strnicmp":   {{Name: "left", Type: charPointer()}, {Name: "right", Type: charPointer()}, {Name: "count", Type: size()}},
		"_strnicmp":  {{Name: "left", Type: charPointer()}, {Name: "right", Type: charPointer()}, {Name: "count", Type: size()}},
		"strchr":     {{Name: "s", Type: charPointer()}, {Name: "ch", Type: i32()}},
		"basename":   {{Name: "path", Type: charPointer()}},
		"strrchr":    {{Name: "s", Type: charPointer()}, {Name: "ch", Type: i32()}},
		"strstr":     {{Name: "haystack", Type: charPointer()}, {Name: "needle", Type: charPointer()}},
		"strtok":     {{Name: "s", Type: charPointer()}, {Name: "delim", Type: charPointer()}},
		"strcspn":    {{Name: "s", Type: charPointer()}, {Name: "reject", Type: charPointer()}},
		"strspn":     {{Name: "s", Type: charPointer()}, {Name: "accept", Type: charPointer()}},
		"strpbrk":    {{Name: "s", Type: charPointer()}, {Name: "accept", Type: charPointer()}},
		"strerror":   {{Name: "errnum", Type: i32()}},
		"strerror_r": {{Name: "errnum", Type: i32()}, {Name: "buffer", Type: charPointer()}, {Name: "size", Type: size()}},
		"strsep":     {{Name: "stringp", Type: charPointerPointer()}, {Name: "delim", Type: charPointer()}},
		"strsignal":  {{Name: "sig", Type: i32()}},
		"strdup":     {{Name: "s", Type: charPointer()}},
		"_strdup":    {{Name: "s", Type: charPointer()}},
		"strupr":     {{Name: "s", Type: charPointer()}},
		"_strupr":    {{Name: "s", Type: charPointer()}},
		"strlwr":     {{Name: "s", Type: charPointer()}},
		"_strlwr":    {{Name: "s", Type: charPointer()}},
		"memcpy":     {{Name: "dst", Type: voidPointer()}, {Name: "src", Type: voidPointer()}, {Name: "count", Type: size()}},
		"memmove":    {{Name: "dst", Type: voidPointer()}, {Name: "src", Type: voidPointer()}, {Name: "count", Type: size()}},
		"memcmp":     {{Name: "left", Type: voidPointer()}, {Name: "right", Type: voidPointer()}, {Name: "count", Type: size()}},
		"memchr":     {{Name: "ptr", Type: voidPointer()}, {Name: "ch", Type: i32()}, {Name: "count", Type: size()}},
		"rawmemchr":  {{Name: "s", Type: voidPointer()}, {Name: "c", Type: i32()}},
		"memset":     {{Name: "dst", Type: voidPointer()}, {Name: "value", Type: signedType(4)}, {Name: "count", Type: size()}},
		"wcslen":     {{Name: "s", Type: voidPointer()}},
		"wcscmp":     {{Name: "left", Type: voidPointer()}, {Name: "right", Type: voidPointer()}},
		"wcsncmp":    {{Name: "left", Type: voidPointer()}, {Name: "right", Type: voidPointer()}, {Name: "count", Type: size()}},
		"wcscpy":     {{Name: "dst", Type: voidPointer()}, {Name: "src", Type: voidPointer()}},
		"wcsncpy":    {{Name: "dst", Type: voidPointer()}, {Name: "src", Type: voidPointer()}, {Name: "count", Type: size()}},
		"wcscat":     {{Name: "dst", Type: voidPointer()}, {Name: "src", Type: voidPointer()}},
		"wcschr":     {{Name: "s", Type: voidPointer()}, {Name: "ch", Type: u32()}},
		"wcsrchr":    {{Name: "s", Type: voidPointer()}, {Name: "ch", Type: u32()}},
		"wcsstr":     {{Name: "haystack", Type: voidPointer()}, {Name: "needle", Type: voidPointer()}},
		"wcsicmp":    {{Name: "left", Type: voidPointer()}, {Name: "right", Type: voidPointer()}},
		"_wcsicmp":   {{Name: "left", Type: voidPointer()}, {Name: "right", Type: voidPointer()}},
		"wcsnicmp":   {{Name: "left", Type: voidPointer()}, {Name: "right", Type: voidPointer()}, {Name: "count", Type: size()}},
		"_wcsnicmp":  {{Name: "left", Type: voidPointer()}, {Name: "right", Type: voidPointer()}, {Name: "count", Type: size()}},
		// UCRT / C11 Annex K bounds-checked variants
		"strcpy_s":                    {{Name: "dst", Type: charPointer()}, {Name: "dstsz", Type: size()}, {Name: "src", Type: charPointer()}},
		"strncpy_s":                   {{Name: "dst", Type: charPointer()}, {Name: "dstsz", Type: size()}, {Name: "src", Type: charPointer()}, {Name: "count", Type: size()}},
		"strcat_s":                    {{Name: "dst", Type: charPointer()}, {Name: "dstsz", Type: size()}, {Name: "src", Type: charPointer()}},
		"strncat_s":                   {{Name: "dst", Type: charPointer()}, {Name: "dstsz", Type: size()}, {Name: "src", Type: charPointer()}, {Name: "count", Type: size()}},
		"memcpy_s":                    {{Name: "dst", Type: voidPointer()}, {Name: "dstsz", Type: size()}, {Name: "src", Type: voidPointer()}, {Name: "count", Type: size()}},
		"memmove_s":                   {{Name: "dst", Type: voidPointer()}, {Name: "dstsz", Type: size()}, {Name: "src", Type: voidPointer()}, {Name: "count", Type: size()}},
		"wcscpy_s":                    {{Name: "dst", Type: voidPointer()}, {Name: "dstsz", Type: size()}, {Name: "src", Type: voidPointer()}},
		"wcsncpy_s":                   {{Name: "dst", Type: voidPointer()}, {Name: "dstsz", Type: size()}, {Name: "src", Type: voidPointer()}, {Name: "count", Type: size()}},
		"wcscat_s":                    {{Name: "dst", Type: voidPointer()}, {Name: "dstsz", Type: size()}, {Name: "src", Type: voidPointer()}},
		"wcsncat_s":                   {{Name: "dst", Type: voidPointer()}, {Name: "dstsz", Type: size()}, {Name: "src", Type: voidPointer()}, {Name: "count", Type: size()}},
		"wcsncat":                     {{Name: "dst", Type: voidPointer()}, {Name: "src", Type: voidPointer()}, {Name: "count", Type: size()}},
		"strtok_s":                    {{Name: "s", Type: charPointer()}, {Name: "delim", Type: charPointer()}, {Name: "ctx", Type: voidPointer()}},
		"wcstok":                      {{Name: "s", Type: voidPointer()}, {Name: "delim", Type: voidPointer()}, {Name: "ctx", Type: voidPointer()}},
		"wcstok_s":                    {{Name: "s", Type: voidPointer()}, {Name: "delim", Type: voidPointer()}, {Name: "ctx", Type: voidPointer()}},
		"fopen_s":                     {{Name: "stream", Type: voidPointer()}, {Name: "path", Type: charPointer()}, {Name: "mode", Type: charPointer()}},
		"sprintf_s":                   {{Name: "dst", Type: charPointer()}, {Name: "dstsz", Type: size()}, {Name: "format", Type: charPointer()}},
		"vsprintf_s":                  {{Name: "dst", Type: charPointer()}, {Name: "dstsz", Type: size()}, {Name: "format", Type: charPointer()}, {Name: "ap", Type: voidPointer()}},
		"snprintf_s":                  {{Name: "dst", Type: charPointer()}, {Name: "dstsz", Type: size()}, {Name: "count", Type: size()}, {Name: "format", Type: charPointer()}},
		"_snprintf_s":                 {{Name: "dst", Type: charPointer()}, {Name: "dstsz", Type: size()}, {Name: "count", Type: size()}, {Name: "format", Type: charPointer()}},
		"vsnprintf_s":                 {{Name: "dst", Type: charPointer()}, {Name: "dstsz", Type: size()}, {Name: "count", Type: size()}, {Name: "format", Type: charPointer()}, {Name: "ap", Type: voidPointer()}},
		"_vsnprintf_s":                {{Name: "dst", Type: charPointer()}, {Name: "dstsz", Type: size()}, {Name: "count", Type: size()}, {Name: "format", Type: charPointer()}, {Name: "ap", Type: voidPointer()}},
		"swprintf_s":                  {{Name: "dst", Type: voidPointer()}, {Name: "dstsz", Type: size()}, {Name: "format", Type: voidPointer()}},
		"vswprintf_s":                 {{Name: "dst", Type: voidPointer()}, {Name: "dstsz", Type: size()}, {Name: "format", Type: voidPointer()}, {Name: "ap", Type: voidPointer()}},
		"sscanf_s":                    {{Name: "src", Type: charPointer()}, {Name: "format", Type: charPointer()}},
		"__acrt_iob_func":             {{Name: "index", Type: u32()}},
		"__iob_func":                  {},
		"__stdio_common_vfwprintf":    {{Name: "options", Type: size()}, {Name: "stream", Type: voidPointer()}, {Name: "format", Type: voidPointer()}, {Name: "locale", Type: voidPointer()}, {Name: "ap", Type: voidPointer()}},
		"__stdio_common_vsnwprintf_s": {{Name: "options", Type: size()}, {Name: "buf", Type: voidPointer()}, {Name: "bufcnt", Type: size()}, {Name: "maxcnt", Type: size()}, {Name: "format", Type: voidPointer()}, {Name: "locale", Type: voidPointer()}, {Name: "ap", Type: voidPointer()}},
		"__stdio_common_vfprintf":     {{Name: "options", Type: size()}, {Name: "stream", Type: voidPointer()}, {Name: "format", Type: charPointer()}, {Name: "locale", Type: voidPointer()}, {Name: "ap", Type: voidPointer()}},
		"__stdio_common_vfprintf_s":   {{Name: "options", Type: size()}, {Name: "stream", Type: voidPointer()}, {Name: "format", Type: charPointer()}, {Name: "locale", Type: voidPointer()}, {Name: "ap", Type: voidPointer()}},
		"__stdio_common_vfprintf_p":   {{Name: "options", Type: size()}, {Name: "stream", Type: voidPointer()}, {Name: "format", Type: charPointer()}, {Name: "locale", Type: voidPointer()}, {Name: "ap", Type: voidPointer()}},
		"__stdio_common_vsprintf":     {{Name: "options", Type: size()}, {Name: "buf", Type: charPointer()}, {Name: "bufcnt", Type: size()}, {Name: "format", Type: charPointer()}, {Name: "locale", Type: voidPointer()}, {Name: "ap", Type: voidPointer()}},
		"__stdio_common_vsprintf_s":   {{Name: "options", Type: size()}, {Name: "buf", Type: charPointer()}, {Name: "bufcnt", Type: size()}, {Name: "format", Type: charPointer()}, {Name: "locale", Type: voidPointer()}, {Name: "ap", Type: voidPointer()}},
		"__stdio_common_vsnprintf_s":  {{Name: "options", Type: size()}, {Name: "buf", Type: charPointer()}, {Name: "bufcnt", Type: size()}, {Name: "maxcnt", Type: size()}, {Name: "format", Type: charPointer()}, {Name: "locale", Type: voidPointer()}, {Name: "ap", Type: voidPointer()}},
		"__stdio_common_vfscanf":      {{Name: "options", Type: size()}, {Name: "stream", Type: voidPointer()}, {Name: "format", Type: charPointer()}, {Name: "locale", Type: voidPointer()}, {Name: "ap", Type: voidPointer()}},
		"__stdio_common_vsscanf":      {{Name: "options", Type: size()}, {Name: "buf", Type: charPointer()}, {Name: "bufcnt", Type: size()}, {Name: "format", Type: charPointer()}, {Name: "locale", Type: voidPointer()}, {Name: "ap", Type: voidPointer()}},
		"__stdio_common_vswprintf":    {{Name: "options", Type: size()}, {Name: "buf", Type: voidPointer()}, {Name: "bufcnt", Type: size()}, {Name: "format", Type: voidPointer()}, {Name: "locale", Type: voidPointer()}, {Name: "ap", Type: voidPointer()}},
		"__stdio_common_vswprintf_s":  {{Name: "options", Type: size()}, {Name: "buf", Type: voidPointer()}, {Name: "bufcnt", Type: size()}, {Name: "format", Type: voidPointer()}, {Name: "locale", Type: voidPointer()}, {Name: "ap", Type: voidPointer()}},
		"__stdio_common_vfwscanf":     {{Name: "options", Type: size()}, {Name: "stream", Type: voidPointer()}, {Name: "format", Type: voidPointer()}, {Name: "locale", Type: voidPointer()}, {Name: "ap", Type: voidPointer()}},
		"__stdio_common_vswscanf":     {{Name: "options", Type: size()}, {Name: "buf", Type: voidPointer()}, {Name: "bufcnt", Type: size()}, {Name: "format", Type: voidPointer()}, {Name: "locale", Type: voidPointer()}, {Name: "ap", Type: voidPointer()}},
		"__printf_chk":                {{Name: "flag", Type: i32()}, {Name: "format", Type: charPointer()}},
		"__fprintf_chk":               {{Name: "stream", Type: voidPointer()}, {Name: "flag", Type: i32()}, {Name: "format", Type: charPointer()}},
		"__sprintf_chk":               {{Name: "dst", Type: charPointer()}, {Name: "flag", Type: i32()}, {Name: "dstlen", Type: size()}, {Name: "format", Type: charPointer()}},
		"__snprintf_chk":              {{Name: "dst", Type: charPointer()}, {Name: "maxlen", Type: size()}, {Name: "flag", Type: i32()}, {Name: "dstlen", Type: size()}, {Name: "format", Type: charPointer()}},
		"__vprintf_chk":               {{Name: "flag", Type: i32()}, {Name: "format", Type: charPointer()}, {Name: "ap", Type: voidPointer()}},
		"__vfprintf_chk":              {{Name: "stream", Type: voidPointer()}, {Name: "flag", Type: i32()}, {Name: "format", Type: charPointer()}, {Name: "ap", Type: voidPointer()}},
		"__vsprintf_chk":              {{Name: "dst", Type: charPointer()}, {Name: "flag", Type: i32()}, {Name: "dstlen", Type: size()}, {Name: "format", Type: charPointer()}, {Name: "ap", Type: voidPointer()}},
		"__vsnprintf_chk":             {{Name: "dst", Type: charPointer()}, {Name: "maxlen", Type: size()}, {Name: "flag", Type: i32()}, {Name: "dstlen", Type: size()}, {Name: "format", Type: charPointer()}, {Name: "ap", Type: voidPointer()}},
		"__isoc99_scanf":              {{Name: "format", Type: charPointer()}},
		"__isoc99_fscanf":             {{Name: "stream", Type: voidPointer()}, {Name: "format", Type: charPointer()}},
		"__isoc99_sscanf":             {{Name: "src", Type: charPointer()}, {Name: "format", Type: charPointer()}},
		"__isoc23_scanf":              {{Name: "format", Type: charPointer()}},
		"__isoc23_fscanf":             {{Name: "stream", Type: voidPointer()}, {Name: "format", Type: charPointer()}},
		"__isoc23_sscanf":             {{Name: "src", Type: charPointer()}, {Name: "format", Type: charPointer()}},
		"__isoc23_strtol":             {{Name: "s", Type: charPointer()}, {Name: "end", Type: voidPointer()}, {Name: "base", Type: i32()}},
		"__isoc23_strtoul":            {{Name: "s", Type: charPointer()}, {Name: "end", Type: voidPointer()}, {Name: "base", Type: i32()}},
		"__isoc23_strtoll":            {{Name: "s", Type: charPointer()}, {Name: "end", Type: voidPointer()}, {Name: "base", Type: i32()}},
		"__isoc23_strtoull":           {{Name: "s", Type: charPointer()}, {Name: "end", Type: voidPointer()}, {Name: "base", Type: i32()}},
		"bcmp":                        {{Name: "left", Type: voidPointer()}, {Name: "right", Type: voidPointer()}, {Name: "count", Type: size()}},
		"bcopy":                       {{Name: "src", Type: voidPointer()}, {Name: "dst", Type: voidPointer()}, {Name: "count", Type: size()}},
		"bzero":                       {{Name: "dst", Type: voidPointer()}, {Name: "count", Type: size()}},
		"explicit_bzero":              {{Name: "dst", Type: voidPointer()}, {Name: "count", Type: size()}},
		"ffs":                         {{Name: "i", Type: i32()}},
		"index":                       {{Name: "s", Type: charPointer()}, {Name: "ch", Type: i32()}},
		"rindex":                      {{Name: "s", Type: charPointer()}, {Name: "ch", Type: i32()}},
		"stpcpy":                      {{Name: "dst", Type: charPointer()}, {Name: "src", Type: charPointer()}},
		"stpncpy":                     {{Name: "dst", Type: charPointer()}, {Name: "src", Type: charPointer()}, {Name: "count", Type: size()}},
		"strndup":                     {{Name: "s", Type: charPointer()}, {Name: "count", Type: size()}},
		"strlcpy":                     {{Name: "dst", Type: charPointer()}, {Name: "src", Type: charPointer()}, {Name: "count", Type: size()}},
		"strlcat":                     {{Name: "dst", Type: charPointer()}, {Name: "src", Type: charPointer()}, {Name: "count", Type: size()}},
		"mempcpy":                     {{Name: "dst", Type: voidPointer()}, {Name: "src", Type: voidPointer()}, {Name: "count", Type: size()}},
		"__memcpy_chk":                {{Name: "dst", Type: voidPointer()}, {Name: "src", Type: voidPointer()}, {Name: "count", Type: size()}, {Name: "dstlen", Type: size()}},
		"__memmove_chk":               {{Name: "dst", Type: voidPointer()}, {Name: "src", Type: voidPointer()}, {Name: "count", Type: size()}, {Name: "dstlen", Type: size()}},
		"__memset_chk":                {{Name: "dst", Type: voidPointer()}, {Name: "value", Type: i32()}, {Name: "count", Type: size()}, {Name: "dstlen", Type: size()}},
		"__strcpy_chk":                {{Name: "dst", Type: charPointer()}, {Name: "src", Type: charPointer()}, {Name: "dstlen", Type: size()}},
		"__strncpy_chk":               {{Name: "dst", Type: charPointer()}, {Name: "src", Type: charPointer()}, {Name: "count", Type: size()}, {Name: "dstlen", Type: size()}},
		"__strcat_chk":                {{Name: "dst", Type: charPointer()}, {Name: "src", Type: charPointer()}, {Name: "dstlen", Type: size()}},
		"__strncat_chk":               {{Name: "dst", Type: charPointer()}, {Name: "src", Type: charPointer()}, {Name: "count", Type: size()}, {Name: "dstlen", Type: size()}},
		"unlink":                      {{Name: "path", Type: charPointer()}},
		"_unlink":                     {{Name: "path", Type: charPointer()}},
		"memccpy":                     {{Name: "dst", Type: voidPointer()}, {Name: "src", Type: voidPointer()}, {Name: "ch", Type: i32()}, {Name: "count", Type: size()}},
		"_memccpy":                    {{Name: "dst", Type: voidPointer()}, {Name: "src", Type: voidPointer()}, {Name: "ch", Type: i32()}, {Name: "count", Type: size()}},
		"strcasecmp":                  {{Name: "left", Type: charPointer()}, {Name: "right", Type: charPointer()}},
		"strcasestr":                  {{Name: "haystack", Type: charPointer()}, {Name: "needle", Type: charPointer()}},
		"strncasecmp":                 {{Name: "left", Type: charPointer()}, {Name: "right", Type: charPointer()}, {Name: "count", Type: size()}},
		"__overflow":                  {{Name: "stream", Type: stream()}, {Name: "ch", Type: i32()}},
		"__uflow":                     {{Name: "stream", Type: stream()}},
		"__underflow":                 {{Name: "stream", Type: stream()}},
		"clearerr_unlocked":           {{Name: "stream", Type: stream()}},
		"fflush_unlocked":             {{Name: "stream", Type: stream()}},
		"fputs_unlocked":              {{Name: "s", Type: charPointer()}, {Name: "stream", Type: stream()}},
		"fputc_unlocked":              {{Name: "ch", Type: i32()}, {Name: "stream", Type: stream()}},
		"fgetc_unlocked":              {{Name: "stream", Type: stream()}},
		"putc_unlocked":               {{Name: "ch", Type: i32()}, {Name: "stream", Type: stream()}},
		"getc_unlocked":               {{Name: "stream", Type: stream()}},
		"fread_unlocked":              {{Name: "ptr", Type: voidPointer()}, {Name: "size", Type: size()}, {Name: "count", Type: size()}, {Name: "stream", Type: stream()}},
		"fwrite_unlocked":             {{Name: "ptr", Type: voidPointer()}, {Name: "size", Type: size()}, {Name: "count", Type: size()}, {Name: "stream", Type: stream()}},
		"strchrnul":                   {{Name: "s", Type: charPointer()}, {Name: "ch", Type: i32()}},
		"wcscoll":                     {{Name: "s1", Type: voidPointer()}, {Name: "s2", Type: voidPointer()}},
		"wcsxfrm":                     {{Name: "dst", Type: voidPointer()}, {Name: "src", Type: voidPointer()}, {Name: "n", Type: size()}},
		"mbsinit":                     {{Name: "ps", Type: voidPointer()}},
		"mbsrtowcs":                   {{Name: "dst", Type: voidPointer()}, {Name: "src", Type: voidPointer()}, {Name: "len", Type: size()}, {Name: "ps", Type: voidPointer()}},
		"wcsrtombs":                   {{Name: "dst", Type: charPointer()}, {Name: "src", Type: voidPointer()}, {Name: "len", Type: size()}, {Name: "ps", Type: voidPointer()}},
		"_Unwind_Resume":              {{Name: "exc", Type: voidPointer()}},
		"strcoll":                     {{Name: "s1", Type: charPointer()}, {Name: "s2", Type: charPointer()}},
		"strtok_r":                    {{Name: "str", Type: charPointer()}, {Name: "delim", Type: charPointer()}, {Name: "saveptr", Type: voidPointer()}},
		"putchar_unlocked":            {{Name: "c", Type: i32()}},
		"getchar_unlocked":            {},
		"feof_unlocked":               {{Name: "stream", Type: stream()}},
		"ferror_unlocked":             {{Name: "stream", Type: stream()}},
		"isatty":                      {{Name: "fd", Type: i32()}},
		"access":                      {{Name: "path", Type: charPointer()}, {Name: "mode", Type: i32()}},
		"socket":                      {{Name: "domain", Type: i32()}, {Name: "type", Type: i32()}, {Name: "protocol", Type: i32()}},
		"lseek":                       {{Name: "fd", Type: i32()}, {Name: "offset", Type: i64()}, {Name: "whence", Type: i32()}},
	}
}

func (m *Model) finishOrder() {
	m.Order = m.Order[:0]
	visited := make(map[string]bool)
	var visit func(name string)
	var visitType func(typ *CType)
	visit = func(name string) {
		if visited[name] {
			return
		}
		def, ok := m.Structs[name]
		if !ok {
			return
		}
		visited[name] = true
		for _, field := range def.Fields {
			visitType(field.Type)
		}
		m.Order = append(m.Order, name)
	}
	// An array element must be complete before the array is declared. A pointer
	// target may stay incomplete, which is what lets recursive types compile.
	visitType = func(typ *CType) {
		if typ == nil {
			return
		}
		switch typ.Kind {
		case TypeStruct:
			visit(typ.Name)
		case TypeArray:
			visitType(typ.Elem)
		}
	}
	// Keep independent definitions stable while emitting dependencies
	// before their users.
	names := make([]string, 0, len(m.Structs))
	for name := range m.Structs {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		visit(name)
	}
}

// Size returns the byte size of a type. A zero size means the size is unknown
// to the model.
func (t *CType) SizeBytes() int64 {
	if t == nil {
		return 0
	}
	if t.Size > 0 {
		return t.Size
	}
	switch t.Kind {
	case TypeChar, TypeBool:
		return 1
	case TypePointer, TypeFunc:
		return 8
	case TypeVec128:
		return 16
	case TypeStruct:
		return t.Size
	case TypeArray:
		if t.Elem != nil {
			return t.Elem.SizeBytes() * t.Len
		}
	}
	return 0
}

// CTypeName renders a type as a C type name without a declarator.
func CTypeName(t *CType) string {
	if t == nil {
		return "uint64_t"
	}
	if t.Alias != "" {
		return t.Alias
	}
	switch t.Kind {
	case TypeVoid:
		return "void"
	case TypeInt:
		switch {
		case t.Bits <= 8:
			return "int8_t"
		case t.Bits <= 16:
			return "int16_t"
		case t.Bits <= 32:
			return "int32_t"
		default:
			return "int64_t"
		}
	case TypeUInt:
		switch {
		case t.Bits <= 8:
			return "uint8_t"
		case t.Bits <= 16:
			return "uint16_t"
		case t.Bits <= 32:
			return "uint32_t"
		default:
			return "uint64_t"
		}
	case TypeChar:
		return "char"
	case TypeBool:
		return "bool"
	case TypeFloat:
		if t.Bits == 32 {
			return "float"
		}
		return "double"
	case TypePointer:
		if t.Elem == nil || t.Elem.Kind == TypeVoid {
			return "void *"
		}
		return CTypeName(t.Elem) + " *"
	case TypeStruct:
		if t.Union {
			return "union " + t.Name
		}
		return "struct " + t.Name
	case TypeArray:
		return CTypeName(t.Elem)
	case TypeVec128:
		return "__reify_v128_t"
	default:
		return "uint64_t"
	}
}

// Declare renders one C declaration.
func Declare(t *CType, name string) string {
	if t == nil {
		return "uint64_t " + name
	}
	switch t.Kind {
	case TypeArray:
		return Declare(t.Elem, name+"["+strconv.FormatInt(t.Len, 10)+"]")
	case TypePointer:
		if t.Alias != "" {
			return t.Alias + name
		}
		if t.Elem != nil && t.Elem.Kind == TypeFunc {
			return "void *" + name
		}
		stars := ""
		for t.Elem != nil && t.Elem.Kind == TypePointer {
			stars += "*"
			t = t.Elem
		}
		elem := t.Elem
		if elem == nil || elem.Kind == TypeVoid {
			return "void " + stars + "*" + name
		}
		base := CTypeName(elem)
		if elem.Kind == TypeArray {
			base = CTypeName(elem.Elem)
		}
		return base + " " + stars + "*" + name
	case TypeStruct:
		if t.Union {
			return "union " + t.Name + " " + name
		}
		return "struct " + t.Name + " " + name
	default:
		return CTypeName(t) + " " + name
	}
}

func literalUint64(data []byte) uint64 {
	var buffer [8]byte
	copy(buffer[:], data)
	return binary.LittleEndian.Uint64(buffer[:])
}
