// Package detect classifies an input path before a backend is chosen. It only
// reads headers and archive central directories; it never loads a full image.
package detect

import (
	"archive/zip"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/yaklang/yaklang/common/yak/binary/schema"
)

// Info is the result of classification.
type Info struct {
	Kind   string
	Format string
	// Note explains a non-obvious classification, for example that an MZ file
	// carries no PE header.
	Note string
}

// Classify inspects path and names the backend family and container format.
func Classify(path string) (Info, error) {
	stat, err := os.Stat(path)
	if err != nil {
		return Info{}, err
	}
	if stat.IsDir() {
		return classifyDir(path)
	}
	if !stat.Mode().IsRegular() {
		return Info{Kind: schema.KindUnknown, Format: "unknown"}, fmt.Errorf("%s is not a regular file", path)
	}
	file, err := os.Open(path)
	if err != nil {
		return Info{}, err
	}
	defer file.Close()
	return classifyReader(file, stat.Size())
}

func classifyReader(r io.ReaderAt, size int64) (Info, error) {
	head := make([]byte, 16)
	n, err := r.ReadAt(head, 0)
	if err != nil && err != io.EOF {
		return Info{}, err
	}
	head = head[:n]

	switch {
	case len(head) >= 4 && head[0] == 0x7f && string(head[1:4]) == "ELF":
		return Info{Kind: schema.KindNative, Format: "elf"}, nil
	case len(head) >= 4 && head[0] == 0x00 && string(head[1:4]) == "asm":
		return Info{Kind: schema.KindNative, Format: "wasm"}, nil
	case len(head) >= 2 && head[0] == 'M' && head[1] == 'Z':
		if isPE(r) {
			if isManagedPE(r) {
				return Info{Kind: schema.KindDotNet, Format: "pe-dotnet"}, nil
			}
			return Info{Kind: schema.KindNative, Format: "pe"}, nil
		}
		return Info{Kind: schema.KindNative, Format: "mz", Note: "MZ image without a PE header"}, nil
	case len(head) >= 8 && isMachO(head):
		return Info{Kind: schema.KindNative, Format: "macho"}, nil
	case len(head) >= 8 && string(head[:8]) == "!<arch>\n":
		return Info{Kind: schema.KindNative, Format: "archive"}, nil
	case len(head) >= 4 && head[0] == 0xca && head[1] == 0xfe && head[2] == 0xba && head[3] == 0xbe:
		if isJavaClass(head) {
			return Info{Kind: schema.KindJava, Format: "class"}, nil
		}
		return Info{Kind: schema.KindNative, Format: "macho"}, nil
	case len(head) >= 4 && ((head[0] == 0xca && head[1] == 0xfe && head[2] == 0xda && head[3] == 0xda) ||
		(head[0] == 0xda && head[1] == 0xda && head[2] == 0xfe && head[3] == 0xca)):
		return Info{Kind: schema.KindJava, Format: "jimage"}, nil
	case len(head) >= 8 && string(head[:4]) == "dex\n" && head[7] == 0:
		return Info{Kind: schema.KindJava, Format: "dex"}, nil
	case len(head) >= 8 && head[0] == 'J' && head[1] == 'M' && head[2] == 0x01 && head[3] == 0x00 && head[4] == 'P' && head[5] == 'K':
		return Info{Kind: schema.KindJava, Format: "jmod"}, nil
	case len(head) >= 4 && head[0] == 'P' && head[1] == 'K':
		return classifyZip(r, size)
	case size >= 20 && isCOFF(r, size):
		return Info{Kind: schema.KindNative, Format: "coff"}, nil
	case size >= 11 && isIntelHEX(r, size):
		return Info{Kind: schema.KindNative, Format: "ihex"}, nil
	case size >= 10 && isSREC(r, size):
		return Info{Kind: schema.KindNative, Format: "srec"}, nil
	}
	return Info{Kind: schema.KindUnknown, Format: "unknown"}, nil
}

func firstNonEmptyLine(r io.ReaderAt, size int64) (string, bool) {
	probe := int64(600)
	if size < probe {
		probe = size
	}
	if probe <= 0 {
		return "", false
	}
	buf := make([]byte, probe)
	n, err := r.ReadAt(buf, 0)
	if err != nil && err != io.EOF && n == 0 {
		return "", false
	}
	s := strings.TrimPrefix(string(buf[:n]), "\xef\xbb\xbf")
	for _, rawLine := range strings.Split(s, "\n") {
		line := strings.TrimRight(rawLine, "\r \t")
		if line != "" {
			return line, true
		}
	}
	return "", false
}

func isIntelHEX(r io.ReaderAt, size int64) bool {
	line, ok := firstNonEmptyLine(r, size)
	if !ok || len(line) < 11 || line[0] != ':' || len(line)%2 == 0 {
		return false
	}
	raw, err := hex.DecodeString(line[1:])
	if err != nil || len(raw) < 5 || len(raw) != int(raw[0])+5 || raw[3] > 5 {
		return false
	}
	var sum byte
	for _, b := range raw {
		sum += b
	}
	return sum == 0
}

func isSREC(r io.ReaderAt, size int64) bool {
	line, ok := firstNonEmptyLine(r, size)
	if !ok || len(line) < 10 || line[0] != 'S' || line[1] < '0' || line[1] > '9' || line[1] == '4' || len(line)%2 != 0 {
		return false
	}
	raw, err := hex.DecodeString(line[2:])
	if err != nil || len(raw) < 4 || len(raw) != int(raw[0])+1 {
		return false
	}
	var sum byte
	for _, b := range raw {
		sum += b
	}
	return sum == 0xff
}

// isCOFF reports whether r begins with a valid COFF relocatable object header
// (no optional header, valid machine constant, section table and optional
// symbol table within file bounds).
func isCOFF(r io.ReaderAt, size int64) bool {
	if size < 60 {
		return false
	}
	var hdr [60]byte
	if _, err := r.ReadAt(hdr[:], 0); err != nil {
		return false
	}
	machine := binary.LittleEndian.Uint16(hdr[0:2])
	switch machine {
	case 0x014c, // IMAGE_FILE_MACHINE_I386
		0x8664, // IMAGE_FILE_MACHINE_AMD64
		0xaa64, // IMAGE_FILE_MACHINE_ARM64
		0x01c0, // IMAGE_FILE_MACHINE_ARM
		0x01c4, // IMAGE_FILE_MACHINE_ARMNT
		0x5032, // IMAGE_FILE_MACHINE_RISCV32
		0x5064: // IMAGE_FILE_MACHINE_RISCV64
	default:
		return false
	}
	numSections := binary.LittleEndian.Uint16(hdr[2:4])
	if numSections == 0 || numSections > 4096 {
		return false
	}
	symTabOff := binary.LittleEndian.Uint32(hdr[8:12])
	numSyms := binary.LittleEndian.Uint32(hdr[12:16])
	optHdrSize := binary.LittleEndian.Uint16(hdr[16:18])
	if optHdrSize != 0 {
		return false
	}
	if int64(20)+int64(numSections)*40 > size {
		return false
	}
	if symTabOff != 0 {
		if int64(symTabOff)+int64(numSyms)*18 > size {
			return false
		}
	}
	// Sanity-check the first section header: printable ASCII name (or '/N'
	// string-table offset) and file-backed raw data range within file bounds.
	secName := hdr[20:28]
	if secName[0] < 0x20 || secName[0] > 0x7e {
		return false
	}
	rawSize := binary.LittleEndian.Uint32(hdr[36:40])
	rawPtr := binary.LittleEndian.Uint32(hdr[40:44])
	if rawSize > 0 && rawPtr > 0 && int64(rawPtr)+int64(rawSize) > size {
		return false
	}
	return true
}

func isPE(r io.ReaderAt) bool {
	var off [4]byte
	if _, err := r.ReadAt(off[:], 0x3c); err != nil {
		return false
	}
	pos := int64(binary.LittleEndian.Uint32(off[:]))
	var sig [4]byte
	if _, err := r.ReadAt(sig[:], pos); err != nil {
		return false
	}
	return string(sig[:]) == "PE\x00\x00"
}

// isManagedPE reports whether a PE image carries a non-empty CLR / COM
// Descriptor data directory (DataDirectory[14], ECMA-335 CLI header).
func isManagedPE(r io.ReaderAt) bool {
	var off [4]byte
	if _, err := r.ReadAt(off[:], 0x3c); err != nil {
		return false
	}
	pePos := int64(binary.LittleEndian.Uint32(off[:]))
	// Optional header starts immediately after 4-byte signature + 20-byte COFF file header.
	var optHead [240]byte
	n, err := r.ReadAt(optHead[:], pePos+24)
	if err != nil && err != io.EOF {
		return false
	}
	if n < 2 {
		return false
	}
	magic := binary.LittleEndian.Uint16(optHead[0:2])
	var ddCountOff, dd14Off int
	switch magic {
	case 0x10b: // PE32
		ddCountOff = 92
		dd14Off = 96 + 14*8
	case 0x20b: // PE32+
		ddCountOff = 108
		dd14Off = 112 + 14*8
	default:
		return false
	}
	if n < dd14Off+8 {
		return false
	}
	numDD := binary.LittleEndian.Uint32(optHead[ddCountOff : ddCountOff+4])
	if numDD <= 14 {
		return false
	}
	cliRVA := binary.LittleEndian.Uint32(optHead[dd14Off : dd14Off+4])
	cliSize := binary.LittleEndian.Uint32(optHead[dd14Off+4 : dd14Off+8])
	return cliRVA != 0 && cliSize >= 72
}

func isMachO(head []byte) bool {
	if len(head) < 8 {
		return false
	}
	magic := binary.BigEndian.Uint32(head[:4])
	switch magic {
	case 0xfeedface, 0xfeedfacf, 0xcefaedfe, 0xcffaedfe:
		return true
	case 0xcafebabe:
		// Fat Mach-O and Java class share the magic. A Java class stores the
		// minor version at 4:6 and the major version at 6:8; the major is
		// 45..100 for every class file since JDK 1.1. A fat header stores a
		// 32-bit architecture count at 4:8.
		if isJavaClass(head) {
			return false
		}
		count := binary.BigEndian.Uint32(head[4:8])
		return count > 0 && count <= 64
	case 0xcafebabf:
		// 64-bit Mach-O fat magic is never used by Java class files.
		count := binary.BigEndian.Uint32(head[4:8])
		return count > 0 && count <= 64
	}
	return false
}

func isJavaClass(head []byte) bool {
	if len(head) < 8 {
		return false
	}
	minor := binary.BigEndian.Uint16(head[4:6])
	major := binary.BigEndian.Uint16(head[6:8])
	return minor <= 0xffff && major >= 45 && major <= 100
}

func classifyZip(r io.ReaderAt, size int64) (Info, error) {
	reader, err := zip.NewReader(r, size)
	if err != nil {
		return Info{Kind: schema.KindUnknown, Format: "zip", Note: err.Error()}, nil
	}
	var classes, dex int
	nested := 0
	hasWebInf := false
	for _, file := range reader.File {
		name := strings.ToLower(file.Name)
		if strings.HasPrefix(name, "web-inf/") {
			hasWebInf = true
		}
		switch {
		case strings.HasSuffix(name, ".class"):
			classes++
		case strings.HasSuffix(name, ".dex"):
			dex++
		case strings.HasSuffix(name, ".jar"), strings.HasSuffix(name, ".war"):
			nested++
		}
	}
	note := ""
	if nested > 0 {
		note = fmt.Sprintf("%d nested archive(s) indexed", nested)
	}
	archiveFmt := "jar"
	if hasWebInf {
		archiveFmt = "war"
	}
	switch {
	case dex > 0:
		return Info{Kind: schema.KindJava, Format: "apk", Note: note}, nil
	case classes > 0:
		return Info{Kind: schema.KindJava, Format: archiveFmt, Note: note}, nil
	case nested > 0:
		return Info{Kind: schema.KindJava, Format: archiveFmt, Note: note}, nil
	default:
		return Info{Kind: schema.KindUnknown, Format: "zip", Note: "zip archive without .class entries"}, nil
	}
}

// classifyDir probes a directory for a supported payload. It stops after a
// bounded number of entries so a large tree cannot stall dispatch.
func classifyDir(root string) (Info, error) {
	const maxEntries = 5000
	const maxDepth = 6
	entries := 0

	var java, native, jars int
	var nativeFormat string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		entries++
		if entries > maxEntries {
			return fs.SkipAll
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr == nil {
			depth := strings.Count(filepath.ToSlash(rel), "/")
			if entry.IsDir() && depth >= maxDepth {
				return fs.SkipDir
			}
		}
		if entry.IsDir() {
			name := entry.Name()
			if name == ".git" || name == "node_modules" || name == ".idea" {
				return fs.SkipDir
			}
			return nil
		}
		name := strings.ToLower(entry.Name())
		switch {
		case strings.HasSuffix(name, ".class"):
			java++
		case strings.HasSuffix(name, ".jar"), strings.HasSuffix(name, ".war"):
			jars++
		default:
			if nativeFormat != "" {
				return nil
			}
			file, openErr := os.Open(path)
			if openErr != nil {
				return nil
			}
			info, classErr := classifyReader(file, 16)
			file.Close()
			if classErr == nil && info.Kind == schema.KindNative {
				native++
				nativeFormat = info.Format
			}
		}
		return nil
	})
	if err != nil {
		return Info{}, err
	}
	note := ""
	if entries > maxEntries {
		note = fmt.Sprintf("directory probe stopped after %d entries", maxEntries)
	}
	switch {
	case java > 0 || jars > 0:
		return Info{Kind: schema.KindJava, Format: "directory", Note: note}, nil
	case native > 0:
		return Info{Kind: schema.KindNative, Format: "directory", Note: fmt.Sprintf("directory contains a %s image; pass the file path, not the directory", nativeFormat)}, nil
	default:
		return Info{Kind: schema.KindUnknown, Format: "directory", Note: note}, nil
	}
}
