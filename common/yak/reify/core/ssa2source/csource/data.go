package csource

import (
	"fmt"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// maxDataBlob bounds one recovered data object. A section larger than this is
// only recovered up to the bound; the renderer never turns a whole large image
// into an initializer.
const maxDataBlob = 1 << 20

// dataWindow bounds the bytes recovered around a reference that lies past the
// bounded prefix of a large section. Anchoring at the reference keeps the
// emitted initializer proportional to what the code reads instead of the size
// of the section.
const dataWindow = 1 << 13

// dataMergeGap bounds the hole between two reference windows that still merge
// into one contiguous object. A large table can be referenced in only a few
// of its windows; keeping the windows separate would make a base-plus-index
// read run off the end of the first array.
const dataMergeGap = dataWindow

// dataWindowRange returns the window that covers address inside one section.
// The window is aligned down to a dataWindow boundary, clamped to the section
// and bounded even when the section is much larger.
func dataWindowRange(address, sectionBase, sectionSize uint64) (base, size uint64, ok bool) {
	base = address &^ (dataWindow - 1)
	if base < sectionBase {
		base = sectionBase
	}
	end := sectionBase + sectionSize
	if base >= end {
		return 0, 0, false
	}
	size = dataWindow
	if end-base < size {
		size = end - base
	}
	if address < base || address-base >= size {
		return 0, 0, false
	}
	return base, size, true
}

// dataBlob is one data section or object the recovered program reads through an
// absolute address. The original address is not valid in the recovered process,
// so the bytes are emitted as one array and every reference is printed against
// that array. Without this a call such as memcpy through a constant address
// would read unmapped memory.
type dataBlob struct {
	name    string
	base    uint64
	size    uint64
	section string
	bytes   []byte
}

// collectDataRefs registers every data address an operand names before the
// header is written, so the definitions precede their uses.
func (e *emitter) collectDataRefs(ir *core.LowIR) {
	if ir == nil || e.artifact == nil || e.artifact.Image == nil {
		return
	}
	for _, function := range ir.Functions {
		for _, block := range function.Blocks {
			for _, instruction := range block.Instructions {
				for _, operand := range instruction.Operands {
					switch operand.Kind {
					case core.OperandConstant:
						if len(operand.Literal) > 0 {
							e.ensureData(literalUint64(operand.Literal))
						}
					case core.OperandSymbol:
						if symbol, ok := e.artifact.Image.SymbolByName(operand.Name); ok &&
							symbol.Kind == symbolKindObject && symbol.Address != 0 {
							e.ensureData(symbol.Address)
						}
					}
				}
			}
		}
	}
}

const symbolKindObject = "object"

// ensureData returns the blob that covers address and the offset into it.
func (e *emitter) ensureData(address uint64) (*dataBlob, uint64, bool) {
	if address == 0 || e.artifact == nil || e.artifact.Image == nil {
		return nil, 0, false
	}
	if e.inExecutable(address) {
		return nil, 0, false
	}
	section, ok := e.artifact.Image.SectionAt(address)
	if !ok || section.VirtualAddress == 0 || isNonUserDataSection(section.Name) {
		return nil, 0, false
	}
	base := section.VirtualAddress
	size := section.MemorySize
	sized := false
	if symbol, ok := e.artifact.Image.SymbolAt(address); ok {
		if symbol.Kind == symbolKindObject && symbol.Size > 0 && symbol.Address != 0 {
			base = symbol.Address
			size = symbol.Size
			sized = true
		}
	}
	if size == 0 || address < base || address-base >= size {
		return nil, 0, false
	}
	// A read-only section is usually a pool of unrelated objects. Recovering
	// the section prefix would emit up to a megabyte for one string constant,
	// so anchor the blob at the reference instead.
	if !sized && !section.Writable && size > maxDataBlob {
		var ok bool
		base, size, ok = dataWindowRange(address, section.VirtualAddress, section.MemorySize)
		if !ok {
			return nil, 0, false
		}
	}
	if size > maxDataBlob {
		size = maxDataBlob
	}
	if address-base >= size {
		// A symbol-sized object or a writable section larger than the bound
		// still has a reference past the recovered prefix.
		var ok bool
		base, size, ok = dataWindowRange(address, section.VirtualAddress, section.MemorySize)
		if !ok {
			return nil, 0, false
		}
	}
	if existing, ok := e.dataIndex[base]; ok {
		return e.dataBlobs[existing], address - base, true
	}
	blob := &dataBlob{name: fmt.Sprintf("__reify_data_%d", len(e.dataBlobs)), base: base, size: size}
	blob.bytes = e.readData(base, size)
	e.dataIndex[base] = len(e.dataBlobs)
	e.dataBlobs = append(e.dataBlobs, blob)
	return blob, address - base, true
}

func (e *emitter) readData(base, size uint64) []byte {
	data := make([]byte, size)
	if e.artifact == nil || e.artifact.Image == nil || e.artifact.Reader == nil {
		return data
	}
	section, ok := e.artifact.Image.SectionAt(base)
	if !ok {
		return data
	}
	delta := base - section.VirtualAddress
	if delta >= section.FileSize {
		return data
	}
	available := section.FileSize - delta
	if available > size {
		available = size
	}
	raw, err := e.artifact.Reader.Bytes(section.FileOffset+delta, available)
	if err != nil {
		return data
	}
	copy(data, raw)
	return data
}

func (e *emitter) inExecutable(address uint64) bool {
	if e.artifact == nil || e.artifact.Hints == nil {
		return false
	}
	for _, region := range e.artifact.Hints.ExecSections {
		if address >= region.Address && address-region.Address < region.Size {
			return true
		}
	}
	return false
}

// dataText renders an address inside a blob.
func (e *emitter) dataText(blob *dataBlob, offset uint64) string {
	if offset == 0 {
		return "(uint64_t)(uintptr_t)" + blob.name
	}
	return fmt.Sprintf("(uint64_t)(uintptr_t)(%s + %d)", blob.name, offset)
}

func (e *emitter) dataDefinition(blob *dataBlob) string {
	var b strings.Builder
	nonzero := false
	for _, value := range blob.bytes {
		if value != 0 {
			nonzero = true
			break
		}
	}
	if !nonzero {
		fmt.Fprintf(&b, "static uint8_t %s[%d];\n", blob.name, blob.size)
		return b.String()
	}
	fmt.Fprintf(&b, "static uint8_t %s[%d] = {\n", blob.name, blob.size)
	for index, value := range blob.bytes {
		if index%16 == 0 {
			b.WriteString("    ")
		}
		fmt.Fprintf(&b, "0x%02x,", value)
		if index%16 == 15 {
			b.WriteString("\n")
		} else {
			b.WriteString(" ")
		}
	}
	if len(blob.bytes)%16 != 0 {
		b.WriteString("\n")
	}
	b.WriteString("};\n")
	return b.String()
}

// isMappingSymbol reports the ELF/ARM marker symbols that name a run of code or
// data rather than an object. Treating $d as a variable name produces a C
// identifier that no declaration can satisfy.
func isMappingSymbol(name string) bool {
	return strings.HasPrefix(name, "$") || strings.HasPrefix(name, ".L")
}

// isNonUserDataSection reports ELF/COFF/Mach-O metadata, relocation, unwind,
// or debug sections that must never be promoted into program data blobs or C
// string literals when rendering numeric constants.
func isNonUserDataSection(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	switch {
	case lower == ".interp",
		lower == ".hash",
		lower == ".dynsym",
		lower == ".dynstr",
		lower == ".dynamic",
		lower == ".comment",
		lower == ".shstrtab",
		lower == ".strtab",
		lower == ".symtab",
		lower == ".gcc_except_table",
		lower == ".riscv.attributes",
		lower == ".sframe",
		lower == "__linkedit":
		return true
	case strings.HasPrefix(lower, ".note"),
		strings.HasPrefix(lower, ".gnu."),
		strings.HasPrefix(lower, ".rela"),
		strings.HasPrefix(lower, ".rel."),
		strings.HasPrefix(lower, ".plt"),
		strings.HasPrefix(lower, ".eh_frame"),
		strings.HasPrefix(lower, ".gcc_except_table."),
		strings.HasPrefix(lower, ".arm.exidx"),
		strings.HasPrefix(lower, ".arm.extab"),
		strings.HasPrefix(lower, ".debug"):
		return true
	}
	return false
}
