package golang

import (
	"encoding/binary"
	"fmt"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// A stripped Go image has no runtime.text symbol. Go 1.18+ function entries
// are offsets from that address, which is not necessarily the start of .text
// in an externally linked executable. runtime.moduledata stores the base even
// when the pclntab header omits it.
//
// The field offsets below cover the layout every Go release since 1.18 uses for
// the fields this file reads. Validation checks every table pointer against the
// function table header, so a false candidate is rejected rather than trusted.
// 64-bit runtime.moduledata field offsets (kept for tests and 64-bit defaults).
const (
	moduleDataHeaderOffset    = 0
	moduleDataFuncNameOffset  = 8
	moduleDataCUTabOffset     = 32
	moduleDataFileTabOffset   = 56
	moduleDataPCTabOffset     = 80
	moduleDataPCLNTableOffset = 104
	moduleDataFTabOffset      = 128
	moduleDataFTabLenOffset   = 136
	moduleDataMinPCOffset     = 160
	moduleDataMaxPCOffset     = 168
	moduleDataTextOffset      = 176
	moduleDataETextOffset     = 184
	moduleDataMinimumSize     = moduleDataETextOffset + 8
)

// moduleDataWordLayout returns byte offsets for runtime.moduledata fields
// parameterized by pointer width (4 bytes on 32-bit targets, 8 bytes on 64-bit).
type moduleDataLayout struct {
	ptrSize   int
	header    int
	funcName  int
	cuTab     int
	fileTab   int
	pcTab     int
	pclnTable int
	fTab      int
	fTabLen   int
	minPC     int
	maxPC     int
	text      int
	etext     int
	minSize   int
}

func layoutForPtrSize(ptrSize int) moduleDataLayout {
	if ptrSize != 4 {
		ptrSize = 8
	}
	return moduleDataLayout{
		ptrSize:   ptrSize,
		header:    0 * ptrSize,
		funcName:  1 * ptrSize,
		cuTab:     4 * ptrSize,
		fileTab:   7 * ptrSize,
		pcTab:     10 * ptrSize,
		pclnTable: 13 * ptrSize,
		fTab:      16 * ptrSize,
		fTabLen:   17 * ptrSize,
		minPC:     20 * ptrSize,
		maxPC:     21 * ptrSize,
		text:      22 * ptrSize,
		etext:     23 * ptrSize,
		minSize:   24 * ptrSize,
	}
}

// moduleData is the part of runtime.moduledata this layer needs. Types and
// itabs live after fields whose position changed between releases, so they are
// not read here.
type moduleData struct {
	Address   uint64
	Text      uint64
	EText     uint64
	MinPC     uint64
	MaxPC     uint64
	FuncCount uint64
	Source    string
}

// pclnTables records where each function-table sub-table lives. runtime.moduledata
// repeats these addresses, which is what validation compares.
type pclnTables struct {
	headerAddr uint64
	textStart  uint64 // relocated runtime.text in older headers, zero in newer ones
	funcNames  uint64
	cuTab      uint64
	fileTab    uint64
	pcTab      uint64
	pclnTable  uint64
	funcCount  uint64
}

func (t pclnTables) valid() bool {
	return t.headerAddr != 0 && t.funcCount > 0
}

// readPclnTables reads the header words of the Go 1.18+ function table. word
// returns the value at one pointer-sized header slot.
func readPclnTables(headerAddr uint64, funcCount uint64, word func(int) uint64) pclnTables {
	return pclnTables{
		headerAddr: headerAddr,
		textStart:  word(2),
		funcNames:  word(3),
		cuTab:      word(4),
		fileTab:    word(5),
		pcTab:      word(6),
		pclnTable:  word(7),
		funcCount:  funcCount,
	}
}

// recoverModuleData searches for runtime.moduledata and returns its text range.
// A named section is the cheapest source; a stripped image from another format
// falls back to scanning the data sections for the header pointer.
func recoverModuleData(a *core.Artifact, tables pclnTables, order binary.ByteOrder) (moduleData, bool) {
	if !tables.valid() {
		return moduleData{}, false
	}
	ptrSize := 8
	if a != nil && a.Target.Bits == 32 {
		ptrSize = 4
	}
	layout := layoutForPtrSize(ptrSize)
	if entry, ok := a.Image.SymbolByName("runtime.firstmoduledata"); ok && entry.Address != 0 {
		if data, err := readImageRange(a, entry.Address, uint64(layout.minSize)); err == nil {
			if found, ok := parseModuleData(data, tables, order, layout, entry.Address, "symbol runtime.firstmoduledata"); ok {
				return found, true
			}
		}
	}
	// .go.module holds the linker-built module data in ELF images. Try it first,
	// then scan the remaining data sections, because an older linker or another
	// format may put the structure in .noptrdata or .data.rel.ro.
	for _, section := range a.Image.Sections {
		if section.Name != ".go.module" || section.FileSize < uint64(layout.minSize) {
			continue
		}
		if found, ok := scanModuleDataSection(a, section, tables, order, layout); ok {
			return found, true
		}
	}
	for _, section := range a.Image.Sections {
		if section.Name == ".go.module" || section.FileSize < uint64(layout.minSize) || section.FileSize > moduleDataLimit(section, a.Format) {
			continue
		}
		if !moduleDataSourceSection(section) {
			continue
		}
		if found, ok := scanModuleDataSection(a, section, tables, order, layout); ok {
			return found, true
		}
	}
	return moduleData{}, false
}

// moduleDataLimit allows a PE .rdata merge to be scanned for module data. The
// structure itself is small, but the section also holds the function table and
// large read-only data, so the generic metadata ceiling is too small.
func moduleDataLimit(section core.Section, format core.Format) uint64 {
	if format == core.FormatPE && section.Name == ".rdata" {
		return maxNamedPclntabSize
	}
	return maxMetadataSize
}

// moduleDataSourceSection reports whether a section can hold module data. The
// structure is static data, so code and compiler tables are excluded.
func moduleDataSourceSection(section core.Section) bool {
	switch section.Name {
	case ".noptrdata", ".data", ".data.rel.ro", ".rdata", ".go.module":
		return true
	}
	// Mach-O section names are "<segment>,<section>". __DATA and __DATA_CONST
	// hold the writable and read-only data that module metadata can land in.
	if index := strings.LastIndexByte(section.Name, ','); index >= 0 {
		switch section.Name[index+1:] {
		case "__data", "__const", "__bss", "__common":
			return true
		}
	}
	return false
}

func scanModuleDataSection(a *core.Artifact, section core.Section, tables pclnTables, order binary.ByteOrder, layout moduleDataLayout) (moduleData, bool) {
	const scanChunkSize = 4 << 20
	chunkSize := uint64(scanChunkSize)
	if section.FileSize < chunkSize {
		chunkSize = section.FileSize
	}
	if chunkSize < uint64(layout.minSize) {
		return moduleData{}, false
	}
	buf := make([]byte, int(chunkSize))
	overlap := uint64(layout.minSize - layout.ptrSize)
	alignMask := uint64(layout.ptrSize - 1)
	for pos := uint64(0); pos < section.FileSize; {
		avail := section.FileSize - pos
		if avail < uint64(layout.minSize) {
			break
		}
		readLen := avail
		if readLen > chunkSize {
			readLen = chunkSize
		}
		n, err := a.Reader.ReadAt(buf[:int(readLen)], int64(section.FileOffset+pos))
		if n < layout.minSize || (err != nil && n == 0) {
			break
		}
		data := buf[:n]
		for offset := 0; offset+layout.minSize <= len(data); offset += layout.ptrSize {
			address := section.VirtualAddress + pos + uint64(offset)
			var first uint64
			if layout.ptrSize == 4 {
				first = uint64(order.Uint32(data[offset:]))
			} else {
				first = order.Uint64(data[offset:])
			}
			if first != tables.headerAddr {
				continue
			}
			if found, ok := parseModuleData(data[offset:], tables, order, layout, address, "scan "+section.Name); ok {
				return found, true
			}
		}
		if pos+uint64(n) >= section.FileSize || uint64(n) <= overlap {
			break
		}
		advance := uint64(n) - overlap
		advance &^= alignMask
		if advance == 0 {
			advance = uint64(layout.ptrSize)
		}
		pos += advance
	}
	return moduleData{}, false
}

// parseModuleData validates one candidate structure. Every table pointer and
// the function count must match the header, which is what separates module data
// from a word that happens to equal the header address.
func parseModuleData(data []byte, tables pclnTables, order binary.ByteOrder, layout moduleDataLayout, address uint64, source string) (moduleData, bool) {
	if len(data) < layout.minSize {
		return moduleData{}, false
	}
	word := func(offset int) uint64 {
		if layout.ptrSize == 4 {
			return uint64(order.Uint32(data[offset:]))
		}
		return order.Uint64(data[offset:])
	}
	if word(layout.header) != tables.headerAddr {
		return moduleData{}, false
	}
	if word(layout.funcName) != tables.headerAddr+tables.funcNames ||
		word(layout.cuTab) != tables.headerAddr+tables.cuTab ||
		word(layout.fileTab) != tables.headerAddr+tables.fileTab ||
		word(layout.pcTab) != tables.headerAddr+tables.pcTab ||
		word(layout.pclnTable) != tables.headerAddr+tables.pclnTable {
		return moduleData{}, false
	}
	if word(layout.fTab) != tables.headerAddr+tables.pclnTable {
		return moduleData{}, false
	}
	if word(layout.fTabLen) != tables.funcCount+1 {
		return moduleData{}, false
	}
	text := word(layout.text)
	etext := word(layout.etext)
	minPC := word(layout.minPC)
	maxPC := word(layout.maxPC)
	// Both ranges are half-open. The last Go function can end at etext.
	if text == 0 || minPC < text || maxPC <= minPC || maxPC > etext {
		return moduleData{}, false
	}
	return moduleData{
		Address:   address,
		Text:      text,
		EText:     etext,
		MinPC:     minPC,
		MaxPC:     maxPC,
		FuncCount: tables.funcCount,
		Source:    source,
	}, true
}

func readImageRange(a *core.Artifact, address, size uint64) ([]byte, error) {
	region, err := a.RegionAt(address, size)
	if err != nil {
		return nil, err
	}
	reader, err := a.RegionReader(region)
	if err != nil {
		return nil, err
	}
	return reader.Bytes(0, size)
}

// textStart resolves the address the function table offsets are relative to.
// A symbol or validated moduledata takes precedence over the header, which
// might need relocation. Section starts are the last resort.
func textStart(a *core.Artifact, tables pclnTables, order binary.ByteOrder) (uint64, error) {
	if entry, ok := a.Image.SymbolByName("runtime.text"); ok && entry.Address != 0 {
		return entry.Address, nil
	}
	if found, ok := recoverModuleData(a, tables, order); ok {
		return found.Text, nil
	}
	if tables.textStart != 0 && executableRange(a, tables.textStart, 1) {
		return tables.textStart, nil
	}
	for _, section := range a.Image.Sections {
		if section.VirtualAddress == 0 {
			continue
		}
		if section.Name == ".text" || section.Name == "__TEXT,__text" {
			return section.VirtualAddress, nil
		}
	}
	if a.Hints != nil && len(a.Hints.ExecSections) > 0 {
		return a.Hints.ExecSections[0].Address, nil
	}
	return 0, fmt.Errorf("Go text base is not recoverable: no runtime.text symbol, no module data and no executable section")
}
