package macho

import (
	"context"
	"debug/dwarf"
	"debug/macho"
	"encoding/binary"
	"fmt"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	sym "github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

// Loader loads Mach-O images. Thin images use their own header; universal
// (fat) images expose several architecture slices, and the loader selects one.
type Loader struct{}

var (
	_ core.Loader         = Loader{}
	_ core.ProfileLoader  = Loader{}
	_ core.ProfileChecker = Loader{}
)

const (
	machoCommandMain           = 0x80000028
	machoCommandFunctionStarts = 0x00000026
	machoSegmentText           = "__TEXT"
	machoAttrPureInstructions  = 0x80000000
	machoAttrSomeInstructions  = 0x00000400
	machoAttrDebug             = 0x02000000
	machoSymbolDebugMask       = 0xe0 // N_STAB
	machoSymbolTypeMask        = 0x0e // N_TYPE
	machoSymbolSection         = 0x0e // N_SECT
	machoSymbolExternal        = 0x01 // N_EXT
)

func (Loader) Kind() core.Format   { return core.FormatMachO }
func (Loader) Name() string        { return "Mach-O" }
func (Loader) Description() string { return core.FormatDescription(core.FormatMachO) }

// Match accepts a thin Mach-O magic, or a fat header that is structurally
// plausible. The fat magic is shared with Java class files, so the header must
// also pass fatHeaderPlausible instead of being claimed on the magic alone.
func (Loader) Match(prefix []byte) bool {
	if core.CheckFormat(prefix) == core.FormatMachO {
		return true
	}
	return fatHeaderPlausible(prefix)
}

// fatHeaderPlausible validates the fields a Java class file would not satisfy:
// a small architecture count and a known first CPU type.
func fatHeaderPlausible(prefix []byte) bool {
	if len(prefix) < 8+20 {
		return false
	}
	magic := binary.BigEndian.Uint32(prefix[:4])
	if magic != 0xcafebabe && magic != 0xcafebabf {
		return false
	}
	count := binary.BigEndian.Uint32(prefix[4:8])
	if count == 0 || count > 32 {
		return false
	}
	firstCPU := macho.Cpu(binary.BigEndian.Uint32(prefix[8:12]))
	switch firstCPU {
	case macho.Cpu386, macho.CpuAmd64, macho.CpuArm, macho.CpuArm64,
		macho.CpuPpc, macho.CpuPpc64:
		return true
	default:
		return false
	}
}

func (Loader) Check(r *core.ByteReader) (*core.CheckResult, error) {
	return (Loader{}).CheckProfile(r, core.LoadOptions{})
}

func (Loader) CheckProfile(r *core.ByteReader, options core.LoadOptions) (*core.CheckResult, error) {
	image, target, _, diagnostics, _, err := inspectMachO(r, options)
	if err != nil {
		return nil, err
	}
	return core.NewCheckResult(r, core.FormatMachO, target, image, diagnostics)
}

func (Loader) Load(ctx context.Context, r *core.ByteReader) (*core.Artifact, error) {
	return (Loader{}).LoadProfile(ctx, r, core.LoadOptions{})
}

func (Loader) LoadProfile(ctx context.Context, r *core.ByteReader, options core.LoadOptions) (*core.Artifact, error) {
	image, target, hints, diagnostics, debug, err := inspectMachO(r, options)
	if err != nil {
		return nil, err
	}
	artifact, err := core.NewArtifact(ctx, r, core.FormatMachO, target, image, diagnostics)
	if err != nil {
		return nil, err
	}
	artifact.Hints = hints
	artifact.DWARF = debug
	return artifact, nil
}

func inspectMachO(reader *core.ByteReader, options core.LoadOptions) (*core.Image, core.Target, *core.BoundaryHints, []core.Diagnostic, *dwarf.Data, error) {
	file, sliceOffset, diagnostics, err := openMachO(reader, options.Target)
	if err != nil {
		return nil, core.Target{}, nil, nil, nil, err
	}
	defer file.Close()
	bits := 32
	if file.Magic == macho.Magic64 {
		bits = 64
	}
	target := core.Target{
		OS:           core.OSDarwin,
		Architecture: machoArchitecture(file.Cpu),
		Bits:         bits,
		ByteOrder:    core.ByteOrderOf(file.ByteOrder),
		ABI:          "macho",
		Machine:      fmt.Sprintf("%s/subcpu-0x%x", file.Cpu, file.SubCpu),
	}
	image := &core.Image{ObjectType: file.Type.String(), Sections: make([]core.Section, 0, len(file.Sections))}
	var hints *core.BoundaryHints
	if !options.SkipHints {
		hints = &core.BoundaryHints{}
	}
	textAddress, textOffset := uint64(0), uint64(0)
	var entry *uint64
	// Pass 1: locate __TEXT first so LC_MAIN, LC_FUNCTION_STARTS and chained
	// fixups work regardless of load-command order. It is also the Mach-O image
	// base that runtime-offset fixup pointers are relative to.
	for _, load := range file.Loads {
		if segment, ok := load.(*macho.Segment); ok && segment.Name == machoSegmentText && textAddress == 0 {
			textAddress, textOffset = segment.Addr, segment.Offset
		}
	}
	image.Base = textAddress
	for _, load := range file.Loads {
		raw := load.Raw()
		if len(raw) < 8 {
			continue
		}
		command := file.ByteOrder.Uint32(raw[:4])
		switch command {
		case machoCommandMain:
			if len(raw) >= 16 {
				offset := file.ByteOrder.Uint64(raw[8:16])
				if textAddress != 0 && offset >= textOffset {
					value := textAddress + offset - textOffset
					entry = &value
				}
			}
		case machoCommandFunctionStarts:
			if hints != nil && len(raw) >= 16 {
				dataOffset := file.ByteOrder.Uint32(raw[8:12])
				dataSize := file.ByteOrder.Uint32(raw[12:16])
				if data, err := reader.Bytes(sliceOffset+uint64(dataOffset), uint64(dataSize)); err == nil {
					hints.FunctionStarts = parseMachOFunctionStarts(data, textAddress)
				}
			}
		}
	}
	image.Entry = entry
	for _, section := range file.Sections {
		fileSize := section.Size
		// Mach-O SECTION_TYPE: S_ZEROFILL, S_GB_ZEROFILL and
		// S_THREAD_LOCAL_ZEROFILL have no file payload.
		switch section.Flags & 0xff {
		case 0x01, 0x0c, 0x12:
			fileSize = 0
		}
		image.Sections = append(image.Sections, core.Section{
			Name:           section.Seg + "," + section.Name,
			FileOffset:     sliceOffset + uint64(section.Offset),
			FileSize:       fileSize,
			VirtualAddress: section.Addr,
			MemorySize:     section.Size,
			Flags:          uint64(section.Flags),
			Writable:       strings.HasPrefix(section.Seg, "__DATA"),
			Alloc:          section.Addr != 0,
		})
		if fileSize == 0 {
			continue
		}
		if hints != nil && section.Seg == machoSegmentText && section.Name == "__eh_frame" && len(hints.EHFrame) == 0 {
			if data, err := reader.Bytes(sliceOffset+uint64(section.Offset), fileSize); err == nil {
				hints.EHFrame = data
				hints.EHFrameAddr = section.Addr
			}
		}
		if hints != nil && section.Flags&(machoAttrPureInstructions|machoAttrSomeInstructions) != 0 {
			hints.ExecSections = append(hints.ExecSections, core.Region{
				Address: section.Addr,
				Offset:  sliceOffset + uint64(section.Offset),
				Size:    fileSize,
			})
		}
	}
	if !options.SkipSymbols && file.Symtab != nil {
		// Count first so the large symbol slice grows once instead of
		// repeatedly reallocating on large Swift images.
		count := 0
		for i := range file.Symtab.Syms {
			item := &file.Symtab.Syms[i]
			if item.Type&machoSymbolDebugMask != 0 || item.Type&machoSymbolTypeMask != machoSymbolSection {
				continue
			}
			// N_SECT uses a one-based section ordinal. A function can start at
			// address zero in a relocatable object, and a data symbol can name
			// a zero-filled section with no bytes in the file.
			if item.Sect == 0 || int(item.Sect) > len(image.Sections) {
				continue
			}
			section := &image.Sections[int(item.Sect)-1]
			if section.Flags&machoAttrDebug != 0 || item.Value < section.VirtualAddress || item.Value-section.VirtualAddress >= section.MemorySize {
				continue
			}
			if strings.TrimPrefix(item.Name, "_") == "" || isAssemblerTempSymbol(*item) {
				continue
			}
			count++
		}
		if count > 0 {
			image.Symbols = make([]sym.Symbol, 0, len(image.Symbols)+count)
		}
		for i := range file.Symtab.Syms {
			item := file.Symtab.Syms[i]
			if item.Type&machoSymbolDebugMask != 0 || item.Type&machoSymbolTypeMask != machoSymbolSection {
				continue
			}
			// N_SECT uses a one-based section ordinal. A function can start at
			// address zero in a relocatable object, and a data symbol can name
			// a zero-filled section with no bytes in the file.
			if item.Sect == 0 || int(item.Sect) > len(image.Sections) {
				continue
			}
			section := &image.Sections[int(item.Sect)-1]
			if section.Flags&machoAttrDebug != 0 || item.Value < section.VirtualAddress || item.Value-section.VirtualAddress >= section.MemorySize {
				continue
			}
			name := strings.TrimPrefix(item.Name, "_")
			if name == "" || isAssemblerTempSymbol(item) {
				continue
			}
			kind := sym.SymbolObject
			addr := item.Value
			if section.FileSize > 0 && section.Flags&(machoAttrPureInstructions|machoAttrSomeInstructions) != 0 {
				kind = sym.SymbolFunction
				// Mach-O marks 32-bit ARM Thumb functions via N_ARM_THUMB_DEF (0x0008)
				// in n_desc rather than setting bit 0 of n_value. Set bit 0 so ARM
				// boundary discovery recognizes Thumb mode uniformly with ELF.
				const machoNArmThumbDef = 0x0008
				if target.Architecture == core.ArchARM && item.Desc&machoNArmThumbDef != 0 {
					addr |= 1
				}
			}
			image.Symbols = append(image.Symbols, sym.Symbol{
				Name:    name,
				Address: addr,
				Kind:    kind,
			})
		}
	}
	if !options.SkipSymbols {
		if imported, err := file.ImportedSymbols(); err == nil {
			for _, name := range imported {
				image.Symbols = append(image.Symbols, sym.Symbol{
					Name:     strings.TrimPrefix(name, "_"),
					Kind:     sym.SymbolUnknown,
					Imported: true,
				})
			}
		}
	}
	if !options.SkipRelocations || !options.SkipSymbols {
		resolveMachOImportsAndStubs(file, reader, sliceOffset, target, image, !options.SkipSymbols, !options.SkipRelocations)
	}
	if !options.SkipRelocations {
		image.Relocations = append(image.Relocations, machoCodeRelocations(file, image.Sections)...)
	}
	if entry == nil {
		diagnostics = append(diagnostics, core.Diagnostic{
			Code:    "entry-point-unavailable",
			Message: "Mach-O LC_MAIN did not provide a usable entry point",
		})
	}
	var debug *dwarf.Data
	if !options.SkipDebug {
		debug = dwarfSections(file)
	}
	return image, target, hints, diagnostics, debug, nil
}

// machoCodeRelocations records the relocations that rewrite an executable
// section. Before linking a branch displacement is zero, so the call site keeps
// the symbol name instead of an address the consumer cannot decode.
func machoCodeRelocations(file *macho.File, sections []core.Section) []core.Relocation {
	if file.Symtab == nil || len(file.Symtab.Syms) == 0 {
		return nil
	}
	var result []core.Relocation
	for index, section := range file.Sections {
		if index >= len(sections) || len(section.Relocs) == 0 {
			continue
		}
		if section.Flags&(machoAttrPureInstructions|machoAttrSomeInstructions) == 0 {
			continue
		}
		base := sections[index].VirtualAddress
		for _, relocation := range section.Relocs {
			if !relocation.Extern || relocation.Scattered {
				continue
			}
			position := int(relocation.Value)
			if position < 0 || position >= len(file.Symtab.Syms) {
				continue
			}
			symbol := file.Symtab.Syms[position]
			name := strings.TrimPrefix(symbol.Name, "_")
			if name == "" {
				continue
			}
			value := uint64(0)
			if symbol.Sect != 0 {
				value = symbol.Value
			}
			result = append(result, core.Relocation{
				Address: base + uint64(relocation.Addr),
				Value:   value,
				Symbol:  name,
			})
		}
	}
	return result
}

// dwarfSections collects the __debug_* sections. The object file stores DWARF
// in a __DWARF segment, and a linked image may omit it entirely; both cases
// return nil rather than an error.
func dwarfSections(file *macho.File) *dwarf.Data {
	sections := make(map[string][]byte)
	for _, section := range file.Sections {
		if !strings.HasPrefix(section.Name, "__debug_") {
			continue
		}
		data, err := section.Data()
		if err != nil || len(data) == 0 {
			continue
		}
		sections[strings.TrimPrefix(section.Name, "__debug_")] = data
	}
	debug, err := core.DwarfFromSections(sections)
	if err != nil {
		return nil
	}
	return debug
}

// LLVM emits local Mach-O labels named ltmpN, including section anchors that
// can share a function's address. Use the raw name to preserve source
// symbols such as _ltmp29.
func isAssemblerTempSymbol(item macho.Symbol) bool {
	suffix, ok := strings.CutPrefix(item.Name, "ltmp")
	return item.Type&machoSymbolExternal == 0 && ok && suffix != "" &&
		strings.Trim(suffix, "0123456789") == ""
}

// openMachO opens a thin or a universal image. A universal image exposes one
// slice per architecture; the loader picks ARM64 first, then AMD64, then the
// first slice, and returns the slice's file offset for all later reads.
type fatSlice struct {
	cpu    macho.Cpu
	offset uint64
	size   uint64
}

// readFatSlices parses only the universal header table. Reading every slice
// through debug/macho's FatFile parses all symbol tables and load commands,
// which is wasted work when only one architecture is selected.
func readFatSlices(reader *core.ByteReader) ([]fatSlice, error) {
	header, err := reader.Bytes(0, 8)
	if err != nil {
		return nil, err
	}
	magic := binary.BigEndian.Uint32(header[:4])
	count := binary.BigEndian.Uint32(header[4:8])
	entrySize := uint64(20)
	if magic == 0xcafebabf {
		entrySize = 32
	} else if magic != 0xcafebabe {
		return nil, fmt.Errorf("invalid universal Mach-O magic 0x%x", magic)
	}
	if count == 0 || count > 32 {
		return nil, fmt.Errorf("universal Mach-O has invalid slice count %d", count)
	}
	if err := reader.CheckRange(8, uint64(count)*entrySize); err != nil {
		return nil, err
	}
	table, err := reader.Bytes(8, uint64(count)*entrySize)
	if err != nil {
		return nil, err
	}
	out := make([]fatSlice, 0, count)
	for i := uint32(0); i < count; i++ {
		base := uint64(i) * entrySize
		cpu := macho.Cpu(binary.BigEndian.Uint32(table[base : base+4]))
		var offset, size uint64
		if entrySize == 32 {
			offset = binary.BigEndian.Uint64(table[base+8 : base+16])
			size = binary.BigEndian.Uint64(table[base+16 : base+24])
		} else {
			offset = uint64(binary.BigEndian.Uint32(table[base+8 : base+12]))
			size = uint64(binary.BigEndian.Uint32(table[base+12 : base+16]))
		}
		if err := reader.CheckRange(offset, size); err != nil {
			return nil, err
		}
		out = append(out, fatSlice{cpu: cpu, offset: offset, size: size})
	}
	return out, nil
}

func selectFatSlice(slices []fatSlice, target core.TargetOverrides) (fatSlice, error) {
	if len(slices) == 0 {
		return fatSlice{}, fmt.Errorf("universal Mach-O image has no slices")
	}
	if wantCPU, requested := normalizeRequestedMachOCPU(target.Arch); requested {
		for _, slice := range slices {
			if slice.cpu == wantCPU {
				return slice, nil
			}
		}
		return fatSlice{}, fmt.Errorf("universal Mach-O image has no slice matching requested arch %q", target.Arch)
	}
	var arm64, amd64 *fatSlice
	for i := range slices {
		slice := &slices[i]
		switch slice.cpu {
		case macho.CpuArm64:
			if arm64 == nil {
				arm64 = slice
			}
		case macho.CpuAmd64:
			if amd64 == nil {
				amd64 = slice
			}
		}
	}
	if arm64 != nil {
		return *arm64, nil
	}
	if amd64 != nil {
		return *amd64, nil
	}
	return slices[0], nil
}

func openMachO(reader *core.ByteReader, target core.TargetOverrides) (*macho.File, uint64, []core.Diagnostic, error) {
	if core.CheckFormat(prefixOf(reader)) != core.FormatMachO {
		slices, err := readFatSlices(reader)
		if err != nil {
			return nil, 0, nil, err
		}
		arch, err := selectFatSlice(slices, target)
		if err != nil {
			return nil, 0, nil, err
		}
		view, err := reader.Slice(arch.offset, arch.size)
		if err != nil {
			return nil, 0, nil, err
		}
		file, err := macho.NewFile(view)
		if err != nil {
			return nil, 0, nil, err
		}
		return file, arch.offset, []core.Diagnostic{{
			Code:    "fat-slice-selected",
			Message: fmt.Sprintf("selected the %s slice at file offset 0x%x from %d slices", arch.cpu, arch.offset, len(slices)),
		}}, nil
	}
	file, err := macho.NewFile(reader)
	if err != nil {
		return nil, 0, nil, err
	}
	return file, 0, nil, nil
}

func prefixOf(reader *core.ByteReader) []byte {
	size := uint64(core.ProbeSize)
	if uint64(reader.Size()) < size {
		size = uint64(reader.Size())
	}
	prefix, err := reader.Bytes(0, size)
	if err != nil {
		return nil
	}
	return prefix
}

// selectFatArch selects the requested architecture slice from a universal
// Mach-O image, or prefers ARM64, then AMD64, then the first slice when no
// explicit architecture override is given.
func selectFatArch(fat *macho.FatFile, target core.TargetOverrides) (*macho.FatArch, error) {
	if wantCPU, requested := normalizeRequestedMachOCPU(target.Arch); requested {
		for index := range fat.Arches {
			arch := &fat.Arches[index]
			if wantCPU != 0 && arch.Cpu == wantCPU {
				return arch, nil
			}
		}
		return nil, fmt.Errorf("universal Mach-O image has no slice matching requested arch %q", target.Arch)
	}
	var arm64, amd64 *macho.FatArch
	for index := range fat.Arches {
		arch := &fat.Arches[index]
		switch arch.Cpu {
		case macho.CpuArm64:
			if arm64 == nil {
				arm64 = arch
			}
		case macho.CpuAmd64:
			if amd64 == nil {
				amd64 = arch
			}
		}
	}
	switch {
	case arm64 != nil:
		return arm64, nil
	case amd64 != nil:
		return amd64, nil
	case len(fat.Arches) > 0:
		return &fat.Arches[0], nil
	default:
		return nil, fmt.Errorf("universal Mach-O image has no slices")
	}
}

func normalizeRequestedMachOCPU(arch core.Architecture) (macho.Cpu, bool) {
	switch strings.ToLower(strings.TrimSpace(string(arch))) {
	case "":
		return 0, false
	case "amd64", "x86_64", "x86-64", "x64":
		return macho.CpuAmd64, true
	case "arm64", "aarch64":
		return macho.CpuArm64, true
	case "386", "i386", "x86":
		return macho.Cpu386, true
	case "arm", "arm32":
		return macho.CpuArm, true
	case "ppc":
		return macho.CpuPpc, true
	case "ppc64":
		return macho.CpuPpc64, true
	default:
		return 0, true
	}
}

func parseMachOFunctionStarts(data []byte, base uint64) []uint64 {
	var result []uint64
	address := base
	for index := 0; index < len(data) && data[index] != 0; {
		delta, next := readULEB128(data[index:])
		if next <= 0 {
			break
		}
		index += next
		address += delta
		if address != 0 {
			result = append(result, address)
		}
	}
	return result
}

func readULEB128(data []byte) (uint64, int) {
	var value uint64
	var shift uint
	for index, current := range data {
		value |= uint64(current&0x7f) << shift
		if current&0x80 == 0 {
			return value, index + 1
		}
		shift += 7
		if shift >= 64 {
			return 0, 0
		}
	}
	return 0, 0
}

func machoArchitecture(cpu macho.Cpu) core.Architecture {
	switch cpu {
	case macho.CpuAmd64:
		return core.ArchAMD64
	case macho.Cpu386:
		return core.Arch386
	case macho.CpuArm64:
		return core.ArchARM64
	case macho.CpuArm:
		return core.ArchARM
	case macho.CpuPpc:
		return core.ArchPPC
	case macho.CpuPpc64:
		return core.ArchPPC64
	default:
		return core.ArchUnknown
	}
}
