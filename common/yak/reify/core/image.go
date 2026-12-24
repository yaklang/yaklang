package core

import (
	"sort"
	"strings"
	"sync"

	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

// Section preserves header facts. FileSize is zero for zero-filled sections.
// FileOffset is relative to Origin; VirtualAddress is an image address before
// runtime relocation. Flags retain their file-format-specific meaning, and
// Writable states the one fact consumers need in a format-neutral form.
type Section struct {
	Name           string `json:"name"`
	FileOffset     uint64 `json:"file_offset"`
	FileSize       uint64 `json:"file_size"`
	VirtualAddress uint64 `json:"virtual_address"`
	MemorySize     uint64 `json:"memory_size"`
	Flags          uint64 `json:"flags"`
	// Type, EntSize, Link and Info are the raw ELF section-header fields.
	// Non-ELF loaders leave them zero.
	Type    uint32 `json:"type,omitempty"`
	EntSize uint64 `json:"entsize,omitempty"`
	Link    uint32 `json:"link,omitempty"`
	Info    uint32 `json:"info,omitempty"`
	// Writable reports whether the section can change while the program runs.
	// A loader sets it from its own section attributes, so a consumer never has to
	// recognize section names.
	Writable bool `json:"writable,omitempty"`
	// Alloc reports whether the section occupies a virtual address at run time.
	// A non-allocated section (a symbol table, a comment, a debug string) has no
	// virtual address; its offset is a file offset, not an address.
	Alloc bool `json:"alloc,omitempty"`
}

// RelocationState explicitly records whether a relocation's target address was
// resolved, distinguishing a resolved zero value from an undefined/missing or
// unsupported entry.
type RelocationState string

const (
	// RelocStateUnknown is the zero value for legacy inputs that did not set an
	// explicit state. Consumers treat Value!=0 or HasValue as resolved and keep
	// ambiguous Value==0 entries symbolic with a diagnostic.
	RelocStateUnknown     RelocationState = ""
	RelocStateResolved    RelocationState = "resolved"
	RelocStateUnresolved  RelocationState = "unresolved"
	RelocStateMissing     RelocationState = "missing"
	RelocStateUnsupported RelocationState = "unsupported"
)

// Relocation states the value a loader writes at an address before the program
// runs. A position-independent image leaves zero in the file and relies on the
// dynamic linker, so reading the bytes alone is not enough. A relocatable object
// may leave unresolved symbols symbolic while recording explicit State, Addend,
// Section, and Width metadata so lifters never confuse Value==0 with undefined.
type Relocation struct {
	Address   uint64          `json:"address"`
	Value     uint64          `json:"value"`
	Addend    int64           `json:"addend,omitempty"`
	HasAddend bool            `json:"has_addend,omitempty"`
	HasValue  bool            `json:"has_value,omitempty"`
	State     RelocationState `json:"state,omitempty"`
	Section   string          `json:"section,omitempty"`
	Width     uint8           `json:"width,omitempty"`
	Type      string          `json:"type,omitempty"`
	Symbol    string          `json:"symbol,omitempty"`
}

// IsResolved reports whether this relocation carries a concrete resolved target
// value (which may legitimately be 0 when State==RelocStateResolved or HasValue).
func (r Relocation) IsResolved() bool {
	switch r.State {
	case RelocStateResolved:
		return true
	case RelocStateUnresolved, RelocStateMissing, RelocStateUnsupported:
		return false
	default:
		return r.HasValue || r.Value != 0
	}
}

// EffectiveWidth returns the relocation field byte width, inferring it from
// common relocation type names when Width is omitted.
func (r Relocation) EffectiveWidth() uint8 {
	if r.Width > 0 {
		return r.Width
	}
	switch r.Type {
	case "R_X86_64_PC32", "R_X86_64_PLT32", "R_X86_64_32", "R_X86_64_32S",
		"R_X86_64_GOTPCREL", "R_X86_64_GOTPCRELX", "R_X86_64_REX_GOTPCRELX",
		"R_X86_64_GOT32", "R_X86_64_GOTPC32", "R_AARCH64_ABS32":
		return 4
	case "R_X86_64_64", "R_X86_64_PC64", "R_X86_64_RELATIVE", "R_X86_64_GLOB_DAT",
		"R_X86_64_JUMP_SLOT", "R_X86_64_GOTOFF64", "R_X86_64_IRELATIVE",
		"R_AARCH64_ABS64", "R_AARCH64_RELATIVE", "R_AARCH64_GLOB_DAT", "R_AARCH64_JUMP_SLOT":
		return 8
	}
	return 0
}

// ProgramHeader is one ELF program-header entry. Non-ELF loaders leave the
// slice empty.
// IATInfo is one import address table range.
type IATInfo struct {
	Address uint64 `json:"address"`
	Size    uint64 `json:"size"`
	Source  string `json:"source,omitempty"`
}

type ProgramHeader struct {
	Type     uint32 `json:"type"`
	Flags    uint32 `json:"flags"`
	Offset   uint64 `json:"offset"`
	Vaddr    uint64 `json:"vaddr"`
	Paddr    uint64 `json:"paddr"`
	FileSize uint64 `json:"file_size"`
	MemSize  uint64 `json:"mem_size"`
	Align    uint64 `json:"align"`
}

// Image is a concrete, format-neutral address-space view. Loaders fill it from
// their format headers; consumers do not need a format-specific image type.
// EntryPoint reports whether a header-derived entry address is available.
type Image struct {
	ObjectType     string          `json:"object_type"`
	Base           uint64          `json:"image_base,omitempty"`
	Entry          *uint64         `json:"entry_point,omitempty"`
	Sections       []Section       `json:"sections"`
	ProgramHeaders []ProgramHeader `json:"program_headers,omitempty"`
	Symbols        []symbol.Symbol `json:"symbols,omitempty"`
	Relocations    []Relocation    `json:"relocations,omitempty"`
	// DynamicLibraries lists DT_NEEDED (or the platform equivalent) names.
	DynamicLibraries []string `json:"dynamic_libraries,omitempty"`
	// PointerFixups maps a data slot address to the pointer value a container
	// fixup resolves there. It is kept out of Relocations and JSON because it
	// describes pointer payloads inside data, not code references; language
	// layers use PointerFixupAt when decoding metadata.
	PointerFixups map[uint64]uint64 `json:"-"`
	// PDBPath is the CodeView record path from a PE debug directory. It is
	// empty for ELF and Mach-O images.
	PDBPath string `json:"pdb_path,omitempty"`
	// IAT is the import address table. A PE may leave directory entry 12 at
	// zero while its import descriptors still name a usable table.
	IAT *IATInfo `json:"iat,omitempty"`
	// IATSlots maps an import address table slot VA to the imported name.
	// A PE stores an ILT RVA in that slot before the loader writes the final
	// address; resolving by slot keeps that RVA out of function pointers.
	IATSlots map[uint64]string `json:"-"`
	// GuardCFDispatches holds the VAs of Windows Control Flow Guard / eXtended
	// Flow Guard indirect call dispatch pointers (GuardCFDispatchFunctionPointer,
	// GuardXFGDispatchFunctionPointer, GuardXFGTableDispatchFunctionPointer).
	// An indirect call `call [slot]` dispatches to the function pointer in rax/eax.
	GuardCFDispatches []uint64 `json:"guard_cf_dispatches,omitempty"`

	// Compact lazy indexes storing int32 indices into Symbols/Relocations so the
	// index never duplicates full symbol.Symbol or Relocation values in memory.
	once              sync.Once
	byAddressFirst    map[uint64]int32
	byAddressExtra    map[uint64][]int32
	byName            map[string]int32
	byMangled         map[string]int32
	sizedSymbols      []int32
	sizedMaxEnd       []uint64
	sortedAddrs       []uint64
	relocOnce         sync.Once
	relocDirectSorted bool
	relocSorted       []int32
}

// SetSymbols replaces the symbol table during artifact construction. Call it
// before publishing the image to concurrent readers; it invalidates the lazy
// indexes when a metadata layer adds or renames symbols.
func (i *Image) SetSymbols(symbols []symbol.Symbol) {
	i.Symbols = symbols
	i.once = sync.Once{}
	i.byAddressFirst = nil
	i.byAddressExtra = nil
	i.byName = nil
	i.byMangled = nil
	i.sizedSymbols = nil
	i.sizedMaxEnd = nil
	i.sortedAddrs = nil
}

func (i *Image) ensureSymbolIndex() {
	i.once.Do(func() {
		n := len(i.Symbols)
		i.byAddressFirst = make(map[uint64]int32, n)
		i.byName = make(map[string]int32, n)
		var mangledCount int
		var sizedCount int
		_, zeroMapped := i.SectionAt(0)
		var addrCount int
		for idx := range i.Symbols {
			entry := &i.Symbols[idx]
			if entry.Mangled != "" {
				mangledCount++
			}
			if !entry.Imported && (entry.Address != 0 || zeroMapped) {
				addrCount++
				if entry.Size > 0 {
					sizedCount++
				}
			}
		}
		if mangledCount > 0 {
			i.byMangled = make(map[string]int32, mangledCount)
		}
		if sizedCount > 0 {
			i.sizedSymbols = make([]int32, 0, sizedCount)
		}
		if addrCount > 0 {
			i.sortedAddrs = make([]uint64, 0, addrCount)
		}
		for idx := range i.Symbols {
			entry := &i.Symbols[idx]
			pos := int32(idx)
			if first, exists := i.byAddressFirst[entry.Address]; exists {
				if i.byAddressExtra == nil {
					i.byAddressExtra = make(map[uint64][]int32)
				}
				extra := i.byAddressExtra[entry.Address]
				if len(extra) == 0 {
					extra = []int32{first, pos}
				} else {
					extra = append(extra, pos)
				}
				i.byAddressExtra[entry.Address] = extra
			} else {
				i.byAddressFirst[entry.Address] = pos
			}
			if entry.Name != "" {
				if _, exists := i.byName[entry.Name]; !exists {
					i.byName[entry.Name] = pos
				}
			}
			if entry.Mangled != "" && i.byMangled != nil {
				if _, exists := i.byMangled[entry.Mangled]; !exists {
					i.byMangled[entry.Mangled] = pos
				}
			}
			if !entry.Imported && (entry.Address != 0 || zeroMapped) {
				i.sortedAddrs = append(i.sortedAddrs, entry.Address)
				if entry.Size > 0 {
					i.sizedSymbols = append(i.sizedSymbols, pos)
				}
			}
		}
		if len(i.sizedSymbols) > 1 {
			sort.Slice(i.sizedSymbols, func(a, b int) bool {
				sa := i.Symbols[i.sizedSymbols[a]].Address
				sb := i.Symbols[i.sizedSymbols[b]].Address
				if sa != sb {
					return sa < sb
				}
				return i.sizedSymbols[a] < i.sizedSymbols[b]
			})
		}
		if len(i.sizedSymbols) > 0 {
			i.sizedMaxEnd = make([]uint64, len(i.sizedSymbols))
			var maxEnd uint64
			for pos, symIdx := range i.sizedSymbols {
				entry := &i.Symbols[symIdx]
				end := entry.Address + entry.Size
				if end < entry.Address {
					end = ^uint64(0)
				}
				if end > maxEnd {
					maxEnd = end
				}
				i.sizedMaxEnd[pos] = maxEnd
			}
		}
		if len(i.sortedAddrs) > 1 {
			sort.Slice(i.sortedAddrs, func(a, b int) bool { return i.sortedAddrs[a] < i.sortedAddrs[b] })
			dedup := i.sortedAddrs[:1]
			for _, addr := range i.sortedAddrs[1:] {
				if addr != dedup[len(dedup)-1] {
					dedup = append(dedup, addr)
				}
			}
			i.sortedAddrs = dedup
		}
	})
}

func (i *Image) ImageBase() uint64 {
	if i == nil {
		return 0
	}
	return i.Base
}

func (i *Image) EntryPoint() (uint64, bool) {
	if i == nil || i.Entry == nil {
		return 0, false
	}
	return *i.Entry, true
}

// SectionAt returns the section containing address. Zero-sized sections never
// match.
func (i *Image) SectionAt(address uint64) (*Section, bool) {
	if i == nil {
		return nil, false
	}
	// A TLS .tbss can share virtual addresses with the sections that follow it;
	// its bytes are not in the file. Prefer a section that can supply bytes.
	var zeroFill *Section
	for idx := range i.Sections {
		section := &i.Sections[idx]
		if address < section.VirtualAddress || address-section.VirtualAddress >= section.MemorySize {
			continue
		}
		if address-section.VirtualAddress < section.FileSize {
			return section, true
		}
		if zeroFill == nil {
			zeroFill = section
		}
	}
	return zeroFill, zeroFill != nil
}

func (i *Image) ensureRelocIndex() {
	i.relocOnce.Do(func() {
		n := len(i.Relocations)
		sorted := true
		for idx := 1; idx < n; idx++ {
			if i.Relocations[idx].Address < i.Relocations[idx-1].Address {
				sorted = false
				break
			}
		}
		if sorted {
			i.relocDirectSorted = true
			return
		}
		i.relocSorted = make([]int32, n)
		for idx := 0; idx < n; idx++ {
			i.relocSorted[idx] = int32(idx)
		}
		sort.SliceStable(i.relocSorted, func(a, b int) bool {
			return i.Relocations[i.relocSorted[a]].Address < i.Relocations[i.relocSorted[b]].Address
		})
	})
}

// PointerFixupAt returns the pointer value a container fixup resolves at a data
// slot address.
func (i *Image) PointerFixupAt(address uint64) (uint64, bool) {
	if i == nil || i.PointerFixups == nil {
		return 0, false
	}
	value, ok := i.PointerFixups[address]
	return value, ok
}

// RelocationAt returns the relocation that writes this address.
func (i *Image) RelocationAt(address uint64) (Relocation, bool) {
	if i == nil || len(i.Relocations) == 0 {
		return Relocation{}, false
	}
	i.ensureRelocIndex()
	if i.relocDirectSorted {
		pos := sort.Search(len(i.Relocations), func(k int) bool {
			return i.Relocations[k].Address >= address
		})
		if pos < len(i.Relocations) && i.Relocations[pos].Address == address {
			return i.Relocations[pos], true
		}
		return Relocation{}, false
	}
	pos := sort.Search(len(i.relocSorted), func(k int) bool {
		return i.Relocations[i.relocSorted[k]].Address >= address
	})
	if pos < len(i.relocSorted) {
		rel := i.Relocations[i.relocSorted[pos]]
		if rel.Address == address {
			return rel, true
		}
	}
	return Relocation{}, false
}

// RelocationsInRange returns every relocation with start <= Address < end
// using O(log R + k) binary search on the lazily sorted relocation index.
func (i *Image) RelocationsInRange(start, end uint64) []Relocation {
	if i == nil || len(i.Relocations) == 0 || end <= start {
		return nil
	}
	i.ensureRelocIndex()
	if i.relocDirectSorted {
		pos := sort.Search(len(i.Relocations), func(k int) bool {
			return i.Relocations[k].Address >= start
		})
		var result []Relocation
		for k := pos; k < len(i.Relocations); k++ {
			rel := i.Relocations[k]
			if rel.Address >= end {
				break
			}
			result = append(result, rel)
		}
		return result
	}
	pos := sort.Search(len(i.relocSorted), func(k int) bool {
		return i.Relocations[i.relocSorted[k]].Address >= start
	})
	var result []Relocation
	for k := pos; k < len(i.relocSorted); k++ {
		rel := i.Relocations[i.relocSorted[k]]
		if rel.Address >= end {
			break
		}
		result = append(result, rel)
	}
	return result
}

// InferredSymbolSize returns the byte range a symbol covers when its format
// records no size. Mach-O symbol entries carry only an address, so the next
// symbol in the same section bounds the range and the section end bounds the
// last symbol. A recorded size is returned unchanged.
func (i *Image) InferredSymbolSize(entry symbol.Symbol) uint64 {
	if i == nil || entry.Size > 0 {
		return entry.Size
	}
	section, ok := i.SectionAt(entry.Address)
	if !ok {
		return 0
	}
	limit := section.VirtualAddress + section.FileSize
	if limit <= entry.Address {
		limit = section.VirtualAddress + section.MemorySize
	}
	i.ensureSymbolIndex()
	next := limit
	pos := sort.Search(len(i.sortedAddrs), func(idx int) bool { return i.sortedAddrs[idx] > entry.Address })
	if pos < len(i.sortedAddrs) {
		cand := i.sortedAddrs[pos]
		if cand-section.VirtualAddress < section.MemorySize && cand < next {
			next = cand
		}
	}
	if next <= entry.Address {
		return 0
	}
	return next - entry.Address
}

// SymbolsAt returns every symbol defined at one address. Several symbols share an
// address: a mapping symbol marks the start of a run and the function name follows.
func (i *Image) SymbolsAt(address uint64) []symbol.Symbol {
	if i == nil || len(i.Symbols) == 0 {
		return nil
	}
	i.ensureSymbolIndex()
	if i.byAddressExtra != nil {
		if extra := i.byAddressExtra[address]; len(extra) > 0 {
			out := make([]symbol.Symbol, len(extra))
			for k, idx := range extra {
				out[k] = i.Symbols[idx]
			}
			return out
		}
	}
	if idx, ok := i.byAddressFirst[address]; ok {
		return []symbol.Symbol{i.Symbols[idx]}
	}
	return nil
}

// SymbolByName returns the first symbol with this name. A language layer keeps
// the compiler-encoded name in Mangled, so a caller may pass either the display
// name or the encoded one. When an exact match does not exist and name has no
// leading underscore, PE32/COFF and Mach-O C-ABI leading-underscore names
// ("_" + name) and unique 32-bit stdcall names ("_" + name + "@<bytes>") are
// tried as a fallback.
func (i *Image) SymbolByName(name string) (symbol.Symbol, bool) {
	if i == nil || name == "" {
		return symbol.Symbol{}, false
	}
	i.ensureSymbolIndex()
	if idx, ok := i.byName[name]; ok {
		return i.Symbols[idx], true
	}
	if i.byMangled != nil {
		if idx, ok := i.byMangled[name]; ok {
			return i.Symbols[idx], true
		}
	}
	if !strings.HasPrefix(name, "_") {
		prefixed := "_" + name
		if idx, ok := i.byName[prefixed]; ok {
			return i.Symbols[idx], true
		}
		if i.byMangled != nil {
			if idx, ok := i.byMangled[prefixed]; ok {
				return i.Symbols[idx], true
			}
		}
		if sym, ok := i.uniqueStdcallSymbol(prefixed + "@"); ok {
			return sym, true
		}
	}
	return symbol.Symbol{}, false
}

func (i *Image) uniqueStdcallSymbol(prefix string) (symbol.Symbol, bool) {
	var matched symbol.Symbol
	found := false
	for _, entry := range i.Symbols {
		if !isStdcallDecoration(entry.Name, prefix) && !isStdcallDecoration(entry.Mangled, prefix) {
			continue
		}
		if found && entry.Address != matched.Address {
			return symbol.Symbol{}, false
		}
		matched = entry
		found = true
	}
	return matched, found
}

func isStdcallDecoration(candidate, prefix string) bool {
	if !strings.HasPrefix(candidate, prefix) || len(candidate) <= len(prefix) {
		return false
	}
	for k := len(prefix); k < len(candidate); k++ {
		if candidate[k] < '0' || candidate[k] > '9' {
			return false
		}
	}
	return true
}

// SymbolAt returns the symbol at address.
func (i *Image) SymbolAt(address uint64) (symbol.Symbol, bool) {
	if i == nil {
		return symbol.Symbol{}, false
	}
	i.ensureSymbolIndex()
	if idx, ok := i.byAddressFirst[address]; ok {
		if address != 0 {
			return i.Symbols[idx], true
		}
		if _, mapped := i.SectionAt(0); mapped {
			if !i.Symbols[idx].Imported {
				return i.Symbols[idx], true
			}
			if i.byAddressExtra != nil {
				for _, extraIdx := range i.byAddressExtra[0] {
					if !i.Symbols[extraIdx].Imported {
						return i.Symbols[extraIdx], true
					}
				}
			}
		}
	}
	pos := sort.Search(len(i.sizedSymbols), func(idx int) bool {
		return i.Symbols[i.sizedSymbols[idx]].Address > address
	})
	if pos == 0 {
		return symbol.Symbol{}, false
	}
	bestIdx := int32(-1)
	for idx := pos - 1; idx >= 0; idx-- {
		if i.sizedMaxEnd[idx] <= address {
			break
		}
		symIdx := i.sizedSymbols[idx]
		cand := &i.Symbols[symIdx]
		if address-cand.Address < cand.Size {
			if bestIdx < 0 || symIdx < bestIdx {
				bestIdx = symIdx
			}
		}
	}
	if bestIdx >= 0 {
		return i.Symbols[bestIdx], true
	}
	return symbol.Symbol{}, false
}
