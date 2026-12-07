package structrecover

import (
	"encoding/binary"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// ClassBase is one direct base class of a C++ class.
type ClassBase struct {
	// Class is the Itanium class scope, such as _ZN4node11Environment.
	Class string
	// Offset is the byte offset of the base subobject inside the derived
	// object. A virtual base records the offset the vtable uses.
	Offset int64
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
	suffix, ok := classMangledSuffix(class)
	if !ok {
		return nil
	}
	image := artifact.Image
	info, ok := image.SymbolByName("_ZTI" + suffix)
	if !ok || info.Address == 0 {
		return nil
	}
	vtable, ok := readPointer(artifact, info.Address)
	if !ok {
		return nil
	}
	kind, ok := image.SymbolAt(vtable)
	if !ok {
		return nil
	}
	kindName := kind.Mangled
	if kindName == "" {
		kindName = kind.Name
	}
	switch {
	case strings.Contains(kindName, "__vmi_class_type_info"):
		return classBasesMultiple(artifact, info.Address, class)
	case strings.Contains(kindName, "__si_class_type_info"):
		base, ok := readPointer(artifact, info.Address+16)
		if !ok {
			return nil
		}
		if class, ok := classFromTypeInfo(image, base); ok {
			return []ClassBase{{Class: class}}
		}
	}
	// __class_type_info: the class has no base.
	return nil
}

// classBasesMultiple decodes the base array of a __vmi_class_type_info. A
// virtual base stores its vtable offset, not its object offset; the vtable
// entry named by that offset holds the byte offset from the complete object.
func classBasesMultiple(artifact *core.Artifact, info uint64, class string) []ClassBase {
	count, ok := readUint32(artifact, info+20)
	if !ok {
		return nil
	}
	var bases []ClassBase
	for index := uint64(0); index < uint64(count) && index < 64; index++ {
		entry := info + 24 + index*16
		base, ok := readPointer(artifact, entry)
		if !ok {
			continue
		}
		offsetFlags, ok := readPointer(artifact, entry+8)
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
	suffix, ok := classMangledSuffix(derived)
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

// classFromTypeInfoName converts a _ZTI symbol name to a class scope.
func classFromTypeInfoName(name string) (string, bool) {
	prefix := "_ZN"
	switch {
	case strings.HasPrefix(name, "__ZTI"):
		name, prefix = name[len("__ZTI"):], "__ZN"
	case strings.HasPrefix(name, "_ZTI"):
		name = name[len("_ZTI"):]
	default:
		return "", false
	}
	if name == "" {
		return "", false
	}
	return prefix + name, true
}

// classMangledSuffix strips the nested-name prefix from a class scope. The
// typeinfo symbol appends the same length-prefixed components after _ZTI.
func classMangledSuffix(class string) (string, bool) {
	for _, prefix := range []string{"_ZNK", "__ZNK", "_ZN", "__ZN"} {
		if !strings.HasPrefix(class, prefix) {
			continue
		}
		suffix := class[len(prefix):]
		if suffix == "" {
			return "", false
		}
		return suffix, true
	}
	return "", false
}

// readPointer reads one 8-byte pointer from the image. A position-independent
// image leaves zero in the file and records the target in a relocation, so the
// relocation value wins.
func readPointer(artifact *core.Artifact, address uint64) (uint64, bool) {
	if relocation, ok := artifact.Image.RelocationAt(address); ok && relocation.Value != 0 {
		return relocation.Value, true
	}
	data, ok := readImageBytes(artifact, address, 8)
	if !ok {
		return 0, false
	}
	if artifact.Target.ByteOrder == core.BigEndian {
		return binary.BigEndian.Uint64(data), true
	}
	return binary.LittleEndian.Uint64(data), true
}

func readUint32(artifact *core.Artifact, address uint64) (uint32, bool) {
	data, ok := readImageBytes(artifact, address, 4)
	if !ok {
		return 0, false
	}
	if artifact.Target.ByteOrder == core.BigEndian {
		return binary.BigEndian.Uint32(data), true
	}
	return binary.LittleEndian.Uint32(data), true
}

func readImageBytes(artifact *core.Artifact, address, size uint64) ([]byte, bool) {
	section, ok := artifact.Image.SectionAt(address)
	if !ok || section.VirtualAddress == 0 {
		return nil, false
	}
	delta := address - section.VirtualAddress
	if delta+size > section.FileSize {
		return nil, false
	}
	data := make([]byte, size)
	n, err := artifact.Reader.ReadAt(data, int64(section.FileOffset+delta))
	if err != nil || n != int(size) {
		return nil, false
	}
	return data, true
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
	suffix, ok := classMangledSuffix(class)
	if !ok {
		return false
	}
	want := map[string]bool{"_ZTI" + suffix: true, "__ZTI" + suffix: true}
	for _, entry := range artifact.Image.Symbols {
		if want[entry.Name] || want[entry.Mangled] {
			return true
		}
	}
	return false
}
