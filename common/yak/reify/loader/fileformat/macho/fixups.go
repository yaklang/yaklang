package macho

import (
	"debug/macho"
	"encoding/binary"
	"sort"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	sym "github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

const (
	machoCommandDyldChainedFixups = 0x80000034

	machoSectionTypeMask          = 0xff
	machoSecNonLazySymbolPointers = 0x06
	machoSecLazySymbolPointers    = 0x07
	machoSecSymbolStubs           = 0x08

	dyldChainedImportFormatStandard = 1
	dyldChainedImportFormatAddend   = 2
	dyldChainedImportFormatAddend64 = 3

	dyldChainedPtrARM64E           = 1
	dyldChainedPtr64               = 2
	dyldChainedPtr64Offset         = 6
	dyldChainedPtrARM64EUserland   = 9
	dyldChainedPtrARM64EUserland24 = 12
)

type machoSegmentSpan struct {
	fileOff uint64
	fileSz  uint64
	vmAddr  uint64
	vmSize  uint64
}

// resolveMachOImportsAndStubs resolves bound imports and stub/GOT addresses
// from both LC_DYSYMTAB indirect symbol tables and LC_DYLD_CHAINED_FIXUPS.
// All binary reads are strictly bounds-checked against reader.Size().
func resolveMachOImportsAndStubs(
	file *macho.File,
	reader *core.ByteReader,
	sliceOffset uint64,
	target core.Target,
	image *core.Image,
	hints *core.BoundaryHints,
) {
	if file == nil || reader == nil || image == nil {
		return
	}
	boundBySlot := make(map[uint64]string)
	chainedBound := make(map[uint64]bool)
	rebasedBySlot := make(map[uint64]uint64)
	stubSyms := make(map[uint64]string)

	// 0. Extract raw reserved1/reserved2 fields per section from LC_SEGMENT / LC_SEGMENT_64.
	type secReserved struct{ r1, r2 uint32 }
	reserved := extractMachOSectionReserved(file)
	_ = secReserved{}

	// 1. LC_DYSYMTAB indirect symbol table (classic Mach-O stubs and GOT pointers).
	if file.Dysymtab != nil && file.Symtab != nil && len(file.Dysymtab.IndirectSyms) > 0 && len(file.Symtab.Syms) > 0 {
		indirect := file.Dysymtab.IndirectSyms
		syms := file.Symtab.Syms
		for _, sec := range file.Sections {
			secType := sec.Flags & machoSectionTypeMask
			if secType != machoSecSymbolStubs && secType != machoSecNonLazySymbolPointers && secType != machoSecLazySymbolPointers {
				continue
			}
			rv := reserved[sec.Seg+","+sec.Name]
			entrySize := uint64(target.Bits / 8)
			if entrySize == 0 {
				entrySize = 8
			}
			if secType == machoSecSymbolStubs {
				if rv.r2 == 0 {
					continue
				}
				entrySize = uint64(rv.r2)
			}
			if entrySize == 0 || sec.Size < entrySize {
				continue
			}
			count := sec.Size / entrySize
			first := uint64(rv.r1)
			for i := uint64(0); i < count; i++ {
				if first+i >= uint64(len(indirect)) {
					break
				}
				symIdx := indirect[first+i]
				// Skip INDIRECT_SYMBOL_LOCAL (0x80000000) / ABS (0x40000000).
				if symIdx&0xc0000000 != 0 || int(symIdx) >= len(syms) {
					continue
				}
				name := strings.TrimPrefix(syms[symIdx].Name, "_")
				if name == "" {
					continue
				}
				addr := sec.Addr + i*entrySize
				if secType == machoSecSymbolStubs {
					stubSyms[addr] = name
				} else {
					boundBySlot[addr] = name
				}
			}
		}
	}

	// 2. LC_DYLD_CHAINED_FIXUPS (modern ld64/lld Mach-O binaries).
	var segs []machoSegmentSpan
	for _, load := range file.Loads {
		if seg, ok := load.(*macho.Segment); ok {
			segs = append(segs, machoSegmentSpan{
				fileOff: seg.Offset,
				fileSz:  seg.Filesz,
				vmAddr:  seg.Addr,
				vmSize:  seg.Memsz,
			})
		}
	}
	for _, load := range file.Loads {
		raw := load.Raw()
		if len(raw) < 16 {
			continue
		}
		if file.ByteOrder.Uint32(raw[:4]) != machoCommandDyldChainedFixups {
			continue
		}
		dataOff := uint64(file.ByteOrder.Uint32(raw[8:12]))
		dataSize := uint64(file.ByteOrder.Uint32(raw[12:16]))
		if dataSize < 28 || sliceOffset+dataOff+dataSize > uint64(reader.Size()) {
			continue
		}
		data, err := reader.Bytes(sliceOffset+dataOff, dataSize)
		if err != nil || len(data) < 28 {
			continue
		}
		parseChainedFixupsDetailed(data, file.ByteOrder, segs, reader, sliceOffset, image.Base, boundBySlot, chainedBound, rebasedBySlot)
	}

	// 3. Follow __TEXT,__stubs thunks to GOT slots resolved by chained fixups.
	for _, sec := range file.Sections {
		secType := sec.Flags & machoSectionTypeMask
		if secType != machoSecSymbolStubs && !(sec.Seg == machoSegmentText && sec.Name == "__stubs") {
			continue
		}
		if sec.Size == 0 || sliceOffset+uint64(sec.Offset)+sec.Size > uint64(reader.Size()) {
			continue
		}
		code, err := reader.Bytes(sliceOffset+uint64(sec.Offset), sec.Size)
		if err != nil || len(code) == 0 {
			continue
		}
		entrySize := int(reserved[sec.Seg+","+sec.Name].r2)
		if entrySize <= 0 {
			if target.Architecture == core.ArchARM64 {
				entrySize = 12
			} else if target.Architecture == core.ArchAMD64 {
				entrySize = 6
			}
		}
		if entrySize <= 0 {
			continue
		}
		for off := 0; off+entrySize <= len(code); off += entrySize {
			stubAddr := sec.Addr + uint64(off)
			if _, exists := stubSyms[stubAddr]; exists {
				continue
			}
			slotAddr, ok := decodeMachOStubTarget(target.Architecture, code[off:off+entrySize], stubAddr)
			if !ok {
				continue
			}
			if name, found := boundBySlot[slotAddr]; found && name != "" {
				stubSyms[stubAddr] = name
			}
		}
	}

	// 4. Emit relocations for bound GOT/data slots and symbols for stubs.
	existingSym := make(map[uint64]bool, len(image.Symbols))
	for _, s := range image.Symbols {
		if s.Address != 0 {
			existingSym[s.Address] = true
		}
	}
	boundAddrs := make([]uint64, 0, len(boundBySlot))
	for slotAddr := range boundBySlot {
		boundAddrs = append(boundAddrs, slotAddr)
	}
	sort.Slice(boundAddrs, func(i, j int) bool { return boundAddrs[i] < boundAddrs[j] })
	for _, slotAddr := range boundAddrs {
		reloc := core.Relocation{
			Address: slotAddr,
			Symbol:  boundBySlot[slotAddr],
		}
		if chainedBound[slotAddr] {
			reloc.Type = "chained-bind"
		}
		image.Relocations = append(image.Relocations, reloc)
	}
	if len(rebasedBySlot) > 0 {
		if image.PointerFixups == nil {
			image.PointerFixups = make(map[uint64]uint64, len(rebasedBySlot))
		}
		for slotAddr, target := range rebasedBySlot {
			if _, bound := boundBySlot[slotAddr]; bound {
				continue
			}
			image.PointerFixups[slotAddr] = target
		}
	}
	stubAddrs := make([]uint64, 0, len(stubSyms))
	for stubAddr := range stubSyms {
		stubAddrs = append(stubAddrs, stubAddr)
	}
	sort.Slice(stubAddrs, func(i, j int) bool { return stubAddrs[i] < stubAddrs[j] })
	for _, stubAddr := range stubAddrs {
		name := stubSyms[stubAddr]
		if hints != nil {
			hints.PLTTargets = append(hints.PLTTargets, core.PLTEntry{
				Address: stubAddr,
				Name:    name,
			})
		}
		if existingSym[stubAddr] {
			continue
		}
		existingSym[stubAddr] = true
		image.Symbols = append(image.Symbols, sym.Symbol{
			Name:     name,
			Address:  stubAddr,
			Kind:     sym.SymbolFunction,
			Imported: true,
		})
	}
}

type machoSecReserved struct {
	r1 uint32
	r2 uint32
}

func extractMachOSectionReserved(file *macho.File) map[string]machoSecReserved {
	out := make(map[string]machoSecReserved)
	const (
		cmdSegment   = 0x01
		cmdSegment64 = 0x19
	)
	for _, load := range file.Loads {
		raw := load.Raw()
		if len(raw) < 8 {
			continue
		}
		cmd := file.ByteOrder.Uint32(raw[:4])
		switch cmd {
		case cmdSegment:
			if len(raw) < 56 {
				continue
			}
			nsects := int(file.ByteOrder.Uint32(raw[48:52]))
			pos := 56
			for i := 0; i < nsects && pos+68 <= len(raw); i++ {
				sect := strings.TrimRight(string(raw[pos:pos+16]), "\x00")
				seg := strings.TrimRight(string(raw[pos+16:pos+32]), "\x00")
				r1 := file.ByteOrder.Uint32(raw[pos+60 : pos+64])
				r2 := file.ByteOrder.Uint32(raw[pos+64 : pos+68])
				out[seg+","+sect] = machoSecReserved{r1: r1, r2: r2}
				pos += 68
			}
		case cmdSegment64:
			if len(raw) < 72 {
				continue
			}
			nsects := int(file.ByteOrder.Uint32(raw[64:68]))
			pos := 72
			for i := 0; i < nsects && pos+80 <= len(raw); i++ {
				sect := strings.TrimRight(string(raw[pos:pos+16]), "\x00")
				seg := strings.TrimRight(string(raw[pos+16:pos+32]), "\x00")
				r1 := file.ByteOrder.Uint32(raw[pos+68 : pos+72])
				r2 := file.ByteOrder.Uint32(raw[pos+72 : pos+76])
				out[seg+","+sect] = machoSecReserved{r1: r1, r2: r2}
				pos += 80
			}
		}
	}
	return out
}

func parseChainedFixups(
	data []byte,
	order binary.ByteOrder,
	segs []machoSegmentSpan,
	reader *core.ByteReader,
	sliceOffset uint64,
	boundBySlot map[uint64]string,
) {
	parseChainedFixupsDetailed(data, order, segs, reader, sliceOffset, 0, boundBySlot, nil, nil)
}

func parseChainedFixupsDetailed(
	data []byte,
	order binary.ByteOrder,
	segs []machoSegmentSpan,
	reader *core.ByteReader,
	sliceOffset uint64,
	imageBase uint64,
	boundBySlot map[uint64]string,
	chainedBound map[uint64]bool,
	rebasedBySlot map[uint64]uint64,
) {
	if len(data) < 28 || reader == nil {
		return
	}
	ver := order.Uint32(data[0:4])
	startsOff := uint64(order.Uint32(data[4:8]))
	importsOff := uint64(order.Uint32(data[8:12]))
	symbolsOff := uint64(order.Uint32(data[12:16]))
	importsCount := uint64(order.Uint32(data[16:20]))
	importsFormat := order.Uint32(data[20:24])
	symbolsFormat := order.Uint32(data[24:28])
	if ver != 0 || importsCount > 1<<20 {
		return
	}
	var imports []string
	if importsCount > 0 {
		if symbolsFormat != 0 {
			return
		}
		var importSize uint64
		switch importsFormat {
		case dyldChainedImportFormatStandard:
			importSize = 4
		case dyldChainedImportFormatAddend:
			importSize = 8
		case dyldChainedImportFormatAddend64:
			importSize = 16
		default:
			return
		}
		if importsOff > uint64(len(data)) || symbolsOff > uint64(len(data)) {
			return
		}
		if importsCount*importSize > uint64(len(data))-importsOff {
			return
		}
		imports = make([]string, importsCount)
		for i := uint64(0); i < importsCount; i++ {
			off := importsOff + i*importSize
			var nameOff uint64
			if importsFormat == dyldChainedImportFormatAddend64 {
				w := order.Uint64(data[off : off+8])
				nameOff = w >> 32
			} else {
				w := order.Uint32(data[off : off+4])
				nameOff = uint64(w >> 9)
			}
			if nameOff >= uint64(len(data))-symbolsOff {
				continue
			}
			start := symbolsOff + nameOff
			end := start
			for end < uint64(len(data)) && data[end] != 0 {
				end++
			}
			imports[i] = strings.TrimPrefix(string(data[start:end]), "_")
		}
	}

	if startsOff+4 > uint64(len(data)) {
		return
	}
	segCount := uint64(order.Uint32(data[startsOff : startsOff+4]))
	if segCount > 128 || startsOff+4+segCount*4 > uint64(len(data)) {
		return
	}
	readerSize := uint64(reader.Size())
	var rawSlot [8]byte
	for s := uint64(0); s < segCount; s++ {
		relSeg := uint64(order.Uint32(data[startsOff+4+s*4 : startsOff+8+s*4]))
		if relSeg == 0 || startsOff+relSeg+22 > uint64(len(data)) {
			continue
		}
		so := startsOff + relSeg
		pageSize := uint64(order.Uint16(data[so+4 : so+6]))
		ptrFmt := order.Uint16(data[so+6 : so+8])
		segOffset := order.Uint64(data[so+8 : so+16])
		pageCount := uint64(order.Uint16(data[so+20 : so+22]))
		if pageSize == 0 || pageCount == 0 || so+22+pageCount*2 > uint64(len(data)) {
			continue
		}
		stride := uint64(0)
		switch ptrFmt {
		case dyldChainedPtrARM64E, dyldChainedPtrARM64EUserland, dyldChainedPtrARM64EUserland24:
			stride = 8
		case dyldChainedPtr64, dyldChainedPtr64Offset:
			stride = 4
		default:
			continue
		}
		var vmBase uint64
		foundVM := false
		for _, sp := range segs {
			if sp.fileOff == segOffset {
				vmBase = sp.vmAddr
				foundVM = true
				break
			}
		}
		if !foundVM {
			continue
		}
		offsetTargets := ptrFmt == dyldChainedPtr64Offset ||
			ptrFmt == dyldChainedPtrARM64EUserland ||
			ptrFmt == dyldChainedPtrARM64EUserland24
		for p := uint64(0); p < pageCount; p++ {
			pageStart := uint64(order.Uint16(data[so+22+p*2 : so+24+p*2]))
			if pageStart == 0xffff || pageStart&0x8000 != 0 {
				continue
			}
			curOff := segOffset + p*pageSize + pageStart
			for steps := 0; steps < 65536; steps++ {
				if curOff > ^uint64(0)-sliceOffset || sliceOffset+curOff+8 > readerSize {
					break
				}
				if _, err := reader.ReadAt(rawSlot[:], int64(sliceOffset+curOff)); err != nil {
					break
				}
				val := order.Uint64(rawSlot[:])
				slotVM := vmBase + (curOff - segOffset)
				var next uint64
				var bind bool
				switch ptrFmt {
				case dyldChainedPtrARM64E, dyldChainedPtrARM64EUserland, dyldChainedPtrARM64EUserland24:
					next = (val >> 51) & 0x7ff
					bind = (val>>62)&1 != 0
					if bind {
						ordinal := val & 0xffff
						if ptrFmt == dyldChainedPtrARM64EUserland24 {
							ordinal = val & 0xffffff
						}
						if ordinal < uint64(len(imports)) && imports[ordinal] != "" && boundBySlot != nil {
							boundBySlot[slotVM] = imports[ordinal]
							if chainedBound != nil {
								chainedBound[slotVM] = true
							}
						}
						break
					}
					auth := (val>>63)&1 != 0
					var target uint64
					if auth {
						target = imageBase + (val & 0xffffffff)
					} else {
						target = val & ((1 << 43) - 1)
						if offsetTargets {
							target += imageBase
						}
						high8 := uint64((val >> 43) & 0xff)
						if high8 != 0 {
							target = (target & 0x00ffffffffffffff) | (high8 << 56)
						}
					}
					if rebasedBySlot != nil {
						rebasedBySlot[slotVM] = target
					}
				case dyldChainedPtr64, dyldChainedPtr64Offset:
					next = (val >> 51) & 0xfff
					bind = (val>>63)&1 != 0
					if bind {
						ordinal := val & 0xffffff
						if ordinal < uint64(len(imports)) && imports[ordinal] != "" && boundBySlot != nil {
							boundBySlot[slotVM] = imports[ordinal]
							if chainedBound != nil {
								chainedBound[slotVM] = true
							}
						}
						break
					}
					target := val & ((1 << 36) - 1)
					high8 := uint64((val >> 36) & 0xff)
					if ptrFmt == dyldChainedPtr64Offset {
						target += imageBase
					}
					if high8 != 0 {
						target = (target & 0x00ffffffffffffff) | (high8 << 56)
					}
					if rebasedBySlot != nil {
						rebasedBySlot[slotVM] = target
					}
				}
				if next == 0 {
					break
				}
				curOff += next * stride
			}
		}
	}
}

func decodeMachOStubTarget(arch core.Architecture, bytes []byte, stubAddr uint64) (uint64, bool) {
	switch arch {
	case core.ArchARM64:
		if len(bytes) < 12 {
			return 0, false
		}
		i0 := binary.LittleEndian.Uint32(bytes[0:4])
		i1 := binary.LittleEndian.Uint32(bytes[4:8])
		// ADRP x16, page
		if i0&0x9f00001f != 0x90000010 {
			return 0, false
		}
		immlo := uint64((i0 >> 29) & 0x3)
		immhi := uint64((i0 >> 5) & 0x7ffff)
		imm := int64((immhi<<2)|immlo) << 12
		if imm&(1<<32) != 0 {
			imm -= 1 << 33
		}
		page := (stubAddr &^ 0xfff) + uint64(imm)
		// LDR x16, [x16, #imm12*8]
		if i1&0xffc003ff == 0xf9400210 {
			off := uint64((i1>>10)&0xfff) * 8
			return page + off, true
		}
		return 0, false
	case core.ArchAMD64:
		// ff 25 disp32 : jmp qword ptr [rip + disp32]
		if len(bytes) < 6 || bytes[0] != 0xff || bytes[1] != 0x25 {
			return 0, false
		}
		disp := int64(int32(binary.LittleEndian.Uint32(bytes[2:6])))
		return stubAddr + 6 + uint64(disp), true
	default:
		return 0, false
	}
}
