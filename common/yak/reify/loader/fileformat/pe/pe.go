package pe

import (
	"bytes"
	"context"
	"debug/dwarf"
	"debug/pe"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"sort"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	sym "github.com/yaklang/yaklang/common/yak/reify/core/symbol"
	"github.com/yaklang/yaklang/common/yak/reify/loader/internal/dotnetmeta"
)

// PE loads Portable Executable images. The subsystem is not always Windows:
// firmware and other execution environments also use the PE container.
type Loader struct{}

var (
	_ core.Loader = Loader{}
)

const (
	peSectionCode         = 0x00000020
	peSectionExecute      = 0x20000000
	peSymbolTypeFunction  = 0x20
	peDirectoryException  = 3
	peExceptionEntrySize  = 12 // RUNTIME_FUNCTION for x86-64
	peArm64ExceptionEntry = 8  // RUNTIME_FUNCTION for ARM64
)

func (Loader) Kind() core.Format   { return core.FormatPE }
func (Loader) Name() string        { return "PE" }
func (Loader) Description() string { return core.FormatDescription(core.FormatPE) }
func (Loader) Match(prefix []byte) bool {
	// A PE image starts with an MZ stub and carries the PE signature at the
	// offset the stub records. An MZ executable has the same first two bytes, so
	// the stub header decides: the signature offset must point inside the file
	// and past the DOS header.
	return core.CheckFormat(prefix) == core.FormatMZ && peSignaturePlausible(prefix)
}

// MatchReader verifies the actual "PE\x00\x00" signature at e_lfanew even when
// a custom DOS stub places e_lfanew past 0x1000.
func (Loader) MatchReader(r *core.ByteReader, prefix []byte) bool {
	if core.CheckFormat(prefix) != core.FormatMZ || len(prefix) < 0x40 {
		return false
	}
	offset := uint64(binary.LittleEndian.Uint32(prefix[0x3c:]))
	if offset < 0x40 || r == nil || offset+4 > uint64(r.Size()) {
		return false
	}
	var sig [4]byte
	if n, err := r.ReadAt(sig[:], int64(offset)); n < 4 || (err != nil && n < 4) {
		return false
	}
	return sig[0] == 'P' && sig[1] == 'E' && sig[2] == 0 && sig[3] == 0
}

// peSignaturePlausible reports whether the DOS stub names a signature offset
// that a PE image can occupy.
func peSignaturePlausible(prefix []byte) bool {
	if len(prefix) < 0x40 {
		return false
	}
	offset := int(binary.LittleEndian.Uint32(prefix[0x3c:]))
	if offset < 0x40 {
		return false
	}
	if offset+4 <= len(prefix) && prefix[offset] == 'P' && prefix[offset+1] == 'E' && prefix[offset+2] == 0 && prefix[offset+3] == 0 {
		return true
	}
	return offset < 0x1000
}

func (Loader) Check(r *core.ByteReader) (*core.CheckResult, error) {
	image, target, _, managed, diagnostics, _, err := inspectPE(r, core.LoadOptions{}, false)
	if err != nil {
		return nil, err
	}
	result, err := core.NewCheckResult(r, core.FormatPE, target, image, diagnostics)
	if err != nil {
		return nil, err
	}
	if managed {
		result.Kind = core.KindBytecode
	}
	return result, nil
}

func (Loader) Load(ctx context.Context, r *core.ByteReader) (*core.Artifact, error) {
	return Loader{}.LoadProfile(ctx, r, core.LoadOptions{})
}

// LoadProfile opens the image with the requested parse depth. A lite profile
// skips COFF symbols, exports, base relocations and debug sections; headers,
// sections, imports and the exception table stay so extraction and search keep
// the same addresses.
func (Loader) LoadProfile(ctx context.Context, r *core.ByteReader, options core.LoadOptions) (*core.Artifact, error) {
	image, target, hints, managed, diagnostics, debug, err := inspectPE(r, options, true)
	if err != nil {
		return nil, err
	}
	artifact, err := core.NewArtifact(ctx, r, core.FormatPE, target, image, diagnostics)
	if err != nil {
		return nil, err
	}
	artifact.Hints = hints
	artifact.DWARF = debug
	if managed {
		artifact.Kind = core.KindBytecode
	}
	return artifact, nil
}

func inspectPE(reader *core.ByteReader, options core.LoadOptions, collectManagedSymbols bool) (*core.Image, core.Target, *core.BoundaryHints, bool, []core.Diagnostic, *dwarf.Data, error) {
	file, diagnostics, err := openPESafe(reader)
	if err != nil {
		return nil, core.Target{}, nil, false, nil, nil, err
	}
	defer file.Close()
	mode := ""
	if file.Machine == pe.IMAGE_FILE_MACHINE_ARMNT {
		// Windows ARMNT (0x01c4) executes exclusively in Thumb-2 mode.
		mode = "thumb"
	}
	target := core.Target{
		Architecture: peArchitecture(file.Machine),
		ByteOrder:    core.LittleEndian,
		Machine:      fmt.Sprintf("0x%04x", file.Machine),
		Mode:         mode,
	}
	image := &core.Image{Sections: make([]core.Section, 0, len(file.Sections))}
	hints := &core.BoundaryHints{}
	var entryRVA uint32
	var subsystem uint16
	var directories []pe.DataDirectory
	switch header := file.OptionalHeader.(type) {
	case *pe.OptionalHeader32:
		target.Bits, image.Base, entryRVA = 32, uint64(header.ImageBase), header.AddressOfEntryPoint
		image.ObjectType, subsystem = "PE32", header.Subsystem
		directories = header.DataDirectory[:]
	case *pe.OptionalHeader64:
		target.Bits, image.Base, entryRVA = 64, header.ImageBase, header.AddressOfEntryPoint
		image.ObjectType, subsystem = "PE32+", header.Subsystem
		directories = header.DataDirectory[:]
	default:
		return nil, core.Target{}, nil, false, nil, nil, fmt.Errorf("PE image has no supported optional header")
	}
	target.OS = peOS(subsystem)
	target.ABI = fmt.Sprintf("pe-subsystem-%d", subsystem)
	baseOverflow := false
	if entryRVA != 0 {
		if _, err := Address(image.Base, entryRVA); err != nil {
			baseOverflow = true
		}
	}
	if !baseOverflow {
		for _, section := range file.Sections {
			if _, err := Address(image.Base, section.VirtualAddress); err != nil {
				baseOverflow = true
				break
			}
		}
	}
	if baseOverflow {
		diagnostics = append(diagnostics, core.Diagnostic{
			Code:    "pe-address-overflow",
			Message: fmt.Sprintf("PE image base 0x%x overflows section/entry RVA; falling back to base 0x0", image.Base),
		})
		image.Base = 0
	}
	var managed *parsedManaged
	if cliRVA, ok := cliHeaderDirectory(directories); ok {
		// A managed image stores IL bytecode where a native image stores
		// machine code. The PE loader maps the CLI header and metadata as
		// read-only sections and leaves IL decoding to the MSIL parser.
		parsed, managedDiagnostics, err := parseManaged(reader, file, cliRVA, image.Base)
		if err != nil {
			return nil, core.Target{}, nil, false, nil, nil, fmt.Errorf("managed PE: %w", err)
		}
		managed = parsed
		target.Architecture = core.ArchMSIL
		diagnostics = append(diagnostics, managedDiagnostics...)
	}
	if entryRVA != 0 {
		entry, err := Address(image.Base, entryRVA)
		if err != nil {
			return nil, core.Target{}, nil, false, nil, nil, err
		}
		image.Entry = &entry
	}
	for _, section := range file.Sections {
		address, err := Address(image.Base, section.VirtualAddress)
		if err != nil {
			return nil, core.Target{}, nil, false, nil, nil, fmt.Errorf("section %q: %w", section.Name, err)
		}
		memorySize := uint64(section.VirtualSize)
		if memorySize < uint64(section.Size) {
			memorySize = uint64(section.Size)
		}
		fileSize := uint64(section.Size)
		if section.Offset == 0 || section.Characteristics&0x00000080 != 0 {
			fileSize = 0
		}
		image.Sections = append(image.Sections, core.Section{
			Name:           section.Name,
			FileOffset:     uint64(section.Offset),
			FileSize:       fileSize,
			VirtualAddress: address,
			MemorySize:     memorySize,
			Flags:          uint64(section.Characteristics),
			Writable:       section.Characteristics&pe.IMAGE_SCN_MEM_WRITE != 0,
			Alloc:          section.VirtualAddress != 0,
		})
		if fileSize == 0 {
			continue
		}
		if section.Characteristics&peSectionCode != 0 || section.Characteristics&peSectionExecute != 0 {
			region := core.Region{
				Address: address,
				Offset:  uint64(section.Offset),
				Size:    uint64(section.Size),
			}
			hints.ExecSections = append(hints.ExecSections, region)
			if target.Mode != "" {
				hints.ModeRegions = append(hints.ModeRegions, core.ModeRegion{
					Region: region,
					Mode:   target.Mode,
				})
			}
		}
	}
	if managed != nil {
		appendManagedSections(image, managed)
		if entry := managedEntryPointAddress(image, managed); entry != 0 {
			image.Entry = &entry
		}
		if collectManagedSymbols {
			if err := appendManagedSymbols(reader, file, image, managed); err != nil {
				return nil, core.Target{}, nil, true, nil, nil, fmt.Errorf("managed PE symbols: %w", err)
			}
		}
	}
	if !options.SkipSymbols {
		parsePECOFFSymbols(file, image)
		parsePEExports(reader, file, image, directories, image.Base)
	}
	parsePEExceptionTable(reader, file, &target, image, directories, hints)
	parsePEMSVCRTTI(reader, file, &target, image, hints)
	if len(image.Symbols) > 0 {
		seen := make(map[uint64]bool, len(image.Symbols))
		for _, item := range image.Symbols {
			if item.Kind != sym.SymbolFunction || item.Imported || item.Address == 0 || seen[item.Address] {
				continue
			}
			seen[item.Address] = true
			hints.FunctionStarts = append(hints.FunctionStarts, item.Address)
		}
	}
	hints.FunctionStarts = uniqueAddresses(hints.FunctionStarts)
	parsePEImports(reader, file, image, directories, target.Bits == 64)
	parsePEIATThunks(reader, &target, image, hints)
	deriveIAT(image, directories, target.Bits == 64)
	parsePELoadConfig(reader, file, image, directories, target.Bits == 64)
	if !options.SkipRelocations {
		parsePERelocations(reader, file, image, directories)
	}
	if !options.SkipDebug {
		parsePEDebug(reader, file, image, directories)
		return image, target, hints, managed != nil, diagnostics, dwarfSections(file), nil
	}
	return image, target, hints, managed != nil, diagnostics, nil, nil
}

type parsedManaged struct {
	meta           *dotnetmeta.Image
	header         dotnetmeta.CLIHeader
	cliHeaderFile  uint64
	metadataFile   uint64
	metadataSize   uint64
	peHeaderLength uint64
}

// parseManaged validates the COR20 header and BSJB metadata. It does not
// decode IL bodies or choose an architecture; it returns the container facts
// used to map read-only metadata views and symbols.
func parseManaged(reader *core.ByteReader, file *pe.File, cliRVA uint32, imageBase uint64) (*parsedManaged, []core.Diagnostic, error) {
	cliOffset, avail, err := peRVARange(reader, file, cliRVA, dotnetmeta.CLIHeaderSize)
	if err != nil {
		return nil, nil, fmt.Errorf("CLI header at RVA 0x%x: %w", cliRVA, err)
	}
	if avail < dotnetmeta.CLIHeaderSize {
		return nil, nil, fmt.Errorf("CLI header at RVA 0x%x is truncated: %d bytes", cliRVA, avail)
	}
	var cliRaw [dotnetmeta.CLIHeaderSize]byte
	if n, err := reader.ReadAt(cliRaw[:], int64(cliOffset)); n < len(cliRaw) || (err != nil && err != io.EOF) {
		return nil, nil, fmt.Errorf("CLI header at RVA 0x%x: %w", cliRVA, err)
	}
	header, err := dotnetmeta.ParseCLIHeader(cliRaw[:])
	if err != nil {
		return nil, nil, fmt.Errorf("CLI header at RVA 0x%x: %w", cliRVA, err)
	}
	if header.MetadataRVA == 0 || header.MetadataSize == 0 {
		return nil, nil, fmt.Errorf("CLI header has no metadata directory")
	}
	metadataOffset, metadataAvail, err := peRVARange(reader, file, header.MetadataRVA, uint64(header.MetadataSize))
	if err != nil {
		return nil, nil, fmt.Errorf("CLI metadata at RVA 0x%x: %w", header.MetadataRVA, err)
	}
	if metadataAvail < uint64(header.MetadataSize) {
		return nil, nil, fmt.Errorf("CLI metadata at RVA 0x%x is truncated: %d of %d bytes", header.MetadataRVA, metadataAvail, header.MetadataSize)
	}
	key, err := dotnetmeta.MetadataKeyFromReader(reader, metadataOffset, uint64(header.MetadataSize))
	if err != nil {
		return nil, nil, fmt.Errorf("CLI metadata at RVA 0x%x: %w", header.MetadataRVA, err)
	}
	cached, err := dotnetmeta.LoadMetadata(key, uint64(header.MetadataSize), func() (*dotnetmeta.CachedMetadata, error) {
		metadataBytes, err := reader.Bytes(metadataOffset, uint64(header.MetadataSize))
		if err != nil {
			return nil, fmt.Errorf("CLI metadata at RVA 0x%x: %w", header.MetadataRVA, err)
		}
		meta, diagnostics, err := dotnetmeta.ParseMetadata(metadataBytes)
		if err != nil {
			return nil, err
		}
		return &dotnetmeta.CachedMetadata{
			Image: meta, Diagnostics: diagnostics, CLIHeader: header, ImageBase: imageBase,
		}, nil
	})
	if err != nil {
		return nil, nil, err
	}
	if cached.CLIHeader != header || cached.ImageBase != imageBase {
		metadataBytes, err := reader.Bytes(metadataOffset, uint64(header.MetadataSize))
		if err != nil {
			return nil, nil, fmt.Errorf("CLI metadata at RVA 0x%x: %w", header.MetadataRVA, err)
		}
		meta, diagnostics, err := dotnetmeta.ParseMetadata(metadataBytes)
		if err != nil {
			return nil, nil, err
		}
		cached = &dotnetmeta.CachedMetadata{
			Image: meta, Diagnostics: diagnostics, CLIHeader: header, ImageBase: imageBase,
		}
		dotnetmeta.StoreMetadata(key, uint64(header.MetadataSize), cached)
	}
	peHeaderLength, err := peHeaderFileLength(reader)
	if err != nil {
		return nil, nil, err
	}
	return &parsedManaged{
		meta:           cached.Image,
		header:         cached.CLIHeader,
		cliHeaderFile:  cliOffset,
		metadataFile:   metadataOffset,
		metadataSize:   uint64(header.MetadataSize),
		peHeaderLength: peHeaderLength,
	}, cached.Diagnostics, nil
}

func peHeaderFileLength(reader *core.ByteReader) (uint64, error) {
	if reader == nil || reader.Size() < 0x40 {
		return 0, fmt.Errorf("PE header is shorter than 0x40 bytes")
	}
	var dos [0x40]byte
	n, err := reader.ReadAt(dos[:], 0)
	if n < len(dos) || (err != nil && err != io.EOF) {
		return 0, fmt.Errorf("read PE DOS header: %w", err)
	}
	if dos[0] != 'M' || dos[1] != 'Z' {
		return 0, fmt.Errorf("PE DOS header has no MZ signature")
	}
	peOffset := uint64(binary.LittleEndian.Uint32(dos[0x3c:]))
	if peOffset < 0x40 || peOffset > uint64(reader.Size())-24 {
		return 0, fmt.Errorf("PE header offset 0x%x is outside the file", peOffset)
	}
	var coff [24]byte
	n, err = reader.ReadAt(coff[:], int64(peOffset))
	if n < len(coff) || (err != nil && err != io.EOF) {
		return 0, fmt.Errorf("read PE COFF header: %w", err)
	}
	if string(coff[:4]) != "PE\x00\x00" {
		return 0, fmt.Errorf("PE header has no PE signature")
	}
	sectionCount := uint64(binary.LittleEndian.Uint16(coff[6:]))
	optionalSize := uint64(binary.LittleEndian.Uint16(coff[20:]))
	end := peOffset + 24 + optionalSize + sectionCount*40
	if end > uint64(reader.Size()) || end > 2<<20 {
		return 0, fmt.Errorf("PE headers end at 0x%x, outside the file or size limit", end)
	}
	return end, nil
}

func appendManagedSections(image *core.Image, managed *parsedManaged) {
	const readOnlyData = uint64(pe.IMAGE_SCN_MEM_READ | pe.IMAGE_SCN_CNT_INITIALIZED_DATA)
	image.Sections = append(image.Sections,
		core.Section{
			Name:           ".dotnet.meta",
			FileOffset:     managed.metadataFile,
			FileSize:       managed.metadataSize,
			VirtualAddress: dotnetmeta.MetaBaseAddr,
			MemorySize:     managed.metadataSize,
			Flags:          readOnlyData,
			Alloc:          true,
		},
		core.Section{
			Name:           ".dotnet.cli",
			FileOffset:     managed.cliHeaderFile,
			FileSize:       dotnetmeta.CLIHeaderSize,
			VirtualAddress: dotnetmeta.CLIBaseAddr,
			MemorySize:     dotnetmeta.CLIHeaderSize,
			Flags:          readOnlyData,
			Alloc:          true,
		},
		core.Section{
			Name:           ".dotnet.pe",
			FileOffset:     0,
			FileSize:       managed.peHeaderLength,
			VirtualAddress: dotnetmeta.PEBaseAddr,
			MemorySize:     managed.peHeaderLength,
			Flags:          readOnlyData,
			Alloc:          true,
		},
	)
}

func appendManagedSymbols(reader *core.ByteReader, file *pe.File, image *core.Image, managed *parsedManaged) error {
	for index := range managed.meta.Methods {
		method := &managed.meta.Methods[index]
		if !method.IsIL() {
			continue
		}
		address, err := Address(image.Base, method.RVA)
		if err != nil {
			return fmt.Errorf("method 0x%08x: %w", method.Token, err)
		}
		bodyOffset, avail, err := peRVARange(reader, file, method.RVA, 12)
		if err != nil {
			continue
		}
		length := min(avail, uint64(12))
		var probe [12]byte
		n, readErr := reader.ReadAt(probe[:length], int64(bodyOffset))
		if n < int(length) || (readErr != nil && readErr != io.EOF) {
			continue
		}
		header, err := dotnetmeta.ParseBodyHeader(probe[:length])
		if err != nil {
			continue
		}
		image.Symbols = append(image.Symbols, sym.Symbol{
			Name:    managed.meta.MethodSymbolName(method),
			Address: address,
			Size:    header.TotalSize(),
			Kind:    sym.SymbolFunction,
			Source:  sym.SourceDotNetMeta,
		})
	}
	return nil
}

func managedEntryPointAddress(image *core.Image, managed *parsedManaged) uint64 {
	token := managed.header.EntryPointToken
	if token>>24 != 0x06 {
		return 0
	}
	method := managed.meta.MethodByToken(token)
	if method == nil || !method.IsIL() {
		return 0
	}
	address, err := Address(image.Base, method.RVA)
	if err != nil {
		return 0
	}
	return address
}

const maxPEDebugSectionSize = 128 << 20

type overlayReaderAt struct {
	hdr  []byte
	base io.ReaderAt
}

func (o overlayReaderAt) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, fmt.Errorf("negative offset %d", off)
	}
	if off >= int64(len(o.hdr)) {
		return o.base.ReadAt(p, off)
	}
	n := copy(p, o.hdr[int(off):])
	if n < len(p) {
		m, err := o.base.ReadAt(p[n:], off+int64(n))
		return n + m, err
	}
	return n, nil
}

func openPESafe(reader *core.ByteReader) (*pe.File, []core.Diagnostic, error) {
	file, err := pe.NewFile(reader)
	if err == nil {
		return file, nil, nil
	}
	total := uint64(reader.Size())
	if total < 0x40 {
		return nil, nil, err
	}
	var dos [0x40]byte
	if n, rerr := reader.ReadAt(dos[:], 0); (rerr != nil && rerr != io.EOF) || n < 0x40 {
		return nil, nil, err
	}
	if dos[0] != 'M' || dos[1] != 'Z' {
		return nil, nil, err
	}
	peOff := uint64(binary.LittleEndian.Uint32(dos[0x3c:]))
	if peOff < 0x40 || peOff > total-24 {
		return nil, nil, err
	}
	var peHdr [24]byte
	if n, rerr := reader.ReadAt(peHdr[:], int64(peOff)); (rerr != nil && rerr != io.EOF) || n < 24 {
		return nil, nil, err
	}
	if string(peHdr[:4]) != "PE\x00\x00" {
		return nil, nil, err
	}
	nsec := uint64(binary.LittleEndian.Uint16(peHdr[6:]))
	optSz := uint64(binary.LittleEndian.Uint16(peHdr[20:]))
	if optSz == 0 || nsec > 4096 || peOff+24+optSz > total || nsec*40 > total-(peOff+24+optSz) {
		return nil, nil, err
	}
	hdrEnd := peOff + 24 + optSz + nsec*40
	if hdrEnd > 2<<20 {
		return nil, nil, err
	}
	hdr := make([]byte, int(hdrEnd))
	if n, rerr := reader.ReadAt(hdr, 0); (rerr != nil && rerr != io.EOF) || n < len(hdr) {
		return nil, nil, err
	}
	modified := false
	ptrSym := uint64(binary.LittleEndian.Uint32(hdr[peOff+12:]))
	nSym := uint64(binary.LittleEndian.Uint32(hdr[peOff+16:]))
	if nSym > 0 && (ptrSym == 0 || ptrSym > total || nSym > (total-ptrSym)/18) {
		clear(hdr[peOff+12 : peOff+20])
		modified = true
	}
	secTable := peOff + 24 + optSz
	for i := uint64(0); i < nsec; i++ {
		off := secTable + i*40
		relPtr := uint64(binary.LittleEndian.Uint32(hdr[off+24:]))
		nRel := uint64(binary.LittleEndian.Uint16(hdr[off+32:]))
		if nRel > 0 && (relPtr == 0 || relPtr > total || nRel > (total-relPtr)/10) {
			clear(hdr[off+24 : off+28])
			clear(hdr[off+32 : off+34])
			modified = true
		}
	}
	if !modified {
		return nil, nil, err
	}
	recovered, recErr := pe.NewFile(overlayReaderAt{hdr: hdr, base: reader})
	if recErr != nil {
		return nil, nil, err
	}
	return recovered, []core.Diagnostic{{
		Code:    "pe-malformed-header-recovered",
		Message: fmt.Sprintf("recovered PE headers after sanitizing invalid table offsets: %v", err),
	}}, nil
}

// dwarfSections collects the debug sections a PE image carries. Go's debug/pe
// does not build DWARF on its own, but the sections are ordinary COFF sections
// with their full names resolved.
func dwarfSections(file *pe.File) *dwarf.Data {
	sections := make(map[string][]byte)
	for _, section := range file.Sections {
		name := strings.TrimPrefix(section.Name, ".")
		if !strings.HasPrefix(name, "debug_") || uint64(section.Size) > maxPEDebugSectionSize {
			continue
		}
		data, err := section.Data()
		if err != nil || len(data) == 0 {
			continue
		}
		sections[strings.TrimPrefix(name, "debug_")] = data
	}
	debug, err := core.DwarfFromSections(sections)
	if err != nil {
		return nil
	}
	return debug
}

// cliHeaderDirectory reports the RVA of the CLI header directory. Directory
// entry fourteen is the COM descriptor, which only a managed image fills.
func cliHeaderDirectory(directories []pe.DataDirectory) (uint32, bool) {
	const cliDirectory = 14
	if len(directories) <= cliDirectory {
		return 0, false
	}
	directory := directories[cliDirectory]
	if directory.VirtualAddress == 0 || directory.Size == 0 {
		return 0, false
	}
	return directory.VirtualAddress, true
}

func Address(base uint64, rva uint32) (uint64, error) {
	if uint64(rva) > math.MaxUint64-base {
		return 0, fmt.Errorf("PE image base plus RVA overflows")
	}
	return base + uint64(rva), nil
}

func parsePECOFFSymbols(file *pe.File, image *core.Image) {
	seen := make(map[uint64]bool)
	for _, item := range file.Symbols {
		if item.SectionNumber <= 0 || int(item.SectionNumber) > len(file.Sections) {
			continue
		}
		section := file.Sections[item.SectionNumber-1]
		isCode := section.Characteristics&(peSectionCode|peSectionExecute) != 0
		if !isCode {
			if item.Name == "" || item.Name == section.Name || strings.HasPrefix(item.Name, ".") {
				continue
			}
			// Keep external (2) or static (3) object symbols; skip section/auxiliary labels.
			if item.StorageClass != 2 && item.StorageClass != 3 {
				continue
			}
		}
		// A COFF value is an offset inside its section, and a linked image adds
		// the image base to the section address. Requiring a non-zero value would
		// drop the first function of every section.
		if uint64(section.VirtualAddress) > math.MaxUint64-image.Base || uint64(item.Value) > math.MaxUint64-image.Base-uint64(section.VirtualAddress) {
			continue
		}
		address := image.Base + uint64(section.VirtualAddress) + uint64(item.Value)
		if address == 0 || seen[address] {
			continue
		}
		seen[address] = true
		kind := sym.SymbolObject
		if isCode {
			kind = sym.SymbolFunction
		}
		image.Symbols = append(image.Symbols, sym.Symbol{
			Name:    item.Name,
			Address: address,
			Kind:    kind,
		})
	}
}

// parsePEExports reads the export directory so exported functions get names and
// exact addresses even when COFF symbols were stripped.
func parsePEExports(reader *core.ByteReader, file *pe.File, image *core.Image, directories []pe.DataDirectory, base uint64) {
	if len(directories) <= pe.IMAGE_DIRECTORY_ENTRY_EXPORT {
		return
	}
	directory := directories[pe.IMAGE_DIRECTORY_ENTRY_EXPORT]
	if directory.VirtualAddress == 0 || directory.Size < 40 {
		return
	}
	data, err := peReadRVA(reader, file, directory.VirtualAddress, 40)
	if err != nil || len(data) < 40 {
		return
	}
	order := binary.LittleEndian
	numberOfFunctions := uint64(order.Uint32(data[20:24]))
	numberOfNames := uint64(order.Uint32(data[24:28]))
	functionsRVA := order.Uint32(data[28:32])
	namesRVA := order.Uint32(data[32:36])
	ordinalsRVA := order.Uint32(data[36:40])
	const maxExportEntries = 1 << 20
	if numberOfFunctions == 0 || numberOfNames == 0 || numberOfNames > numberOfFunctions || numberOfFunctions > maxExportEntries {
		return
	}
	names, err := peReadRVA(reader, file, namesRVA, uint32(numberOfNames*4))
	if err != nil || uint64(len(names)) < numberOfNames*4 {
		return
	}
	functions, err := peReadRVA(reader, file, functionsRVA, uint32(numberOfFunctions*4))
	if err != nil || uint64(len(functions)) < numberOfFunctions*4 {
		return
	}
	ordinals, err := peReadRVA(reader, file, ordinalsRVA, uint32(numberOfNames*2))
	if err != nil || uint64(len(ordinals)) < numberOfNames*2 {
		return
	}
	var strBuf [512]byte
	for index := uint64(0); index < numberOfNames; index++ {
		nameRVA := order.Uint32(names[index*4:])
		ordinal := uint64(order.Uint16(ordinals[index*2:]))
		if ordinal >= numberOfFunctions {
			continue
		}
		functionRVA := order.Uint32(functions[ordinal*4:])
		if functionRVA == 0 {
			continue
		}
		name, err := peReadCString(reader, file, nameRVA, strBuf[:])
		if err != nil || name == "" {
			continue
		}
		address, err := Address(base, functionRVA)
		if err != nil {
			continue
		}
		image.Symbols = append(image.Symbols, sym.Symbol{Name: name, Address: address, Kind: sym.SymbolFunction})
	}
}

// parsePEExceptionTable reads the pdata RUNTIME_FUNCTION table. Each entry
// starts at a function's begin address, which gives exact boundaries without
// disassembly.
func parsePEExceptionTable(reader *core.ByteReader, file *pe.File, target *core.Target, image *core.Image, directories []pe.DataDirectory, hints *core.BoundaryHints) {
	if len(directories) <= peDirectoryException {
		return
	}
	entrySize := uint32(peExceptionEntrySize)
	if target.Architecture == core.ArchARM64 {
		entrySize = peArm64ExceptionEntry
	}
	directory := directories[peDirectoryException]
	if directory.VirtualAddress == 0 || directory.Size < entrySize {
		return
	}
	data, err := peReadRVA(reader, file, directory.VirtualAddress, directory.Size)
	if err != nil {
		return
	}
	existing := make(map[uint64]int, len(image.Symbols))
	for index, item := range image.Symbols {
		if item.Imported || item.Address == 0 {
			continue
		}
		if _, ok := existing[item.Address]; !ok {
			existing[item.Address] = index
		}
	}
	seen := make(map[uint64]bool, len(data)/int(entrySize))
	for offset := 0; offset+int(entrySize) <= len(data); offset += int(entrySize) {
		begin := binary.LittleEndian.Uint32(data[offset:])
		if begin == 0 {
			continue
		}
		address, err := Address(image.Base, begin)
		if err != nil || seen[address] {
			continue
		}
		seen[address] = true
		var size uint64
		if target.Architecture == core.ArchARM64 {
			unwind := binary.LittleEndian.Uint32(data[offset+4:])
			if unwind&0x3 != 0 {
				// Packed ARM64 unwind record: FunctionLength in bits [12:2] (4-byte words).
				size = uint64((unwind>>2)&0x7ff) * 4
			} else if unwind != 0 {
				if xdata, xerr := peReadRVA(reader, file, unwind, 4); xerr == nil && len(xdata) == 4 {
					size = uint64(binary.LittleEndian.Uint32(xdata)&0x3ffff) * 4
				}
			}
		} else {
			end := binary.LittleEndian.Uint32(data[offset+4:])
			if end > begin && uint64(end-begin) <= 16<<20 {
				size = uint64(end - begin)
			}
		}
		hints.FunctionStarts = append(hints.FunctionStarts, address)
		if idx, ok := existing[address]; ok {
			if size > 0 && image.Symbols[idx].Size == 0 {
				image.Symbols[idx].Size = size
			}
		} else {
			existing[address] = len(image.Symbols)
			image.Symbols = append(image.Symbols, sym.Symbol{
				Name:    fmt.Sprintf("sub_0x%x", address),
				Address: address,
				Size:    size,
				Kind:    sym.SymbolFunction,
			})
		}
	}
}

// parsePEMSVCRTTI discovers virtual method entry points from MSVC-style RTTI
// structures (TypeDescriptor in .data/.rdata -> RTTICompleteObjectLocator ->
// vtable slots) when PDB debug symbols are absent.
func parsePEMSVCRTTI(reader *core.ByteReader, file *pe.File, target *core.Target, image *core.Image, hints *core.BoundaryHints) {
	if reader == nil || file == nil || image == nil || hints == nil || len(hints.ExecSections) == 0 {
		return
	}
	if target.Bits != 32 && target.Bits != 64 {
		return
	}
	is64 := target.Bits == 64
	if !is64 && image.Base > math.MaxUint32 {
		return
	}
	const (
		maxRTTIScanBytes   = 16 << 20
		maxMethodsPerTable = 256
		maxTotalMethods    = 4096
		maxRTTINameLen     = 256
	)
	type secBlob struct {
		rva  uint32
		data []byte
		ro   bool
	}
	var blobs []secBlob
	var scanned uint64
	for _, sec := range file.Sections {
		if sec.Size == 0 || sec.Offset == 0 || sec.Characteristics&(peSectionCode|peSectionExecute|0x00000080) != 0 {
			continue
		}
		if scanned >= maxRTTIScanBytes {
			break
		}
		limit := uint64(sec.Size)
		if limit > maxRTTIScanBytes-scanned {
			limit = maxRTTIScanBytes - scanned
		}
		if reader.Size() <= 0 || uint64(sec.Offset) >= uint64(reader.Size()) {
			continue
		}
		if avail := uint64(reader.Size()) - uint64(sec.Offset); limit > avail {
			limit = avail
		}
		data, err := reader.Bytes(uint64(sec.Offset), limit)
		if err != nil || len(data) == 0 {
			continue
		}
		scanned += uint64(len(data))
		ro := sec.Characteristics&pe.IMAGE_SCN_MEM_WRITE == 0
		blobs = append(blobs, secBlob{rva: sec.VirtualAddress, data: data, ro: ro})
	}
	if len(blobs) == 0 {
		return
	}

	isValidRTTIChar := func(b byte) bool {
		return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') || b == '_' || b == '@' || b == '?'
	}
	tdRefs := make(map[uint32]bool)
	for _, b := range blobs {
		data := b.data
		for i := 0; i+8 <= len(data); i++ {
			if data[i] != '.' || data[i+1] != '?' || data[i+2] != 'A' || (data[i+3] != 'V' && data[i+3] != 'U') {
				continue
			}
			end := i + 4
			limit := i + maxRTTINameLen
			if limit > len(data) {
				limit = len(data)
			}
			for end < limit && data[end] != 0 && isValidRTTIChar(data[end]) {
				end++
			}
			if end >= len(data) || data[end] != 0 || end-i < 7 || data[end-2] != '@' || data[end-1] != '@' {
				continue
			}
			if uint64(b.rva) > math.MaxUint64-uint64(i) {
				continue
			}
			strRVA := uint64(b.rva) + uint64(i)
			if is64 {
				if strRVA < 16 || strRVA-16 > math.MaxUint32 {
					continue
				}
				tdRefs[uint32(strRVA-16)] = true
			} else {
				if strRVA < 8 || strRVA-8 > math.MaxUint32-image.Base {
					continue
				}
				tdRefs[uint32(image.Base+(strRVA-8))] = true
			}
			i = end
		}
	}
	if len(tdRefs) == 0 {
		return
	}

	inAnyRVA := func(rva uint32) bool {
		for _, sec := range file.Sections {
			size := max(sec.VirtualSize, sec.Size)
			if rva >= sec.VirtualAddress && rva-sec.VirtualAddress < size {
				return true
			}
		}
		return false
	}
	order := binary.LittleEndian
	colVAs := make(map[uint64]bool)
	colSize := 20
	if is64 {
		colSize = 24
	}
	for _, b := range blobs {
		if !b.ro || len(b.data) < colSize {
			continue
		}
		data := b.data
		for i := 0; i+colSize <= len(data); i += 4 {
			sig := order.Uint32(data[i:])
			off := order.Uint32(data[i+4:])
			cdOff := order.Uint32(data[i+8:])
			tdRef := order.Uint32(data[i+12:])
			if !tdRefs[tdRef] || off >= 0x100000 || cdOff >= 0x100000 {
				continue
			}
			if uint64(b.rva) > math.MaxUint32-uint64(i) {
				continue
			}
			colRVA := b.rva + uint32(i)
			if is64 {
				if sig != 1 || order.Uint32(data[i+20:]) != colRVA {
					continue
				}
			} else {
				classDesc := order.Uint32(data[i+16:])
				if sig != 0 || uint64(classDesc) < image.Base || !inAnyRVA(classDesc-uint32(image.Base)) {
					continue
				}
			}
			if uint64(colRVA) <= math.MaxUint64-image.Base {
				colVAs[image.Base+uint64(colRVA)] = true
			}
		}
	}
	if len(colVAs) == 0 {
		return
	}

	isExecVA := func(va uint64) bool {
		for _, reg := range hints.ExecSections {
			if va >= reg.Address && va-reg.Address < reg.Size {
				return true
			}
		}
		return false
	}
	existing := make(map[uint64]bool, len(image.Symbols))
	for _, item := range image.Symbols {
		if !item.Imported && item.Address != 0 {
			existing[item.Address] = true
		}
	}
	step := 4
	if is64 {
		step = 8
	}
	added := 0
	for _, b := range blobs {
		if !b.ro || len(b.data) < step*2 {
			continue
		}
		data := b.data
		for i := 0; i+step*2 <= len(data) && added < maxTotalMethods; i += step {
			var ptr uint64
			if is64 {
				ptr = order.Uint64(data[i:])
			} else {
				ptr = uint64(order.Uint32(data[i:]))
			}
			if !colVAs[ptr] {
				continue
			}
			for k := 1; k <= maxMethodsPerTable && i+(k+1)*step <= len(data) && added < maxTotalMethods; k++ {
				var fnVA uint64
				if is64 {
					fnVA = order.Uint64(data[i+k*step:])
				} else {
					fnVA = uint64(order.Uint32(data[i+k*step:]))
				}
				if colVAs[fnVA] || !isExecVA(fnVA) {
					break
				}
				hints.FunctionStarts = append(hints.FunctionStarts, fnVA)
				if !existing[fnVA] {
					existing[fnVA] = true
					image.Symbols = append(image.Symbols, sym.Symbol{
						Name:    fmt.Sprintf("sub_0x%x", fnVA),
						Address: fnVA,
						Kind:    sym.SymbolFunction,
					})
				}
				added++
			}
		}
	}
}

// parsePELoadConfig reads GuardCFDispatchFunctionPointer from the PE Load
// Config directory (entry 10) when present so indirect calls routed through
// MSVC Control Flow Guard (`call [__guard_dispatch_icall_fptr]`) can be lifted
// to direct calls on the target register (rax/eax).
func parsePELoadConfig(reader *core.ByteReader, file *pe.File, image *core.Image, directories []pe.DataDirectory, isPE64 bool) {
	const loadConfigDirectory = 10
	if len(directories) <= loadConfigDirectory {
		return
	}
	dir := directories[loadConfigDirectory]
	if dir.VirtualAddress == 0 || dir.Size < 4 {
		return
	}
	readLen := dir.Size
	if readLen > 512 {
		readLen = 512
	}
	data, err := peReadRVA(reader, file, dir.VirtualAddress, readLen)
	if err != nil || len(data) < 4 {
		return
	}
	structSize := binary.LittleEndian.Uint32(data[:4])
	addDispatch := func(va uint64) {
		if va == 0 {
			return
		}
		for _, existing := range image.GuardCFDispatches {
			if existing == va {
				return
			}
		}
		image.GuardCFDispatches = append(image.GuardCFDispatches, va)
	}
	if isPE64 {
		// IMAGE_LOAD_CONFIG_DIRECTORY64:
		//   0x78  GuardCFDispatchFunctionPointer
		//   0x120 GuardXFGDispatchFunctionPointer
		//   0x128 GuardXFGTableDispatchFunctionPointer
		for _, off := range []uint32{0x78, 0x120, 0x128} {
			if structSize >= off+8 && uint32(len(data)) >= off+8 {
				addDispatch(binary.LittleEndian.Uint64(data[off:]))
			}
		}
	} else {
		// IMAGE_LOAD_CONFIG_DIRECTORY32:
		//   0x4c GuardCFDispatchFunctionPointer
		//   0xb4 GuardXFGDispatchFunctionPointer
		//   0xb8 GuardXFGTableDispatchFunctionPointer
		for _, off := range []uint32{0x4c, 0xb4, 0xb8} {
			if structSize >= off+4 && uint32(len(data)) >= off+4 {
				addDispatch(uint64(binary.LittleEndian.Uint32(data[off:])))
			}
		}
	}
}

// parsePERelocations records base relocations from the .reloc directory. A
// loader relocation rewrites one pointer-width field; the address is the image
// virtual address that the entry patches.
func parsePERelocations(reader *core.ByteReader, file *pe.File, image *core.Image, directories []pe.DataDirectory) {
	const baseRelocDirectory = 5
	if len(directories) <= baseRelocDirectory {
		return
	}
	directory := directories[baseRelocDirectory]
	if directory.VirtualAddress == 0 || directory.Size < 8 {
		return
	}
	const maxRelocBytes = 32 << 20
	readLen := directory.Size
	if readLen > maxRelocBytes {
		readLen = maxRelocBytes
	}
	data, err := peReadRVA(reader, file, directory.VirtualAddress, readLen)
	if err != nil || len(data) < 8 {
		return
	}
	order := binary.LittleEndian
	for offset := 0; offset+8 <= len(data); {
		pageRVA := order.Uint32(data[offset:])
		blockSize := int(order.Uint32(data[offset+4:]))
		if blockSize < 8 || offset+blockSize > len(data) {
			break
		}
		for entry := offset + 8; entry+2 <= offset+blockSize; entry += 2 {
			value := order.Uint16(data[entry:])
			kind := value >> 12
			if kind == 0 { // IMAGE_REL_BASED_ABSOLUTE is padding.
				continue
			}
			if uint64(pageRVA) > math.MaxUint64-image.Base || uint64(value&0xfff) > math.MaxUint64-image.Base-uint64(pageRVA) {
				continue
			}
			address := image.Base + uint64(pageRVA) + uint64(value&0xfff)
			image.Relocations = append(image.Relocations, core.Relocation{
				Address: address,
				Type:    peRelocationTypeName(kind),
			})
		}
		offset += blockSize
	}
}

func peRelocationTypeName(kind uint16) string {
	switch kind {
	case 1:
		return "IMAGE_REL_BASED_HIGH"
	case 2:
		return "IMAGE_REL_BASED_LOW"
	case 3:
		return "IMAGE_REL_BASED_HIGHLOW"
	case 4:
		return "IMAGE_REL_BASED_HIGHADJ"
	case 5:
		return "IMAGE_REL_BASED_MIPS_JMPADDR"
	case 7:
		return "IMAGE_REL_BASED_THUMB_MOV32"
	case 9:
		return "IMAGE_REL_BASED_MIPS_JMPADDR16"
	case 10:
		return "IMAGE_REL_BASED_DIR64"
	default:
		return fmt.Sprintf("IMAGE_REL_BASED_%d", kind)
	}
}

// parsePEDebug reads the CodeView record from the PE debug directory and keeps
// its PDB path. A PE image names its PDB only in this record; the path is not
// a section and has no virtual address of its own.
func parsePEDebug(reader *core.ByteReader, file *pe.File, image *core.Image, directories []pe.DataDirectory) {
	const debugDirectory = 6
	if len(directories) <= debugDirectory {
		return
	}
	directory := directories[debugDirectory]
	if directory.VirtualAddress == 0 || directory.Size < 28 {
		return
	}
	const maxDebugEntries = 64
	data, err := peReadRVA(reader, file, directory.VirtualAddress, directory.Size)
	if err != nil || len(data) < 28 {
		return
	}
	order := binary.LittleEndian
	for offset, entries := 0, 0; offset+28 <= len(data) && entries < maxDebugEntries; offset, entries = offset+28, entries+1 {
		kind := order.Uint32(data[offset+12:])
		size := order.Uint32(data[offset+16:])
		address := order.Uint32(data[offset+20:])
		if kind != 2 || size < 4 || address == 0 { // IMAGE_DEBUG_TYPE_CODEVIEW
			continue
		}
		if size > 4096 {
			size = 4096
		}
		record, err := peReadRVA(reader, file, address, size)
		if err != nil || len(record) < 8 {
			continue
		}
		path := pdbPathFromCodeView(record)
		if path != "" {
			image.PDBPath = path
			return
		}
	}
}

// pdbPathFromCodeView decodes the RSDS and NB10 CodeView layouts. Both end in
// a NUL-terminated UTF-8 path after a fixed header.
func pdbPathFromCodeView(record []byte) string {
	if len(record) < 8 {
		return ""
	}
	var start int
	switch string(record[:4]) {
	case "RSDS":
		start = 4 + 16 + 4 // GUID and age
	case "NB10":
		start = 4 + 4 + 4 + 4 // offset, signature, age
	default:
		return ""
	}
	if start >= len(record) {
		return ""
	}
	path := record[start:]
	if end := bytes.IndexByte(path, 0); end >= 0 {
		path = path[:end]
	}
	text := strings.TrimSpace(string(path))
	if text == "" {
		return ""
	}
	for _, value := range []byte(text) {
		if value < 0x20 || value > 0x7e {
			return ""
		}
	}
	return text
}

// parsePEImports reads the PE import directory directly from bounded RVA slices,
// avoiding stdlib pe.File.ImportedSymbols which reads the entire containing
// section (often >100 MB .rdata) into memory once per imported DLL.
func parsePEImports(reader *core.ByteReader, file *pe.File, image *core.Image, directories []pe.DataDirectory, isPE64 bool) {
	image.IAT = nil

	if len(directories) <= pe.IMAGE_DIRECTORY_ENTRY_IMPORT {
		return
	}
	directory := directories[pe.IMAGE_DIRECTORY_ENTRY_IMPORT]
	if directory.VirtualAddress == 0 || directory.Size < 20 {
		return
	}
	const (
		maxImportDirBytes = 4 << 20
		maxImportDLLs     = 1 << 14
		maxImportSymbols  = 1 << 20
		thunkChunkSize    = 4096
	)
	readLen := directory.Size
	if readLen > maxImportDirBytes {
		readLen = maxImportDirBytes
	}
	dirData, err := peReadRVA(reader, file, directory.VirtualAddress, readLen)
	if err != nil || len(dirData) < 20 {
		return
	}
	order := binary.LittleEndian
	step := uint32(4)
	if isPE64 {
		step = 8
	}
	var (
		thunkBuf [thunkChunkSize]byte
		strBuf   [512]byte
		total    int
		iatMin   uint32
		iatMax   uint32
	)
	descriptors := 0
	for off := 0; off+20 <= len(dirData) && descriptors < maxImportDLLs; off += 20 {
		descriptors++
		origFirstThunk := order.Uint32(dirData[off:])
		nameRVA := order.Uint32(dirData[off+12:])
		firstThunk := order.Uint32(dirData[off+16:])
		if origFirstThunk == 0 && nameRVA == 0 && firstThunk == 0 {
			break
		}
		if origFirstThunk == 0 {
			// Match stdlib debug/pe behavior when OriginalFirstThunk is absent,
			// while still falling back if Name is present? Only use FirstThunk when valid.
			origFirstThunk = firstThunk
		}
		if origFirstThunk == 0 || nameRVA == 0 {
			continue
		}
		_ = firstThunk
		dll, err := peReadCString(reader, file, nameRVA, strBuf[:])
		if err != nil || dll == "" {
			continue
		}
		curRVA := origFirstThunk
		for total < maxImportSymbols {
			n, err := peReadRVABuf(reader, file, curRVA, thunkBuf[:])
			if err != nil || n < int(step) {
				break
			}
			usable := (n / int(step)) * int(step)
			done := false
			for i := 0; i < usable && total < maxImportSymbols; i += int(step) {
				var entry uint64
				if isPE64 {
					entry = order.Uint64(thunkBuf[i:])
					if entry == 0 {
						done = true
						break
					}
					if entry&(1<<63) != 0 {
						continue
					}
				} else {
					v := order.Uint32(thunkBuf[i:])
					if v == 0 {
						done = true
						break
					}
					if v&(1<<31) != 0 {
						continue
					}
					entry = uint64(v)
				}
				if entry > math.MaxUint32-2 {
					continue
				}
				iatSlot := curRVA + uint32(i)
				if firstThunk != 0 {
					// OriginalFirstThunk names the ILT; the loader writes the
					// resolved address into FirstThunk. That second slot is the
					// one a call through the IAT reads.
					iatSlot = firstThunk + (curRVA - origFirstThunk) + uint32(i)
				}
				if iatMin == 0 || iatSlot < iatMin {
					iatMin = iatSlot
				}
				if iatMax == 0 || iatSlot+step > iatMax {
					iatMax = iatSlot + step
				}
				fn, err := peReadCString(reader, file, uint32(entry)+2, strBuf[:])
				if err != nil || fn == "" {
					continue
				}
				if firstThunk != 0 && uint64(iatSlot) <= math.MaxUint64-image.Base {
					if image.IATSlots == nil {
						image.IATSlots = make(map[uint64]string)
					}
					image.IATSlots[image.Base+uint64(iatSlot)] = fn
				}
				image.Symbols = append(image.Symbols, sym.Symbol{
					Name:     fn,
					Kind:     sym.SymbolFunction,
					Imported: true,
					Library:  dll,
				})
				total++
			}
			if done || uint64(curRVA)+uint64(usable) > math.MaxUint32 {
				break
			}
			curRVA += uint32(usable)
		}
	}
	if total > 0 && iatMin != 0 && iatMax > iatMin && uint64(iatMin) <= math.MaxUint64-image.Base {
		image.IAT = &core.IATInfo{Address: image.Base + uint64(iatMin), Size: uint64(iatMax - iatMin), Source: "import_descriptor"}
	}
}

// parsePEIATThunks scans executable sections for 6-byte `jmp [iat_slot]`
// (FF 25 <disp32>) import jump thunks whose target matches a known IAT slot,
// recording each thunk as a PLT entry and replacing any synthetic sub_0x...
// symbol at that address with the imported function name.
func parsePEIATThunks(reader *core.ByteReader, target *core.Target, image *core.Image, hints *core.BoundaryHints) {
	if reader == nil || image == nil || hints == nil || len(image.IATSlots) == 0 {
		return
	}
	if target.Architecture != core.ArchAMD64 && target.Architecture != core.Arch386 {
		return
	}
	is64 := target.Architecture == core.ArchAMD64
	const maxThunkScanBytes = 32 << 20
	symByAddr := make(map[uint64]int, len(image.Symbols))
	type fnRange struct{ start, end uint64 }
	var fnRanges []fnRange
	for i, s := range image.Symbols {
		if s.Address != 0 {
			symByAddr[s.Address] = i
			if !s.Imported && s.Kind == sym.SymbolFunction && s.Size > 0 {
				fnRanges = append(fnRanges, fnRange{start: s.Address, end: s.Address + s.Size})
			}
		}
	}
	sort.Slice(fnRanges, func(i, j int) bool { return fnRanges[i].start < fnRanges[j].start })
	insideFunc := func(addr uint64) bool {
		idx := sort.Search(len(fnRanges), func(i int) bool { return fnRanges[i].end > addr })
		return idx < len(fnRanges) && fnRanges[idx].start < addr && addr < fnRanges[idx].end
	}
	seenPLT := make(map[uint64]bool, len(hints.PLTTargets))
	for _, p := range hints.PLTTargets {
		seenPLT[p.Address] = true
	}
	const chunkSize = 64 << 10
	buf := make([]byte, chunkSize+6)
	var totalScanned uint64
	for _, sec := range hints.ExecSections {
		if sec.Size < 6 || totalScanned >= maxThunkScanBytes {
			continue
		}
		limit := sec.Size
		if totalScanned+limit > maxThunkScanBytes {
			limit = maxThunkScanBytes - totalScanned
		}
		totalScanned += limit
		var prevByte byte
		for off := uint64(0); off+6 <= limit; {
			readLen := limit - off
			if readLen > chunkSize+6 {
				readLen = chunkSize + 6
			}
			n, err := reader.ReadAt(buf[:readLen], int64(sec.Offset+off))
			if n < 6 {
				break
			}
			data := buf[:n]
			scanEnd := n - 6
			if off+uint64(n) < limit {
				scanEnd = chunkSize - 1
				if scanEnd > n-6 {
					scanEnd = n - 6
				}
			}
			for i := 0; i <= scanEnd; i++ {
				if data[i] != 0xff || data[i+1] != 0x25 {
					continue
				}
				// Skip REX-prefixed 7-byte tail jumps (e.g. `48 ff 25 <disp32>`) in PE32+
				// and any match strictly inside a .pdata runtime function body.
				if is64 {
					p := prevByte
					if i > 0 {
						p = data[i-1]
					}
					if p >= 0x40 && p <= 0x4f {
						continue
					}
				}
				va := sec.Address + off + uint64(i)
				if insideFunc(va) {
					continue
				}
				disp := binary.LittleEndian.Uint32(data[i+2 : i+6])
				var slot uint64
				if is64 {
					slot = uint64(int64(va+6) + int64(int32(disp)))
				} else {
					slot = uint64(disp)
				}
				name, ok := image.IATSlots[slot]
				if !ok || name == "" {
					continue
				}
				if !seenPLT[va] {
					seenPLT[va] = true
					hints.PLTTargets = append(hints.PLTTargets, core.PLTEntry{Address: va, Name: name})
				}
				if idx, exists := symByAddr[va]; exists {
					cur := &image.Symbols[idx]
					if cur.Name == "" || strings.HasPrefix(cur.Name, "sub_0x") {
						cur.Name = name
						cur.Imported = true
						cur.Kind = sym.SymbolFunction
					}
				} else {
					symByAddr[va] = len(image.Symbols)
					image.Symbols = append(image.Symbols, sym.Symbol{
						Name:     name,
						Address:  va,
						Size:     6,
						Kind:     sym.SymbolFunction,
						Imported: true,
					})
				}
				i += 5
			}
			if scanEnd >= 0 && scanEnd < n {
				prevByte = data[scanEnd]
			}
			if err != nil || off+uint64(n) >= limit {
				break
			}
			off += chunkSize
		}
	}
}

// deriveIAT prefers data directory 12. A PE that leaves it at zero still has a
// usable range when its import descriptors name FirstThunk slots; that range
// is what the loader actually fills.
func deriveIAT(image *core.Image, directories []pe.DataDirectory, isPE64 bool) {
	const iatDirectory = 12
	if len(directories) > iatDirectory {
		directory := directories[iatDirectory]
		if directory.VirtualAddress != 0 && directory.Size != 0 && uint64(directory.VirtualAddress) <= math.MaxUint64-image.Base {
			image.IAT = &core.IATInfo{Address: image.Base + uint64(directory.VirtualAddress), Size: uint64(directory.Size), Source: "data_directory"}
			return
		}
	}
	_ = isPE64
}

// uniqueAddresses removes duplicates while keeping the first occurrence.
func uniqueAddresses(addresses []uint64) []uint64 {
	if len(addresses) < 2 {
		return addresses
	}
	seen := make(map[uint64]bool, len(addresses))
	result := addresses[:0]
	for _, address := range addresses {
		if seen[address] {
			continue
		}
		seen[address] = true
		result = append(result, address)
	}
	return result
}

func peRVARange(reader *core.ByteReader, file *pe.File, rva uint32, size uint64) (uint64, uint64, error) {
	if reader == nil {
		return 0, 0, fmt.Errorf("PE RVA 0x%x has no backing reader", rva)
	}
	for _, section := range file.Sections {
		if rva < section.VirtualAddress || rva-section.VirtualAddress >= max(section.VirtualSize, section.Size) {
			continue
		}
		delta := rva - section.VirtualAddress
		if section.Offset == 0 || delta >= section.Size || size == 0 {
			return 0, 0, fmt.Errorf("PE RVA 0x%x has no file data", rva)
		}
		fileOffset := uint64(section.Offset) + uint64(delta)
		if reader.Size() <= 0 || fileOffset >= uint64(reader.Size()) {
			return 0, 0, fmt.Errorf("PE RVA 0x%x exceeds file size", rva)
		}
		avail := min(size, uint64(section.Size-delta), uint64(reader.Size())-fileOffset)
		return fileOffset, avail, nil
	}
	return 0, 0, fmt.Errorf("PE RVA 0x%x is not in a section", rva)
}

func peReadRVA(reader *core.ByteReader, file *pe.File, rva, size uint32) ([]byte, error) {
	offset, length, err := peRVARange(reader, file, rva, uint64(size))
	if err != nil {
		return nil, err
	}
	return reader.Bytes(offset, length)
}

func peReadRVABuf(reader *core.ByteReader, file *pe.File, rva uint32, dst []byte) (int, error) {
	offset, length, err := peRVARange(reader, file, rva, uint64(len(dst)))
	if err != nil {
		return 0, err
	}
	return reader.ReadAt(dst[:int(length)], int64(offset))
}

func peReadCString(reader *core.ByteReader, file *pe.File, rva uint32, scratch []byte) (string, error) {
	n, err := peReadRVABuf(reader, file, rva, scratch)
	if err != nil {
		return "", err
	}
	data := scratch[:n]
	end := 0
	for end < len(data) && data[end] != 0 {
		end++
	}
	return string(data[:end]), nil
}

func peArchitecture(machine uint16) core.Architecture {
	switch machine {
	case pe.IMAGE_FILE_MACHINE_AMD64:
		return core.ArchAMD64
	case pe.IMAGE_FILE_MACHINE_I386:
		return core.Arch386
	case pe.IMAGE_FILE_MACHINE_ARM64:
		return core.ArchARM64
	case pe.IMAGE_FILE_MACHINE_ARM, pe.IMAGE_FILE_MACHINE_ARMNT:
		return core.ArchARM
	default:
		return core.ArchUnknown
	}
}

func peOS(subsystem uint16) core.OperatingSystem {
	switch subsystem {
	// IMAGE_SUBSYSTEM_UNKNOWN (0) means the linker did not name an execution
	// environment. The image is still a Windows PE container, so treat it as
	// Windows instead of losing the only OS fact the loader has.
	case 0, pe.IMAGE_SUBSYSTEM_NATIVE, pe.IMAGE_SUBSYSTEM_WINDOWS_GUI,
		pe.IMAGE_SUBSYSTEM_WINDOWS_CUI, pe.IMAGE_SUBSYSTEM_NATIVE_WINDOWS,
		pe.IMAGE_SUBSYSTEM_WINDOWS_CE_GUI, pe.IMAGE_SUBSYSTEM_WINDOWS_BOOT_APPLICATION:
		return core.OSWindows
	default:
		// PE also describes firmware and other execution environments.
		return core.OSUnknown
	}
}
