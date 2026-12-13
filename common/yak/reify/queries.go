package reify

import (
	"context"
	"debug/dwarf"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

// RelocationInfo is one loader-written fix.
type RelocationInfo struct {
	Address    uint64 `json:"address"`
	FileOffset uint64 `json:"file_offset"`
	Type       string `json:"type,omitempty"`
	Symbol     string `json:"symbol,omitempty"`
	Value      uint64 `json:"value,omitempty"`
	Section    string `json:"section,omitempty"`
}

// DynamicInfo is the loader-visible dynamic surface.
type DynamicInfo struct {
	Libraries []string        `json:"libraries,omitempty"`
	Symbols   []symbol.Symbol `json:"symbols,omitempty"`
}

// StringInfo is one printable run.
type StringInfo struct {
	// Address is the virtual address. It is zero and Mapped is false for a run
	// in a non-allocated section, which has no address.
	Address       uint64 `json:"address"`
	Mapped        bool   `json:"mapped"`
	FileOffset    uint64 `json:"file_offset"`
	Section       string `json:"section"`
	SectionOffset uint64 `json:"section_offset"`
	Length        uint64 `json:"length"`
	Encoding      string `json:"encoding"`
	Value         string `json:"value"`
}

// DumpLine is one 16-byte hex row.
type DumpLine struct {
	Address uint64 `json:"address"`
	Hex     string `json:"hex"`
	ASCII   string `json:"ascii"`
}

// DumpResult is one section or range dump.
type DumpResult struct {
	Address    uint64     `json:"address"`
	FileOffset uint64     `json:"file_offset"`
	Section    string     `json:"section,omitempty"`
	Size       uint64     `json:"size"`
	Lines      []DumpLine `json:"lines"`
}

// LineInfo is one addr2line answer.
type LineInfo struct {
	Address  uint64 `json:"address"`
	Found    bool   `json:"found"`
	File     string `json:"file,omitempty"`
	Line     int    `json:"line,omitempty"`
	Function string `json:"function,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

// RelocationsFromArtifact lists loader relocations with their section.
func RelocationsFromArtifact(artifact *core.Artifact) []RelocationInfo {
	if artifact == nil || artifact.Image == nil {
		return nil
	}
	result := make([]RelocationInfo, 0, len(artifact.Image.Relocations))
	for _, relocation := range artifact.Image.Relocations {
		info := RelocationInfo{Address: relocation.Address, Value: relocation.Value, Type: relocation.Type, Symbol: relocation.Symbol}
		if section, ok := artifact.Image.SectionAt(relocation.Address); ok {
			info.Section = section.Name
			if relocation.Address >= section.VirtualAddress {
				info.FileOffset = section.FileOffset + relocation.Address - section.VirtualAddress
			}
		}
		result = append(result, info)
	}
	sort.SliceStable(result, func(i, j int) bool { return result[i].FileOffset < result[j].FileOffset })
	return result
}

// Relocations opens path and lists loader relocations.
func Relocations(ctx context.Context, path string, options ...Option) ([]RelocationInfo, error) {
	artifact, _, err := Inspect(ctx, path, options...)
	if err != nil {
		return nil, err
	}
	defer artifact.Close()
	return RelocationsFromArtifact(artifact), nil
}

// DynamicFromArtifact lists DT_NEEDED names and dynamic symbols.
func DynamicFromArtifact(artifact *core.Artifact) DynamicInfo {
	if artifact == nil || artifact.Image == nil {
		return DynamicInfo{}
	}
	result := DynamicInfo{Libraries: append([]string(nil), artifact.Image.DynamicLibraries...)}
	seen := make(map[string]bool)
	for _, entry := range artifact.Image.Symbols {
		if !entry.Imported && !entry.Dynamic {
			continue
		}
		key := fmt.Sprintf("%s@0x%x", entry.Name, entry.Address)
		if seen[key] {
			continue
		}
		seen[key] = true
		result.Symbols = append(result.Symbols, entry)
	}
	return result
}

// Dynamic opens path and lists dynamic dependencies and symbols.
func Dynamic(ctx context.Context, path string, options ...Option) (DynamicInfo, error) {
	artifact, _, err := Inspect(ctx, path, options...)
	if err != nil {
		return DynamicInfo{}, err
	}
	defer artifact.Close()
	return DynamicFromArtifact(artifact), nil
}

// StringOptions controls a string-pool scan.
type StringOptions struct {
	MinLen   uint64
	Sections []string
	Encoding string
	Limit    int
	Offset   int
	// Need stops the enumeration after this many runs. Zero enumerates every
	// run. A page request asks for Offset+Limit+1, so the extra run proves
	// that the list continues.
	Need int
}

// stringScanChunk bounds one read from a section. A run that fills a whole
// window makes the scan read the next window before it cuts, so a long run is
// never split and memory stays at one run plus one window.
const stringScanChunk = 1 << 20

// StringsFromArtifact extracts printable runs with addresses.
func StringsFromArtifact(artifact *core.Artifact, options StringOptions) []StringInfo {
	result, _ := StringsFromArtifactContext(context.Background(), artifact, options)
	return result
}

// StringsFromArtifactContext is StringsFromArtifact with cancellation and a
// truncation report. The bool is true when the scan stopped at Need or the
// context was cancelled before the last section. A cancelled context returns
// the runs found so far, so the caller decides whether that is an error.
func StringsFromArtifactContext(ctx context.Context, artifact *core.Artifact, options StringOptions) ([]StringInfo, bool) {
	if artifact == nil || artifact.Image == nil || artifact.Reader == nil {
		return nil, false
	}
	minLen := options.MinLen
	if minLen == 0 {
		minLen = 4
	}
	encoding := strings.ToLower(options.Encoding)
	if encoding == "" {
		encoding = "ascii"
	}
	unit, order := 1, binary.ByteOrder(nil)
	switch encoding {
	case "utf16le":
		unit, order = 2, binary.LittleEndian
	case "utf16be":
		unit, order = 2, binary.BigEndian
	}
	need := options.Need
	var result []StringInfo
	for _, section := range stringSections(artifact, options.Sections) {
		if ctx.Err() != nil {
			return result, true
		}
		remaining := 0
		if need > 0 {
			remaining = need - len(result)
			if remaining <= 0 {
				return result, true
			}
		}
		found, stopped := scanSectionStrings(ctx, artifact, section, minLen, encoding, unit, order, remaining)
		result = append(result, found...)
		if stopped {
			return result, true
		}
	}
	sort.SliceStable(result, func(i, j int) bool { return result[i].FileOffset < result[j].FileOffset })
	if options.Offset > 0 {
		if options.Offset >= len(result) {
			return nil, false
		}
		result = result[options.Offset:]
	}
	if options.Limit > 0 && len(result) > options.Limit {
		result = result[:options.Limit]
	}
	return result, false
}

// stringSections resolves the requested section names, or every file-backed
// section. The list is ordered by file offset, so a scan that stops early still
// returns the same prefix a complete scan would return.
func stringSections(artifact *core.Artifact, names []string) []*core.Section {
	result := make([]*core.Section, 0, len(artifact.Image.Sections))
	if len(names) == 0 {
		for index := range artifact.Image.Sections {
			section := &artifact.Image.Sections[index]
			if section.FileSize > 0 {
				result = append(result, section)
			}
		}
	} else {
		for _, name := range names {
			if section := sectionByName(artifact, name); section != nil && section.FileSize > 0 {
				result = append(result, section)
			}
		}
	}
	sort.SliceStable(result, func(i, j int) bool { return result[i].FileOffset < result[j].FileOffset })
	return result
}

// scanSectionStrings reads one section in windows. A window ends at the last
// non-printable unit, so every returned run is complete; when the whole window
// is printable the scan reads further before it cuts. need caps the returned
// runs; zero returns every run.
func scanSectionStrings(ctx context.Context, artifact *core.Artifact, section *core.Section, minLen uint64, encoding string, unit int, order binary.ByteOrder, need int) ([]StringInfo, bool) {
	var result []StringInfo
	size := int(section.FileSize)
	for base := 0; base < size; {
		if ctx.Err() != nil {
			return result, true
		}
		var data []byte
		cursor := base
		cut := 0
		const maxContiguousStringRun = 16 << 20
		for {
			if ctx.Err() != nil {
				return result, true
			}
			limit := cursor + stringScanChunk
			if limit > size {
				limit = size
			}
			window, err := artifact.Reader.Bytes(section.FileOffset+uint64(cursor), uint64(limit-cursor))
			if err != nil {
				// A section that cannot be read is skipped like the whole-section
				// read did; the caller still gets the runs already found.
				return result, false
			}
			data = append(data, window...)
			cut = stringBreakCut(data, unit, order)
			cursor = limit
			if cut > 0 || cursor >= size || len(data) >= maxContiguousStringRun {
				break
			}
		}
		if cut == 0 {
			cut = len(data)
		}
		if cut > 0 {
			var found []StringInfo
			if unit == 2 {
				found = utf16Strings(section, data[:cut], base, encoding, minLen)
			} else {
				found = asciiStrings(section, data[:cut], base, encoding, minLen)
			}
			result = append(result, found...)
			if need > 0 && len(result) >= need {
				return result[:need], true
			}
		}
		if cut == 0 {
			base = cursor
			continue
		}
		base += cut
	}
	return result, false
}

// stringBreakCut returns the length of the prefix of data that ends at a
// non-printable unit, or zero when every unit is printable. The cut respects
// the unit width, so a UTF-16 code unit never splits.
func stringBreakCut(data []byte, unit int, order binary.ByteOrder) int {
	if unit == 2 {
		for index := len(data)/2*2 - 2; index >= 0; index -= 2 {
			if !printableUnit(order.Uint16(data[index:])) {
				return index + 2
			}
		}
		return 0
	}
	for index := len(data) - 1; index >= 0; index-- {
		if !printableByte(data[index]) {
			return index + 1
		}
	}
	return 0
}

// Strings opens path and extracts printable runs.
func Strings(ctx context.Context, path string, options StringOptions, reifyOptions ...Option) ([]StringInfo, error) {
	artifact, _, err := Inspect(ctx, path, reifyOptions...)
	if err != nil {
		return nil, err
	}
	defer artifact.Close()
	return StringsFromArtifact(artifact, options), nil
}

// asciiStrings returns the runs in data, whose first byte sits at base inside
// section. base keeps the file offset and virtual address anchored when the
// caller scans a section in pieces.
func asciiStrings(section *core.Section, data []byte, base int, encoding string, minLen uint64) []StringInfo {
	var result []StringInfo
	start := -1
	flush := func(end int) {
		if start < 0 {
			return
		}
		length := end - start
		if uint64(length) >= minLen {
			value := string(data[start:end])
			if encoding != "utf8" || utf8.ValidString(value) {
				address, mapped := stringLocation(section, base+start)
				result = append(result, StringInfo{
					Address: address, Mapped: mapped, FileOffset: section.FileOffset + uint64(base+start),
					Section: section.Name, SectionOffset: uint64(base + start), Length: uint64(length), Encoding: encoding, Value: value,
				})
			}
		}
		start = -1
	}
	for index, value := range data {
		if printableByte(value) {
			if start < 0 {
				start = index
			}
			continue
		}
		flush(index)
	}
	flush(len(data))
	return result
}

func printableByte(value byte) bool {
	return value == '\t' || (value >= 0x20 && value <= 0x7e)
}

func printableUnit(value uint16) bool {
	return value == '\t' || (value >= 0x20 && value <= 0x7e)
}

// stringLocation turns a section offset into a virtual address only when the
// section is allocated. A non-allocated section has no address; adding its
// offset to a zero base would invent one.
func stringLocation(section *core.Section, offset int) (uint64, bool) {
	if section == nil || !section.Alloc {
		return 0, false
	}
	return section.VirtualAddress + uint64(offset), true
}

func utf16Strings(section *core.Section, data []byte, base int, encoding string, minLen uint64) []StringInfo {
	var result []StringInfo
	var order binary.ByteOrder = binary.LittleEndian
	if encoding == "utf16be" {
		order = binary.BigEndian
	}
	start := -1
	flush := func(end int) {
		if start < 0 {
			return
		}
		units := make([]uint16, 0, (end-start)/2)
		for index := start; index+1 < end; index += 2 {
			units = append(units, order.Uint16(data[index:]))
		}
		text := string(utf16.Decode(units))
		if uint64(len(text)) >= minLen {
			address, mapped := stringLocation(section, base+start)
			result = append(result, StringInfo{
				Address: address, Mapped: mapped, FileOffset: section.FileOffset + uint64(base+start),
				Section: section.Name, SectionOffset: uint64(base + start), Length: uint64(end - start), Encoding: encoding, Value: text,
			})
		}
		start = -1
	}
	for index := 0; index+1 < len(data); index += 2 {
		unit := order.Uint16(data[index:])
		if printableUnit(unit) {
			if start < 0 {
				start = index
			}
			continue
		}
		flush(index)
	}
	flush(len(data) &^ 1)
	return result
}

// DumpOptions selects one section or one address range.
type DumpOptions struct {
	Section  string
	Address  uint64
	Size     uint64
	MaxBytes uint64
}

// DumpFromArtifact renders hex and ASCII rows.
func DumpFromArtifact(artifact *core.Artifact, options DumpOptions) (*DumpResult, error) {
	if artifact == nil || artifact.Image == nil || artifact.Reader == nil {
		return nil, fmt.Errorf("%w: artifact has no image", core.ErrRegion)
	}
	address := options.Address
	size := options.Size
	sectionName := options.Section
	if sectionName != "" {
		section := sectionByName(artifact, sectionName)
		if section == nil {
			return nil, fmt.Errorf("section %q not found", sectionName)
		}
		address = section.VirtualAddress
		size = section.FileSize
	}
	if size == 0 {
		size = 256
	}
	maxBytes := options.MaxBytes
	if maxBytes == 0 {
		maxBytes = 1 << 20
	}
	if size > maxBytes {
		size = maxBytes
	}
	region, err := artifact.RegionAt(address, size)
	if err != nil {
		return nil, err
	}
	data, err := artifact.Reader.Bytes(region.Offset, size)
	if err != nil {
		return nil, err
	}
	result := &DumpResult{Address: address, FileOffset: region.Offset, Section: sectionName, Size: size}
	for offset := 0; offset < len(data); offset += 16 {
		end := offset + 16
		if end > len(data) {
			end = len(data)
		}
		row := data[offset:end]
		var ascii strings.Builder
		for _, value := range row {
			if value >= 0x20 && value <= 0x7e {
				ascii.WriteByte(value)
			} else {
				ascii.WriteByte('.')
			}
		}
		result.Lines = append(result.Lines, DumpLine{
			Address: address + uint64(offset),
			Hex:     hex.EncodeToString(row),
			ASCII:   ascii.String(),
		})
	}
	return result, nil
}

// Dump opens path and renders one section or range.
func Dump(ctx context.Context, path string, options DumpOptions, reifyOptions ...Option) (*DumpResult, error) {
	artifact, _, err := Inspect(ctx, path, reifyOptions...)
	if err != nil {
		return nil, err
	}
	defer artifact.Close()
	return DumpFromArtifact(artifact, options)
}

// Addr2LineFromArtifact maps an address through DWARF line tables.
func Addr2LineFromArtifact(artifact *core.Artifact, address uint64) LineInfo {
	result := LineInfo{Address: address}
	if artifact == nil || artifact.DWARF == nil {
		result.Reason = "E_NO_DEBUG_INFO"
		return result
	}
	reader := artifact.DWARF.Reader()
	best := LineInfo{Address: address}
	for {
		entry, err := reader.Next()
		if err != nil || entry == nil {
			break
		}
		if entry.Tag != dwarf.TagCompileUnit {
			reader.SkipChildren()
			continue
		}
		reader.SkipChildren()
		lines, err := artifact.DWARF.LineReader(entry)
		if err != nil || lines == nil {
			continue
		}
		var line dwarf.LineEntry
		if err := lines.SeekPC(address, &line); err != nil || line.EndSequence {
			continue
		}
		if line.Address <= address && line.Address >= best.Address && line.File != nil {
			best.Found = true
			best.File = line.File.Name
			best.Line = line.Line
		}
	}
	if !best.Found {
		best.Reason = "E_NO_LINE_INFO"
	}
	return best
}

// Addr2Line opens path and maps an address through DWARF.
func Addr2Line(ctx context.Context, path string, address uint64, options ...Option) (LineInfo, error) {
	artifact, _, err := Inspect(ctx, path, options...)
	if err != nil {
		return LineInfo{}, err
	}
	defer artifact.Close()
	return Addr2LineFromArtifact(artifact, address), nil
}

func sectionByName(artifact *core.Artifact, name string) *core.Section {
	if artifact == nil || artifact.Image == nil {
		return nil
	}
	for index := range artifact.Image.Sections {
		if artifact.Image.Sections[index].Name == name {
			return &artifact.Image.Sections[index]
		}
	}
	return nil
}
