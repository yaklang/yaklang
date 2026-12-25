package elf

import (
	"context"
	"debug/dwarf"
	"debug/elf"
	"encoding/binary"
	"fmt"
	"io"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	sym "github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

// ELF loads Executable and Linkable Format images. OS, architecture and byte
// order are independent fields derived from the header.
type Loader struct{}

var (
	_ core.Loader = Loader{}
)

func (Loader) Kind() core.Format        { return core.FormatELF }
func (Loader) Name() string             { return "ELF" }
func (Loader) Description() string      { return core.FormatDescription(core.FormatELF) }
func (Loader) Match(prefix []byte) bool { return core.CheckFormat(prefix) == core.FormatELF }

func (Loader) Check(r *core.ByteReader) (*core.CheckResult, error) {
	image, target, _, diagnostics, _, err := inspectELFContext(context.Background(), r, core.LoadOptions{})
	if err != nil {
		return nil, err
	}
	return core.NewCheckResult(r, core.FormatELF, target, image, diagnostics)
}

func (Loader) Load(ctx context.Context, r *core.ByteReader) (*core.Artifact, error) {
	return Loader{}.LoadProfile(ctx, r, core.LoadOptions{})
}

// LoadProfile opens the image with the requested parse depth. A lite profile
// keeps the headers, sections and boundary hints but skips the symbol table,
// relocation sections and DWARF, which is where a large stripped Go image
// spends most of its open time.
func (Loader) LoadProfile(ctx context.Context, r *core.ByteReader, options core.LoadOptions) (*core.Artifact, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	image, target, hints, diagnostics, debug, err := inspectELFContext(ctx, r, options)
	if err != nil {
		return nil, err
	}
	artifact, err := core.NewArtifact(ctx, r, core.FormatELF, target, image, diagnostics)
	if err != nil {
		return nil, err
	}
	artifact.Hints = hints
	artifact.DWARF = debug
	return artifact, nil
}

func inspectELF(reader *core.ByteReader, options core.LoadOptions) (*core.Image, core.Target, *core.BoundaryHints, []core.Diagnostic, *dwarf.Data, error) {
	return inspectELFContext(context.Background(), reader, options)
}

func inspectELFContext(ctx context.Context, reader *core.ByteReader, options core.LoadOptions) (*core.Image, core.Target, *core.BoundaryHints, []core.Diagnostic, *dwarf.Data, error) {
	file, err := elf.NewFile(reader)
	if err != nil {
		return nil, core.Target{}, nil, nil, nil, err
	}
	defer file.Close()
	bits := 32
	if file.Class == elf.ELFCLASS64 {
		bits = 64
	}
	os := elfOS(file.OSABI)
	if os == core.OSUnknown && file.OSABI == elf.ELFOSABI_NONE {
		// Linux toolchains leave OSABI as ELFOSABI_NONE and record the target
		// OS in a GNU note or in the program interpreter instead.
		os = inferELFOS(file)
	}
	arch := elfArchitectureForFile(file, bits)
	abi := file.OSABI.String()
	machineName := elfMachineName(file.Machine)
	if arch == core.ArchBPF {
		abi = "ebpf"
	} else if arch == core.ArchSBPF {
		abi = "sbpf"
	}
	target := core.Target{
		OS:           os,
		Architecture: arch,
		Bits:         bits,
		ByteOrder:    core.ByteOrderOf(file.ByteOrder),
		ABI:          abi,
		Machine:      machineName,
	}
	if file.Machine == elf.EM_ARM {
		// ARM images carry both encodings. The entry point and the Thumb
		// function symbols set the low bit of the address, which is the only
		// per-address record of the mode.
		target.Mode = armMode(file)
	} else if file.Machine == elf.EM_PPC && hasPPCVLESection(file) {
		target.Mode = "vle"
	}
	image := &core.Image{ObjectType: file.Type.String(), Sections: make([]core.Section, 0, len(file.Sections))}
	if libraries, err := file.ImportedLibraries(); err == nil {
		image.DynamicLibraries = libraries
	}
	// A relocatable object carries no assigned addresses; lay sections out from
	// a non-zero synthetic base so each range stays distinct and the first
	// symbol does not land at address 0 (which SymbolAt treats as absent).
	relocatableBase := uint64(0x10000)
	if file.Entry != 0 {
		entry := file.Entry
		image.Entry = &entry
	}
	// sectionBases maps a section header index to the address the layout
	// assigned. The image skips SHT_NULL sections, so the indices differ.
	sectionBases := make(map[elf.SectionIndex]uint64, len(file.Sections))
	for index, section := range file.Sections {
		if section.Type == elf.SHT_NULL {
			continue
		}
		fileSize := section.FileSize
		if section.Type == elf.SHT_NOBITS {
			fileSize = 0
		}
		address := section.Addr
		if file.Type == elf.ET_REL && address == 0 {
			// A relocatable object has no assigned addresses: the linker places
			// each section. The loader lays the sections out in file order so
			// their ranges stay distinct, which is what the boundary scanner
			// needs to tell a code region from a data region.
			address = relocatableBase
			relocatableBase += (section.Size + 0xf) &^ 0xf
		}
		sectionBases[elf.SectionIndex(index)] = address
		image.Sections = append(image.Sections, core.Section{
			Name:           section.Name,
			FileOffset:     section.Offset,
			FileSize:       fileSize,
			VirtualAddress: address,
			MemorySize:     section.Size,
			Flags:          uint64(section.Flags),
			Type:           uint32(section.Type),
			EntSize:        section.Entsize,
			Link:           section.Link,
			Info:           section.Info,
			Writable:       section.Flags&elf.SHF_WRITE != 0,
			Alloc:          section.Flags&elf.SHF_ALLOC != 0,
		})
	}
	for _, program := range file.Progs {
		image.ProgramHeaders = append(image.ProgramHeaders, core.ProgramHeader{
			Type: uint32(program.Type), Flags: uint32(program.Flags), Offset: program.Off,
			Vaddr: program.Vaddr, Paddr: program.Paddr, FileSize: program.Filesz,
			MemSize: program.Memsz, Align: program.Align,
		})
	}
	// A relocatable symbol value is relative to its section, so the loader adds
	// the section base that the layout above assigned.
	var dynRelocs []elfRelocation
	var pltRelocs []elfRelocation
	if !options.SkipRelocations || !options.SkipSymbols || !options.SkipHints {
		dynRelocs = elfRelocations(file, ".rela.dyn", ".rel.dyn")
		pltRelocs = elfRelocations(file, ".rela.plt", ".rel.plt")
	}
	var relocations []core.Relocation
	var descriptors map[uint64]uint64
	if !options.SkipRelocations {
		relocations = relativeRelocationsWith(ctx, file, dynRelocs, pltRelocs)
	}
	if !options.SkipSymbols {
		if !options.SkipRelocations {
			descriptors = ppc64Descriptors(file, relocations, sectionBases)
		}
		parseELFSymbolsWith(file, image, sectionBases, file.Type == elf.ET_REL, descriptors, dynRelocs, pltRelocs)
	}
	var hints *core.BoundaryHints
	if !options.SkipHints {
		hints = parseELFHintsWith(file, image, sectionBases, dynRelocs, pltRelocs)
		// A PowerPC ELFv1 call reaches the function descriptor; the symbol lookup needs
		// the code address it holds.
		hints.OpdDescriptors = descriptors
	}
	image.Relocations = relocations
	if file.Type == elf.ET_REL && !options.SkipRelocations {
		// A relocatable object leaves a call displacement zero and names the callee
		// only in the relocation. Recording the symbol here is what keeps a call
		// from resolving to the next instruction of the same section.
		image.Relocations = append(image.Relocations, relocatableCodeRelocations(file, sectionBases)...)
	}
	// Debug information is optional. A stripped image or one built without -g
	// has no .debug_info, so the error is not a load failure. Guard compressed
	// sections before calling stdlib file.DWARF() so a bogus uncompressed size
	// cannot trigger an OOM allocation.
	var diagnostics []core.Diagnostic
	var debug *dwarf.Data
	if !options.SkipDebug {
		debug = safeELFDWARF(file, &diagnostics)
	}
	return image, target, hints, diagnostics, debug, nil
}

const (
	maxELFDebugSectionSize = 128 << 20
	maxELFDebugRatioCheck  = 16 << 20
	maxELFDebugRatio       = 256
)

func safeELFDWARF(file *elf.File, diagnostics *[]core.Diagnostic) *dwarf.Data {
	if file == nil {
		return nil
	}
	for _, s := range file.Sections {
		if s == nil {
			continue
		}
		isDebug := strings.HasPrefix(s.Name, ".debug_")
		isZDebug := strings.HasPrefix(s.Name, ".zdebug_")
		if !isDebug && !isZDebug {
			continue
		}
		if s.Flags&elf.SHF_COMPRESSED != 0 {
			if s.Size > maxELFDebugSectionSize || s.FileSize == 0 || (s.Size > maxELFDebugRatioCheck && s.Size/maxELFDebugRatio > s.FileSize) {
				*diagnostics = append(*diagnostics, core.Diagnostic{
					Code:    "elf-dwarf-compressed-oversized",
					Message: fmt.Sprintf("skipped DWARF: compressed section %q claims %d bytes from %d bytes on disk", s.Name, s.Size, s.FileSize),
				})
				return nil
			}
			continue
		}
		if isZDebug {
			if s.FileSize < 12 {
				continue
			}
			var hdr [12]byte
			if s.ReaderAt != nil {
				if n, err := s.ReaderAt.ReadAt(hdr[:], 0); (err == nil || err == io.EOF) && n == 12 && string(hdr[:4]) == "ZLIB" {
					uncompressed := binary.BigEndian.Uint64(hdr[4:12])
					if uncompressed > maxELFDebugSectionSize || (uncompressed > maxELFDebugRatioCheck && uncompressed/maxELFDebugRatio > s.FileSize) {
						*diagnostics = append(*diagnostics, core.Diagnostic{
							Code:    "elf-dwarf-compressed-oversized",
							Message: fmt.Sprintf("skipped DWARF: zdebug section %q claims %d bytes from %d bytes on disk", s.Name, uncompressed, s.FileSize),
						})
						return nil
					}
				}
			}
			continue
		}
		if s.Size > maxELFDebugSectionSize {
			*diagnostics = append(*diagnostics, core.Diagnostic{
				Code:    "elf-dwarf-compressed-oversized",
				Message: fmt.Sprintf("skipped DWARF: debug section %q size %d exceeds limit", s.Name, s.Size),
			})
			return nil
		}
	}
	debug, _ := file.DWARF()
	return debug
}

type elfRelocation struct {
	offset    uint64
	symIndex  uint32
	typeValue uint32
	addend    uint64
}

// parseELFSymbols reads the static symbol table. When relocatable is true the
// symbol values are section-relative and need the section base.
// ppc64Descriptors maps each PowerPC ELFv1 function descriptor to the code
// address it holds. In that ABI a function symbol points at an eight-byte
// descriptor in .opd: the first word is the entry point and the second the TOC.
// Without the mapping a symbol reports an address in a data section, and the
// parser has nothing to decode.
func ppc64Descriptors(file *elf.File, relocations []core.Relocation, bases map[elf.SectionIndex]uint64) map[uint64]uint64 {
	if file.Machine != elf.EM_PPC64 || file.ByteOrder != binary.BigEndian {
		return nil
	}
	section := file.Section(".opd")
	if section == nil || section.Type == elf.SHT_NOBITS {
		return nil
	}
	data, err := section.Data()
	if err != nil {
		return nil
	}
	opdBase := section.Addr
	for index, candidate := range file.Sections {
		if candidate == section {
			if base, ok := bases[elf.SectionIndex(index)]; ok {
				opdBase = base
			}
			break
		}
	}
	// A position-independent image leaves the descriptor empty in the file and
	// fills it through a relative relocation at load time.
	written := make(map[uint64]uint64, len(relocations))
	for _, relocation := range relocations {
		written[relocation.Address] = relocation.Value
	}
	// A relocatable object leaves every descriptor word zero and fills it from
	// .rela.opd. Each ADDR64 entry names the code section and the function
	// offset, so the descriptor value is the section base plus both.
	if relocationSection := file.Section(".rela.opd"); relocationSection != nil {
		if symbols, err := file.Symbols(); err == nil {
			for _, entry := range parseRelocationSection(file, relocationSection) {
				if entry.symIndex == 0 || int(entry.symIndex) > len(symbols) {
					continue
				}
				target := symbols[entry.symIndex-1]
				value := target.Value + entry.addend
				if base, ok := bases[target.Section]; ok {
					value += base
				}
				written[opdBase+entry.offset] = value
			}
		}
	}
	descriptors := make(map[uint64]uint64, len(data)/8)
	for offset := 0; offset+8 <= len(data); offset += 8 {
		address := opdBase + uint64(offset)
		entry := binary.BigEndian.Uint64(data[offset:])
		if entry == 0 {
			entry = written[address]
		}
		if entry == 0 {
			continue
		}
		descriptors[address] = entry
	}
	return descriptors
}

// relocatableCodeRelocations records every relocation targeting an allocated
// or executable section of a relocatable object (including .text, .rodata,
// .data.rel.ro, .data, and .eh_frame). Both named symbols and unnamed
// STT_SECTION section symbols are resolved against their assigned section
// bases, and 32-bit SHT_REL entries read their implicit in-place addends.
func relocatableCodeRelocations(file *elf.File, bases map[elf.SectionIndex]uint64) []core.Relocation {
	symbols, err := file.Symbols()
	if err != nil || len(symbols) == 0 {
		return nil
	}
	var result []core.Relocation
	for _, section := range file.Sections {
		if section.Type != elf.SHT_RELA && section.Type != elf.SHT_REL {
			continue
		}
		targetIndex := elf.SectionIndex(section.Info)
		if int(targetIndex) >= len(file.Sections) {
			continue
		}
		target := file.Sections[targetIndex]
		if target.Flags&(elf.SHF_EXECINSTR|elf.SHF_ALLOC) == 0 {
			continue
		}
		entries := parseRelocationSection(file, section)
		base, ok := bases[targetIndex]
		if !ok {
			continue
		}
		var targetBytes []byte
		if section.Type == elf.SHT_REL && target.Type != elf.SHT_NOBITS {
			targetBytes, _ = target.Data()
		}
		for _, entry := range entries {
			if entry.symIndex == 0 || int(entry.symIndex) > len(symbols) {
				continue
			}
			symbol := symbols[entry.symIndex-1]
			symName := symbol.Name
			if symName == "" {
				if elf.ST_TYPE(symbol.Info) == elf.STT_SECTION && int(symbol.Section) < len(file.Sections) {
					symName = file.Sections[symbol.Section].Name
				}
				if symName == "" {
					continue
				}
			}
			relType := elfRelocationTypeName(file.Machine, entry.typeValue)
			width := elfRelocationFieldWidth(file.Machine, entry.typeValue, file.Class)
			addend := int64(entry.addend)
			hasAddend := section.Type == elf.SHT_RELA
			if section.Type == elf.SHT_REL && len(targetBytes) > 0 {
				if file.Machine == elf.EM_BPF {
					switch entry.typeValue {
					case 1: // R_BPF_64_64: 16-byte lddw stores lo32 at +4 and hi32 at +12.
						if entry.offset+16 <= uint64(len(targetBytes)) {
							lo := uint64(file.ByteOrder.Uint32(targetBytes[entry.offset+4 : entry.offset+8]))
							hi := uint64(file.ByteOrder.Uint32(targetBytes[entry.offset+12 : entry.offset+16]))
							addend = int64((hi << 32) | lo)
							hasAddend = true
						}
					case 10: // R_BPF_64_32: call stores placeholder -1 (addend 0) at +4.
						if entry.offset+8 <= uint64(len(targetBytes)) {
							imm32 := int32(file.ByteOrder.Uint32(targetBytes[entry.offset+4 : entry.offset+8]))
							if targetBytes[entry.offset] == 0x85 && imm32 == -1 {
								addend = 0
							} else {
								addend = int64(imm32)
							}
							hasAddend = true
						}
					}
				} else {
					readWidth := uint64(width)
					if readWidth == 0 {
						if file.Class == elf.ELFCLASS64 {
							readWidth = 8
						} else {
							readWidth = 4
						}
					}
					if readWidth == 8 && entry.offset+8 <= uint64(len(targetBytes)) {
						addend = int64(file.ByteOrder.Uint64(targetBytes[entry.offset:]))
						hasAddend = true
					} else if readWidth == 4 && entry.offset+4 <= uint64(len(targetBytes)) {
						addend = int64(int32(file.ByteOrder.Uint32(targetBytes[entry.offset:])))
						hasAddend = true
					}
				}
			}
			// A defined symbol (or STT_SECTION symbol) names an address in this
			// object; the value is its section base plus the symbol offset and
			// the relocation addend. GOT-relative relocations in an unlinked
			// ET_REL have no synthesized GOT slot yet and stay unresolved.
			value := uint64(0)
			hasValue := false
			state := core.RelocStateUnresolved
			if symbol.Section != elf.SHN_UNDEF {
				if isGOTSlotReloc(relType) {
					state = core.RelocStateUnresolved
				} else if symbolBase, ok := bases[symbol.Section]; ok {
					value = uint64(int64(symbolBase) + int64(symbol.Value) + addend)
					hasValue = true
					state = core.RelocStateResolved
				} else {
					state = core.RelocStateMissing
				}
			}
			result = append(result, core.Relocation{
				Address:   base + entry.offset,
				Value:     value,
				Addend:    addend,
				HasAddend: hasAddend,
				HasValue:  hasValue,
				State:     state,
				Section:   target.Name,
				Width:     width,
				Type:      relType,
				Symbol:    symName,
			})
		}
	}
	return result
}

// parseRelocationSection decodes the SHT_RELA or SHT_REL entries of one section.
func parseRelocationSection(file *elf.File, section *elf.Section) []elfRelocation {
	data, err := section.Data()
	if err != nil {
		return nil
	}
	hasAddend := section.Type == elf.SHT_RELA
	var entrySize uint64
	switch file.Class {
	case elf.ELFCLASS64:
		if hasAddend {
			entrySize = 24
		} else {
			entrySize = 16
		}
	case elf.ELFCLASS32:
		if hasAddend {
			entrySize = 12
		} else {
			entrySize = 8
		}
	default:
		return nil
	}
	result := make([]elfRelocation, 0, uint64(len(data))/entrySize)
	for offset := uint64(0); offset+entrySize <= uint64(len(data)); offset += entrySize {
		entry := elfRelocation{}
		switch file.Class {
		case elf.ELFCLASS64:
			info := file.ByteOrder.Uint64(data[offset+8:])
			entry.offset = file.ByteOrder.Uint64(data[offset:])
			entry.symIndex = elf.R_SYM64(info)
			entry.typeValue = elf.R_TYPE64(info)
			if hasAddend {
				entry.addend = file.ByteOrder.Uint64(data[offset+16:])
			}
		case elf.ELFCLASS32:
			info := file.ByteOrder.Uint32(data[offset+4:])
			entry.offset = uint64(file.ByteOrder.Uint32(data[offset:]))
			entry.symIndex = elf.R_SYM32(info)
			entry.typeValue = elf.R_TYPE32(info)
			if hasAddend {
				entry.addend = uint64(int64(int32(file.ByteOrder.Uint32(data[offset+8:]))))
			}
		}
		result = append(result, entry)
	}
	return result
}

func parseELFSymbols(file *elf.File, image *core.Image, bases map[elf.SectionIndex]uint64, relocatable bool, descriptors map[uint64]uint64) {
	parseELFSymbolsWith(file, image, bases, relocatable, descriptors,
		elfRelocations(file, ".rela.dyn", ".rel.dyn"),
		elfRelocations(file, ".rela.plt", ".rel.plt"))
}

func parseELFSymbolsWith(file *elf.File, image *core.Image, bases map[elf.SectionIndex]uint64, relocatable bool, descriptors map[uint64]uint64, dynRelocs, pltRelocs []elfRelocation) {
	seen := make(map[string]bool)
	add := func(symbol sym.Symbol) {
		if symbol.Name == "" {
			return
		}
		key := fmt.Sprintf("%s@0x%x", symbol.Name, symbol.Address)
		if seen[key] {
			return
		}
		seen[key] = true
		image.Symbols = append(image.Symbols, symbol)
	}

	if symbols, err := file.Symbols(); err == nil {
		for _, symbol := range symbols {
			if symbol.Name == "" {
				continue
			}
			if symbol.Section == elf.SHN_UNDEF {
				add(sym.Symbol{Name: symbol.Name, Kind: elfSymbolKind(symbol), Imported: true, Library: symbol.Library, Source: sym.SourceSymtab})
				continue
			}
			if symbol.Value == 0 && !relocatable {
				// A zero value in a linked image names the section start, which
				// the symbol table also records as the section symbol.
				continue
			}
			address := symbol.Value
			if relocatable {
				// A relocatable value is relative to its section, and zero is a
				// legitimate offset: the first function of a section starts at
				// zero. Resolve it before the descriptor lookup, because the
				// descriptor table is keyed by the laid-out address.
				address = bases[symbol.Section] + symbol.Value
			}
			if entry, ok := descriptors[address]; ok {
				// The symbol names a function descriptor; the code lives at the
				// address the descriptor holds.
				address = entry
			}
			add(sym.Symbol{
				Name:    symbol.Name,
				Address: address,
				Size:    symbol.Size,
				Kind:    elfSymbolKind(symbol),
				Library: symbol.Library,
				Source:  sym.SourceSymtab,
			})
		}
	}

	dynamicSymbols, err := file.DynamicSymbols()
	if err != nil {
		return
	}
	for _, symbol := range dynamicSymbols {
		if symbol.Name == "" {
			continue
		}
		if symbol.Section == elf.SHN_UNDEF {
			add(sym.Symbol{Name: symbol.Name, Kind: elfSymbolKind(symbol), Imported: true, Dynamic: true, Library: symbol.Library, Source: sym.SourceDynsym})
			continue
		}
		if symbol.Value == 0 {
			continue
		}
		add(sym.Symbol{
			Name:    symbol.Name,
			Address: symbol.Value,
			Size:    symbol.Size,
			Kind:    elfSymbolKind(symbol),
			Dynamic: true,
			Library: symbol.Library,
			Source:  sym.SourceDynsym,
		})
	}

	var cachedARMPLT []uint64
	if file.Machine == elf.EM_ARM {
		cachedARMPLT = armPLTEntries(file)
	}
	for _, set := range []struct {
		relocations []elfRelocation
		plt         bool
	}{
		{pltRelocs, true},
		{dynRelocs, false},
	} {
		for index, relocation := range set.relocations {
			if relocation.symIndex == 0 || int(relocation.symIndex) > len(dynamicSymbols) {
				continue
			}
			symbol := dynamicSymbols[relocation.symIndex-1]
			if symbol.Name == "" {
				continue
			}
			kind := elfSymbolKind(symbol)
			ptrSize := uint64(8)
			if file.Class == elf.ELFCLASS32 {
				ptrSize = 4
			}
			add(sym.Symbol{
				Name:     symbol.Name,
				Address:  relocation.offset,
				Size:     ptrSize,
				Kind:     kind,
				Imported: true,
				Library:  symbol.Library,
				Source:   sym.SourceRelocation,
			})
			if !set.plt {
				continue
			}
			pltAddress, ok := elfPLTAddressCached(file, index, cachedARMPLT)
			if !ok {
				continue
			}
			if _, known := sym.Lookup(symbol.Name); !known {
				continue
			}
			add(sym.Symbol{
				Name:     symbol.Name,
				Address:  pltAddress,
				Size:     16,
				Kind:     sym.SymbolFunction,
				Imported: true,
				Library:  symbol.Library,
				Source:   sym.SourcePLT,
			})
		}
	}
}

func elfRelocations(file *elf.File, relaName, relName string) []elfRelocation {
	section := file.Section(relaName)
	hasAddend := true
	if section == nil {
		section = file.Section(relName)
		hasAddend = false
	}
	if section == nil {
		return nil
	}
	data, err := section.Data()
	if err != nil {
		return nil
	}
	var entrySize uint64
	switch file.Class {
	case elf.ELFCLASS64:
		if hasAddend {
			entrySize = 24
		} else {
			entrySize = 16
		}
	case elf.ELFCLASS32:
		if hasAddend {
			entrySize = 12
		} else {
			entrySize = 8
		}
	default:
		return nil
	}
	result := make([]elfRelocation, 0, uint64(len(data))/entrySize)
	for offset := uint64(0); offset+entrySize <= uint64(len(data)); offset += entrySize {
		switch file.Class {
		case elf.ELFCLASS64:
			info := file.ByteOrder.Uint64(data[offset+8:])
			entry := elfRelocation{
				offset:    file.ByteOrder.Uint64(data[offset:]),
				symIndex:  elf.R_SYM64(info),
				typeValue: elf.R_TYPE64(info),
			}
			if hasAddend {
				entry.addend = file.ByteOrder.Uint64(data[offset+16:])
			}
			result = append(result, entry)
		case elf.ELFCLASS32:
			info := file.ByteOrder.Uint32(data[offset+4:])
			entry := elfRelocation{
				offset:    uint64(file.ByteOrder.Uint32(data[offset:])),
				symIndex:  elf.R_SYM32(info),
				typeValue: elf.R_TYPE32(info),
			}
			if hasAddend {
				entry.addend = uint64(int64(int32(file.ByteOrder.Uint32(data[offset+8:]))))
			}
			result = append(result, entry)
		}
	}
	return result
}

// elfPLTAddress maps a relocation index to its PLT stub. x86-64 reserves the
// first .plt entry; .plt.sec, when present, has one entry per import.
func elfPLTAddress(file *elf.File, index int) (uint64, bool) {
	var armEntries []uint64
	if file.Machine == elf.EM_ARM {
		armEntries = armPLTEntries(file)
	}
	return elfPLTAddressCached(file, index, armEntries)
}

func elfPLTAddressCached(file *elf.File, index int, armEntries []uint64) (uint64, bool) {
	// The stub size follows the relocation the architecture uses: sixteen bytes
	// on x86, ARM64, RISC-V and LoongArch; twenty-four on PowerPC64; thirty-two
	// on s390x; twelve on 32-bit ARM, which keeps a four-byte literal.
	stride := uint64(16)
	switch file.Machine {
	case elf.EM_386, elf.EM_X86_64, elf.EM_AARCH64, elf.EM_RISCV, elf.EM_LOONGARCH, elf.EM_ARM:
	case elf.EM_PPC64:
		stride = 24
	case elf.EM_S390:
		stride = 32
	default:
		// The remaining architectures place their import stubs elsewhere or use a
		// layout that this formula does not describe.
		return 0, false
	}
	if file.Machine == elf.EM_ARM {
		// The ARM PLT is not uniform: the linker inserts a four-byte Thumb
		// trampoline where an import is only reachable through one. Reading the
		// stub addresses out of the section is exact, a fixed stride is not.
		if armEntries != nil {
			if index < len(armEntries) {
				return armEntries[index], true
			}
			return 0, false
		}
		stride = 12
	}
	if file.Machine == elf.EM_AARCH64 {
		// AArch64 linkers with BTI padding emit 24-byte PLT stubs instead of
		// the usual 16. Derive the stride from the section when possible so a
		// wrong address does not fabricate a call-target boundary over a PLT
		// stub and leave imports unresolved.
		if actual, ok := arm64PLTStride(file); ok {
			stride = actual
		}
	}
	if section := file.Section(".plt.sec"); section != nil && section.Addr != 0 {
		return section.Addr + uint64(index)*stride, true
	}
	if section := file.Section(".plt"); section != nil && section.Addr != 0 {
		offset, ok := pltStubOffsetWithStride(file.Machine, index, stride)
		if !ok {
			return 0, false
		}
		return section.Addr + offset, true
	}
	return 0, false
}

// arm64PLTStride reads the actual AArch64 .plt entry size from the section
// sizes. Standard stubs are 16 bytes; BTI-enabled ones add padding and use 24.
func arm64PLTStride(file *elf.File) (uint64, bool) {
	if file == nil || file.Machine != elf.EM_AARCH64 {
		return 0, false
	}
	plt := file.Section(".plt")
	if plt == nil || plt.Size <= 32 {
		return 0, false
	}
	var count uint64
	if sec := file.Section(".rela.plt"); sec != nil && sec.Entsize > 0 {
		count = sec.Size / sec.Entsize
	} else if sec := file.Section(".rel.plt"); sec != nil && sec.Entsize > 0 {
		count = sec.Size / sec.Entsize
	} else if sec := file.Section(".rela.plt"); sec != nil && sec.Size > 0 {
		count = sec.Size / 24
	}
	if count == 0 {
		return 0, false
	}
	return arm64PLTStrideFromSizes(plt.Size, count)
}

func arm64PLTStrideFromSizes(pltSize, relocCount uint64) (uint64, bool) {
	if pltSize <= 32 || relocCount == 0 {
		return 0, false
	}
	body := pltSize - 32
	if body%relocCount != 0 {
		return 0, false
	}
	stride := body / relocCount
	if stride != 16 && stride != 24 {
		return 0, false
	}
	return stride, true
}

// pltStubOffset returns the distance from the start of .plt to the stub of one
// relocation. The first entry follows the resolver header, whose size differs by
// architecture: one stub on x86 and PowerPC64, two on ARM, ARM64, RISC-V and
// LoongArch, and a single wide entry on s390x.
func pltStubOffset(machine elf.Machine, index int) (uint64, bool) {
	stride := uint64(16)
	switch machine {
	case elf.EM_386, elf.EM_X86_64:
	case elf.EM_ARM, elf.EM_AARCH64, elf.EM_RISCV, elf.EM_LOONGARCH:
	case elf.EM_PPC64:
		stride = 24
	case elf.EM_S390:
		stride = 32
	default:
		// The remaining architectures place their import stubs elsewhere or use a
		// layout that this formula does not describe.
		return 0, false
	}
	return pltStubOffsetWithStride(machine, index, stride)
}

func pltStubOffsetWithStride(machine elf.Machine, index int, stride uint64) (uint64, bool) {
	header := uint64(16)
	switch machine {
	case elf.EM_386, elf.EM_X86_64:
	case elf.EM_ARM, elf.EM_AARCH64, elf.EM_RISCV, elf.EM_LOONGARCH:
		header = 32
	case elf.EM_PPC64:
		header = 24
		if stride == 0 {
			stride = 24
		}
	case elf.EM_S390:
		header = 32
		if stride == 0 {
			stride = 32
		}
	default:
		return 0, false
	}
	if stride == 0 {
		return 0, false
	}
	return header + uint64(index)*stride, true
}

// armPLTEntries returns the address of every ARM PLT stub in relocation order.
// The relocation order matches the section order.
func armPLTEntries(file *elf.File) []uint64 {
	section := file.Section(".plt")
	if section == nil || section.Addr == 0 {
		return nil
	}
	data, err := section.Data()
	if err != nil {
		return nil
	}
	offsets := armPLTStubOffsets(data)
	entries := make([]uint64, 0, len(offsets))
	for _, offset := range offsets {
		entries = append(entries, section.Addr+offset)
	}
	return entries
}

// armPLTStubOffsets returns the byte offset of every ARM PLT stub in one .plt
// payload. A stub is three instructions: add ip, pc, #0; add ip, ip, #imm;
// ldr pc, [ip, #imm]. The immediate in the second instruction is the distance to
// the GOT, so the match ignores the immediate fields.
func armPLTStubOffsets(data []byte) []uint64 {
	const (
		addIPPC    = 0xe28fc000 // add ip, pc, #imm
		addIPIP    = 0xe28cc000 // add ip, ip, #imm
		loadPCPop  = 0xe5bcf000 // ldr pc, [ip, #imm]
		opcodeMask = 0xfffff000
	)
	var offsets []uint64
	for offset := 0; offset+12 <= len(data); offset += 4 {
		if binary.LittleEndian.Uint32(data[offset:])&opcodeMask != addIPPC {
			continue
		}
		if binary.LittleEndian.Uint32(data[offset+4:])&opcodeMask != addIPIP {
			continue
		}
		if binary.LittleEndian.Uint32(data[offset+8:])&opcodeMask != loadPCPop {
			continue
		}
		offsets = append(offsets, uint64(offset))
	}
	return offsets
}

func elfSymbolKind(symbol elf.Symbol) sym.SymbolKind {
	switch elf.ST_TYPE(symbol.Info) {
	case elf.STT_FUNC:
		return sym.SymbolFunction
	case elf.STT_OBJECT:
		return sym.SymbolObject
	default:
		return sym.SymbolUnknown
	}
}

// armMode reports the mode of the image entry point. A set low bit means Thumb.
// Images whose entry is ARM still carry Thumb functions, so the per-function
// boundary records the mode it discovered.
func armMode(file *elf.File) string {
	if file.Entry%2 == 1 {
		return "thumb"
	}
	return "arm"
}

const shfPPCVLE = elf.SectionFlag(0x10000000)

func hasPPCVLESection(file *elf.File) bool {
	if file == nil {
		return false
	}
	for _, sec := range file.Sections {
		if sec.Flags&elf.SHF_EXECINSTR != 0 && sec.Flags&shfPPCVLE != 0 {
			return true
		}
	}
	return false
}

const (
	emBPF        = elf.Machine(247)
	emSBPF       = elf.Machine(263)
	emXtensa     = elf.Machine(94)
	emTriCore    = elf.Machine(44)
	emSW64       = elf.Machine(0x9916)
	emCSKY       = elf.Machine(252)
	emV850       = elf.Machine(87)
	emRH850      = elf.Machine(219)
	emARCCompact = elf.Machine(93)
	emARCv2      = elf.Machine(195)
	emHexagon    = elf.Machine(164)
	emTIC6000    = elf.Machine(140)
)

func elfMachineName(machine elf.Machine) string {
	switch machine {
	case emSBPF:
		return "EM_SBPF"
	case emSW64:
		return "EM_SW_64"
	case emCSKY:
		return "EM_CSKY"
	case emRH850:
		return "EM_RH850"
	case emARCv2:
		return "EM_ARC_COMPACT2"
	case emHexagon:
		return "EM_HEXAGON"
	case emTIC6000:
		return "EM_TI_C6000"
	default:
		return machine.String()
	}
}

func elfArchitectureForFile(file *elf.File, bits int) core.Architecture {
	if file == nil {
		return core.ArchUnknown
	}
	if file.Machine == emSBPF {
		return core.ArchSBPF
	}
	if file.Machine == emBPF {
		if isSolanaSBPF(file) {
			return core.ArchSBPF
		}
		return core.ArchBPF
	}
	return elfArchitecture(file.Machine, bits)
}

// isSolanaSBPF distinguishes legacy Solana BPF (sBPF v0/v1, which reuses
// EM_BPF=247) from standard Linux/RFC 9669 eBPF objects so the two dialects
// and calling conventions are never conflated.
func isSolanaSBPF(file *elf.File) bool {
	if file == nil {
		return false
	}
	if file.Machine == emSBPF {
		return true
	}
	if file.Machine != emBPF {
		return false
	}
	// Solana sBPF programs are linked as ET_DYN shared objects with a dynamic
	// table or SBPF version flags, whereas standard eBPF objects are ET_REL.
	if file.Type == elf.ET_DYN {
		return true
	}
	if file.Section(".dynamic") != nil {
		return true
	}
	if syms, err := file.Symbols(); err == nil {
		for _, s := range syms {
			if strings.HasPrefix(s.Name, "sol_") || s.Name == "entrypoint" {
				return true
			}
		}
	}
	if dynSyms, err := file.DynamicSymbols(); err == nil {
		for _, s := range dynSyms {
			if strings.HasPrefix(s.Name, "sol_") || s.Name == "entrypoint" {
				return true
			}
		}
	}
	return false
}

func elfArchitecture(machine elf.Machine, bits int) core.Architecture {
	switch machine {
	case elf.EM_X86_64:
		return core.ArchAMD64
	case elf.EM_386:
		return core.Arch386
	case elf.EM_AARCH64:
		return core.ArchARM64
	case elf.EM_ARM:
		return core.ArchARM
	case elf.EM_RISCV:
		if bits == 64 {
			return core.ArchRISCV64
		}
		return core.ArchRISCV32
	case elf.EM_MIPS:
		if bits == 64 {
			return core.ArchMIPS64
		}
		return core.ArchMIPS
	case elf.EM_PPC:
		return core.ArchPPC
	case elf.EM_PPC64:
		return core.ArchPPC64
	case elf.EM_S390:
		return core.ArchS390X
	case elf.EM_LOONGARCH:
		return core.ArchLOONG64
	case emBPF:
		return core.ArchBPF
	case emSBPF:
		return core.ArchSBPF
	case emXtensa:
		return core.ArchXtensa
	case emTriCore:
		return core.ArchTriCore
	case emSW64:
		return core.ArchSW64
	case emCSKY:
		return core.ArchCSKY
	case emV850, emRH850:
		return core.ArchV850
	case emARCCompact, emARCv2:
		return core.ArchARC
	case emHexagon:
		return core.ArchHexagon
	case emTIC6000:
		return core.ArchTMS320C6x
	default:
		return core.ArchUnknown
	}
}

func elfOS(abi elf.OSABI) core.OperatingSystem {
	switch abi {
	case elf.ELFOSABI_LINUX:
		return core.OSLinux
	case elf.ELFOSABI_FREEBSD:
		return core.OSFreeBSD
	case elf.ELFOSABI_NETBSD:
		return core.OSNetBSD
	case elf.ELFOSABI_OPENBSD:
		return core.OSOpenBSD
	case elf.ELFOSABI_SOLARIS:
		return core.OSSolaris
	default:
		// System V, HP-UX, Standalone and unknown ABIs do not identify an OS.
		return core.OSUnknown
	}
}

// inferELFOS reads the OS markers Linux toolchains emit when OSABI stays
// ELFOSABI_NONE. A GNU ABI-tag note names the OS outright. Otherwise an
// executable or shared object with a program interpreter is a Linux user-space
// image: the interpreter path is only present when the kernel is asked to load
// a dynamic loader. Relocatable objects and core files have neither marker, so
// they stay unknown rather than being assumed to target the host OS.
func inferELFOS(file *elf.File) core.OperatingSystem {
	for _, section := range file.Sections {
		if section.Name != ".note.ABI-tag" {
			continue
		}
		data, err := section.Data()
		if err != nil {
			continue
		}
		if os, ok := gnuABITagOS(data, file.ByteOrder); ok {
			return os
		}
	}
	if file.Type != elf.ET_EXEC && file.Type != elf.ET_DYN {
		return core.OSUnknown
	}
	if elfInterpreter(file) != "" {
		return core.OSLinux
	}
	return core.OSUnknown
}

// elfInterpreter returns the PT_INTERP string, falling back to the .interp
// section when the program header table was stripped.
func elfInterpreter(file *elf.File) string {
	for _, prog := range file.Progs {
		if prog.Type != elf.PT_INTERP || prog.Filesz == 0 {
			continue
		}
		size := prog.Filesz
		if size > 4096 {
			size = 4096
		}
		data := make([]byte, size)
		if _, err := prog.ReadAt(data, 0); err == nil {
			return strings.TrimRight(string(data), "\x00")
		}
	}
	if section := file.Section(".interp"); section != nil {
		if data, err := section.Data(); err == nil {
			return strings.TrimRight(string(data), "\x00")
		}
	}
	return ""
}

// gnuABITagOS parses the notes in a .note.ABI-tag section and returns the OS
// named by NT_GNU_ABI_TAG. A valid note with an OS this package cannot map
// returns (OSUnknown, true): the note is authoritative, so the interpreter
// must not override it. A malformed note returns ok=false so the caller can
// try the next marker.
func gnuABITagOS(data []byte, order binary.ByteOrder) (core.OperatingSystem, bool) {
	const ntGNUABITag = 1
	for len(data) >= 12 {
		namesz := uint64(order.Uint32(data[0:4]))
		descsz := uint64(order.Uint32(data[4:8]))
		typ := order.Uint32(data[8:12])
		nameEnd := (12 + namesz + 3) &^ 3
		descStart := nameEnd
		descEnd := (descStart + descsz + 3) &^ 3
		if nameEnd > uint64(len(data)) || descEnd > uint64(len(data)) {
			return core.OSUnknown, false
		}
		name := strings.TrimRight(string(data[12:nameEnd]), "\x00")
		if typ == ntGNUABITag && name == "GNU" && descsz >= 16 {
			switch order.Uint32(data[descStart : descStart+4]) {
			case 0:
				return core.OSLinux, true
			case 2:
				return core.OSSolaris, true
			case 3:
				return core.OSFreeBSD, true
			default:
				return core.OSUnknown, true
			}
		}
		data = data[descEnd:]
	}
	return core.OSUnknown, false
}

// ELFArchitecture exposes the machine mapping for tests and callers.
func ELFArchitecture(machine elf.Machine, bits int) core.Architecture {
	return elfArchitecture(machine, bits)
}

// LoaderArchitecture is the exported spelling of the machine mapping; callers
// outside the package use this one.
func LoaderArchitecture(machine elf.Machine, bits int) core.Architecture {
	return elfArchitecture(machine, bits)
}

// parseELFHints collects the format facts an architecture boundary discoverer
// needs: executable ranges, .eh_frame, init/fini targets, PLT stubs and GOT
// resolutions. It never decodes instructions.
func parseELFHints(file *elf.File, image *core.Image, bases map[elf.SectionIndex]uint64) *core.BoundaryHints {
	return parseELFHintsWith(file, image, bases,
		elfRelocations(file, ".rela.dyn", ".rel.dyn"),
		elfRelocations(file, ".rela.plt", ".rel.plt"))
}

// elfPLTHintName names a PLT boundary. Known libc signatures keep the
// symbol name so calls resolve to typed prototypes. Unknown imports keep a
// C-safe internal name: PLT boundaries still mark the stub for lifting, and
// generic uint64_t declarations cannot conflict with standard C headers (for
// example renameat in <stdio.h>).
func elfPLTHintName(name string) string {
	if _, ok := sym.Lookup(name); ok {
		return name
	}
	var builder strings.Builder
	builder.WriteString("__reify_import_")
	for i := 0; i < len(name); i++ {
		ch := name[i]
		if ch == '_' || ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' {
			builder.WriteByte(ch)
		} else {
			builder.WriteByte('_')
		}
	}
	return builder.String()
}

func parseELFHintsWith(file *elf.File, image *core.Image, bases map[elf.SectionIndex]uint64, dynRelocs, pltRelocs []elfRelocation) *core.BoundaryHints {
	byteOrder := core.LittleEndian
	if file.ByteOrder == binary.BigEndian {
		byteOrder = core.BigEndian
	}
	hints := &core.BoundaryHints{
		ByteOrder: byteOrder,
		GOTRelocs: make(map[uint64]uint64),
	}
	if file.Machine == elf.EM_PPC64 && file.ByteOrder == binary.LittleEndian {
		// ELFv2 keeps a local entry point eight bytes past the global one, and a
		// local call targets it.
		hints.LocalEntryOffset = 8
	}
	for index, section := range file.Sections {
		if section.Flags&elf.SHF_EXECINSTR == 0 || section.FileSize == 0 {
			continue
		}
		// A relocatable object records no addresses, so the region address has
		// to be the one the layout assigned. Using the raw header value would
		// put every executable section at zero and a lookup by address would
		// then find the wrong section.
		address := section.Addr
		if base, ok := bases[elf.SectionIndex(index)]; ok && address == 0 {
			address = base
		}
		hints.ExecSections = append(hints.ExecSections, core.Region{
			Address: address,
			Offset:  section.Offset,
			Size:    section.FileSize,
		})
		// The ARM linker emits the PLT and the init stub in ARM mode even when
		// the rest of the image is Thumb. Record that so the boundary scanner
		// decodes each range with the right decoder.
		if file.Machine == elf.EM_ARM && (section.Name == ".plt" || section.Name == ".init" || section.Name == ".plt.sec") {
			hints.ModeRegions = append(hints.ModeRegions, core.ModeRegion{
				Region: core.Region{Address: address, Offset: section.Offset, Size: section.FileSize},
				Mode:   "arm",
			})
		}
		if file.Machine == elf.EM_PPC && section.Flags&shfPPCVLE != 0 {
			hints.DefaultMode = "vle"
			hints.ModeRegions = append(hints.ModeRegions, core.ModeRegion{
				Region: core.Region{Address: address, Offset: section.Offset, Size: section.FileSize},
				Mode:   "vle",
			})
		}
	}
	if section := file.Section(".eh_frame"); section != nil && section.FileSize > 0 {
		if data, err := section.Data(); err == nil {
			hints.EHFrame = data
			hints.EHFrameAddr = section.Addr
		}
	}
	if file.Machine == elf.EM_ARM {
		parseARMExidx(file, bases, hints)
	}

	wordSize := uint64(8)
	if file.Class == elf.ELFCLASS32 {
		wordSize = 4
	}
	type initArraySection struct {
		sec  *elf.Section
		data []byte
	}
	var initArrays []initArraySection
	for _, name := range []string{".init_array", ".fini_array"} {
		section := file.Section(name)
		if section == nil || section.FileSize < wordSize {
			continue
		}
		data, err := section.Data()
		if err != nil {
			continue
		}
		initArrays = append(initArrays, initArraySection{sec: section, data: data})
	}

	dynamicSymbols, _ := file.DynamicSymbols()
	var initRelocTargets map[uint64]uint64
	if len(initArrays) > 0 {
		initRelocTargets = make(map[uint64]uint64, 8)
		inInitArray := func(addr uint64) bool {
			for _, item := range initArrays {
				if addr >= item.sec.Addr && addr < item.sec.Addr+item.sec.FileSize {
					return true
				}
			}
			return false
		}
		for _, list := range [][]elfRelocation{dynRelocs, pltRelocs} {
			for _, relocation := range list {
				if !inInitArray(relocation.offset) {
					continue
				}
				if target, ok := elfSingleRelocationTarget(file, relocation, dynamicSymbols); ok {
					initRelocTargets[relocation.offset] = target
				}
			}
		}
	}
	for _, item := range initArrays {
		section := item.sec
		data := item.data
		for offset := uint64(0); offset+wordSize <= uint64(len(data)); offset += wordSize {
			var address uint64
			if wordSize == 4 {
				address = uint64(file.ByteOrder.Uint32(data[offset:]))
			} else {
				address = file.ByteOrder.Uint64(data[offset:])
			}
			if target, ok := initRelocTargets[section.Addr+offset]; ok {
				address = target
			}
			if address != 0 {
				hints.InitTargets = append(hints.InitTargets, address)
			}
		}
	}

	var cachedARMPLT []uint64
	if file.Machine == elf.EM_ARM {
		cachedARMPLT = armPLTEntries(file)
	}
	for _, set := range []struct {
		relocations []elfRelocation
		plt         bool
	}{
		{pltRelocs, true},
		{dynRelocs, false},
	} {
		for index, relocation := range set.relocations {
			if relocation.symIndex == 0 || int(relocation.symIndex) > len(dynamicSymbols) {
				continue
			}
			symbol := dynamicSymbols[relocation.symIndex-1]
			if symbol.Name == "" {
				continue
			}
			if set.plt {
				if pltAddress, ok := elfPLTAddressCached(file, index, cachedARMPLT); ok {
					hints.PLTTargets = append(hints.PLTTargets, core.PLTEntry{Address: pltAddress, Name: elfPLTHintName(symbol.Name)})
					hints.GOTRelocs[relocation.offset] = pltAddress
				}
				continue
			}
			if target, ok := elfSingleRelocationTarget(file, relocation, dynamicSymbols); ok {
				hints.GOTRelocs[relocation.offset] = target
			}
		}
	}
	return hints
}

func elfSingleRelocationTarget(file *elf.File, relocation elfRelocation, dynamicSymbols []elf.Symbol) (uint64, bool) {
	var target int64
	if file.Class == elf.ELFCLASS32 {
		target = int64(int32(relocation.addend))
	} else {
		target = int64(relocation.addend)
	}
	if relocation.symIndex > 0 && int(relocation.symIndex) <= len(dynamicSymbols) {
		symbol := dynamicSymbols[relocation.symIndex-1]
		if symbol.Section != elf.SHN_UNDEF {
			target += int64(symbol.Value)
		}
	}
	if target > 0 {
		return uint64(target), true
	}
	return 0, false
}

// elfRelocationTargets maps a relocated slot to its resolved image address.
func elfRelocationTargets(file *elf.File) map[uint64]uint64 {
	return elfRelocationTargetsWith(file,
		elfRelocations(file, ".rela.dyn", ".rel.dyn"),
		elfRelocations(file, ".rela.plt", ".rel.plt"))
}

func elfRelocationTargetsWith(file *elf.File, dynRelocs, pltRelocs []elfRelocation) map[uint64]uint64 {
	result := make(map[uint64]uint64)
	dynamicSymbols, _ := file.DynamicSymbols()
	for _, list := range [][]elfRelocation{dynRelocs, pltRelocs} {
		for _, relocation := range list {
			var target int64
			if file.Class == elf.ELFCLASS32 {
				target = int64(int32(relocation.addend))
			} else {
				target = int64(relocation.addend)
			}
			if relocation.symIndex > 0 && int(relocation.symIndex) <= len(dynamicSymbols) {
				symbol := dynamicSymbols[relocation.symIndex-1]
				if symbol.Section != elf.SHN_UNDEF {
					target += int64(symbol.Value)
				}
			}
			if target > 0 {
				result[relocation.offset] = uint64(target)
			}
		}
	}
	return result
}

// relativeRelocations lists the value the dynamic linker writes at an address. A
// relative relocation carries no symbol: the addend is the address to write. A
// symbolic relocation writes symbol+addend; the symbol may be defined in this
// image (a vtable, a typeinfo record) or imported (the typeinfo kind vtable), so
// the name is kept even when the address is only known at load time. A
// position-independent image leaves zero in the file, so a reader that ignores
// these entries sees an empty slot where a pointer is.
func relativeRelocations(ctx context.Context, file *elf.File) []core.Relocation {
	return relativeRelocationsWith(ctx, file,
		elfRelocations(file, ".rela.dyn", ".rel.dyn"),
		elfRelocations(file, ".rela.plt", ".rel.plt"))
}

func relativeRelocationsWith(ctx context.Context, file *elf.File, dynRelocs, pltRelocs []elfRelocation) []core.Relocation {
	result := make([]core.Relocation, 0, len(dynRelocs)+len(pltRelocs))
	dynamicSymbols, _ := file.DynamicSymbols()
	for _, list := range [][]elfRelocation{dynRelocs, pltRelocs} {
		for _, relocation := range list {
			entry := core.Relocation{
				Address:   relocation.offset,
				Value:     relocation.addend,
				Addend:    int64(relocation.addend),
				HasAddend: true,
				HasValue:  true,
				State:     core.RelocStateResolved,
				Width:     elfRelocationFieldWidth(file.Machine, relocation.typeValue, file.Class),
				Type:      elfRelocationTypeName(file.Machine, relocation.typeValue),
			}
			if relocation.symIndex != 0 && int(relocation.symIndex) <= len(dynamicSymbols) {
				symbol := dynamicSymbols[relocation.symIndex-1]
				entry.Symbol = symbol.Name
				if symbol.Section == elf.SHN_UNDEF {
					// The loader resolves an imported symbol; its addend is not
					// an address this image can name.
					entry.Value = 0
					entry.HasValue = false
					entry.State = core.RelocStateUnresolved
				} else {
					entry.Value += symbol.Value
				}
			}
			result = append(result, entry)
		}
	}
	result = append(result, relrRelocations(ctx, file)...)
	return result
}

// relrRelocations decodes SHT_RELR (DT_RELR) entries. A RELR stream stores
// either a direct address (low bit clear) or a bitmap (low bit set) whose bits
// select consecutive word-sized slots after the previous address. The addend is
// the value already present in the slot, so reading the image bytes recovers
// the pointer a relative relocation would write.
func relrRelocations(ctx context.Context, file *elf.File) []core.Relocation {
	section := file.Section(".relr.dyn")
	if section == nil || section.Type != elf.SectionType(19) || section.Size == 0 {
		return nil
	}
	entrySize := uint64(8)
	if file.Class == elf.ELFCLASS32 {
		entrySize = 4
	}
	data, err := section.Data()
	if err != nil || uint64(len(data)) < entrySize {
		return nil
	}
	bitmapBits := entrySize*8 - 1 // 63 on ELF64, 31 on ELF32
	readWord := func(offset uint64) uint64 {
		if offset+entrySize > uint64(len(data)) {
			return 0
		}
		if entrySize == 4 {
			return uint64(file.ByteOrder.Uint32(data[offset:]))
		}
		return file.ByteOrder.Uint64(data[offset:])
	}
	// Pre-collect file-backed allocatable sections once and read 4/8 bytes on the
	// stack via ReadAt instead of calling candidate.Data() per slot (which would
	// re-copy multi-megabyte .data.rel.ro sections tens of thousands of times).
	var backed []*elf.Section
	for _, s := range file.Sections {
		if s.Type == elf.SHT_NOBITS || s.Addr == 0 || s.FileSize < entrySize {
			continue
		}
		backed = append(backed, s)
	}
	var lastSec *elf.Section
	const relrCacheSize = 64 << 10
	var cacheSec *elf.Section
	var cacheStart int64
	var cacheData []byte
	readSlot := func(address uint64) uint64 {
		var target *elf.Section
		if lastSec != nil && address >= lastSec.Addr && address-lastSec.Addr+entrySize <= lastSec.FileSize {
			target = lastSec
		} else {
			for _, candidate := range backed {
				if address >= candidate.Addr && address-candidate.Addr+entrySize <= candidate.FileSize {
					target = candidate
					lastSec = candidate
					break
				}
			}
		}
		if target == nil {
			return 0
		}
		off := int64(address - target.Addr)
		if cacheSec != target || off < cacheStart || off+int64(entrySize) > cacheStart+int64(len(cacheData)) {
			start := off &^ int64(relrCacheSize-1)
			size := int64(target.FileSize) - start
			if size > relrCacheSize {
				size = relrCacheSize
			}
			if size <= 0 {
				return 0
			}
			buf := make([]byte, size)
			n, readErr := target.ReadAt(buf, start)
			if readErr != nil && n < int(entrySize) {
				return 0
			}
			cacheSec, cacheStart, cacheData = target, start, buf[:n]
		}
		pos := off - cacheStart
		if pos < 0 || pos+int64(entrySize) > int64(len(cacheData)) {
			return 0
		}
		if entrySize == 4 {
			return uint64(file.ByteOrder.Uint32(cacheData[pos : pos+4]))
		}
		return file.ByteOrder.Uint64(cacheData[pos : pos+8])
	}
	var result []core.Relocation
	relType := elfRelocationTypeName(file.Machine, 8)
	add := func(address uint64) {
		if address == 0 {
			return
		}
		result = append(result, core.Relocation{
			Address:  address,
			Value:    readSlot(address),
			HasValue: true,
			State:    core.RelocStateResolved,
			Width:    uint8(entrySize),
			Type:     relType,
		})
	}
	var next uint64
	for offset := uint64(0); offset+entrySize <= uint64(len(data)); offset += entrySize {
		if len(result)&4095 == 0 && ctx != nil && ctx.Err() != nil {
			return result
		}
		word := readWord(offset)
		if word&1 == 0 {
			next = word
			add(next)
			next += entrySize
			continue
		}
		for bit := uint64(0); bit < bitmapBits; bit++ {
			if word&(uint64(1)<<(bit+1)) == 0 {
				continue
			}
			add(next + bit*entrySize)
		}
		next += bitmapBits * entrySize
	}
	return result
}

// elfRelocationTypeName maps the common x86-64 and AArch64 relocation types to
// their readelf spelling. Other machines fall back to a numeric type so a
// caller can still group entries.
func elfRelocationTypeName(machine elf.Machine, value uint32) string {
	switch machine {
	case elf.EM_X86_64:
		switch value {
		case 0:
			return "R_X86_64_NONE"
		case 1:
			return "R_X86_64_64"
		case 2:
			return "R_X86_64_PC32"
		case 3:
			return "R_X86_64_GOT32"
		case 4:
			return "R_X86_64_PLT32"
		case 5:
			return "R_X86_64_COPY"
		case 6:
			return "R_X86_64_GLOB_DAT"
		case 7:
			return "R_X86_64_JUMP_SLOT"
		case 8:
			return "R_X86_64_RELATIVE"
		case 9:
			return "R_X86_64_GOTPCREL"
		case 10:
			return "R_X86_64_32"
		case 11:
			return "R_X86_64_32S"
		case 16:
			return "R_X86_64_DTPMOD64"
		case 17:
			return "R_X86_64_DTPOFF64"
		case 18:
			return "R_X86_64_TPOFF64"
		case 24:
			return "R_X86_64_PC64"
		case 25:
			return "R_X86_64_GOTOFF64"
		case 26:
			return "R_X86_64_GOTPC32"
		case 36:
			return "R_X86_64_TLSDESC"
		case 37:
			return "R_X86_64_IRELATIVE"
		case 41:
			return "R_X86_64_GOTPCRELX"
		case 42:
			return "R_X86_64_REX_GOTPCRELX"
		}
	case elf.EM_386:
		switch value {
		case 0:
			return "R_386_NONE"
		case 1:
			return "R_386_32"
		case 2:
			return "R_386_PC32"
		case 3:
			return "R_386_GOT32"
		case 4:
			return "R_386_PLT32"
		case 5:
			return "R_386_COPY"
		case 6:
			return "R_386_GLOB_DAT"
		case 7:
			return "R_386_JMP_SLOT"
		case 8:
			return "R_386_RELATIVE"
		case 9:
			return "R_386_GOTOFF"
		case 10:
			return "R_386_GOTPC"
		case 42:
			return "R_386_IRELATIVE"
		}
	case elf.EM_ARM:
		switch value {
		case 0:
			return "R_ARM_NONE"
		case 2:
			return "R_ARM_ABS32"
		case 3:
			return "R_ARM_REL32"
		case 20:
			return "R_ARM_COPY"
		case 21:
			return "R_ARM_GLOB_DAT"
		case 22:
			return "R_ARM_JUMP_SLOT"
		case 23:
			return "R_ARM_RELATIVE"
		case 160:
			return "R_ARM_IRELATIVE"
		}
	case elf.EM_PPC:
		switch value {
		case 0:
			return "R_PPC_NONE"
		case 1:
			return "R_PPC_ADDR32"
		case 19:
			return "R_PPC_COPY"
		case 20:
			return "R_PPC_GLOB_DAT"
		case 21:
			return "R_PPC_JMP_SLOT"
		case 22:
			return "R_PPC_RELATIVE"
		case 26:
			return "R_PPC_REL32"
		case 248:
			return "R_PPC_IRELATIVE"
		}
	case elf.EM_PPC64:
		switch value {
		case 0:
			return "R_PPC64_NONE"
		case 1:
			return "R_PPC64_ADDR32"
		case 19:
			return "R_PPC64_COPY"
		case 20:
			return "R_PPC64_GLOB_DAT"
		case 21:
			return "R_PPC64_JMP_SLOT"
		case 22:
			return "R_PPC64_RELATIVE"
		case 26:
			return "R_PPC64_REL32"
		case 38:
			return "R_PPC64_ADDR64"
		case 44:
			return "R_PPC64_REL64"
		case 248:
			return "R_PPC64_IRELATIVE"
		}
	case elf.EM_S390:
		switch value {
		case 0:
			return "R_390_NONE"
		case 4:
			return "R_390_32"
		case 5:
			return "R_390_PC32"
		case 9:
			return "R_390_COPY"
		case 10:
			return "R_390_GLOB_DAT"
		case 11:
			return "R_390_JMP_SLOT"
		case 12:
			return "R_390_RELATIVE"
		case 22:
			return "R_390_64"
		case 23:
			return "R_390_PC64"
		case 61:
			return "R_390_IRELATIVE"
		}
	case elf.EM_RISCV:
		switch value {
		case 0:
			return "R_RISCV_NONE"
		case 1:
			return "R_RISCV_32"
		case 2:
			return "R_RISCV_64"
		case 3:
			return "R_RISCV_RELATIVE"
		case 4:
			return "R_RISCV_COPY"
		case 5:
			return "R_RISCV_JUMP_SLOT"
		case 35:
			return "R_RISCV_ADD32"
		case 36:
			return "R_RISCV_ADD64"
		case 39:
			return "R_RISCV_SUB32"
		case 40:
			return "R_RISCV_SUB64"
		case 57:
			return "R_RISCV_32_PCREL"
		case 58:
			return "R_RISCV_IRELATIVE"
		}
	case elf.EM_LOONGARCH:
		switch value {
		case 0:
			return "R_LARCH_NONE"
		case 1:
			return "R_LARCH_32"
		case 2:
			return "R_LARCH_64"
		case 3:
			return "R_LARCH_RELATIVE"
		case 4:
			return "R_LARCH_COPY"
		case 5:
			return "R_LARCH_JUMP_SLOT"
		case 12:
			return "R_LARCH_IRELATIVE"
		case 99:
			return "R_LARCH_32_PCREL"
		case 109:
			return "R_LARCH_64_PCREL"
		}
	case elf.EM_AARCH64:
		switch value {
		case 0:
			return "R_AARCH64_NONE"
		case 257:
			return "R_AARCH64_ABS64"
		case 258:
			return "R_AARCH64_ABS32"
		case 1024:
			return "R_AARCH64_COPY"
		case 1025:
			return "R_AARCH64_GLOB_DAT"
		case 1026:
			return "R_AARCH64_JUMP_SLOT"
		case 1027:
			return "R_AARCH64_RELATIVE"
		case 1032:
			return "R_AARCH64_IRELATIVE"
		}
	case emHexagon:
		switch value {
		case 1:
			return "R_HEX_B22_PCREL"
		case 16:
			return "R_HEX_B32_PCREL_X"
		case 19:
			return "R_HEX_B15_PCREL_X"
		case 21:
			return "R_HEX_B9_PCREL_X"
		case 31:
			return "R_HEX_32_PCREL"
		case 65:
			return "R_HEX_6_PCREL_X"
		}
	case emBPF, emSBPF:
		switch value {
		case 0:
			return "R_BPF_NONE"
		case 1:
			return "R_BPF_64_64"
		case 2:
			return "R_BPF_64_ABS64"
		case 3:
			return "R_BPF_64_ABS32"
		case 4:
			return "R_BPF_64_NODYLD32"
		case 8:
			return "R_BPF_64_RELATIVE"
		case 10:
			return "R_BPF_64_32"
		}
	case emSW64:
		switch value {
		case 0:
			return "R_SW_64_NONE"
		case 1:
			return "R_SW_64_REFLONG"
		case 2:
			return "R_SW_64_REFQUAD"
		case 3:
			return "R_SW_64_GPREL32"
		case 4:
			return "R_SW_64_LITERAL"
		case 5:
			return "R_SW_64_LITUSE"
		case 6:
			return "R_SW_64_GPDISP"
		case 7:
			return "R_SW_64_BRADDR"
		case 8:
			return "R_SW_64_HINT"
		case 25:
			return "R_SW_64_GLOB_DAT"
		case 26:
			return "R_SW_64_JMP_SLOT"
		case 27:
			return "R_SW_64_RELATIVE"
		}
	case emCSKY:
		switch value {
		case 0:
			return "R_CKCORE_NONE"
		case 1:
			return "R_CKCORE_ADDR32"
		case 2:
			return "R_CKCORE_PCRELIMM8BY4"
		case 3:
			return "R_CKCORE_PCRELIMM11BY2"
		case 6:
			return "R_CKCORE_PCRELJSR_IMM11BY2"
		case 9:
			return "R_CKCORE_RELATIVE"
		case 10:
			return "R_CKCORE_COPY"
		case 11:
			return "R_CKCORE_GLOB_DAT"
		case 12:
			return "R_CKCORE_JUMP_SLOT"
		case 13:
			return "R_CKCORE_GOTOFF"
		case 14:
			return "R_CKCORE_GOTPC"
		case 15:
			return "R_CKCORE_GOT32"
		case 16:
			return "R_CKCORE_PLT32"
		case 26:
			return "R_CKCORE_PCREL_JSR_IMM26BY2"
		}
	}
	return fmt.Sprintf("R_%d", value)
}

func isGOTSlotReloc(relType string) bool {
	switch relType {
	case "R_X86_64_GOTPCREL", "R_X86_64_GOTPCRELX", "R_X86_64_REX_GOTPCRELX":
		return true
	default:
		return false
	}
}

func elfRelocationFieldWidth(machine elf.Machine, value uint32, class elf.Class) uint8 {
	if machine == elf.EM_X86_64 {
		switch value {
		case 0:
			return 0
		case 2, 3, 4, 9, 10, 11, 26, 41, 42:
			return 4
		case 1, 6, 7, 8, 16, 17, 18, 24, 25, 37:
			return 8
		}
	}
	if class == elf.ELFCLASS32 {
		return 4
	}
	return 8
}

// parseARMExidx extracts function entry addresses from the ARM EABI exception
// index table (.ARM.exidx, SHT_ARM_EXIDX = 0x70000001). Each 8-byte entry
// begins with a signed 31-bit PC-relative offset (prel31) pointing directly to
// a function start, allowing stripped ARM32/Thumb-2 binaries without .eh_frame
// to recover exact function boundaries.
func parseARMExidx(file *elf.File, bases map[elf.SectionIndex]uint64, hints *core.BoundaryHints) {
	const shtARMExidx = elf.SectionType(0x70000001)
	if file == nil || hints == nil || len(hints.ExecSections) == 0 {
		return
	}
	inExec := func(addr uint64) bool {
		for _, region := range hints.ExecSections {
			if addr >= region.Address && addr-region.Address < region.Size {
				return true
			}
		}
		return false
	}
	for index, section := range file.Sections {
		if section.Type != shtARMExidx && section.Name != ".ARM.exidx" {
			continue
		}
		if section.FileSize < 8 {
			continue
		}
		data, err := section.Data()
		if err != nil || len(data) < 8 {
			continue
		}
		secAddr := section.Addr
		if base, ok := bases[elf.SectionIndex(index)]; ok && secAddr == 0 {
			secAddr = base
		}
		for off := uint64(0); off+8 <= uint64(len(data)); off += 8 {
			raw := file.ByteOrder.Uint32(data[off : off+4])
			// Sign-extend 31-bit prel31 offset relative to the address of the word itself.
			rel := int32(raw<<1) >> 1
			entryAddr := secAddr + off
			target := uint64(int64(entryAddr) + int64(rel))
			if target != 0 && inExec(target&^1) {
				hints.FunctionStarts = append(hints.FunctionStarts, target)
			}
		}
	}
}
