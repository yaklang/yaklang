// Package coff loads Windows COFF object files. A COFF object carries one code
// and one data section per translation unit, with the symbol table naming the
// functions the linker will place.
package coff

import (
	"context"
	"encoding/binary"
	"fmt"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	sym "github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

// Header sizes.
const (
	fileHeaderSize    = 20
	sectionHeaderSize = 40
	symbolSize        = 18
)

// Machine identifiers from the COFF specification.
const (
	machineI386    = 0x014c
	machineAMD64   = 0x8664
	machineARM     = 0x01c0
	machineARMNT   = 0x01c4
	machineARM64   = 0xaa64
	machineRISCV32 = 0x5032
	machineRISCV64 = 0x5064
)

// section characteristics.
const (
	sectionCode        = 0x00000020
	sectionExecute     = 0x20000000
	sectionWrite       = 0x80000000
	symbolTypeMask     = 0x00000030
	symbolTypeFunction = 0x00000020
	storageClassStatic = 3
)

// Loader loads COFF object files.
type Loader struct{}

var _ core.Loader = Loader{}

func (Loader) Kind() core.Format   { return core.FormatCOFF }
func (Loader) Name() string        { return "COFF" }
func (Loader) Description() string { return "Windows COFF object files" }

// Match accepts a COFF object header. A COFF object has no magic: the machine
// identifier and the section count decide, and the PE loader claims an MZ
// image before this loader sees it.
func (Loader) Match(prefix []byte) bool {
	if len(prefix) < fileHeaderSize {
		return false
	}
	machine := binary.LittleEndian.Uint16(prefix)
	if !knownMachine(machine) {
		return false
	}
	sections := binary.LittleEndian.Uint16(prefix[2:])
	if sections == 0 || sections > 0x2000 {
		return false
	}
	optional := binary.LittleEndian.Uint16(prefix[16:])
	// A COFF object has no optional header. Windows keeps a small "bigobj"
	// header elsewhere; a value above 0x400 is not an object file.
	return optional <= 0x400
}

// knownMachine reports whether the identifier matches a supported architecture.
func knownMachine(machine uint16) bool {
	switch machine {
	case machineI386, machineAMD64, machineARM, machineARMNT, machineARM64, machineRISCV32, machineRISCV64:
		return true
	}
	return false
}

func (Loader) Check(reader *core.ByteReader) (*core.CheckResult, error) {
	artifact, err := Loader{}.Load(context.Background(), reader)
	if err != nil {
		return nil, err
	}
	return &core.CheckResult{
		Kind:       core.KindNative,
		Format:     core.FormatCOFF,
		Target:     artifact.Target,
		ObjectType: artifact.Image.ObjectType,
		Sections:   len(artifact.Image.Sections),
	}, nil
}

func (Loader) Load(ctx context.Context, reader *core.ByteReader) (*core.Artifact, error) {
	if reader == nil {
		return nil, fmt.Errorf("coff: nil reader")
	}
	header, err := reader.Bytes(0, fileHeaderSize)
	if err != nil || len(header) < fileHeaderSize {
		return nil, fmt.Errorf("coff: short file header")
	}
	machine := binary.LittleEndian.Uint16(header)
	sections := int(binary.LittleEndian.Uint16(header[2:]))
	symbolOffset := uint64(binary.LittleEndian.Uint32(header[8:]))
	symbolCount := uint64(binary.LittleEndian.Uint32(header[12:]))
	optionalSize := uint64(binary.LittleEndian.Uint16(header[16:]))

	mode := ""
	if machine == machineARMNT {
		// PE/COFF IMAGE_FILE_MACHINE_ARMNT (0x01c4) is exclusively Thumb-2.
		mode = "thumb"
	}
	target := core.Target{
		OS:           core.OSWindows,
		Architecture: architecture(machine),
		Bits:         bitsOf(machine),
		ByteOrder:    core.LittleEndian,
		ABI:          "coff",
		Machine:      machineName(machine),
		Mode:         mode,
	}
	if target.Architecture == core.ArchUnknown {
		return nil, fmt.Errorf("coff: unsupported machine 0x%04x", machine)
	}
	if symbolCount > 0 {
		if symbolOffset == 0 {
			return nil, fmt.Errorf("coff: missing symbol table offset")
		}
		if err := reader.CheckRange(symbolOffset, symbolCount*symbolSize); err != nil {
			return nil, fmt.Errorf("coff: invalid symbol table: %w", err)
		}
	}

	image := &core.Image{ObjectType: "COFF"}
	hints := &core.BoundaryHints{}
	debugSections := make(map[string][]byte)
	tableOffset := fileHeaderSize + optionalSize
	// The string table sits after the symbol table and holds the section names
	// longer than eight bytes.
	names := readStringTable(reader, symbolOffset, symbolCount)
	// A relocatable object gives every section address zero, because the linker
	// assigns the addresses. Lay the sections out in file order from address 0
	// so their ranges stay distinct and record each section base for symbol and
	// relocation resolution (core.Image.SymbolAt supports defined symbols at 0
	// whenever section 0 is mapped).
	bases := make([]uint64, sections)
	namesOf := make([]string, sections)
	sectionFlags := make([]uint32, sections)
	type parsedSection struct {
		index           int
		name            string
		virtualSize     uint64
		address         uint64
		rawSize         uint64
		fileOffset      uint64
		relocOff        uint64
		relocCount      uint64
		characteristics uint32
		size            uint64
	}
	parsedSections := make([]parsedSection, sections)
	for index := 0; index < sections; index++ {
		entry, err := reader.Bytes(tableOffset+uint64(index)*sectionHeaderSize, sectionHeaderSize)
		if err != nil || len(entry) < sectionHeaderSize {
			return nil, fmt.Errorf("coff: short section header %d", index)
		}
		name := sectionName(entry, names)
		virtualSize := uint64(binary.LittleEndian.Uint32(entry[8:]))
		address := uint64(binary.LittleEndian.Uint32(entry[12:]))
		rawSize := uint64(binary.LittleEndian.Uint32(entry[16:]))
		fileOffset := uint64(binary.LittleEndian.Uint32(entry[20:]))
		relocOff := uint64(binary.LittleEndian.Uint32(entry[24:]))
		relocCount := uint64(binary.LittleEndian.Uint16(entry[32:]))
		characteristics := binary.LittleEndian.Uint32(entry[36:])
		size := rawSize
		if virtualSize > size {
			size = virtualSize
		}
		namesOf[index] = name
		sectionFlags[index] = characteristics
		parsedSections[index] = parsedSection{
			index:           index,
			name:            name,
			virtualSize:     virtualSize,
			address:         address,
			rawSize:         rawSize,
			fileOffset:      fileOffset,
			relocOff:        relocOff,
			relocCount:      relocCount,
			characteristics: characteristics,
			size:            size,
		}
	}
	// Lay out executable sections first starting at 0x0 so code symbols begin
	// at 0 even when data/directive sections appear earlier in the table.
	base := uint64(0)
	for pass := 0; pass < 2; pass++ {
		wantExec := pass == 0
		for i := range parsedSections {
			sec := &parsedSections[i]
			if sec.size == 0 {
				continue
			}
			isExec := sec.characteristics&(sectionCode|sectionExecute) != 0
			if isExec != wantExec {
				continue
			}
			if sec.address == 0 {
				sec.address = base
			}
			if end := sec.address + ((sec.size + 0xf) &^ 0xf); end > base {
				base = end
			}
			bases[sec.index] = sec.address
		}
	}
	type coffRelocSection struct {
		base       uint64
		relocOff   uint64
		relocCount uint64
	}
	var relocSections []coffRelocSection
	for i := range parsedSections {
		sec := parsedSections[i]
		if sec.size == 0 {
			// The section is an empty marker with no payload.
			continue
		}
		fileSize := sec.rawSize
		// Uninitialized (.bss) sections carry PointerToRawData == 0 with a
		// non-zero SizeOfRawData; they have no file-backed bytes.
		if sec.fileOffset == 0 || sec.characteristics&0x00000080 != 0 {
			fileSize = 0
		}
		image.Sections = append(image.Sections, core.Section{
			Name:           sec.name,
			FileOffset:     sec.fileOffset,
			FileSize:       fileSize,
			VirtualAddress: sec.address,
			MemorySize:     sec.size,
			Flags:          uint64(sec.characteristics),
			Writable:       sec.characteristics&sectionWrite != 0,
			Alloc:          sec.size > 0,
		})
		if key, ok := debugSectionKey(sec.name); ok && fileSize > 0 {
			if raw, err := reader.Bytes(sec.fileOffset, fileSize); err == nil && len(raw) > 0 {
				debugSections[key] = raw
			}
		}
		if sec.relocOff != 0 && sec.relocCount > 0 {
			relocSections = append(relocSections, coffRelocSection{
				base:       sec.address,
				relocOff:   sec.relocOff,
				relocCount: sec.relocCount,
			})
		}
		if sec.characteristics&(sectionCode|sectionExecute) != 0 && fileSize > 0 {
			region := core.Region{
				Address: sec.address,
				Offset:  sec.fileOffset,
				Size:    fileSize,
			}
			hints.ExecSections = append(hints.ExecSections, region)
			if mode != "" {
				hints.ModeRegions = append(hints.ModeRegions, core.ModeRegion{
					Region: region,
					Mode:   mode,
				})
			}
		}
	}
	var symbolNamesByIdx map[uint64]string
	var symbolAddrsByIdx map[uint64]uint64
	if symbolOffset != 0 && symbolCount > 0 {
		symbols, starts, byIdxName, byIdxAddr := readSymbols(reader, symbolOffset, symbolCount, names, bases, namesOf, sectionFlags)
		image.Symbols = append(image.Symbols, symbols...)
		hints.FunctionStarts = append(hints.FunctionStarts, starts...)
		symbolNamesByIdx = byIdxName
		symbolAddrsByIdx = byIdxAddr
	}
	for _, rs := range relocSections {
		const coffRelocSize = 10
		if err := reader.CheckRange(rs.relocOff, rs.relocCount*coffRelocSize); err != nil {
			continue
		}
		for i := uint64(0); i < rs.relocCount; i++ {
			rec, err := reader.Bytes(rs.relocOff+i*coffRelocSize, coffRelocSize)
			if err != nil || len(rec) < coffRelocSize {
				break
			}
			rva := uint64(binary.LittleEndian.Uint32(rec[0:4]))
			symIdx := uint64(binary.LittleEndian.Uint32(rec[4:8]))
			rType := binary.LittleEndian.Uint16(rec[8:10])
			image.Relocations = append(image.Relocations, core.Relocation{
				Address: rs.base + rva,
				Value:   symbolAddrsByIdx[symIdx],
				Type:    fmt.Sprintf("COFF_%d", rType),
				Symbol:  symbolNamesByIdx[symIdx],
			})
		}
	}
	if len(image.Sections) == 0 {
		return nil, fmt.Errorf("coff: object has no section with a payload")
	}
	artifact := &core.Artifact{
		Kind:   core.KindNative,
		Format: core.FormatCOFF,
		Image:  image,
		Target: target,
		Hints:  hints,
	}
	if debug, err := core.DwarfFromSections(debugSections); err == nil {
		artifact.DWARF = debug
	}
	return artifact, nil
}

// debugSectionKey maps a section name to the canonical DWARF suffix. A COFF
// object stores the same .debug_* sections an ELF object does.
func debugSectionKey(name string) (string, bool) {
	const prefix = ".debug_"
	if !strings.HasPrefix(name, prefix) {
		return "", false
	}
	return strings.TrimPrefix(name, prefix), true
}

// readStringTable reads the string table that follows the symbol table. Its
// first four bytes hold its own size, so a zero or absent table is empty.
func readStringTable(reader *core.ByteReader, symbolOffset, symbolCount uint64) []byte {
	if symbolOffset == 0 {
		return nil
	}
	start := symbolOffset + symbolCount*symbolSize
	header, err := reader.Bytes(start, 4)
	if err != nil || len(header) < 4 {
		return nil
	}
	size := binary.LittleEndian.Uint32(header)
	if size < 4 {
		return nil
	}
	data, err := reader.Bytes(start, uint64(size))
	if err != nil && len(data) < int(size) {
		return nil
	}
	// Index zero is the size field itself, so a name offset starts at four.
	return data
}

// sectionName returns the resolved name of one section header.
func sectionName(entry []byte, names []byte) string {
	raw := strings.TrimRight(string(entry[0:8]), "\x00")
	if strings.HasPrefix(raw, "/") && len(raw) > 1 {
		var index int
		if _, err := fmt.Sscanf(raw[1:], "%d", &index); err == nil && index >= 0 && index+4 <= len(names) {
			rest := names[index:]
			end := 0
			for end < len(rest) && rest[end] != 0 {
				end++
			}
			return string(rest[:end])
		}
	}
	return raw
}

// readSymbols reads the symbol table and returns the defined symbols together
// with the start addresses of the functions. A symbol value is relative to its
// section, so the section base is added.
func readSymbols(reader *core.ByteReader, offset, count uint64, names []byte, bases []uint64, sectionNames []string, sectionFlags []uint32) ([]sym.Symbol, []uint64, map[uint64]string, map[uint64]uint64) {
	var result []sym.Symbol
	var starts []uint64
	byIdxName := make(map[uint64]string)
	byIdxAddr := make(map[uint64]uint64)
	for index := uint64(0); index < count; index++ {
		entry, err := reader.Bytes(offset+index*symbolSize, symbolSize)
		if err != nil || len(entry) < symbolSize {
			break
		}
		symIdx := index
		numAux := uint64(entry[17])
		// Always advance past COFF auxiliary symbol records so they are never
		// misinterpreted as primary symbol table entries.
		index += numAux

		name := symbolName(entry, names)
		if name != "" {
			byIdxName[symIdx] = name
		}
		value := uint64(binary.LittleEndian.Uint32(entry[8:]))
		sectionNumber := int16(binary.LittleEndian.Uint16(entry[12:]))
		storageClass := entry[16]
		sectionIndex := int(sectionNumber) - 1
		if sectionNumber <= 0 || storageClass == 0 {
			// An undefined or section-less symbol is an import reference.
			continue
		}
		address := value
		if sectionIndex < len(bases) {
			address += bases[sectionIndex]
		}
		byIdxAddr[symIdx] = address
		kind := sym.SymbolObject
		if isSectionSymbol(entry, name, sectionIndex, sectionNames) {
			// The section symbol names the section and carries its start, not a
			// definition of its own.
			continue
		}
		if isFunctionSymbol(entry, sectionIndex, sectionFlags) {
			kind = sym.SymbolFunction
			starts = append(starts, address)
		}
		result = append(result, sym.Symbol{
			Name:    name,
			Address: address,
			Kind:    kind,
		})
	}
	return result, starts, byIdxName, byIdxAddr
}

// isSectionSymbol reports whether one entry is the static symbol that names its
// own section. The COFF writer emits one per section, with the section name as
// its name and the section start as its value.
func isSectionSymbol(entry []byte, name string, sectionIndex int, sectionNames []string) bool {
	if sectionIndex < 0 || sectionIndex >= len(sectionNames) {
		return false
	}
	if entry[16] != storageClassStatic {
		return false
	}
	return name == sectionNames[sectionIndex]
}

// isFunctionSymbol reports whether one symbol table entry names a function. The
// type field is zero in most object files, so the section decides: a symbol in a
// code section is a function, and the section symbol itself is not.
func isFunctionSymbol(entry []byte, sectionIndex int, sectionFlags []uint32) bool {
	if sectionIndex < 0 || sectionIndex >= len(sectionFlags) {
		return false
	}
	symbolType := binary.LittleEndian.Uint16(entry[14:])
	if symbolType&symbolTypeMask == symbolTypeFunction {
		return true
	}
	if entry[16] == storageClassStatic {
		return false
	}
	return sectionFlags[sectionIndex]&(sectionCode|sectionExecute) != 0
}

// symbolName resolves one symbol name. A name of eight bytes or fewer is inline;
// a longer name stores a zero first word and the offset into the string table in
// the second.
func symbolName(entry []byte, names []byte) string {
	if binary.LittleEndian.Uint32(entry[0:4]) == 0 {
		index := int(binary.LittleEndian.Uint32(entry[4:8]))
		if index >= 4 && index < len(names) {
			rest := names[index:]
			end := 0
			for end < len(rest) && rest[end] != 0 {
				end++
			}
			return string(rest[:end])
		}
		return ""
	}
	return strings.TrimRight(string(entry[0:8]), "\x00")
}

// architecture maps one machine identifier to an architecture.
func architecture(machine uint16) core.Architecture {
	switch machine {
	case machineI386:
		return core.Arch386
	case machineAMD64:
		return core.ArchAMD64
	case machineARM, machineARMNT:
		return core.ArchARM
	case machineARM64:
		return core.ArchARM64
	case machineRISCV32:
		return core.ArchRISCV32
	case machineRISCV64:
		return core.ArchRISCV64
	}
	return core.ArchUnknown
}

// bitsOf returns the address width of one machine.
func bitsOf(machine uint16) int {
	switch machine {
	case machineAMD64, machineARM64, machineRISCV64:
		return 64
	}
	return 32
}

// machineName renders one machine identifier.
func machineName(machine uint16) string {
	switch machine {
	case machineI386:
		return "i386"
	case machineAMD64:
		return "amd64"
	case machineARM:
		return "arm"
	case machineARMNT:
		return "armnt"
	case machineARM64:
		return "arm64"
	case machineRISCV32:
		return "riscv32"
	case machineRISCV64:
		return "riscv64"
	}
	return fmt.Sprintf("0x%04x", machine)
}
