package dotnet_test

import (
	"bytes"
	"context"
	"debug/pe"
	"encoding/binary"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
	"github.com/yaklang/yaklang/common/yak/reify/loader"
	"github.com/yaklang/yaklang/common/yak/reify/loader/language/dotnet"
)

func writeValue(t *testing.T, buffer *bytes.Buffer, value any) {
	t.Helper()
	if err := binary.Write(buffer, binary.LittleEndian, value); err != nil {
		t.Fatal(err)
	}
}

// managedFixture builds one PE32+ image whose TypeDef Demo.Program has two
// overloaded static Concat methods at RVAs 0x1000 and 0x1010.
func managedFixture(t *testing.T) []byte {
	t.Helper()
	stringsHeap := []byte("\x00test\x00Demo\x00Program\x00Concat\x00")
	blobHeap := []byte{0x00, 0x03, 0x00, 0x00, 0x01}

	var tables bytes.Buffer
	writeValue(t, &tables, uint32(0))
	tables.Write([]byte{2, 0, 0, 1})
	writeValue(t, &tables, uint64(0x45)) // Module, TypeDef, MethodDef
	writeValue(t, &tables, uint64(0))
	writeValue(t, &tables, uint32(1))
	writeValue(t, &tables, uint32(1))
	writeValue(t, &tables, uint32(2))
	// Module row.
	writeValue(t, &tables, uint16(0))
	writeValue(t, &tables, uint16(1)) // Module name: test
	writeValue(t, &tables, uint16(0))
	writeValue(t, &tables, uint16(0))
	writeValue(t, &tables, uint16(0))
	// TypeDef row: namespace Demo, name Program, two methods starting at row 1.
	writeValue(t, &tables, uint32(0))
	writeValue(t, &tables, uint16(11)) // TypeDef name: Program
	writeValue(t, &tables, uint16(6))  // TypeDef namespace: Demo
	writeValue(t, &tables, uint16(0))
	writeValue(t, &tables, uint16(1))
	writeValue(t, &tables, uint16(1))
	// Two MethodDef rows named Concat.
	for _, rva := range []uint32{0x1000, 0x1010} {
		writeValue(t, &tables, rva)
		writeValue(t, &tables, uint16(0))
		writeValue(t, &tables, uint16(0x16))
		writeValue(t, &tables, uint16(19)) // Method name: Concat
		writeValue(t, &tables, uint16(1))
		writeValue(t, &tables, uint16(1))
	}

	const rootHeaderSize = 80
	version := append([]byte("v4.0.30319"), 0, 0)
	var root bytes.Buffer
	root.WriteString("BSJB")
	writeValue(t, &root, uint16(1))
	writeValue(t, &root, uint16(1))
	writeValue(t, &root, uint32(0))
	writeValue(t, &root, uint32(len(version)))
	root.Write(version)
	writeValue(t, &root, uint16(0))
	writeValue(t, &root, uint16(3))
	writeValue(t, &root, uint32(rootHeaderSize))
	writeValue(t, &root, uint32(tables.Len()))
	root.WriteString("#~")
	root.Write([]byte{0, 0})
	stringsOffset := rootHeaderSize + tables.Len()
	writeValue(t, &root, uint32(stringsOffset))
	writeValue(t, &root, uint32(len(stringsHeap)))
	root.WriteString("#Strings")
	root.Write([]byte{0, 0, 0, 0})
	blobOffset := stringsOffset + len(stringsHeap)
	writeValue(t, &root, uint32(blobOffset))
	writeValue(t, &root, uint32(len(blobHeap)))
	root.WriteString("#Blob")
	root.Write([]byte{0, 0, 0})
	root.Write(tables.Bytes())
	root.Write(stringsHeap)
	root.Write(blobHeap)
	metadata := root.Bytes()

	raw := make([]byte, 0xa00)
	copy(raw, "MZ")
	binary.LittleEndian.PutUint32(raw[0x3c:], 0x80)
	optional := pe.OptionalHeader64{
		Magic: 0x20b, ImageBase: 0x140000000, AddressOfEntryPoint: 0,
		SectionAlignment: 0x1000, FileAlignment: 0x200, SizeOfImage: 0x4000,
		SizeOfHeaders: 0x400, Subsystem: pe.IMAGE_SUBSYSTEM_WINDOWS_CUI, NumberOfRvaAndSizes: 16,
	}
	optional.DataDirectory[14] = pe.DataDirectory{VirtualAddress: 0x2000, Size: 0x48}
	text := pe.SectionHeader32{
		VirtualSize: 0x200, VirtualAddress: 0x1000, SizeOfRawData: 0x200,
		PointerToRawData: 0x400, Characteristics: 0x60000020,
	}
	copy(text.Name[:], ".text")
	meta := pe.SectionHeader32{
		VirtualSize: 0x400, VirtualAddress: 0x2000, SizeOfRawData: 0x400,
		PointerToRawData: 0x600, Characteristics: 0x40000040,
	}
	copy(meta.Name[:], ".clrmeta")
	var header bytes.Buffer
	header.WriteString("PE\x00\x00")
	writeValue(t, &header, pe.FileHeader{
		Machine: pe.IMAGE_FILE_MACHINE_AMD64, NumberOfSections: 2,
		SizeOfOptionalHeader: uint16(binary.Size(optional)), Characteristics: 0x0022,
	})
	writeValue(t, &header, optional)
	writeValue(t, &header, text)
	writeValue(t, &header, meta)
	copy(raw[0x80:], header.Bytes())

	cli := raw[0x600:0x648]
	binary.LittleEndian.PutUint32(cli[0:], 72)
	binary.LittleEndian.PutUint16(cli[4:], 2)
	binary.LittleEndian.PutUint16(cli[6:], 5)
	binary.LittleEndian.PutUint32(cli[8:], 0x2020)
	binary.LittleEndian.PutUint32(cli[12:], uint32(len(metadata)))
	binary.LittleEndian.PutUint32(cli[16:], 0x1)
	binary.LittleEndian.PutUint32(cli[20:], 0x06000001)
	copy(raw[0x620:], metadata)
	raw[0x400], raw[0x401] = 0x06, 0x2a
	raw[0x410], raw[0x411] = 0x06, 0x2a
	return raw
}

func TestDotNetLanguageReportAndRecovery(t *testing.T) {
	raw := managedFixture(t)
	artifact, err := loader.Default.Open(context.Background(), "managed.dll", bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = artifact.Close() }()
	report := artifact.Language
	if report == nil || report.Language != core.LanguageDotNet || report.Confidence != core.ConfidenceCertain {
		t.Fatalf("report = %+v", report)
	}
	if report.Runtime != "CLR 2.5 / v4.0.30319" {
		t.Fatalf("runtime = %q", report.Runtime)
	}
	if report.Strings == nil || !report.Strings.Valid() {
		t.Fatalf("strings = %+v", report.Strings)
	}
	if details := report.EvidenceOf("section"); !containsDetail(details, ".dotnet.meta") || !containsDetail(details, ".dotnet.cli") {
		t.Fatalf("section evidence = %v", details)
	}
	metadata := report.EvidenceOf("metadata")
	for _, want := range []string{"module test", "types=1 methods=2 il_methods=2"} {
		if !containsDetail(metadata, want) {
			t.Fatalf("metadata evidence %v missing %q", metadata, want)
		}
	}
	if report.EvidenceOf(symbol.SourceDotNetMeta) == nil {
		t.Fatalf("recovery evidence missing: %+v", report.Evidence)
	}
	if len(report.Notes) < 2 {
		t.Fatalf("notes = %v", report.Notes)
	}

	symbols := artifact.Image.Symbols
	if len(symbols) != 2 {
		t.Fatalf("symbols = %+v", symbols)
	}
	wantNames := []string{"Demo.Program::Concat@0x1000", "Demo.Program::Concat@0x1010"}
	for index, expected := range wantNames {
		item := symbols[index]
		if item.Name != expected {
			t.Fatalf("symbol[%d].Name = %q, want %q", index, item.Name, expected)
		}
		if item.Source != symbol.SourceDotNetMeta || item.Kind != symbol.SymbolFunction || item.Size != 2 {
			t.Fatalf("symbol[%d] = %+v", index, item)
		}
		if item.Identity == nil || item.Identity.Package != "Demo" ||
			item.Identity.Receiver != "Demo.Program" || item.Identity.Function != "Concat" {
			t.Fatalf("symbol[%d].Identity = %+v", index, item.Identity)
		}
	}

	recovered, err := (dotnet.DotNet{}).Recover(artifact)
	if err != nil {
		t.Fatal(err)
	}
	if len(recovered) != 2 || recovered[0].Name != wantNames[0] || recovered[1].Name != wantNames[1] {
		t.Fatalf("recovered = %+v", recovered)
	}
	// Recover must be repeatable without changing existing symbols.
	if report := (dotnet.DotNet{}).Detect(artifact); report == nil || report.Runtime != "CLR 2.5 / v4.0.30319" {
		t.Fatalf("detect = %+v", report)
	}
}

func containsDetail(details []string, want string) bool {
	for _, detail := range details {
		if strings.Contains(detail, want) {
			return true
		}
	}
	return false
}
