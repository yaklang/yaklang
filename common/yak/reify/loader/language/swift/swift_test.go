package swift

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

const (
	swTypesSection   = 0x1000
	swProtosSection  = 0x1008
	swProtoSection   = 0x100C
	swModuleDesc     = 0x1100
	swFooDesc        = 0x1120
	swBarDesc        = 0x1140
	swProtoDesc      = 0x1160
	swFieldDesc      = 0x1180
	swStrings        = 0x1200
	swConformance    = 0x12A0
	swConformanceExt = 0x12B0
	swExtProtoCell   = 0x12C0
)

func swSection(name string, address, size uint64) core.Section {
	return core.Section{
		Name: name, FileOffset: address, FileSize: size,
		VirtualAddress: address, MemorySize: size, Alloc: true,
	}
}

func rel32(field, target uint32) uint32 {
	return uint32(int32(int64(target) - int64(field)))
}

func buildSwiftFixture(t *testing.T) (*core.Artifact, []byte) {
	t.Helper()
	buf := make([]byte, 0x3000)
	put32 := func(address uint32, value uint32) {
		binary.LittleEndian.PutUint32(buf[address:address+4], value)
	}
	put16 := func(address uint32, value uint16) {
		binary.LittleEndian.PutUint16(buf[address:address+2], value)
	}
	putString := func(address uint32, value string) {
		copy(buf[address:], value)
		buf[address+uint32(len(value))] = 0
	}
	putString(swStrings, "main")
	putString(swStrings+0x08, "Foo")
	putString(swStrings+0x10, "So8NSObjectC")
	putString(swStrings+0x24, "Bar")
	putString(swStrings+0x28, "P")
	putString(swStrings+0x30, "Item Element")
	putString(swStrings+0x40, "SS")
	putString(swStrings+0x44, "title")

	// Module descriptor.
	put32(swModuleDesc, 0) // kind 0 module
	put32(swModuleDesc+4, 0)
	put32(swModuleDesc+8, swStrings-(swModuleDesc+8))

	// Class Foo descriptor.
	put32(swFooDesc, 16) // kind 16 class
	put32(swFooDesc+4, rel32(swFooDesc+4, swModuleDesc))
	put32(swFooDesc+8, (swStrings+0x08)-(swFooDesc+8))
	put32(swFooDesc+12, 0)
	put32(swFooDesc+16, swFieldDesc-(swFooDesc+16))
	put32(swFooDesc+20, (swStrings+0x10)-(swFooDesc+20))

	// Struct Bar descriptor.
	put32(swBarDesc, 17) // kind 17 struct
	put32(swBarDesc+4, rel32(swBarDesc+4, swModuleDesc))
	put32(swBarDesc+8, (swStrings+0x24)-(swBarDesc+8))
	put32(swBarDesc+12, 0)
	put32(swBarDesc+16, 0)

	// Protocol P descriptor.
	put32(swProtoDesc, 3) // kind 3 protocol
	put32(swProtoDesc+4, rel32(swProtoDesc+4, swModuleDesc))
	put32(swProtoDesc+8, (swStrings+0x28)-(swProtoDesc+8))
	put32(swProtoDesc+12, 1) // signature requirements
	put32(swProtoDesc+16, 2) // requirements
	put32(swProtoDesc+20, (swStrings+0x30)-(swProtoDesc+20))

	// Field descriptor + one FieldRecord.
	put32(swFieldDesc, 0)
	put32(swFieldDesc+4, 0)
	put16(swFieldDesc+8, 7)
	put16(swFieldDesc+10, 12)
	put32(swFieldDesc+12, 1)
	record := uint32(swFieldDesc + 16)
	put32(record, 0)
	put32(record+4, (swStrings+0x40)-(record+4))
	put32(record+8, (swStrings+0x44)-(record+8))

	// Type list, protocol list, conformance list (relative pointers).
	put32(swTypesSection, swFooDesc-swTypesSection)
	put32(swTypesSection+4, swBarDesc-(swTypesSection+4))
	put32(swProtosSection, swProtoDesc-swProtosSection)
	put32(swProtoSection, swConformance-swProtoSection)
	put32(swProtoSection+4, swConformanceExt-(swProtoSection+4))

	// Conformance 1: direct local protocol + direct class type.
	put32(swConformance, rel32(swConformance, swProtoDesc))
	put32(swConformance+4, rel32(swConformance+4, swFooDesc))
	put32(swConformance+8, 0)
	put32(swConformance+12, 0) // DirectTypeDescriptor
	// Conformance 2: indirect imported protocol cell + direct class type.
	put32(swConformanceExt, (swExtProtoCell-swConformanceExt)|1)
	put32(swConformanceExt+4, rel32(swConformanceExt+4, swFooDesc))
	put32(swConformanceExt+8, 0)
	put32(swConformanceExt+12, 0)

	sections := []core.Section{
		swSection("__TEXT,__swift5_types", swTypesSection, 8),
		swSection("__TEXT,__swift5_protos", swProtosSection, 4),
		swSection("__TEXT,__swift5_proto", swProtoSection, 8),
		swSection("__TEXT,__constg_swiftt", swModuleDesc, 0x200),
	}
	artifact := &core.Artifact{
		Kind: core.KindNative, Format: core.FormatMachO,
		Target: core.Target{OS: core.OSDarwin, Architecture: core.ArchARM64, Bits: 64, ByteOrder: core.LittleEndian},
		Image: &core.Image{
			Base:        0x1000,
			Sections:    sections,
			Relocations: []core.Relocation{{Address: swExtProtoCell, Symbol: "$sSeMp"}},
			Symbols: []symbol.Symbol{
				{Name: "$s4main3FooC3baryyF", Address: 0x2000, Kind: symbol.SymbolFunction, Size: 16},
				{Name: "$sSeMp", Imported: true, Kind: symbol.SymbolUnknown},
				{Name: "_start", Address: 0x2010, Kind: symbol.SymbolFunction},
			},
		},
	}
	reader, err := core.NewByteReader("swift-fixture", bytes.NewReader(buf), int64(len(buf)))
	if err != nil {
		t.Fatal(err)
	}
	artifact.Reader = reader
	return artifact, buf
}

func TestRecoverSwiftMetadata(t *testing.T) {
	artifact, _ := buildSwiftFixture(t)
	layer := Swift{}
	symbols, report, err := layer.RecoverWithSwiftReport(artifact)
	if err != nil {
		t.Fatal(err)
	}
	if report == nil || len(report.Types) != 2 || len(report.Protocols) != 1 || len(report.Conformances) != 2 {
		t.Fatalf("report = %+v", report)
	}
	var foo, bar *core.SwiftType
	for index := range report.Types {
		item := &report.Types[index]
		switch item.Name {
		case "Foo":
			foo = item
		case "Bar":
			bar = item
		}
	}
	if foo == nil || foo.Kind != "class" || foo.QualifiedName != "main.Foo" || foo.Module != "main" ||
		foo.Superclass != "__C.NSObject" || len(foo.Fields) != 1 ||
		foo.Fields[0].Name != "title" || foo.Fields[0].Type != "Swift.String" {
		t.Fatalf("Foo = %+v", foo)
	}
	if len(foo.Protocols) != 2 || foo.Protocols[0] != "Swift.Decodable" || foo.Protocols[1] != "main.P" {
		t.Fatalf("Foo protocols = %+v", foo.Protocols)
	}
	if bar == nil || bar.Kind != "struct" || bar.QualifiedName != "main.Bar" {
		t.Fatalf("Bar = %+v", bar)
	}
	protocol := report.Protocols[0]
	if protocol.QualifiedName != "main.P" || protocol.NumRequirements != 2 ||
		protocol.NumRequirementsInSignature != 1 || len(protocol.AssociatedTypes) != 2 ||
		protocol.AssociatedTypes[0] != "Item" || protocol.AssociatedTypes[1] != "Element" {
		t.Fatalf("protocol = %+v", protocol)
	}
	if len(report.Conformances) != 2 ||
		report.Conformances[0].Type != "main.Foo" || report.Conformances[0].Protocol != "Swift.Decodable" ||
		report.Conformances[1].Protocol != "main.P" {
		t.Fatalf("conformances = %+v", report.Conformances)
	}
	if len(report.Modules) != 1 || report.Modules[0] != "main" {
		t.Fatalf("modules = %+v", report.Modules)
	}
	if len(report.Warnings) != 0 {
		t.Fatalf("warnings = %+v", report.Warnings)
	}
	if len(symbols) != 2 {
		t.Fatalf("symbols = %+v", symbols)
	}
	byName := make(map[string]symbol.Symbol)
	for _, item := range symbols {
		byName[item.Name] = item
		if item.Source != symbol.SourceSwiftDemangle {
			t.Fatalf("symbol source = %+v", item)
		}
	}
	barSym, ok := byName["main.Foo.bar()"]
	if !ok || barSym.Address != 0x2000 || barSym.Mangled != "$s4main3FooC3baryyF" ||
		barSym.Identity == nil || barSym.Identity.Package != "main" || barSym.Identity.Receiver != "Foo" || barSym.Identity.Function != "bar" {
		t.Fatalf("bar symbol = %+v", barSym)
	}
	if _, ok := byName["protocol descriptor for Swift.Decodable"]; !ok {
		t.Fatalf("imported protocol symbol missing: %+v", symbols)
	}
}

func TestSwiftDetectAndMalformedMetadata(t *testing.T) {
	artifact, buf := buildSwiftFixture(t)
	report := (Swift{}).Detect(artifact)
	if report == nil || report.Language != core.LanguageSwift || report.Confidence != core.ConfidenceCertain {
		t.Fatalf("detect = %+v", report)
	}
	importsOnly := &core.Artifact{Kind: core.KindNative, Image: &core.Image{
		Sections: []core.Section{{Name: "__TEXT,__text", FileSize: 4}},
		Symbols:  []symbol.Symbol{{Name: "$s4main3FooC3yF", Imported: true}},
	}}
	report = (Swift{}).Detect(importsOnly)
	if report == nil || report.Confidence != core.ConfidenceLikely {
		t.Fatalf("symbol-only detect = %+v", report)
	}
	plain := &core.Artifact{Kind: core.KindNative, Image: &core.Image{Sections: []core.Section{{Name: ".text"}}}}
	if got := (Swift{}).Detect(plain); got != nil {
		t.Fatalf("plain binary detected as Swift: %+v", got)
	}

	// Point the type list at an unmapped address and corrupt the field count.
	binary.LittleEndian.PutUint32(buf[swTypesSection:], 0x7ffffff0)
	binary.LittleEndian.PutUint32(buf[swFieldDesc+12:], 1<<20)
	artifact.Reader, _ = core.NewByteReader("swift-fixture-mutated", bytes.NewReader(buf), int64(len(buf)))
	_, badReport, err := (Swift{}).RecoverWithSwiftReport(artifact)
	if err != nil || badReport == nil {
		t.Fatalf("malformed metadata: report=%+v err=%v", badReport, err)
	}
	if len(badReport.Warnings) == 0 {
		t.Fatalf("malformed metadata produced no warning: %+v", badReport)
	}
}
