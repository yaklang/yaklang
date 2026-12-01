package core

import (
	"bytes"
	"debug/dwarf"
	"errors"
	"fmt"
	"math"
	"unicode"
	"unicode/utf8"
)

type Origin struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

type Diagnostic struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Artifact is the result of loading one input. It owns the per-input ByteReader
// and records the loader and parser selected for that input, so callers can go
// from a path to LowIR through this value.
type Artifact struct {
	Origin Origin    `json:"origin"`
	Kind   InputKind `json:"kind"`
	Format Format    `json:"format"`
	Target Target    `json:"target"`
	Image  *Image    `json:"image,omitempty"`
	// Managed is set when the container carries CLI metadata instead of (or in
	// addition to) machine code. Kind is then KindBytecode, and the Target
	// architecture describes the container, not the IL payload.
	Managed     *ManagedImage `json:"managed,omitempty"`
	Diagnostics []Diagnostic  `json:"diagnostics,omitempty"`

	Hints *BoundaryHints `json:"-"`

	// Language records the compiler family behind this image. A loader reads the
	// container; the language layer reads compiler metadata inside it. It is nil
	// for a container the layer does not inspect, such as a relocatable object
	// that carries no complete image.
	Language *LanguageReport `json:"language,omitempty"`

	// DWARF holds debug type and variable information when the input carries
	// it. The container loader parses the debug sections exactly once and
	// stores the result here; consumers share this value and never rebuild it.
	// core.DwarfFromSections is the one assembly helper for PE, COFF and
	// Mach-O; ELF uses the standard library's elf.File.DWARF. It is nil for a
	// stripped image or a format without DWARF support.
	DWARF *dwarf.Data `json:"-"`

	Reader *ByteReader `json:"-"`
	Loader Loader      `json:"-"`
	Parser Parser      `json:"-"`
}

var (
	ErrNoParser       = errors.New("no parser for target architecture")
	ErrNoDisassembler = errors.New("parser cannot render assembly")
	ErrRegion         = errors.New("region is outside the artifact")
	// ErrNotExecutable marks an address range that maps to a section without
	// execute permission. The message names the section and its flags.
	ErrNotExecutable = errors.New("region is not executable")
)

// Close releases the input source when it is owned by the artifact, as in
// Catalog.OpenFile. Borrowed sources are not closed.
func (a *Artifact) Close() error {
	if a == nil || a.Reader == nil {
		return nil
	}
	return a.Reader.Close()
}

// Region identifies a contiguous range in both file and image space.
type Region struct {
	Address uint64 `json:"address"`
	Offset  uint64 `json:"offset"`
	Size    uint64 `json:"size"`
}

// RegionAt maps a virtual address range to a file-backed region. Zero-filled
// ranges and ranges crossing a section boundary are rejected.
func (a *Artifact) RegionAt(address, size uint64) (Region, error) {
	if a == nil || a.Image == nil {
		return Region{}, fmt.Errorf("%w: artifact has no image", ErrRegion)
	}
	if size == 0 {
		return Region{}, fmt.Errorf("%w: empty range", ErrRegion)
	}
	if size > math.MaxUint64-address {
		return Region{}, fmt.Errorf("%w: address range overflows", ErrRegion)
	}
	section, ok := a.Image.SectionAt(address)
	if !ok {
		return Region{}, fmt.Errorf("%w: address 0x%x is not in a section", ErrRegion, address)
	}
	delta := address - section.VirtualAddress
	if delta >= section.FileSize {
		return Region{}, fmt.Errorf("%w: address 0x%x is zero-fill only", ErrRegion, address)
	}
	if size > section.FileSize-delta {
		return Region{}, fmt.Errorf("%w: range crosses section %q file data", ErrRegion, section.Name)
	}
	return Region{Address: address, Offset: section.FileOffset + delta, Size: size}, nil
}

// EntryRegion returns the file-backed region that starts at the image entry
// point. The caller supplies the byte count because the header does not encode
// the size of the entry function.
func (a *Artifact) EntryRegion(size uint64) (Region, error) {
	if a == nil || a.Image == nil {
		return Region{}, fmt.Errorf("%w: artifact has no image", ErrRegion)
	}
	entry, ok := a.Image.EntryPoint()
	if !ok {
		return Region{}, fmt.Errorf("%w: image has no entry point", ErrRegion)
	}
	return a.RegionAt(entry, size)
}

// SectionInfo is one section with the two facts a consumer needs without
// knowing the container format: whether it is executable and whether it has
// file-backed bytes. Executable comes from BoundaryHints.ExecSections, so a
// caller never has to interpret format-specific flags.
type SectionInfo struct {
	Name           string `json:"name"`
	VirtualAddress uint64 `json:"virtual_address"`
	FileOffset     uint64 `json:"file_offset"`
	FileSize       uint64 `json:"file_size"`
	MemorySize     uint64 `json:"memory_size"`
	Flags          uint64 `json:"flags"`
	Type           uint32 `json:"type,omitempty"`
	EntSize        uint64 `json:"entsize,omitempty"`
	Link           uint32 `json:"link,omitempty"`
	Info           uint32 `json:"info,omitempty"`
	Executable     bool   `json:"executable"`
	Writable       bool   `json:"writable"`
	FileBacked     bool   `json:"file_backed"`
	Alloc          bool   `json:"alloc"`
}

// SectionInfos returns every section in image order.
func (a *Artifact) SectionInfos() []SectionInfo {
	if a == nil || a.Image == nil {
		return nil
	}
	result := make([]SectionInfo, 0, len(a.Image.Sections))
	for index := range a.Image.Sections {
		section := &a.Image.Sections[index]
		result = append(result, SectionInfo{
			Name:           section.Name,
			VirtualAddress: section.VirtualAddress,
			FileOffset:     section.FileOffset,
			FileSize:       section.FileSize,
			MemorySize:     section.MemorySize,
			Flags:          section.Flags,
			Type:           section.Type,
			EntSize:        section.EntSize,
			Link:           section.Link,
			Info:           section.Info,
			Executable:     a.sectionExecutable(section),
			Writable:       section.Writable,
			FileBacked:     section.FileSize > 0,
			Alloc:          section.Alloc,
		})
	}
	return result
}

// sectionExecutable reports whether a loader marked the section executable. An
// artifact without hints keeps the previous permissive behaviour, because a
// hand-built test image may carry no hints at all.
func (a *Artifact) sectionExecutable(section *Section) bool {
	if section == nil {
		return false
	}
	if a.Hints == nil || len(a.Hints.ExecSections) == 0 {
		return true
	}
	for _, region := range a.Hints.ExecSections {
		if section.VirtualAddress >= region.Address && section.VirtualAddress-region.Address < region.Size {
			return true
		}
	}
	return false
}

// ExecutableRegionAt maps an address range to file-backed bytes and rejects a
// range that starts in a non-executable section. Callers that decode machine
// code use it instead of RegionAt.
func (a *Artifact) ExecutableRegionAt(address, size uint64) (Region, error) {
	region, err := a.RegionAt(address, size)
	if err != nil {
		return Region{}, err
	}
	section, ok := a.Image.SectionAt(address)
	if !ok {
		return Region{}, fmt.Errorf("%w: address 0x%x is not in a section", ErrNotExecutable, address)
	}
	if !a.sectionExecutable(section) {
		return Region{}, fmt.Errorf("%w: section %q at 0x%x flags=0x%x", ErrNotExecutable, section.Name, section.VirtualAddress, section.Flags)
	}
	return region, nil
}

// StringAt returns a NUL-terminated printable string that starts at an image
// address. It reads at most max bytes from the file-backed part of the section.
func (a *Artifact) StringAt(address, max uint64) (string, bool) {
	if a == nil || a.Reader == nil || a.Image == nil {
		return "", false
	}
	section, ok := a.Image.SectionAt(address)
	if !ok || section.VirtualAddress == 0 {
		return "", false
	}
	delta := address - section.VirtualAddress
	if delta >= section.FileSize {
		return "", false
	}
	size := section.FileSize - delta
	if max > 0 && size > max {
		size = max
	}
	data, err := a.Reader.Bytes(section.FileOffset+delta, size)
	if err != nil {
		return "", false
	}
	end := bytes.IndexByte(data, 0)
	if end <= 0 {
		return "", false
	}
	data = data[:end]
	if !utf8.Valid(data) {
		return "", false
	}
	for _, r := range string(data) {
		if !unicode.IsPrint(r) && r != '\n' && r != '\r' && r != '\t' {
			return "", false
		}
	}
	return string(data), true
}

func (a *Artifact) RegionReader(region Region) (*ByteReader, error) {
	if region.Size == 0 {
		return nil, fmt.Errorf("%w: empty range", ErrRegion)
	}
	if err := a.Reader.CheckRange(region.Offset, region.Size); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrRegion, err)
	}
	if region.Size > math.MaxUint64-region.Address {
		return nil, fmt.Errorf("%w: address range overflows", ErrRegion)
	}
	reader, err := a.Reader.Slice(region.Offset, region.Size)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrRegion, err)
	}
	return reader, nil
}
