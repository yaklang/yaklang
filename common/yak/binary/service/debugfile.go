package service

import (
	"bytes"
	"context"
	"debug/dwarf"
	"debug/elf"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"

	"github.com/yaklang/yaklang/common/yak/binary/schema"
)

// applyDebugFile merges symbols from an external debuginfo file into the
// artifact through the shared reify debug-file helper.
func applyDebugFile(artifact *core.Artifact, o nativeOptions) {
	if artifact == nil || artifact.Image == nil {
		return
	}
	path := strings.TrimSpace(o.DebugFile)
	if path == "" && strings.EqualFold(strings.TrimSpace(o.Debuglink), "auto") {
		path = "auto"
	}
	if path == "" {
		return
	}
	_, _, _ = reify.ApplyDebugFile(artifact, path)
}

func externalFunctionAddress(ctx context.Context, path string, o nativeOptions) (uint64, uint64, bool) {
	artifact, release, err := inspectArtifact(ctx, path, o, false)
	if err != nil {
		return 0, 0, false
	}
	defer release()
	for _, item := range artifact.Image.Symbols {
		if item.Name == o.Function && item.Kind == symbol.SymbolFunction && !item.Imported {
			return item.Address, item.Size, true
		}
	}
	boundaries, _, discoverErr := discoverBoundaries(ctx, artifact)
	if discoverErr == nil {
		for _, boundary := range boundaries {
			if boundary.Name == o.Function {
				return boundary.Address, boundary.Size, true
			}
		}
	}
	return 0, 0, false
}

func fillBuildFacts(report *schema.Report, artifact *core.Artifact) {
	if report == nil || artifact == nil {
		return
	}
	switch artifact.Format {
	case core.FormatELF:
		if artifact.Origin.Name == "" {
			return
		}
		file, err := elf.Open(artifact.Origin.Name)
		if err != nil {
			return
		}
		defer file.Close()
		report.BuildID = readBuildIDFromELF(file)
		if name, crc := readDebuglinkFromELF(file); name != "" {
			report.Debuglink = &schema.DebuglinkInfo{Name: name, CRC32: crc}
		}
		if section := file.Section(".comment"); section != nil {
			if data, readErr := section.Data(); readErr == nil {
				report.Comment = joinCommentStrings(data)
			}
		}
		if report.Comment == "" {
			report.Comment = scanSectionCompilerSignatures(artifact, []string{".rodata", ".text"})
		}
	case core.FormatPE:
		report.Comment = detectPECompilerComment(artifact)
	case core.FormatCOFF:
		report.Comment = detectCOFFCompilerComment(artifact)
	case core.FormatMachO:
		report.Comment = detectMachOCompilerComment(artifact)
	}
	report.Compiler = inferCompilerAttribution(report, artifact)
}

func inferCompilerAttribution(report *schema.Report, artifact *core.Artifact) string {
	if report == nil {
		return ""
	}
	if strings.EqualFold(report.Language, "go") {
		if artifact != nil && artifact.Language != nil && artifact.Language.Runtime != "" {
			return "gc (" + artifact.Language.Runtime + ")"
		}
		if report.Runtime != "" {
			return "gc (" + report.Runtime + ")"
		}
		return "gc (Go)"
	}
	if c := strings.TrimSpace(report.Comment); c != "" {
		if artifact != nil && artifact.Format == core.FormatPE && c == "GCC (MinGW-W64)" {
			if peComp := detectPELinkerCompiler(artifact); peComp != "" && strings.HasPrefix(peComp, "Clang") {
				return "Clang (LLVM-MinGW / LLD)"
			}
		}
		return c
	}
	if strings.EqualFold(report.Language, "rust") {
		return "rustc"
	}
	if artifact != nil && artifact.Format == core.FormatPE {
		if peComp := detectPELinkerCompiler(artifact); peComp != "" {
			return peComp
		}
	}
	if artifact != nil && artifact.Format == core.FormatELF && isCOrCppLanguage(report.Language) {
		if gnu := detectStrippedELFGNUCompiler(artifact); gnu != "" {
			return gnu
		}
	}
	return ""
}

func isCOrCppLanguage(lang string) bool {
	return strings.EqualFold(lang, "c") || strings.EqualFold(lang, "c++") || strings.EqualFold(lang, "cpp")
}

func detectStrippedELFGNUCompiler(artifact *core.Artifact) string {
	if artifact == nil || artifact.Image == nil {
		return ""
	}
	hasGNUABI := false
	hasGLIBC := false
	hasITMMarker := false
	for _, sec := range artifact.Image.Sections {
		if sec.Name == ".note.ABI-tag" || sec.Name == ".gnu.version_r" {
			hasGNUABI = true
		}
	}
	for _, sym := range artifact.Image.Symbols {
		switch {
		case sym.Name == "_ITM_registerTMCloneTable" || sym.Name == "__libc_start_main":
			hasITMMarker = true
		case strings.Contains(sym.Library, "libc.so.6") || strings.Contains(sym.Name, "GLIBC_"):
			hasGLIBC = true
		}
	}
	if (hasGNUABI && hasITMMarker) || (hasITMMarker && hasGLIBC) {
		return "GCC / GNU toolchain (glibc)"
	}
	return ""
}

func detectPELinkerCompiler(artifact *core.Artifact) string {
	if artifact == nil || artifact.Reader == nil || artifact.Reader.Size() < 0x80 {
		return ""
	}
	dos, err := artifact.Reader.Bytes(0, 0x40)
	if err != nil || len(dos) < 0x40 || dos[0] != 'M' || dos[1] != 'Z' {
		return ""
	}
	peOff := uint64(binary.LittleEndian.Uint32(dos[0x3c:0x40]))
	hdr, err := artifact.Reader.Bytes(peOff, 28)
	if err != nil || len(hdr) < 28 || string(hdr[:4]) != "PE\x00\x00" {
		return ""
	}
	magic := binary.LittleEndian.Uint16(hdr[24:26])
	if magic != 0x10b && magic != 0x20b {
		return ""
	}
	major := hdr[26]
	minor := hdr[27]
	switch {
	case major == 14 && minor == 0:
		return "Clang (LLD linker)"
	case major == 2:
		return fmt.Sprintf("GCC (GNU ld %d.%d)", major, minor)
	case major >= 6:
		return fmt.Sprintf("MSVC (linker %d.%d)", major, minor)
	}
	return ""
}

func joinCommentStrings(data []byte) string {
	parts := bytes.Split(data, []byte{0})
	seen := make(map[string]bool, len(parts))
	out := make([]string, 0, len(parts))
	for _, raw := range parts {
		s := strings.TrimSpace(string(raw))
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return strings.Join(out, "; ")
}

func detectPECompilerComment(artifact *core.Artifact) string {
	if artifact == nil {
		return ""
	}
	var parts []string
	seen := make(map[string]bool)
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s != "" && !seen[s] {
			seen[s] = true
			parts = append(parts, s)
		}
	}
	// 1. Check .comment section (MinGW/Clang/Zig PE binaries often preserve it).
	if artifact.Image != nil && artifact.Reader != nil {
		for _, sec := range artifact.Image.Sections {
			if sec.Name == ".comment" && sec.FileSize > 0 && sec.FileSize <= 64<<10 {
				if data, err := artifact.Reader.Bytes(sec.FileOffset, sec.FileSize); err == nil {
					add(joinCommentStrings(data))
				}
			}
		}
	}
	// 2. Parse PE Rich Header ("DanS" .. "Rich" + XOR key) between DOS header and PE signature.
	if rich := readPERichHeaderCompiler(artifact); rich != "" {
		add(rich)
	}
	// 3. Scan read-only sections (bounded) for standard compiler identity markers.
	if len(parts) == 0 {
		if sig := scanSectionCompilerSignatures(artifact, []string{".rdata", ".rodata", ".text"}); sig != "" {
			add(sig)
		}
	}
	return strings.Join(parts, "; ")
}

func readPERichHeaderCompiler(artifact *core.Artifact) string {
	if artifact == nil || artifact.Reader == nil || artifact.Reader.Size() < 0x80 {
		return ""
	}
	scanLen := uint64(0x400)
	if uint64(artifact.Reader.Size()) < scanLen {
		scanLen = uint64(artifact.Reader.Size())
	}
	hdr, err := artifact.Reader.Bytes(0, scanLen)
	if err != nil || len(hdr) < 0x80 {
		return ""
	}
	richIdx := bytes.Index(hdr, []byte("Rich"))
	if richIdx < 0x40 || richIdx+8 > len(hdr) {
		return ""
	}
	xorKey := binary.LittleEndian.Uint32(hdr[richIdx+4 : richIdx+8])
	dansMagic := uint32(0x536e6144) ^ xorKey // "DanS"
	dansIdx := -1
	for off := 0x40; off+4 <= richIdx; off += 4 {
		if binary.LittleEndian.Uint32(hdr[off:off+4]) == dansMagic {
			dansIdx = off
			break
		}
	}
	if dansIdx < 0 || dansIdx+16 > richIdx {
		return ""
	}
	hasMSVC := false
	var maxBuild uint16
	for off := dansIdx + 16; off+8 <= richIdx; off += 8 {
		compID := binary.LittleEndian.Uint32(hdr[off:off+4]) ^ xorKey
		count := binary.LittleEndian.Uint32(hdr[off+4:off+8]) ^ xorKey
		if count == 0 {
			continue
		}
		prodID := uint16(compID >> 16)
		buildID := uint16(compID & 0xffff)
		if prodID != 0 {
			hasMSVC = true
			if buildID > maxBuild {
				maxBuild = buildID
			}
		}
	}
	if !hasMSVC {
		return ""
	}
	return fmt.Sprintf("MSVC (Rich Header build %d)", maxBuild)
}

func detectCOFFCompilerComment(artifact *core.Artifact) string {
	if artifact == nil || artifact.Image == nil || artifact.Reader == nil {
		return ""
	}
	var parts []string
	seen := make(map[string]bool)
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s != "" && !seen[s] {
			seen[s] = true
			parts = append(parts, s)
		}
	}
	for _, sec := range artifact.Image.Sections {
		if sec.FileSize == 0 || sec.FileSize > 64<<10 {
			continue
		}
		switch sec.Name {
		case ".comment":
			if data, err := artifact.Reader.Bytes(sec.FileOffset, sec.FileSize); err == nil {
				add(joinCommentStrings(data))
			}
		case ".drectve":
			if data, err := artifact.Reader.Bytes(sec.FileOffset, sec.FileSize); err == nil {
				text := strings.TrimSpace(strings.TrimRight(string(data), "\x00"))
				lower := strings.ToLower(text)
				switch {
				case strings.Contains(lower, "clang"):
					add("clang (COFF .drectve)")
				case strings.Contains(lower, "defaultlib:libcmt") || strings.Contains(lower, "defaultlib:msvcrt") || strings.Contains(lower, "defaultlib:ucrt"):
					add("MSVC (COFF .drectve)")
				}
			}
		}
	}
	if len(parts) == 0 {
		if sig := scanSectionCompilerSignatures(artifact, []string{".rdata", ".rodata", ".debug$S"}); sig != "" {
			add(sig)
		}
	}
	return strings.Join(parts, "; ")
}

func detectMachOCompilerComment(artifact *core.Artifact) string {
	if artifact == nil || artifact.Image == nil || artifact.Reader == nil {
		return ""
	}
	return scanSectionCompilerSignatures(artifact, []string{"__TEXT,__cstring", "__TEXT,__const", "__DATA,__const"})
}

func scanSectionCompilerSignatures(artifact *core.Artifact, names []string) string {
	if artifact == nil || artifact.Image == nil || artifact.Reader == nil {
		return ""
	}
	allowed := make(map[string]bool, len(names))
	for _, n := range names {
		allowed[n] = true
	}
	type marker struct {
		prefix []byte
		label  string
	}
	// Ordered from most specific to most general.
	markers := []marker{
		{[]byte("clang version "), ""},
		{[]byte("Apple clang version "), ""},
		{[]byte("GCC: ("), ""},
		{[]byte("rustc version "), ""},
		{[]byte("MinGW-W64"), "GCC (MinGW-W64)"},
		{[]byte("mingw-w64"), "GCC (MinGW-W64)"},
		{[]byte("__mingw_"), "GCC (MinGW)"},
		{[]byte("Mingw-w64 runtime failure"), "GCC (MinGW-W64)"},
		{[]byte("clang-"), "clang"},
		{[]byte("zig_"), "zig"},
	}
	const maxScan = 512 << 10
	for _, sec := range artifact.Image.Sections {
		if !allowed[sec.Name] || sec.FileSize == 0 {
			continue
		}
		sz := sec.FileSize
		if sz > maxScan {
			sz = maxScan
		}
		data, err := artifact.Reader.Bytes(sec.FileOffset, sz)
		if err != nil {
			continue
		}
		for _, m := range markers {
			idx := bytes.Index(data, m.prefix)
			if idx < 0 {
				continue
			}
			if m.label != "" {
				return m.label
			}
			end := idx
			for end < len(data) && end-idx < 128 && data[end] >= 0x20 && data[end] < 0x7f {
				end++
			}
			return strings.TrimSpace(string(data[idx:end]))
		}
	}
	return ""
}

func readDebuglink(path string) (string, uint32) {
	file, err := elf.Open(path)
	if err != nil {
		return "", 0
	}
	defer file.Close()
	return readDebuglinkFromELF(file)
}

func readDebuglinkFromELF(file *elf.File) (string, uint32) {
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

func discoverDebugFile(artifact *core.Artifact) string {
	return reify.DiscoverDebugFile(artifact)
}

func readBuildID(path string) string {
	file, err := elf.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()
	return readBuildIDFromELF(file)
}

func readBuildIDFromELF(file *elf.File) string {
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

func readDebuglinkName(path string) string {
	file, err := elf.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()
	section := file.Section(".gnu_debuglink")
	if section == nil {
		return ""
	}
	data, err := section.Data()
	if err != nil {
		return ""
	}
	end := 0
	for end < len(data) && data[end] != 0 {
		end++
	}
	return string(data[:end])
}

// externalLine maps one PC through an external debug file. It is used when
// the main image is stripped and the line table lives in a separate debuginfo
// file. The caller supplies a path discovered from Build ID or debuglink.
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

// resolveFunctionViaBuildIDDebug locates an external ELF debuginfo file whose
// .note.gnu.build-id matches path (checking sibling .debug files, debuglink
// hints, and standard build-id paths) and returns the symbol address and size for
// funcName when present in its symtab or dynsym.
func resolveFunctionViaBuildIDDebug(path, funcName string) (uint64, uint64, bool) {
	if funcName == "" || strings.HasPrefix(funcName, "sub_0x") || strings.HasPrefix(funcName, "0x") {
		return 0, 0, false
	}
	mainFile, err := elf.Open(path)
	if err != nil {
		return 0, 0, false
	}
	buildID := readBuildIDFromELF(mainFile)
	debugName, _ := readDebuglinkFromELF(mainFile)
	_ = mainFile.Close()
	if buildID == "" {
		return 0, 0, false
	}

	candidates := make([]string, 0, 6)
	seen := map[string]bool{filepath.Clean(path): true}
	addCandidate := func(cand string) {
		if cand == "" {
			return
		}
		cleaned := filepath.Clean(cand)
		if seen[cleaned] {
			return
		}
		seen[cleaned] = true
		candidates = append(candidates, cand)
	}
	if ext := filepath.Ext(path); ext != "" && !strings.EqualFold(ext, ".debug") {
		addCandidate(strings.TrimSuffix(path, ext) + ".debug")
	}
	addCandidate(path + ".debug")
	if debugName != "" {
		dir := filepath.Dir(path)
		addCandidate(filepath.Join(dir, debugName))
		addCandidate(filepath.Join(dir, ".debug", debugName))
	}
	if len(buildID) > 2 {
		addCandidate(filepath.Join("/usr/lib/debug/.build-id", buildID[:2], buildID[2:]+".debug"))
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			addCandidate(filepath.Join(home, ".cache/debuginfod_client", buildID, "debuginfo"))
		}
	}

	lookupSymbol := func(dbg *elf.File) (uint64, uint64, bool) {
		for _, syms := range [][]elf.Symbol{func() []elf.Symbol { s, _ := dbg.Symbols(); return s }(), func() []elf.Symbol { s, _ := dbg.DynamicSymbols(); return s }()} {
			for _, item := range syms {
				if item.Name == funcName && item.Section != elf.SHN_UNDEF && item.Value != 0 {
					return item.Value, item.Size, true
				}
			}
		}
		return 0, 0, false
	}

	for _, cand := range candidates {
		info, err := os.Stat(cand)
		if err != nil || info.IsDir() || info.Size() == 0 {
			continue
		}
		dbg, err := elf.Open(cand)
		if err != nil {
			continue
		}
		if readBuildIDFromELF(dbg) != buildID {
			_ = dbg.Close()
			continue
		}
		addr, size, found := lookupSymbol(dbg)
		_ = dbg.Close()
		if found {
			return addr, size, true
		}
	}
	return 0, 0, false
}
