// Package firmware provides shared target resolution, sparse address-space
// assembly, validation, and Cortex-M vector table detection for headerless
// firmware formats (Raw Binary, Intel HEX, Motorola S-Record).
package firmware

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	sym "github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

// MaxTextFirmwareBytes bounds ASCII record containers (Intel HEX, S-Record) so
// a huge binary or malformed input cannot exhaust memory during text parsing.
const MaxTextFirmwareBytes = 64 << 20

// Chunk is one decoded byte range before sorting, overlap checking, and
// contiguous coalescing.
type Chunk struct {
	Addr uint64
	Data []byte
	Line int
}

type archSpec struct {
	arch         core.Architecture
	defaultBits  int
	allowedBits  []int
	defaultOrder core.ByteOrder
	defaultMode  string
	machine      string
}

var archSpecs = map[string]archSpec{
	"amd64":     {core.ArchAMD64, 64, []int{64}, core.LittleEndian, "", "amd64"},
	"x86_64":    {core.ArchAMD64, 64, []int{64}, core.LittleEndian, "", "amd64"},
	"x64":       {core.ArchAMD64, 64, []int{64}, core.LittleEndian, "", "amd64"},
	"386":       {core.Arch386, 32, []int{32}, core.LittleEndian, "", "386"},
	"x86":       {core.Arch386, 32, []int{32}, core.LittleEndian, "", "386"},
	"i386":      {core.Arch386, 32, []int{32}, core.LittleEndian, "", "386"},
	"8086":      {core.Arch8086, 16, []int{16}, core.LittleEndian, "", "8086"},
	"x86_16":    {core.Arch8086, 16, []int{16}, core.LittleEndian, "", "8086"},
	"i8086":     {core.Arch8086, 16, []int{16}, core.LittleEndian, "", "8086"},
	"arm":       {core.ArchARM, 32, []int{32}, core.LittleEndian, "", "arm"},
	"arm32":     {core.ArchARM, 32, []int{32}, core.LittleEndian, "", "arm"},
	"armv7":     {core.ArchARM, 32, []int{32}, core.LittleEndian, "", "arm"},
	"thumb":     {core.ArchARM, 32, []int{32}, core.LittleEndian, "thumb", "arm-thumb"},
	"thumb2":    {core.ArchARM, 32, []int{32}, core.LittleEndian, "thumb2", "arm-thumb2"},
	"cortex-m":  {core.ArchARM, 32, []int{32}, core.LittleEndian, "thumb", "cortex-m"},
	"cortexm":   {core.ArchARM, 32, []int{32}, core.LittleEndian, "thumb", "cortex-m"},
	"arm-thumb": {core.ArchARM, 32, []int{32}, core.LittleEndian, "thumb", "arm-thumb"},
	"arm64":     {core.ArchARM64, 64, []int{64}, core.LittleEndian, "", "arm64"},
	"aarch64":   {core.ArchARM64, 64, []int{64}, core.LittleEndian, "", "arm64"},
	"riscv32":   {core.ArchRISCV32, 32, []int{32}, core.LittleEndian, "", "riscv32"},
	"rv32":      {core.ArchRISCV32, 32, []int{32}, core.LittleEndian, "", "riscv32"},
	"riscv64":   {core.ArchRISCV64, 64, []int{64}, core.LittleEndian, "", "riscv64"},
	"rv64":      {core.ArchRISCV64, 64, []int{64}, core.LittleEndian, "", "riscv64"},
	"mips":      {core.ArchMIPS, 32, []int{32}, core.BigEndian, "", "mips"},
	"mips32":    {core.ArchMIPS, 32, []int{32}, core.BigEndian, "", "mips"},
	"mipsbe":    {core.ArchMIPS, 32, []int{32}, core.BigEndian, "", "mips"},
	"mipsel":    {core.ArchMIPS, 32, []int{32}, core.LittleEndian, "", "mipsel"},
	"mipsle":    {core.ArchMIPS, 32, []int{32}, core.LittleEndian, "", "mipsel"},
	"mips64":    {core.ArchMIPS64, 64, []int{64}, core.BigEndian, "", "mips64"},
	"mips64be":  {core.ArchMIPS64, 64, []int{64}, core.BigEndian, "", "mips64"},
	"mips64el":  {core.ArchMIPS64, 64, []int{64}, core.LittleEndian, "", "mips64el"},
	"mips64le":  {core.ArchMIPS64, 64, []int{64}, core.LittleEndian, "", "mips64el"},
	"ppc":       {core.ArchPPC, 32, []int{32}, core.BigEndian, "", "ppc"},
	"ppc32":     {core.ArchPPC, 32, []int{32}, core.BigEndian, "", "ppc"},
	"powerpc":   {core.ArchPPC, 32, []int{32}, core.BigEndian, "", "ppc"},
	"ppc-vle":   {core.ArchPPC, 32, []int{32}, core.BigEndian, "vle", "ppc-vle"},
	"ppcvle":    {core.ArchPPC, 32, []int{32}, core.BigEndian, "vle", "ppc-vle"},
	"vle":       {core.ArchPPC, 32, []int{32}, core.BigEndian, "vle", "ppc-vle"},
	"ppc64":     {core.ArchPPC64, 64, []int{64}, core.BigEndian, "", "ppc64"},
	"powerpc64": {core.ArchPPC64, 64, []int{64}, core.BigEndian, "", "ppc64"},
	"ppc64le":   {core.ArchPPC64, 64, []int{64}, core.LittleEndian, "", "ppc64le"},
	"s390x":     {core.ArchS390X, 64, []int{64}, core.BigEndian, "", "s390x"},
	"loong64":   {core.ArchLOONG64, 64, []int{64}, core.LittleEndian, "", "loong64"},
	"loongarch64": {
		core.ArchLOONG64, 64, []int{64}, core.LittleEndian, "", "loong64",
	},
	"bpf":       {core.ArchBPF, 64, []int{64}, core.LittleEndian, "", "bpf"},
	"ebpf":      {core.ArchBPF, 64, []int{64}, core.LittleEndian, "", "bpf"},
	"sbpf":      {core.ArchSBPF, 64, []int{64}, core.LittleEndian, "", "sbpf"},
	"wasm":      {core.ArchWASM, 32, []int{32, 64}, core.LittleEndian, "", "wasm"},
	"wasm32":    {core.ArchWASM, 32, []int{32}, core.LittleEndian, "", "wasm"},
	"xtensa":    {core.ArchXtensa, 32, []int{32}, core.LittleEndian, "", "xtensa"},
	"esp32":     {core.ArchXtensa, 32, []int{32}, core.LittleEndian, "", "xtensa"},
	"esp8266":   {core.ArchXtensa, 32, []int{32}, core.LittleEndian, "", "xtensa"},
	"tricore":   {core.ArchTriCore, 32, []int{32}, core.LittleEndian, "", "tricore"},
	"tc16":      {core.ArchTriCore, 32, []int{32}, core.LittleEndian, "", "tricore"},
	"tc18":      {core.ArchTriCore, 32, []int{32}, core.LittleEndian, "", "tricore"},
	"sw_64":     {core.ArchSW64, 64, []int{64}, core.LittleEndian, "", "sw_64"},
	"sw64":      {core.ArchSW64, 64, []int{64}, core.LittleEndian, "", "sw_64"},
	"csky":      {core.ArchCSKY, 32, []int{32}, core.LittleEndian, "", "csky"},
	"cskyv2":    {core.ArchCSKY, 32, []int{32}, core.LittleEndian, "", "csky"},
	"v850":      {core.ArchV850, 32, []int{32}, core.LittleEndian, "", "v850"},
	"rh850":     {core.ArchV850, 32, []int{32}, core.LittleEndian, "", "rh850"},
	"arc":       {core.ArchARC, 32, []int{32}, core.LittleEndian, "", "arc"},
	"arcv2":     {core.ArchARC, 32, []int{32}, core.LittleEndian, "", "arcv2"},
	"hexagon":   {core.ArchHexagon, 32, []int{32}, core.LittleEndian, "", "hexagon"},
	"qdsp6":     {core.ArchHexagon, 32, []int{32}, core.LittleEndian, "", "hexagon"},
	"tms320c6x": {core.ArchTMS320C6x, 32, []int{32}, core.LittleEndian, "", "tms320c6x"},
	"c6x":       {core.ArchTMS320C6x, 32, []int{32}, core.LittleEndian, "", "tms320c6x"},
}

// ParseByteOrder normalizes an endian flag string.
func ParseByteOrder(raw string) (core.ByteOrder, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return "", nil
	case "little", "le", "lsb":
		return core.LittleEndian, nil
	case "big", "be", "msb":
		return core.BigEndian, nil
	default:
		return "", fmt.Errorf("invalid endian %q (want little or big)", raw)
	}
}

// ResolveTarget validates caller-supplied firmware target options and builds a
// core.Target. When requireArch is true (raw flat binary), an empty Arch fails
// with an actionable error. When requireArch is false (ihex, srec), an empty
// Arch succeeds with ArchUnknown plus a diagnostic advising --arch.
func ResolveTarget(opts core.TargetOverrides, requireArch bool, maxAddr uint64) (core.Target, []core.Diagnostic, error) {
	var diagnostics []core.Diagnostic

	if opts.Bits != 0 && opts.Bits != 16 && opts.Bits != 32 && opts.Bits != 64 {
		return core.Target{}, nil, fmt.Errorf("invalid --bits %d (want 16, 32, or 64)", opts.Bits)
	}
	var order core.ByteOrder
	if opts.ByteOrder != "" && opts.ByteOrder != core.ByteOrderUnknown {
		parsed, err := ParseByteOrder(string(opts.ByteOrder))
		if err != nil {
			return core.Target{}, nil, err
		}
		order = parsed
	}

	rawArch := strings.ToLower(strings.TrimSpace(string(opts.Arch)))
	if rawArch == "" || rawArch == string(core.ArchUnknown) {
		if requireArch {
			return core.Target{}, nil, fmt.Errorf("raw binary requires explicit target architecture (specify --arch, e.g. --arch arm, --arch cortex-m, --arch arm64, --arch riscv32, --arch amd64)")
		}
		bits := opts.Bits
		if bits == 0 {
			if maxAddr > math.MaxUint32 {
				bits = 64
			} else {
				bits = 32
			}
		}
		if order == "" {
			order = core.LittleEndian
		}
		diagnostics = append(diagnostics, core.Diagnostic{
			Code:    "firmware-arch-unspecified",
			Message: "firmware container does not encode CPU architecture; specify --arch (e.g. --arch cortex-m, --arch arm, --arch riscv32) to decode instructions",
		})
		return core.Target{
			OS:           core.OSBareMetal,
			Architecture: core.ArchUnknown,
			Bits:         bits,
			ByteOrder:    order,
			Mode:         opts.Mode,
		}, diagnostics, nil
	}

	spec, ok := archSpecs[rawArch]
	if !ok {
		return core.Target{}, nil, fmt.Errorf("unknown architecture %q (supported examples: amd64, 386, 8086, arm, cortex-m, thumb, arm64, riscv32, riscv64, mips, mipsel, mips64, ppc, ppc64, s390x, loong64, bpf, sbpf, wasm)", opts.Arch)
	}

	bits := spec.defaultBits
	if opts.Bits != 0 {
		allowed := false
		for _, b := range spec.allowedBits {
			if b == opts.Bits {
				allowed = true
				break
			}
		}
		if !allowed {
			return core.Target{}, nil, fmt.Errorf("conflicting target options: architecture %s requires %d-bit addresses, got --bits %d", spec.arch, spec.defaultBits, opts.Bits)
		}
		bits = opts.Bits
	}

	if order == "" {
		order = spec.defaultOrder
	}
	if (rawArch == "mipsel" || rawArch == "mipsle" || rawArch == "mips64el" || rawArch == "mips64le" || rawArch == "ppc64le") && order == core.BigEndian {
		return core.Target{}, nil, fmt.Errorf("conflicting target options: architecture %q implies little-endian, got --endian big", rawArch)
	}
	if (rawArch == "mipsbe" || rawArch == "mips64be") && order == core.LittleEndian {
		return core.Target{}, nil, fmt.Errorf("conflicting target options: architecture %q implies big-endian, got --endian little", rawArch)
	}

	mode := spec.defaultMode
	if opts.Mode != "" {
		mode = strings.ToLower(strings.TrimSpace(opts.Mode))
	}

	return core.Target{
		OS:           core.OSBareMetal,
		Architecture: spec.arch,
		Bits:         bits,
		ByteOrder:    order,
		Machine:      spec.machine,
		Mode:         mode,
	}, diagnostics, nil
}

// ValidateAddressRange checks for uint64 wraparound and target address-width
// overflow (16-bit, 32-bit, or 64-bit).
func ValidateAddressRange(addr, size uint64, bits int) error {
	if size == 0 {
		return nil
	}
	if size > math.MaxUint64-addr {
		return fmt.Errorf("address overflow: 0x%x + 0x%x exceeds 64-bit address space", addr, size)
	}
	end := addr + size
	switch bits {
	case 16:
		if end > 0x10000 {
			return fmt.Errorf("address overflow: 0x%x..0x%x exceeds 16-bit address space (0x10000)", addr, end)
		}
	case 32:
		if end > 0x100000000 {
			return fmt.Errorf("address overflow: 0x%x..0x%x exceeds 32-bit address space (0x100000000)", addr, end)
		}
	}
	return nil
}

// Segment is one coalesced contiguous byte span in the target address space.
type Segment struct {
	Addr uint64
	Data []byte
}

// ValidateTargetAddressRange checks address bounds for a concrete target.
// Intel 8086 real-mode uses 20-bit segmented physical addressing up to
// 0xFFFF<<4 + 0xFFFF = 0x10FFEF (covered by 0x110000), while generic 16-bit
// targets keep the strict 64 KiB limit.
func ValidateTargetAddressRange(addr, size uint64, target core.Target) error {
	if size == 0 {
		return nil
	}
	if size > math.MaxUint64-addr {
		return fmt.Errorf("address overflow: 0x%x + 0x%x exceeds 64-bit address space", addr, size)
	}
	if target.Bits == 16 && target.Architecture == core.Arch8086 {
		if addr+size > 0x110000 {
			return fmt.Errorf("address overflow: 0x%x..0x%x exceeds 8086 20-bit segmented address space (0x110000)", addr, addr+size)
		}
		return nil
	}
	return ValidateAddressRange(addr, size, target.Bits)
}

// CoalesceChunksForTarget validates address bounds for target and merges
// strictly adjacent ranges while preserving sparse gaps as separate segments.
func CoalesceChunksForTarget(chunks []Chunk, target core.Target) ([]Segment, error) {
	if len(chunks) == 0 {
		return nil, fmt.Errorf("firmware image contains no data records")
	}
	for _, c := range chunks {
		if len(c.Data) == 0 {
			continue
		}
		if err := ValidateTargetAddressRange(c.Addr, uint64(len(c.Data)), target); err != nil {
			if c.Line > 0 {
				return nil, fmt.Errorf("line %d: %w", c.Line, err)
			}
			return nil, err
		}
	}
	return coalesceValidatedChunks(chunks)
}

// CoalesceChunks validates address bounds and overlap on chunks, then merges
// strictly adjacent ranges while preserving sparse gaps as separate segments.
func CoalesceChunks(chunks []Chunk, bits int) ([]Segment, error) {
	if len(chunks) == 0 {
		return nil, fmt.Errorf("firmware image contains no data records")
	}
	for _, c := range chunks {
		if len(c.Data) == 0 {
			continue
		}
		if err := ValidateAddressRange(c.Addr, uint64(len(c.Data)), bits); err != nil {
			if c.Line > 0 {
				return nil, fmt.Errorf("line %d: %w", c.Line, err)
			}
			return nil, err
		}
	}
	return coalesceValidatedChunks(chunks)
}

func coalesceValidatedChunks(chunks []Chunk) ([]Segment, error) {
	sorted := make([]Chunk, len(chunks))
	copy(sorted, chunks)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].Addr < sorted[j].Addr
	})

	var segments []Segment
	for _, c := range sorted {
		if len(c.Data) == 0 {
			continue
		}
		if len(segments) == 0 {
			buf := make([]byte, len(c.Data))
			copy(buf, c.Data)
			segments = append(segments, Segment{Addr: c.Addr, Data: buf})
			continue
		}
		last := &segments[len(segments)-1]
		lastEnd := last.Addr + uint64(len(last.Data))
		if c.Addr < lastEnd {
			if c.Line > 0 {
				return nil, fmt.Errorf("line %d: overlapping segment at 0x%x (previous segment covers 0x%x..0x%x)", c.Line, c.Addr, last.Addr, lastEnd)
			}
			return nil, fmt.Errorf("overlapping segment at 0x%x (previous segment covers 0x%x..0x%x)", c.Addr, last.Addr, lastEnd)
		}
		if c.Addr == lastEnd {
			last.Data = append(last.Data, c.Data...)
		} else {
			buf := make([]byte, len(c.Data))
			copy(buf, c.Data)
			segments = append(segments, Segment{Addr: c.Addr, Data: buf})
		}
	}
	if len(segments) == 0 {
		return nil, fmt.Errorf("firmware image contains no payload bytes")
	}
	return segments, nil
}

// BuildSparseArtifact assembles a validated core.Artifact from coalesced sparse
// segments, applies Cortex-M vector table detection when applicable, and backs
// the sections with an in-memory ordered ByteReader.
func BuildSparseArtifact(
	ctx context.Context,
	name string,
	format core.Format,
	objectType string,
	target core.Target,
	segments []Segment,
	explicitEntry *uint64,
	diagnostics []core.Diagnostic,
	opts core.TargetOverrides,
) (*core.Artifact, error) {
	if len(segments) == 0 {
		return nil, fmt.Errorf("%s: no segments to map", format)
	}
	if opts.HasBaseAddr && opts.BaseAddr != segments[0].Addr {
		return nil, fmt.Errorf("conflicting --base-addr 0x%x: %s records already define addresses starting at 0x%x", opts.BaseAddr, format, segments[0].Addr)
	}

	totalLen := 0
	for _, seg := range segments {
		totalLen += len(seg.Data)
	}
	decoded := make([]byte, 0, totalLen)
	sections := make([]core.Section, 0, len(segments))
	execSections := make([]core.Region, 0, len(segments))
	for i, seg := range segments {
		off := uint64(len(decoded))
		decoded = append(decoded, seg.Data...)
		secName := ".text"
		if len(segments) > 1 {
			secName = fmt.Sprintf(".seg%d", i)
		}
		size := uint64(len(seg.Data))
		sections = append(sections, core.Section{
			Name:           secName,
			FileOffset:     off,
			FileSize:       size,
			VirtualAddress: seg.Addr,
			MemorySize:     size,
			Flags:          0x5, // read + execute
			Alloc:          true,
		})
		execSections = append(execSections, core.Region{
			Address: seg.Addr,
			Offset:  off,
			Size:    size,
		})
	}

	memReader, err := core.NewByteReader(name, bytes.NewReader(decoded), int64(len(decoded)))
	if err != nil {
		return nil, err
	}

	image := &core.Image{
		ObjectType: objectType,
		Base:       segments[0].Addr,
		Sections:   sections,
	}
	hints := &core.BoundaryHints{
		ExecSections: execSections,
	}

	if explicitEntry != nil {
		entry := *explicitEntry
		if target.Architecture == core.ArchARM && target.Bits == 32 && entry&1 == 1 {
			entry &^= 1
			if target.Mode == "" {
				target.Mode = "thumb"
			}
		}
		image.Entry = &entry
		if _, ok := image.SectionAt(entry); !ok {
			diagnostics = append(diagnostics, core.Diagnostic{
				Code:    "entry-outside-sections",
				Message: fmt.Sprintf("entry address 0x%x does not fall inside any mapped section", entry),
			})
		}
	}

	artifact, err := core.NewArtifact(ctx, memReader, format, target, image, diagnostics)
	if err != nil {
		return nil, err
	}
	artifact.Hints = hints

	// Detect ARM Cortex-M vector table on 32-bit little-endian ARM firmware.
	ApplyCortexMVectorTable(artifact)

	// Default entry to the start of the first executable section when neither
	// explicit entry records nor a Cortex-M vector table supplied one.
	if artifact.Image.Entry == nil && len(artifact.Hints.ExecSections) > 0 {
		entry := artifact.Hints.ExecSections[0].Address
		artifact.Image.Entry = &entry
	}
	ensureEntrySymbol(artifact)
	return artifact, nil
}

// BuildFlatArtifact assembles a validated core.Artifact for a raw flat binary
// backed directly by the input ByteReader.
func BuildFlatArtifact(
	ctx context.Context,
	reader *core.ByteReader,
	format core.Format,
	objectType string,
	target core.Target,
	baseAddr uint64,
	diagnostics []core.Diagnostic,
) (*core.Artifact, error) {
	size := uint64(reader.Size())
	if size == 0 {
		return nil, fmt.Errorf("%s: empty binary image", format)
	}
	if err := ValidateAddressRange(baseAddr, size, target.Bits); err != nil {
		return nil, err
	}
	image := &core.Image{
		ObjectType: objectType,
		Base:       baseAddr,
		Sections: []core.Section{{
			Name:           ".text",
			FileOffset:     0,
			FileSize:       size,
			VirtualAddress: baseAddr,
			MemorySize:     size,
			Flags:          0x5,
			Alloc:          true,
		}},
	}
	hints := &core.BoundaryHints{
		ExecSections: []core.Region{{
			Address: baseAddr,
			Offset:  0,
			Size:    size,
		}},
	}
	artifact, err := core.NewArtifact(ctx, reader, format, target, image, diagnostics)
	if err != nil {
		return nil, err
	}
	artifact.Hints = hints

	ApplyCortexMVectorTable(artifact)

	if artifact.Image.Entry == nil && len(artifact.Hints.ExecSections) > 0 {
		entry := artifact.Hints.ExecSections[0].Address
		artifact.Image.Entry = &entry
	}
	ensureEntrySymbol(artifact)
	return artifact, nil
}

func ensureEntrySymbol(artifact *core.Artifact) {
	if artifact == nil || artifact.Image == nil || artifact.Image.Entry == nil {
		return
	}
	entry := *artifact.Image.Entry
	for _, s := range artifact.Image.Symbols {
		if s.Kind == sym.SymbolFunction && s.Address == entry {
			return
		}
	}
	artifact.Image.SetSymbols(append(artifact.Image.Symbols, sym.Symbol{
		Name:    "start",
		Address: entry,
		Kind:    sym.SymbolFunction,
	}))
	if artifact.Hints != nil {
		artifact.Hints.FunctionStarts = appendUniqueUint64(artifact.Hints.FunctionStarts, entry)
	}
}

var cortexMStandardVectors = map[int]string{
	1:  "Reset_Handler",
	2:  "NMI_Handler",
	3:  "HardFault_Handler",
	4:  "MemManage_Handler",
	5:  "BusFault_Handler",
	6:  "UsageFault_Handler",
	11: "SVCall_Handler",
	12: "DebugMon_Handler",
	14: "PendSV_Handler",
	15: "SysTick_Handler",
}

func cortexMVectorName(index int) string {
	if name, ok := cortexMStandardVectors[index]; ok {
		return name
	}
	if index >= 16 {
		return fmt.Sprintf("IRQ%d_Handler", index-16)
	}
	return fmt.Sprintf("Exception%d_Handler", index)
}

// ApplyCortexMVectorTable detects an ARMv6-M/ARMv7-M/ARMv8-M vector table at
// the start of the lowest mapped section, splits .isr_vector from executable
// code, sets Thumb mode and Reset_Handler entry, records __initial_sp, and
// publishes every interrupt handler address as a function symbol and boundary
// hint.
func ApplyCortexMVectorTable(artifact *core.Artifact) bool {
	if artifact == nil || artifact.Image == nil || artifact.Reader == nil {
		return false
	}
	if artifact.Target.Architecture != core.ArchARM || artifact.Target.Bits != 32 || artifact.Target.ByteOrder != core.LittleEndian {
		return false
	}
	if len(artifact.Image.Sections) == 0 {
		return false
	}
	sec0 := artifact.Image.Sections[0]
	if sec0.FileSize < 16 || sec0.VirtualAddress&3 != 0 {
		return false
	}
	maxRead := sec0.FileSize
	if maxRead > 1024 {
		maxRead = 1024
	}
	raw, err := artifact.Reader.Bytes(sec0.FileOffset, maxRead)
	if err != nil || len(raw) < 16 {
		return false
	}

	initialSP := binary.LittleEndian.Uint32(raw[0:4])
	resetWord := binary.LittleEndian.Uint32(raw[4:8])
	// Initial MSP must be non-zero, 4-byte aligned, and outside the flash
	// vector/code base (typically SRAM 0x10000000..0x3FFFFFFF or RAM above flash).
	if initialSP == 0 || initialSP&3 != 0 {
		return false
	}
	if sec, ok := artifact.Image.SectionAt(uint64(initialSP)); ok && sec.VirtualAddress == sec0.VirtualAddress {
		return false
	}
	// Reset vector MUST carry the Thumb interworking bit (LSB=1) and point past
	// the initial 4 vector slots into a mapped section.
	if resetWord&1 == 0 {
		return false
	}
	resetAddr := uint64(resetWord &^ 1)
	if resetAddr < sec0.VirtualAddress+16 {
		return false
	}
	if _, ok := artifact.Image.SectionAt(resetAddr); !ok {
		return false
	}

	type vecEntry struct {
		index int
		addr  uint64
		name  string
	}
	vectors := []vecEntry{{index: 1, addr: resetAddr, name: "Reset_Handler"}}
	minTarget := resetAddr
	if _, ok := artifact.Image.SectionAt(resetAddr); !ok {
		return false
	}

	maxSlots := len(raw) / 4
	if maxSlots > 256 {
		maxSlots = 256
	}
	tableSlots := 2
	for i := 2; i < maxSlots; i++ {
		slotAddr := sec0.VirtualAddress + uint64(i*4)
		if slotAddr >= minTarget {
			break
		}
		word := binary.LittleEndian.Uint32(raw[i*4 : i*4+4])
		if word == 0 {
			tableSlots = i + 1
			continue
		}
		if word&1 == 0 {
			if i < 4 {
				return false
			}
			break
		}
		target := uint64(word &^ 1)
		if target < sec0.VirtualAddress+16 {
			if i < 4 {
				return false
			}
			break
		}
		if _, ok := artifact.Image.SectionAt(target); !ok {
			if i < 4 {
				return false
			}
			break
		}
		if target < minTarget && target >= sec0.VirtualAddress+uint64((i+1)*4) {
			minTarget = target
		}
		vectors = append(vectors, vecEntry{
			index: i,
			addr:  target,
			name:  cortexMVectorName(i),
		})
		tableSlots = i + 1
	}

	tableBytes := uint64(tableSlots * 4)
	if minTarget > sec0.VirtualAddress && minTarget < sec0.VirtualAddress+sec0.FileSize && minTarget >= sec0.VirtualAddress+tableBytes {
		// If all vectors ended right at minTarget (normal linker script layout),
		// align the vector table end with minTarget so code starts cleanly.
		if minTarget-sec0.VirtualAddress <= 1024 {
			tableBytes = minTarget - sec0.VirtualAddress
		}
	}

	// Split sec0 into non-executable .isr_vector and executable .text when code
	// follows the vector table in the same section.
	if tableBytes < sec0.FileSize {
		vecSec := core.Section{
			Name:           ".isr_vector",
			FileOffset:     sec0.FileOffset,
			FileSize:       tableBytes,
			VirtualAddress: sec0.VirtualAddress,
			MemorySize:     tableBytes,
			Flags:          0x4, // read-only
			Alloc:          true,
		}
		codeSec := core.Section{
			Name:           sec0.Name,
			FileOffset:     sec0.FileOffset + tableBytes,
			FileSize:       sec0.FileSize - tableBytes,
			VirtualAddress: sec0.VirtualAddress + tableBytes,
			MemorySize:     sec0.MemorySize - tableBytes,
			Flags:          0x5, // read + execute
			Alloc:          true,
		}
		newSections := make([]core.Section, 0, len(artifact.Image.Sections)+1)
		newSections = append(newSections, vecSec, codeSec)
		newSections = append(newSections, artifact.Image.Sections[1:]...)
		artifact.Image.Sections = newSections

		if artifact.Hints != nil {
			var newExec []core.Region
			for _, reg := range artifact.Hints.ExecSections {
				if reg.Address == sec0.VirtualAddress && reg.Size == sec0.FileSize {
					newExec = append(newExec, core.Region{
						Address: codeSec.VirtualAddress,
						Offset:  codeSec.FileOffset,
						Size:    codeSec.FileSize,
					})
				} else {
					newExec = append(newExec, reg)
				}
			}
			artifact.Hints.ExecSections = newExec
		}
	}

	// Switch target to Thumb mode and record Cortex-M metadata.
	if artifact.Target.Mode == "" || artifact.Target.Mode == "arm" {
		artifact.Target.Mode = "thumb"
	}
	if artifact.Target.Machine == "" || artifact.Target.Machine == "arm" || artifact.Target.Machine == "arm-thumb" {
		artifact.Target.Machine = "cortex-m"
	}
	if artifact.Image.Entry == nil || *artifact.Image.Entry == sec0.VirtualAddress || *artifact.Image.Entry == resetAddr || *artifact.Image.Entry == (resetAddr|1) {
		entry := resetAddr
		artifact.Image.Entry = &entry
	}

	// Deduplicate handler addresses (multiple IRQs often alias Default_Handler).
	// Keep the lowest-index name as canonical (Reset_Handler > NMI > HardFault > ...).
	byAddr := make(map[uint64]vecEntry, len(vectors))
	var addrs []uint64
	for _, v := range vectors {
		if _, exists := byAddr[v.addr]; !exists {
			byAddr[v.addr] = v
			addrs = append(addrs, v.addr)
		}
	}
	sort.Slice(addrs, func(i, j int) bool { return addrs[i] < addrs[j] })

	symbols := make([]sym.Symbol, 0, len(artifact.Image.Symbols)+len(addrs)+1)
	symbols = append(symbols, artifact.Image.Symbols...)
	symbols = append(symbols, sym.Symbol{
		Name:    "__initial_sp",
		Address: uint64(initialSP),
		Kind:    sym.SymbolObject,
	})
	for _, addr := range addrs {
		v := byAddr[addr]
		symbols = append(symbols, sym.Symbol{
			Name:    v.name,
			Address: addr,
			Kind:    sym.SymbolFunction,
		})
		if artifact.Hints != nil {
			artifact.Hints.FunctionStarts = appendUniqueUint64(artifact.Hints.FunctionStarts, addr)
		}
	}
	artifact.Image.SetSymbols(symbols)
	artifact.Diagnostics = append(artifact.Diagnostics, core.Diagnostic{
		Code:    "cortex-m-vector-table",
		Message: fmt.Sprintf("Cortex-M vector table at 0x%x: initial_sp=0x%x reset=0x%x handlers=%d", sec0.VirtualAddress, initialSP, resetAddr, len(addrs)),
	})
	return true
}

func appendUniqueUint64(list []uint64, v uint64) []uint64 {
	for _, existing := range list {
		if existing == v {
			return list
		}
	}
	return append(list, v)
}
