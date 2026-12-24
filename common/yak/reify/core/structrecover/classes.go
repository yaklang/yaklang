package structrecover

import (
	"encoding/binary"
	"io"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

// ClassBase is one direct base class of a C++ class.
type ClassBase struct {
	// Class is the Itanium class scope, such as _ZN4node11Environment.
	Class string
	// Offset is the byte offset of the base subobject inside the derived
	// object. A virtual base records the offset the vtable uses.
	Offset int64
}

func ptrWidth(artifact *core.Artifact) uint64 {
	if artifact != nil && artifact.Target.Bits == 32 {
		return 4
	}
	return 8
}

// ClassBases returns the direct base classes of a C++ class from the RTTI
// typeinfo the compiler emits for it. The typeinfo vtable names the RTTI kind,
// so the parser never guesses between single and multiple inheritance. A binary
// built with -fno-rtti carries no typeinfo, and the result is empty: the class
// then keeps its own methods only.
func ClassBases(artifact *core.Artifact, class string) []ClassBase {
	if artifact == nil || artifact.Image == nil || artifact.Reader == nil {
		return nil
	}
	suffix, ok := classTypeSuffix(class)
	if !ok {
		return nil
	}
	pw := ptrWidth(artifact)
	image := artifact.Image
	info, ok := image.SymbolByName("_ZTI" + suffix)
	if !ok || info.Address == 0 {
		info, ok = image.SymbolByName("__ZTI" + suffix)
	}
	if !ok || info.Address == 0 {
		return nil
	}
	vtable, ok := readPointer(artifact, info.Address)
	if !ok {
		return nil
	}
	kindName := typeInfoKindName(artifact, info.Address, vtable)
	switch {
	case strings.Contains(kindName, "__vmi_class_type_info"):
		return classBasesMultiple(artifact, info.Address, class)
	case strings.Contains(kindName, "__si_class_type_info"):
		base, ok := readPointer(artifact, info.Address+2*pw)
		if !ok {
			return nil
		}
		if class, ok := classFromTypeInfo(image, base); ok {
			return []ClassBase{{Class: class}}
		}
	case kindName == "":
		// Structural fallback when the typeinfo vtable points at an unnamed
		// slot (e.g., stripped static libc++/libstdc++): check whether the
		// layout matches __vmi_class_type_info or __si_class_type_info.
		// __vmi_class_type_info layout: vptr (pw), name (pw), flags (4), base_count (4), base_info[]
		if count, ok := readUint32(artifact, info.Address+2*pw+4); ok && count >= 1 && count <= 16 {
			if firstBase, ok := readPointer(artifact, info.Address+2*pw+8); ok && isTypeInfoPointer(image, firstBase) {
				if bases := classBasesMultiple(artifact, info.Address, class); len(bases) > 0 {
					return bases
				}
			}
		}
		if base, ok := readPointer(artifact, info.Address+2*pw); ok {
			if cls, ok := classFromTypeInfo(image, base); ok {
				return []ClassBase{{Class: cls}}
			}
		}
	}
	// __class_type_info: the class has no base.
	return nil
}

// typeInfoKindName names the RTTI record kind. The kind vtable may live in
// libstdc++/libc++, where the word is a relocation target or a PE IAT slot.
func typeInfoKindName(artifact *core.Artifact, info, vtable uint64) string {
	if relocation, ok := artifact.Image.RelocationAt(info); ok && relocation.Symbol != "" {
		return relocation.Symbol
	}
	if vtable == 0 {
		return ""
	}
	pw := ptrWidth(artifact)
	if artifact.Image.IATSlots != nil {
		for _, candidate := range []uint64{vtable, vtable - 2*pw, vtable - pw} {
			if name := artifact.Image.IATSlots[candidate]; name != "" {
				return name
			}
		}
	}
	for _, candidate := range []uint64{vtable, vtable - 2*pw} {
		entry, ok := artifact.Image.SymbolAt(candidate)
		if !ok {
			continue
		}
		if entry.Mangled != "" {
			return entry.Mangled
		}
		if entry.Name != "" {
			return entry.Name
		}
	}
	return ""
}

// classBasesMultiple decodes the base array of a __vmi_class_type_info. A
// virtual base stores its vtable offset, not its object offset; the vtable
// entry named by that offset holds the byte offset from the complete object.
func classBasesMultiple(artifact *core.Artifact, info uint64, class string) []ClassBase {
	pw := ptrWidth(artifact)
	count, ok := readUint32(artifact, info+2*pw+4)
	if !ok {
		return nil
	}
	var bases []ClassBase
	for index := uint64(0); index < uint64(count) && index < 64; index++ {
		entry := info + 2*pw + 8 + index*(2*pw)
		base, ok := readPointer(artifact, entry)
		if !ok {
			continue
		}
		offsetFlags, ok := readPointer(artifact, entry+pw)
		if !ok {
			continue
		}
		baseClass, ok := classFromTypeInfo(artifact.Image, base)
		if !ok {
			continue
		}
		offset := int64(offsetFlags) >> 8
		if offsetFlags&1 != 0 {
			// __virtual_mask: offset is an index into the vtable. The vbase
			// offset lives in the vtable header, before the address point.
			if virtual, ok := virtualBaseOffset(artifact, info, class, offset); ok {
				offset = virtual
			} else {
				// No vtable entry: the offset stays a vtable index and cannot
				// place the subobject.
				continue
			}
		}
		bases = append(bases, ClassBase{Class: baseClass, Offset: offset})
	}
	return bases
}

// virtualBaseOffset reads the virtual base offset a vtable header names. The
// address point is two words into _ZTV; the entry is at a negative index.
func virtualBaseOffset(artifact *core.Artifact, info uint64, derived string, vtableOffset int64) (int64, bool) {
	suffix, ok := classTypeSuffix(derived)
	if !ok {
		return 0, false
	}
	// A class that is never instantiated on its own has no _ZTV of its own;
	// the derived class still emits a construction vtable _ZTC<derived><off>_
	// <base> that carries the same virtual base offsets.
	var vtables []uint64
	if entry, ok := artifact.Image.SymbolByName("_ZTV" + suffix); ok && entry.Address != 0 {
		vtables = append(vtables, entry.Address)
	}
	for _, symbol := range artifact.Image.Symbols {
		name := symbol.Mangled
		if name == "" {
			name = symbol.Name
		}
		if symbol.Address == 0 || !strings.HasSuffix(name, "_"+suffix) {
			continue
		}
		if !strings.HasPrefix(name, "_ZTC") && !strings.HasPrefix(name, "__ZTC") {
			continue
		}
		vtables = append(vtables, symbol.Address)
	}
	if len(vtables) == 0 {
		return 0, false
	}
	// The vtable header starts with the virtual-base offsets, followed by the
	// offset-to-top and the typeinfo pointer. The address point follows the
	// typeinfo word; find it by the typeinfo pointer instead of assuming a
	// header length, which depends on the number of virtual bases.
	resolved := int64(-1)
	for _, vtable := range vtables {
		addressPoint := int64(0)
		for index := int64(0); index < 64; index++ {
			word, ok := readPointer(artifact, vtable+uint64(index*8))
			if !ok {
				break
			}
			if word == info {
				addressPoint = int64(vtable) + (index+1)*8
				break
			}
		}
		if addressPoint == 0 {
			continue
		}
		address := addressPoint + vtableOffset
		if address <= 0 {
			continue
		}
		value, ok := readPointer(artifact, uint64(address))
		if !ok {
			continue
		}
		offset := int64(value)
		if offset < 0 || offset >= 1<<20 {
			continue
		}
		if resolved >= 0 && resolved != offset {
			// Two construction vtables disagree: the offset depends on the
			// context, so it cannot place the subobject.
			return 0, false
		}
		resolved = offset
	}
	if resolved < 0 {
		return 0, false
	}
	return resolved, true
}

// classFromTypeInfo names the class a base-class pointer refers to.
func classFromTypeInfo(image *core.Image, address uint64) (string, bool) {
	entry, ok := image.SymbolAt(address)
	if !ok {
		return "", false
	}
	for _, name := range []string{entry.Mangled, entry.Name} {
		if class, ok := classFromTypeInfoName(name); ok {
			return class, true
		}
	}
	return "", false
}

// classFromTypeInfoName converts a _ZTI symbol name to a class scope. A global
// class appends one component (5Outer); a namespaced class appends a nested
// name (N2ns3FooE), whose trailing E the scope replaces with its own form.
func classFromTypeInfoName(name string) (string, bool) {
	scope := "_Z"
	switch {
	case strings.HasPrefix(name, "__ZTI"):
		name, scope = name[len("__ZTI"):], "__Z"
	case strings.HasPrefix(name, "_ZTI"):
		name = name[len("_ZTI"):]
	default:
		return "", false
	}
	if name == "" {
		return "", false
	}
	if strings.HasPrefix(name, "N") && strings.HasSuffix(name, "E") {
		return scope + name[:len(name)-1], true
	}
	return scope + "N" + name, true
}

// classBody strips the nested-name prefix from a class scope and returns the
// length-prefixed components: "4node11Environment" for _ZN4node11Environment.
func classBody(class string) (string, bool) {
	for _, prefix := range []string{"__ZN", "_ZN"} {
		if strings.HasPrefix(class, prefix) {
			body := class[len(prefix):]
			return body, body != ""
		}
	}
	return "", false
}

// classTypeSuffix encodes a class scope the way a type symbol does. A class in
// the global namespace appends its single component ("5Outer"); a namespaced
// or nested class appends a nested name ("N4node11EnvironmentE").
func classTypeSuffix(class string) (string, bool) {
	body, ok := classBody(class)
	if !ok {
		return "", false
	}
	if nestedNameComponents(body) < 2 {
		return body, true
	}
	return "N" + body + "E", true
}

// nestedNameComponents counts the length-prefixed components of a body. A body
// that does not parse counts as one component, so a malformed name keeps the
// single-component form.
func nestedNameComponents(body string) int {
	count := 0
	for len(body) > 0 && body[0] >= '0' && body[0] <= '9' {
		length := 0
		for len(body) > 0 && body[0] >= '0' && body[0] <= '9' {
			length = length*10 + int(body[0]-'0')
			body = body[1:]
		}
		if length <= 0 || length > len(body) {
			return count
		}
		body = body[length:]
		count++
	}
	return count
}

// readPointer reads one 8-byte pointer from the image. A position-independent
// image leaves zero in the file and records the target in a relocation, so the
// relocation value wins.
func readPointer(artifact *core.Artifact, address uint64) (uint64, bool) {
	if relocation, ok := artifact.Image.RelocationAt(address); ok && relocation.Value != 0 {
		return relocation.Value, true
	}
	pw := ptrWidth(artifact)
	var buf [8]byte
	if !readImageInto(artifact, address, buf[:pw]) {
		return 0, false
	}
	if pw == 4 {
		if artifact.Target.ByteOrder == core.BigEndian {
			return uint64(binary.BigEndian.Uint32(buf[:4])), true
		}
		return uint64(binary.LittleEndian.Uint32(buf[:4])), true
	}
	if artifact.Target.ByteOrder == core.BigEndian {
		return binary.BigEndian.Uint64(buf[:8]), true
	}
	return binary.LittleEndian.Uint64(buf[:8]), true
}

func readUint32(artifact *core.Artifact, address uint64) (uint32, bool) {
	var buf [4]byte
	if !readImageInto(artifact, address, buf[:]) {
		return 0, false
	}
	if artifact.Target.ByteOrder == core.BigEndian {
		return binary.BigEndian.Uint32(buf[:]), true
	}
	return binary.LittleEndian.Uint32(buf[:]), true
}

func readImageInto(artifact *core.Artifact, address uint64, dst []byte) bool {
	section, ok := artifact.Image.SectionAt(address)
	if !ok || section.VirtualAddress == 0 {
		return false
	}
	delta := address - section.VirtualAddress
	if delta+uint64(len(dst)) > section.FileSize {
		return false
	}
	n, err := artifact.Reader.ReadAt(dst, int64(section.FileOffset+delta))
	return (err == nil || (err == io.EOF && n == len(dst))) && n == len(dst)
}

// ClassBasesFromIR returns the class hierarchy a class-scope lift recorded in
// the low-level IR. A binary built without RTTI has no typeinfo; there the
// constructor calls are the only base-class evidence.
func ClassBasesFromIR(ir *core.LowIR, class string) []ClassBase {
	if ir == nil {
		return nil
	}
	recorded := ir.ClassBases[class]
	if len(recorded) == 0 {
		return nil
	}
	bases := make([]ClassBase, 0, len(recorded))
	for _, base := range recorded {
		bases = append(bases, ClassBase{Class: base.Class, Offset: base.Offset})
	}
	return bases
}

// HasTypeInfo reports whether the image defines RTTI for a class. A class with
// typeinfo but no bases is a leaf, not an unknown hierarchy; constructor-call
// evidence must not override that.
func HasTypeInfo(artifact *core.Artifact, class string) bool {
	if artifact == nil || artifact.Image == nil {
		return false
	}
	for index := range artifact.Image.Symbols {
		entry := &artifact.Image.Symbols[index]
		for _, name := range []string{entry.Name, entry.Mangled} {
			if scope, ok := typeInfoScope(name); ok && scope == class {
				return true
			}
		}
	}
	return false
}

// TypeInfoScopes returns every class the image defines RTTI typeinfo for. It
// scans the symbol table once, so a caller can answer HasTypeInfo for many
// classes without a linear scan each time.
func TypeInfoScopes(artifact *core.Artifact) map[string]bool {
	scopes := make(map[string]bool)
	if artifact == nil || artifact.Image == nil {
		return scopes
	}
	for index := range artifact.Image.Symbols {
		entry := &artifact.Image.Symbols[index]
		for _, name := range []string{entry.Name, entry.Mangled} {
			if scope, ok := typeInfoScope(name); ok {
				scopes[scope] = true
			}
		}
	}
	return scopes
}

// typeInfoScope converts a _ZTI/<suffix> typeinfo symbol to the class scope
// the method names use: _ZTI5Outer becomes _ZN5Outer and
// _ZTIN2ns3FooE becomes _ZN2ns3Foo.
func typeInfoScope(name string) (string, bool) {
	return classFromTypeInfoName(name)
}

// VTableInfo is the vtable evidence of one class.
type VTableInfo struct {
	// HasVTable is true when the image defines _ZTV for the class.
	HasVTable bool
	// Polymorphic is true when any vtable symbol names the class: _ZTV, _ZTC,
	// _ZTT or a _ZThn thunk. A class used only as a base has no _ZTV of its
	// own but is still polymorphic.
	Polymorphic bool
	// BaseOffsets are the subobject offsets the class's secondary vtables,
	// construction vtables and non-virtual thunks carry.
	BaseOffsets map[int64]bool
}

// VTableIndex pre-indexes vtable, construction-vtable, VTT and thunk symbols
// once in O(|S|) so per-class lookups never linearly re-scan the symbol table.
type VTableIndex struct {
	artifact       *core.Artifact
	ztcByDerived   map[string][]string
	ztcByBase      map[string]bool
	ztcUnparsed    []string
	ztt            map[string]bool
	thunksByBody   map[string][]int64
	thunksUnparsed []string
}

// splitLeadingClassType splits a length-prefixed Itanium class type encoding
// from the remainder of a symbol name.
func splitLeadingClassType(s string) (string, string, bool) {
	if s == "" {
		return "", "", false
	}
	if s[0] == 'N' {
		i := 1
		components := 0
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			length := 0
			for i < len(s) && s[i] >= '0' && s[i] <= '9' {
				length = length*10 + int(s[i]-'0')
				i++
			}
			if length <= 0 || length > len(s)-i {
				return "", "", false
			}
			i += length
			components++
		}
		if components > 0 && i < len(s) && s[i] == 'E' {
			return s[:i+1], s[i+1:], true
		}
		return "", "", false
	}
	if s[0] >= '0' && s[0] <= '9' {
		i := 0
		length := 0
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			length = length*10 + int(s[i]-'0')
			i++
		}
		if length <= 0 || length > len(s)-i {
			return "", "", false
		}
		return s[:i+length], s[i+length:], true
	}
	return "", "", false
}

// NewVTableIndex builds a single-pass symbol index for VTableInfo lookups.
func NewVTableIndex(artifact *core.Artifact) *VTableIndex {
	idx := &VTableIndex{
		artifact:     artifact,
		ztcByDerived: make(map[string][]string),
		ztcByBase:    make(map[string]bool),
		ztt:          make(map[string]bool),
		thunksByBody: make(map[string][]int64),
	}
	if artifact == nil || artifact.Image == nil {
		return idx
	}
	for i := range artifact.Image.Symbols {
		entry := &artifact.Image.Symbols[i]
		name := entry.Mangled
		if name == "" {
			name = entry.Name
		}
		if name == "" {
			continue
		}
		switch {
		case strings.HasPrefix(name, "_ZTC"), strings.HasPrefix(name, "__ZTC"):
			prefix := "_ZTC"
			if strings.HasPrefix(name, "__ZTC") {
				prefix = "__ZTC"
			}
			body := name[len(prefix):]
			if derived, rest, ok := splitLeadingClassType(body); ok {
				idx.ztcByDerived[derived] = append(idx.ztcByDerived[derived], rest)
				if underscore := strings.LastIndexByte(body, '_'); underscore >= 0 && underscore+1 < len(body) {
					idx.ztcByBase[body[underscore+1:]] = true
				}
			} else {
				idx.ztcUnparsed = append(idx.ztcUnparsed, name)
			}
		case strings.HasPrefix(name, "_ZTT"):
			idx.ztt[name[4:]] = true
		case strings.HasPrefix(name, "__ZTT"):
			idx.ztt[name[5:]] = true
		case strings.HasPrefix(name, "_ZThn"), strings.HasPrefix(name, "__ZThn"):
			prefix := "_ZThn"
			if strings.HasPrefix(name, "__ZThn") {
				prefix = "__ZThn"
			}
			rest := name[len(prefix):]
			underscore := strings.IndexByte(rest, '_')
			if underscore <= 0 {
				idx.thunksUnparsed = append(idx.thunksUnparsed, name)
				continue
			}
			offset, err := strconv.ParseInt(rest[:underscore], 10, 64)
			encoded := rest[underscore+1:]
			if err != nil || offset <= 0 || len(encoded) < 2 || encoded[0] != 'N' {
				idx.thunksUnparsed = append(idx.thunksUnparsed, name)
				continue
			}
			i := 1
			parsed := false
			for i < len(encoded) && encoded[i] >= '0' && encoded[i] <= '9' {
				length := 0
				for i < len(encoded) && encoded[i] >= '0' && encoded[i] <= '9' {
					length = length*10 + int(encoded[i]-'0')
					i++
				}
				if length <= 0 || length > len(encoded)-i {
					break
				}
				i += length
				idx.thunksByBody[encoded[1:i]] = append(idx.thunksByBody[encoded[1:i]], offset)
				parsed = true
			}
			if !parsed {
				idx.thunksUnparsed = append(idx.thunksUnparsed, name)
			}
		}
	}
	return idx
}

// InfoOf returns the vtable evidence for class using the prebuilt symbol index.
func (idx *VTableIndex) InfoOf(class string) VTableInfo {
	info := VTableInfo{}
	if idx == nil || idx.artifact == nil || idx.artifact.Image == nil {
		return info
	}
	artifact := idx.artifact
	suffix, ok := classTypeSuffix(class)
	if !ok {
		return info
	}
	body, _ := classBody(class)
	var vtable symbol.Symbol
	for _, prefix := range []string{"_ZTV", "__ZTV"} {
		if entry, ok := artifact.Image.SymbolByName(prefix + suffix); ok && entry.Address != 0 {
			vtable = entry
			break
		}
	}
	if vtable.Address != 0 {
		info.HasVTable = true
		info.Polymorphic = true
	}
	info.BaseOffsets = vtableBaseOffsets(artifact, vtable)
	if idx.ztt[suffix] {
		info.Polymorphic = true
	}
	for _, rest := range idx.ztcByDerived[suffix] {
		info.Polymorphic = true
		if offset, ok := constructionVTableOffset(rest); ok {
			info.BaseOffsets[offset] = true
		}
	}
	if idx.ztcByBase[suffix] {
		info.Polymorphic = true
	}
	for _, name := range idx.ztcUnparsed {
		for _, prefix := range []string{"_ZTC", "__ZTC"} {
			if strings.HasPrefix(name, prefix+suffix) {
				info.Polymorphic = true
				if offset, ok := constructionVTableOffset(name[len(prefix)+len(suffix):]); ok {
					info.BaseOffsets[offset] = true
				}
				break
			}
			if strings.HasSuffix(name, "_"+suffix) {
				info.Polymorphic = true
				break
			}
		}
	}
	for _, offset := range idx.thunksByBody[body] {
		info.Polymorphic = true
		info.BaseOffsets[offset] = true
	}
	for _, name := range idx.thunksUnparsed {
		if offset, ok := thunkOffset(name, body); ok {
			info.Polymorphic = true
			info.BaseOffsets[offset] = true
		}
	}
	return info
}

// VTableInfoOf decodes the vtable evidence of a class. A secondary vtable
// header starts with the negated offset-to-top word and then the typeinfo
// pointer, or zero when the image has no RTTI. A construction vtable name
// _ZTC<derived><offset>_<base> names the virtual base offset directly. The
// evidence is available with -fno-rtti, where the typeinfo list is empty.
func VTableInfoOf(artifact *core.Artifact, class string) VTableInfo {
	return NewVTableIndex(artifact).InfoOf(class)
}

// vtableBaseOffsets scans a vtable for secondary tables and returns the
// subobject offsets their offset-to-top words name.
func vtableBaseOffsets(artifact *core.Artifact, vtable symbol.Symbol) map[int64]bool {
	offsets := make(map[int64]bool)
	if vtable.Address == 0 {
		return offsets
	}
	pw := ptrWidth(artifact)
	// The symbol size bounds the table when the format records it. A stripped
	// size falls back to a fixed window; a word outside the table fails the
	// typeinfo test below.
	size := uint64(1 << 12)
	if vtable.Size > 0 && vtable.Size <= 1<<16 {
		size = vtable.Size
	}
	for index := uint64(0); index+2*pw <= size; index += pw {
		word, ok := readPointer(artifact, vtable.Address+index)
		if !ok {
			continue
		}
		var offset int64
		if pw == 4 {
			offset = -int64(int32(word))
		} else {
			offset = -int64(word)
		}
		if offset <= 0 || offset >= 1<<20 || offset%int64(pw) != 0 {
			continue
		}
		next, ok := readPointer(artifact, vtable.Address+index+pw)
		if !ok {
			continue
		}
		if next == 0 || isTypeInfoPointer(artifact.Image, next) {
			offsets[offset] = true
		}
	}
	return offsets
}

// constructionVTableOffset parses the offset of a _ZTC<derived><offset>_
// symbol after the derived suffix was stripped.
func constructionVTableOffset(rest string) (int64, bool) {
	underscore := strings.IndexByte(rest, '_')
	if underscore <= 0 {
		return 0, false
	}
	offset, err := strconv.ParseInt(rest[:underscore], 10, 64)
	if err != nil || offset <= 0 {
		return 0, false
	}
	return offset, true
}

// isTypeInfoPointer reports whether an address points at a _ZTI symbol.
func isTypeInfoPointer(image *core.Image, address uint64) bool {
	entry, ok := image.SymbolAt(address)
	if !ok {
		return false
	}
	for _, name := range []string{entry.Mangled, entry.Name} {
		if strings.HasPrefix(name, "_ZTI") || strings.HasPrefix(name, "__ZTI") {
			return true
		}
	}
	return false
}

// thunkOffset parses a _ZThn<offset>_ non-virtual thunk of the queried class.
// body is the length-prefixed class body the thunk's nested name starts with.
func thunkOffset(name, body string) (int64, bool) {
	for _, prefix := range []string{"_ZThn", "__ZThn"} {
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		rest := name[len(prefix):]
		underscore := strings.IndexByte(rest, '_')
		if underscore <= 0 {
			return 0, false
		}
		offset, err := strconv.ParseInt(rest[:underscore], 10, 64)
		if err != nil || offset <= 0 {
			return 0, false
		}
		if !strings.HasPrefix(rest[underscore+1:], "N"+body) {
			return 0, false
		}
		return offset, true
	}
	return 0, false
}
