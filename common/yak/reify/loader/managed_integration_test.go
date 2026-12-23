package loader

import (
	"bytes"
	"context"
	"debug/pe"
	"encoding/binary"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/asm2lowir"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
)

func managedTestMetadata(t *testing.T) []byte {
	t.Helper()
	stringsHeap := []byte("\x00test\x00Program\x00Main\x00")
	blobHeap := []byte{0x00, 0x03, 0x00, 0x00, 0x01}

	var tables bytes.Buffer
	writeValue(t, &tables, uint32(0))
	tables.Write([]byte{2, 0, 0, 1})
	writeValue(t, &tables, uint64(0x45))
	writeValue(t, &tables, uint64(0))
	writeValue(t, &tables, uint32(1))
	writeValue(t, &tables, uint32(1))
	writeValue(t, &tables, uint32(1))
	writeValue(t, &tables, uint16(0))
	writeValue(t, &tables, uint16(1))
	writeValue(t, &tables, uint16(0))
	writeValue(t, &tables, uint16(0))
	writeValue(t, &tables, uint16(0))
	writeValue(t, &tables, uint32(0))
	writeValue(t, &tables, uint16(6))
	writeValue(t, &tables, uint16(0))
	writeValue(t, &tables, uint16(0))
	writeValue(t, &tables, uint16(1))
	writeValue(t, &tables, uint16(1))
	writeValue(t, &tables, uint32(0x1000))
	writeValue(t, &tables, uint16(0))
	writeValue(t, &tables, uint16(0x16))
	writeValue(t, &tables, uint16(14))
	writeValue(t, &tables, uint16(1))
	writeValue(t, &tables, uint16(1))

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
	return root.Bytes()
}

func managedTestPE(t *testing.T) []byte {
	t.Helper()
	metadata := managedTestMetadata(t)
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

	// Tiny IL body at RVA 0x1000: one code byte, `ret`.
	raw[0x400] = 0x06
	raw[0x401] = 0x2a
	return raw
}

func TestManagedPEUsesStandardPipeline(t *testing.T) {
	raw := managedTestPE(t)
	artifact, err := Default.Open(context.Background(), "managed.exe", bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = artifact.Close() }()
	if artifact.Kind != core.KindBytecode {
		t.Fatalf("kind = %s", artifact.Kind)
	}
	if artifact.Target.Architecture != core.ArchMSIL {
		t.Fatalf("architecture = %s", artifact.Target.Architecture)
	}
	if artifact.Parser == nil || artifact.Parser.Kind() != core.ArchMSIL || artifact.Parser.Name() != "msil" {
		t.Fatalf("parser = %+v", artifact.Parser)
	}
	if artifact.Language == nil || artifact.Language.Language != core.LanguageDotNet {
		t.Fatalf("language = %+v", artifact.Language)
	}
	if artifact.Language.Runtime != "CLR 2.5 / v4.0.30319" {
		t.Fatalf("runtime = %q", artifact.Language.Runtime)
	}
	boundaries, stats, err := asm2lowir.DiscoverContext(context.Background(), artifact, asm2lowir.WithAll())
	if err != nil {
		t.Fatal(err)
	}
	if len(boundaries) != 1 || boundaries[0].Name != "Program::Main" || boundaries[0].Size != 2 {
		t.Fatalf("boundaries = %+v", boundaries)
	}
	if stats.Symbol != 1 {
		t.Fatalf("stats = %+v", stats)
	}
	disassembly, err := asm2lowir.Disassemble(context.Background(), artifact, asm2lowir.WithAll())
	if err != nil {
		t.Fatal(err)
	}
	if disassembly.Instructions != 1 || len(disassembly.Lines) != 1 {
		t.Fatalf("disassembly = %+v", disassembly)
	}
	line := disassembly.Lines[0]
	if line.Address != 0x140001001 || line.Size != 1 || !strings.Contains(line.Text, "ret") {
		t.Fatalf("line = %+v", line)
	}
	parsed, err := asm2lowir.Parse(context.Background(), artifact, asm2lowir.WithAll())
	if err != nil {
		t.Fatal(err)
	}
	if len(parsed.IR.Functions) != 1 {
		t.Fatalf("functions = %+v", parsed.IR.Functions)
	}
	fn := parsed.IR.Functions[0]
	if fn.Name != "Program::Main" || fn.Address != 0x140001000 || len(fn.Blocks) != 1 {
		t.Fatalf("function = %+v", fn)
	}
	if len(fn.Blocks[0].Instructions) != 1 || fn.Blocks[0].Instructions[0].Kind != core.OpReturn {
		t.Fatalf("block = %+v", fn.Blocks[0])
	}
	if fn.Blocks[0].Instructions[0].Address != 0x140001001 {
		t.Fatalf("return address = 0x%x", fn.Blocks[0].Instructions[0].Address)
	}
	converted, err := lowir2ssa.Convert(context.Background(), parsed.IR)
	if err != nil {
		t.Fatal(err)
	}
	if converted.Program == nil {
		t.Fatal("lowir2ssa returned no program")
	}
	if converted.Program.Cache != nil && !converted.Program.Cache.IsClosed() {
		converted.Program.Cache.CloseWithoutSave()
	}
	if err := converted.Program.Close(); err != nil {
		t.Fatalf("close program: %v", err)
	}
	checked, err := Default.CheckAs(context.Background(), "managed.exe", bytes.NewReader(raw), int64(len(raw)), core.FormatUnknown)
	if err != nil {
		t.Fatal(err)
	}
	if checked.Kind != core.KindBytecode || checked.Target.Architecture != core.ArchMSIL {
		t.Fatalf("check = %+v", checked)
	}
	if checked.Language == nil || checked.Language.Language != core.LanguageDotNet || checked.Language.Runtime != "CLR 2.5 / v4.0.30319" {
		t.Fatalf("check language = %+v", checked.Language)
	}
}

func TestManagedPEOverflowedImageBaseUsesZeroEndToEnd(t *testing.T) {
	raw := managedTestPE(t)
	// OptionalHeader64 starts at 0x98; ImageBase is the 64-bit value at +24.
	binary.LittleEndian.PutUint64(raw[0xb0:], ^uint64(0)-0xff)
	artifact, err := Default.Open(context.Background(), "managed.exe", bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = artifact.Close() }()
	if artifact.Image.Base != 0 {
		t.Fatalf("image base = 0x%x, want 0 after overflow", artifact.Image.Base)
	}
	foundOverflow := false
	for _, diagnostic := range artifact.Diagnostics {
		if diagnostic.Code == "pe-address-overflow" {
			foundOverflow = true
		}
	}
	if !foundOverflow {
		t.Fatalf("missing pe-address-overflow diagnostic: %+v", artifact.Diagnostics)
	}
	mainSymbol := false
	for _, item := range artifact.Image.Symbols {
		if item.Name == "Program::Main" && item.Address == 0x1000 && item.Size == 2 {
			mainSymbol = true
		}
	}
	if !mainSymbol {
		t.Fatalf("symbols = %+v, want Program::Main at 0x1000", artifact.Image.Symbols)
	}
	parsed, err := asm2lowir.Parse(context.Background(), artifact, asm2lowir.WithAll())
	if err != nil {
		t.Fatal(err)
	}
	if len(parsed.IR.Functions) != 1 || parsed.IR.Functions[0].Address != 0x1000 {
		t.Fatalf("functions = %+v", parsed.IR.Functions)
	}
}
