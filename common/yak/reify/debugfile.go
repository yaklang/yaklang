package reify

import (
	"debug/dwarf"
	"debug/elf"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

// DebuglinkInfo reports the .gnu_debuglink name and CRC and, when requested,
// the discovered debug file and its CRC verification result.
type DebuglinkInfo struct {
	Name        string `json:"name"`
	CRC32       uint32 `json:"crc32,omitempty"`
	Found       bool   `json:"found"`
	Path        string `json:"path,omitempty"`
	Verified    bool   `json:"verified"`
	CRC32Match  bool   `json:"crc32_match"`
	ActualCRC32 uint32 `json:"actual_crc32,omitempty"`
}

// InspectDebuglink reads the .gnu_debuglink metadata from an ELF artifact.
// When verify is true it also searches for the referenced file and compares
// its CRC32 with the recorded value.
func InspectDebuglink(artifact *core.Artifact, verify bool) *DebuglinkInfo {
	info := &DebuglinkInfo{}
	if artifact == nil || artifact.Format != core.FormatELF || artifact.Origin.Name == "" {
		return info
	}
	file, err := elf.Open(artifact.Origin.Name)
	if err != nil {
		return info
	}
	defer file.Close()
	name, crc := readDebuglinkFromELF(file)
	if name == "" {
		return info
	}
	info.Name = name
	info.CRC32 = crc
	if verify {
		target := findDebuglinkPath(artifact.Origin.Name, name)
		if target == "" {
			target = discoverDebugFile(artifact)
		}
		if target != "" {
			if data, readErr := os.ReadFile(target); readErr == nil {
				info.Found = true
				info.Path = target
				info.Verified = true
				info.ActualCRC32 = crc32.ChecksumIEEE(data)
				info.CRC32Match = info.CRC32 == 0 || info.CRC32 == info.ActualCRC32
			}
		}
	}
	return info
}

// DiscoverDebugFile searches standard build-id and .gnu_debuglink locations for
// a separate debug file matching artifact.
func DiscoverDebugFile(artifact *core.Artifact) string {
	return discoverDebugFile(artifact)
}

func discoverDebugFile(artifact *core.Artifact) string {
	if artifact == nil || artifact.Format != core.FormatELF {
		return ""
	}
	path := artifact.Origin.Name
	if path == "" {
		return ""
	}
	file, err := elf.Open(path)
	if err != nil {
		return ""
	}
	buildID := readBuildIDFromELF(file)
	debugName, _ := readDebuglinkFromELF(file)
	_ = file.Close()
	if len(buildID) > 2 {
		prefix := buildID[:2]
		rest := buildID[2:]
		home, _ := os.UserHomeDir()
		candidates := []string{
			filepath.Join("/usr/lib/debug/.build-id", prefix, rest+".debug"),
			filepath.Join(home, ".cache/debuginfod_client", buildID, "debuginfo"),
		}
		for _, candidate := range candidates {
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() && info.Size() > 0 {
				return candidate
			}
		}
	}
	if debugName != "" {
		if candidate := findDebuglinkPath(path, debugName); candidate != "" {
			return candidate
		}
	}
	return ""
}

func findDebuglinkPath(path, name string) string {
	if name == "" {
		return ""
	}
	dir := filepath.Dir(path)
	candidates := []string{
		filepath.Join(dir, name),
		filepath.Join(dir, ".debug", name),
		filepath.Join("/usr/lib/debug", dir, name),
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}
	return ""
}

// ApplyDebugFile merges symbols from an external ELF debug file into artifact.
// debugFile may be "auto" to discover the matching build-id or debuglink file.
// It returns the resolved path and the number of symbols added.
func ApplyDebugFile(artifact *core.Artifact, debugFile string) (string, int, error) {
	if artifact == nil || artifact.Image == nil {
		return "", 0, fmt.Errorf("apply debug file: artifact has no image")
	}
	path := strings.TrimSpace(debugFile)
	if path == "" {
		return "", 0, nil
	}
	if strings.EqualFold(path, "auto") {
		path = discoverDebugFile(artifact)
		if path == "" {
			return "", 0, nil
		}
	}
	file, err := elf.Open(path)
	if err != nil {
		return path, 0, fmt.Errorf("open debug file %q: %w", path, err)
	}
	defer file.Close()
	extra, err := file.Symbols()
	if err != nil {
		return path, 0, fmt.Errorf("read debug symbols %q: %w", path, err)
	}
	all := append([]symbol.Symbol(nil), artifact.Image.Symbols...)
	seen := make(map[string]bool, len(all))
	for _, item := range all {
		seen[fmt.Sprintf("%s@0x%x", item.Name, item.Address)] = true
	}
	added := 0
	for _, item := range extra {
		if item.Name == "" || item.Section == elf.SHN_UNDEF {
			continue
		}
		key := fmt.Sprintf("%s@0x%x", item.Name, item.Value)
		if seen[key] {
			continue
		}
		seen[key] = true
		kind := symbol.SymbolUnknown
		switch elf.ST_TYPE(item.Info) {
		case elf.STT_FUNC:
			kind = symbol.SymbolFunction
		case elf.STT_OBJECT:
			kind = symbol.SymbolObject
		}
		all = append(all, symbol.Symbol{
			Name: item.Name, Address: item.Value, Size: item.Size, Kind: kind,
			Source: symbol.SourceDebuglink,
		})
		added++
	}
	if added > 0 {
		artifact.Image.SetSymbols(all)
	}
	return path, added, nil
}

func readDebuglinkFromELF(file *elf.File) (string, uint32) {
	if file == nil {
		return "", 0
	}
	section := file.Section(".gnu_debuglink")
	if section == nil {
		return "", 0
	}
	data, err := section.Data()
	if err != nil {
		return "", 0
	}
	end := 0
	for end < len(data) && data[end] != 0 {
		end++
	}
	if end == 0 {
		return "", 0
	}
	offset := (end + 4) &^ 3
	if offset+4 > len(data) {
		return string(data[:end]), 0
	}
	order := file.ByteOrder
	if order == nil {
		order = binary.LittleEndian
	}
	return string(data[:end]), order.Uint32(data[offset:])
}

func readBuildIDFromELF(file *elf.File) string {
	if file == nil {
		return ""
	}
	section := file.Section(".note.gnu.build-id")
	if section == nil {
		return ""
	}
	data, err := section.Data()
	if err != nil {
		return ""
	}
	order := file.ByteOrder
	if order == nil {
		order = binary.LittleEndian
	}
	for offset := 0; offset+12 <= len(data); {
		namesz := int(order.Uint32(data[offset:]))
		descsz := int(order.Uint32(data[offset+4:]))
		typ := order.Uint32(data[offset+8:])
		offset += 12
		if namesz < 0 || descsz < 0 || offset+namesz+descsz > len(data) {
			return ""
		}
		name := strings.TrimRight(string(data[offset:offset+namesz]), "\x00")
		offset += namesz
		desc := data[offset : offset+descsz]
		offset += descsz
		offset = (offset + 3) &^ 3
		if name == "GNU" && typ == 3 && len(desc) > 0 {
			return hex.EncodeToString(desc)
		}
	}
	return ""
}

// externalLine maps one PC through an external debug file's DWARF line table.
func externalLine(path string, address uint64) (string, int, string, bool) {
	file, err := elf.Open(path)
	if err != nil {
		return "", 0, "", false
	}
	defer file.Close()
	data, err := file.DWARF()
	if err != nil {
		return "", 0, "", false
	}
	reader := data.Reader()
	cu, err := reader.SeekPC(address)
	if err != nil || cu == nil {
		return "", 0, "", false
	}
	function := ""
	depth := 0
	for {
		entry, nextErr := reader.Next()
		if nextErr != nil || entry == nil {
			break
		}
		if entry.Tag == 0 {
			if depth == 0 {
				break
			}
			depth--
			continue
		}
		if entry.Tag == dwarf.TagCompileUnit {
			break
		}
		if entry.Children {
			depth++
		}
		if entry.Tag != dwarf.TagSubprogram {
			continue
		}
		matched := false
		if ranges, rangeErr := data.Ranges(entry); rangeErr == nil {
			for _, item := range ranges {
				if address >= item[0] && address < item[1] {
					matched = true
					break
				}
			}
		}
		if !matched {
			low, okLow := entry.Val(dwarf.AttrLowpc).(uint64)
			high, okHigh := entry.Val(dwarf.AttrHighpc).(uint64)
			matched = okLow && okHigh && address >= low && address < high
		}
		if matched {
			if name, ok := entry.Val(dwarf.AttrName).(string); ok {
				function = name
			}
			break
		}
	}
	lineReader, err := data.LineReader(cu)
	if err != nil || lineReader == nil {
		return "", 0, function, false
	}
	var entry dwarf.LineEntry
	if err := lineReader.SeekPC(address, &entry); err != nil {
		return "", 0, function, false
	}
	name := ""
	if entry.File != nil {
		name = entry.File.Name
	}
	if function == "" {
		if symbols, symbolErr := file.Symbols(); symbolErr == nil {
			for _, item := range symbols {
				if item.Value <= address && item.Size > 0 && address < item.Value+item.Size {
					function = item.Name
					break
				}
			}
		}
	}
	return name, entry.Line, function, name != ""
}

// ReadELFBuildID returns the GNU build-id of an opened ELF file as hex.
func ReadELFBuildID(file *elf.File) string {
	return readBuildIDFromELF(file)
}

// ReadELFDebuglink returns the .gnu_debuglink name and CRC32 from an opened ELF.
func ReadELFDebuglink(file *elf.File) (string, uint32) {
	return readDebuglinkFromELF(file)
}

// LookupDebugFileLine maps one address through an external debug file's DWARF
// line table.
func LookupDebugFileLine(path string, address uint64) (file string, line int, function string, ok bool) {
	return externalLine(path, address)
}
