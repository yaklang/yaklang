package objc

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

const (
	fxClassList    = 0x10000
	fxCatList      = 0x10008
	fxProtoList    = 0x10010
	fxClassRefs    = 0x10018
	fxSuperRefs    = 0x10020
	fxImageInfo    = 0x10028
	fxClass        = 0x10100
	fxMetaClass    = 0x10140
	fxCategory     = 0x10180
	fxClassRO      = 0x10200
	fxMetaRO       = 0x10248
	fxProtocol     = 0x10290
	fxProtoListIn  = 0x102f0
	fxIvarList     = 0x10300
	fxPropList     = 0x10330
	fxProtoProps   = 0x10350
	fxClassMeth    = 0x10400
	fxMetaMeth     = 0x10440
	fxCatMeth      = 0x10480
	fxProtoMeth    = 0x104c0
	fxProtoOptMeth = 0x10500
	fxClassName    = 0x106a0
	fxMethodName   = 0x10600
	fxMethodType   = 0x10700
	fxSelRefs      = 0x10800
	fxClassNameTab = 0x10900
	fxIvarCells    = 0x10a00
	fxText         = 0x10b00
	fxStubs        = 0x10c00
)

func fixtureSection(name string, address, size uint64) core.Section {
	return core.Section{
		Name:           name,
		FileOffset:     address,
		FileSize:       size,
		VirtualAddress: address,
		MemorySize:     size,
		Alloc:          true,
	}
}

func buildFixture(t *testing.T) (*core.Artifact, []byte) {
	t.Helper()
	buf := make([]byte, 0x11000)
	put32 := func(address uint32, value uint32) {
		binary.LittleEndian.PutUint32(buf[address:address+4], value)
	}
	put64 := func(address uint32, value uint64) {
		binary.LittleEndian.PutUint64(buf[address:address+8], value)
	}
	putString := func(address uint32, value string) {
		copy(buf[address:], value)
		buf[address+uint32(len(value))] = 0
	}

	put32(fxImageInfo, 0)
	put32(fxImageInfo+4, 0x50)

	// class_t at fxClass: isa -> metaclass, superclass is an external bind,
	// cache/vtable zero, data resolves through a chained pointer fixup.
	put64(fxClass, fxMetaClass)
	put64(fxClass+0x20, 0)
	put64(fxMetaClass+0x20, 0)

	// class_ro_t at fxClassRO.
	put32(fxClassRO, 0x10)
	put32(fxClassRO+4, 8)
	put32(fxClassRO+8, 16)
	put64(fxClassRO+0x18, fxClassNameTab) // name
	put64(fxClassRO+0x20, fxClassMeth)    // baseMethods
	put64(fxClassRO+0x28, fxProtoListIn)  // baseProtocols
	put64(fxClassRO+0x30, fxIvarList)     // ivars
	put64(fxClassRO+0x40, fxPropList)     // baseProperties

	// metaclass ro at fxMetaRO. flags RO_META=0x11, 40/40.
	put32(fxMetaRO, 0x11)
	put32(fxMetaRO+4, 40)
	put32(fxMetaRO+8, 40)
	put64(fxMetaRO+0x18, fxClassNameTab) // name
	put64(fxMetaRO+0x20, fxMetaMeth)     // class methods

	// Category at fxCategory: name, cls -> local class, methods, protocols,
	// instance properties. Class and method pointers use direct values and one
	// rebase relocation below.
	put64(fxCategory, fxClassName) // "DemoCategory"
	put64(fxCategory+0x08, fxClass)
	put64(fxCategory+0x10, fxCatMeth)
	put64(fxCategory+0x18, 0)
	put64(fxCategory+0x20, 0)
	put64(fxCategory+0x28, fxPropList)
	put64(fxCategory+0x30, 0)

	// Protocol at fxProtocol: name, inherited list nil, instance/optional
	// methods, properties, size 96.
	put64(fxProtocol, 0)
	put64(fxProtocol+0x08, fxClassNameTab+0x10) // DemoProtocol
	put64(fxProtocol+0x10, 0)
	put64(fxProtocol+0x18, fxProtoMeth)
	put64(fxProtocol+0x20, 0)
	put64(fxProtocol+0x28, fxProtoOptMeth)
	put64(fxProtocol+0x30, 0)
	put64(fxProtocol+0x38, fxProtoProps)
	put32(fxProtocol+0x40, 96)
	put32(fxProtocol+0x44, 0)

	put64(fxProtoListIn, 1)
	put64(fxProtoListIn+8, fxProtocol)

	// ivar_list_t at fxIvarList: entsize 32, count 1; entry's offset is a
	// pointer to a uint32 cell at fxIvarCells.
	put32(fxIvarList, 32)
	put32(fxIvarList+4, 1)
	entry := uint32(fxIvarList + 8)
	put64(entry, fxIvarCells)
	put64(entry+8, fxMethodName+0x50)  // ivarName
	put64(entry+16, fxMethodName+0x60) // @"NSString"
	put32(entry+24, 3)
	put32(entry+28, 8)
	put32(fxIvarCells, 16)

	// property_list_t at fxPropList and fxProtoProps.
	put32(fxPropList, 16)
	put32(fxPropList+4, 1)
	put64(fxPropList+8, fxMethodName+0x70) // propName
	put64(fxPropList+16, fxMethodName+0x80)
	put32(fxProtoProps, 16)
	put32(fxProtoProps+4, 1)
	put64(fxProtoProps+8, fxMethodName+0x70)
	put64(fxProtoProps+16, fxMethodName+0x80)

	// Relative method list at fxClassMeth: entsize 12 | relative flag, count 1.
	// name offset -> selref slot fxSelRefs; types offset -> fxMethodType;
	// imp offset -> fxText.
	put32(fxClassMeth, 0x8000000c)
	put32(fxClassMeth+4, 1)
	nameField := uint32(fxClassMeth + 8)
	put32(nameField, uint32(int32(fxSelRefs-nameField)))
	typeField := uint32(fxClassMeth + 12)
	put32(typeField, uint32(int32(fxMethodType-typeField)))
	impField := uint32(fxClassMeth + 16)
	put32(impField, uint32(int32(fxText-impField)))

	// Pointer method list at fxMetaMeth (entsize 24, count 1).
	put32(fxMetaMeth, 24)
	put32(fxMetaMeth+4, 1)
	put64(fxMetaMeth+8, fxMethodName+0x10)  // classThing
	put64(fxMetaMeth+16, fxMethodType+0x10) // @16@0:8
	put64(fxMetaMeth+24, fxText+0x10)

	// Category pointer method list at fxCatMeth.
	put32(fxCatMeth, 24)
	put32(fxCatMeth+4, 1)
	put64(fxCatMeth+8, fxMethodName+0x20)  // catThing
	put64(fxCatMeth+16, fxMethodType+0x20) // v16@0:8
	put64(fxCatMeth+24, fxText+0x20)

	// Protocol relative method list at fxProtoMeth (imp 0).
	put32(fxProtoMeth, 0x8000000c)
	put32(fxProtoMeth+4, 1)
	pNameField := uint32(fxProtoMeth + 8)
	put32(pNameField, uint32(int32(fxSelRefs+8-pNameField)))
	pTypeField := uint32(fxProtoMeth + 12)
	put32(pTypeField, uint32(int32(fxMethodType+0x30-pTypeField)))
	put32(fxProtoMeth+16, 0)

	// Protocol optional relative method list at fxProtoOptMeth.
	put32(fxProtoOptMeth, 0x8000000c)
	put32(fxProtoOptMeth+4, 1)
	oNameField := uint32(fxProtoOptMeth + 8)
	put32(oNameField, uint32(int32(fxSelRefs+0x10-oNameField)))
	oTypeField := uint32(fxProtoOptMeth + 12)
	put32(oTypeField, uint32(int32(fxMethodType+0x40-oTypeField)))
	put32(fxProtoOptMeth+16, 0)

	putString(fxMethodName, "doThing:")
	putString(fxMethodName+0x10, "classThing")
	putString(fxMethodName+0x20, "catThing")
	putString(fxMethodName+0x30, "protoThing")
	putString(fxMethodName+0x40, "optThing")
	putString(fxMethodName+0x50, "ivarName")
	putString(fxMethodName+0x60, `@"NSString"`)
	putString(fxMethodName+0x70, "propName")
	putString(fxMethodName+0x80, `T@"NSString",R,C`)
	putString(fxClassName, "DemoCategory")
	putString(fxMethodType, "v16@0:8")
	putString(fxMethodType+0x10, "@16@0:8")
	putString(fxMethodType+0x20, "v16@0:8")
	putString(fxMethodType+0x30, "v16@0:8")
	putString(fxMethodType+0x40, "v16@0:8")
	putString(fxClassNameTab, "Demo")
	putString(fxClassNameTab+0x10, "DemoProtocol")

	// selrefs: slot 0 resolves through a pointer fixup; others are direct.
	put64(fxSelRefs, 0)
	put64(fxSelRefs+8, fxMethodName+0x30)
	put64(fxSelRefs+0x10, fxMethodName+0x40)

	// One ARM64 __objc_stubs entry: adrp x1, page; ldr x1, [x1, #0x800].
	binary.LittleEndian.PutUint32(buf[fxStubs:], 0x90000001)
	binary.LittleEndian.PutUint32(buf[fxStubs+4:], 0xf9440021)

	sections := []core.Section{
		fixtureSection("__DATA_CONST,__objc_classlist", fxClassList, 8),
		fixtureSection("__DATA_CONST,__objc_catlist", fxCatList, 8),
		fixtureSection("__DATA_CONST,__objc_protolist", fxProtoList, 8),
		fixtureSection("__DATA_CONST,__objc_classrefs", fxClassRefs, 8),
		fixtureSection("__DATA_CONST,__objc_superrefs", fxSuperRefs, 8),
		fixtureSection("__DATA_CONST,__objc_imageinfo", fxImageInfo, 8),
		fixtureSection("__DATA,__objc_data", fxClass, 0xc0),
		fixtureSection("__DATA,__objc_const", fxClassRO, 0x1b0),
		fixtureSection("__TEXT,__objc_methlist", fxClassMeth, 0x180),
		fixtureSection("__TEXT,__objc_methname", fxMethodName, 0x100),
		fixtureSection("__TEXT,__objc_methtype", fxMethodType, 0x80),
		fixtureSection("__TEXT,__objc_classname", fxClassNameTab, 0x80),
		fixtureSection("__DATA,__objc_selrefs", fxSelRefs, 0x20),
		fixtureSection("__DATA,__objc_ivar", fxIvarCells, 0x20),
		fixtureSection("__TEXT,__text", fxText, 0x40),
		fixtureSection("__TEXT,__objc_stubs", fxStubs, 0x40),
	}

	relocations := []core.Relocation{
		// classlist entry resolves through a chained rebase relocation.
		{Address: fxClassList, Value: fxClass, HasValue: true, State: core.RelocStateResolved},
		// category and protocol lists resolve through relocations too.
		{Address: fxCatList, Value: fxCategory, HasValue: true, State: core.RelocStateResolved},
		{Address: fxProtoList, Value: fxProtocol, HasValue: true, State: core.RelocStateResolved},
		// External class references carry a bind symbol.
		{Address: fxClassRefs, Symbol: "OBJC_CLASS_$_NSObject"},
		{Address: fxSuperRefs, Value: fxClass, HasValue: true, State: core.RelocStateResolved},
		{Address: fxClass + 8, Symbol: "OBJC_CLASS_$_NSObject"},
		{Address: fxMetaClass + 8, Symbol: "OBJC_METACLASS_$_NSObject"},
	}
	pointerFixups := map[uint64]uint64{
		fxClass + 0x20:     fxClassRO,
		fxMetaClass + 0x20: fxMetaRO,
		fxSelRefs:          fxMethodName, // "doThing:"
	}

	reader, err := core.NewByteReader("objc-fixture", bytes.NewReader(buf), int64(len(buf)))
	if err != nil {
		t.Fatal(err)
	}
	artifact := &core.Artifact{
		Kind:   core.KindNative,
		Format: core.FormatMachO,
		Target: core.Target{
			OS:           core.OSDarwin,
			Architecture: core.ArchARM64,
			Bits:         64,
			ByteOrder:    core.LittleEndian,
			ABI:          "macho",
		},
		Image: &core.Image{
			Base:          0x10000,
			Sections:      sections,
			Relocations:   relocations,
			PointerFixups: pointerFixups,
		},
		Reader: reader,
	}
	return artifact, buf
}

func TestRecoverObjectiveCMetadata(t *testing.T) {
	artifact, _ := buildFixture(t)
	layer := ObjectiveC{}
	symbols, report, err := layer.RecoverWithReport(artifact)
	if err != nil {
		t.Fatal(err)
	}
	if report == nil || report.ImageInfo == nil || report.ImageInfo.Flags != 0x50 {
		t.Fatalf("image info = %+v", report)
	}
	if len(report.Classes) != 1 {
		t.Fatalf("classes = %+v", report.Classes)
	}
	class := report.Classes[0]
	if class.Name != "Demo" || class.Superclass != "NSObject" || class.Flags != 0x10 ||
		class.InstanceStart != 8 || class.InstanceSize != 16 || class.Address != fxClass {
		t.Fatalf("class = %+v", class)
	}
	if class.Metaclass == nil || class.Metaclass.Name != "Demo" || class.Metaclass.Address != fxMetaClass ||
		class.Metaclass.Superclass != "NSObject" || class.Metaclass.Flags != 0x11 {
		t.Fatalf("metaclass = %+v", class.Metaclass)
	}
	if len(class.Methods) != 1 || class.Methods[0].Name != "doThing:" ||
		class.Methods[0].Types != "v16@0:8" || class.Methods[0].Address != fxText {
		t.Fatalf("methods = %+v", class.Methods)
	}
	if len(class.ClassMethods) != 1 || class.ClassMethods[0].Name != "classThing" ||
		class.ClassMethods[0].Address != fxText+0x10 {
		t.Fatalf("class methods = %+v", class.ClassMethods)
	}
	if len(class.Ivars) != 1 || class.Ivars[0].Name != "ivarName" || class.Ivars[0].Offset != 16 ||
		class.Ivars[0].Size != 8 || class.Ivars[0].Alignment != 3 || class.Ivars[0].Type != `@"NSString"` {
		t.Fatalf("ivars = %+v", class.Ivars)
	}
	if len(class.Properties) != 1 || class.Properties[0].Name != "propName" ||
		class.Properties[0].Attributes != `T@"NSString",R,C` {
		t.Fatalf("properties = %+v", class.Properties)
	}
	if len(class.Protocols) != 1 || class.Protocols[0] != "DemoProtocol" {
		t.Fatalf("protocols = %+v", class.Protocols)
	}
	if len(report.Categories) != 1 {
		t.Fatalf("categories = %+v", report.Categories)
	}
	category := report.Categories[0]
	if category.Name != "DemoCategory" || category.Class != "Demo" ||
		len(category.Methods) != 1 || category.Methods[0].Name != "catThing" ||
		len(category.Properties) != 1 || category.Properties[0].Name != "propName" {
		t.Fatalf("category = %+v", category)
	}
	if len(report.Protocols) != 1 {
		t.Fatalf("protocols = %+v", report.Protocols)
	}
	protocol := report.Protocols[0]
	if protocol.Name != "DemoProtocol" || len(protocol.InstanceMethods) != 1 ||
		protocol.InstanceMethods[0].Name != "protoThing" || protocol.InstanceMethods[0].Address != 0 ||
		len(protocol.OptionalInstanceMethods) != 1 || protocol.OptionalInstanceMethods[0].Name != "optThing" ||
		len(protocol.Properties) != 1 || protocol.Properties[0].Name != "propName" {
		t.Fatalf("protocol = %+v", protocol)
	}
	if len(report.MsgSendStubs) != 1 || report.MsgSendStubs[0].Address != fxStubs ||
		report.MsgSendStubs[0].Selector != "doThing:" {
		t.Fatalf("stubs = %+v", report.MsgSendStubs)
	}
	selectorNames := make(map[string]Selector)
	for _, selector := range report.Selectors {
		selectorNames[selector.Name] = selector
	}
	for _, name := range []string{"doThing:", "classThing", "catThing", "protoThing", "optThing"} {
		if _, ok := selectorNames[name]; !ok {
			t.Fatalf("selector %q missing from %+v", name, report.Selectors)
		}
	}
	if got := selectorNames["doThing:"]; got.Address != fxMethodName || got.RefAddress != fxSelRefs {
		t.Fatalf("doThing selector = %+v", got)
	}
	if len(report.ClassRefs) != 2 || report.ClassRefs[0] != "Demo" || report.ClassRefs[1] != "NSObject" {
		t.Fatalf("class refs = %+v", report.ClassRefs)
	}
	if len(report.Warnings) != 0 {
		t.Fatalf("warnings = %+v", report.Warnings)
	}

	wantSymbols := map[string]uint64{
		"-[Demo doThing:]":               fxText,
		"+[Demo classThing]":             fxText + 0x10,
		"-[Demo(DemoCategory) catThing]": fxText + 0x20,
		"objc_msgSend$doThing:":          fxStubs,
	}
	if len(symbols) != len(wantSymbols) {
		t.Fatalf("symbols = %+v", symbols)
	}
	for _, item := range symbols {
		if item.Kind != symbol.SymbolFunction || item.Source != symbol.SourceObjCMetadata {
			t.Fatalf("symbol metadata = %+v", item)
		}
		if address, ok := wantSymbols[item.Name]; !ok || address != item.Address {
			t.Fatalf("unexpected symbol %+v", item)
		}
	}
}

func TestDetectObjectiveC(t *testing.T) {
	artifact, _ := buildFixture(t)
	report := (ObjectiveC{}).Detect(artifact)
	if report == nil || report.Language != core.LanguageObjectiveC || report.Confidence != core.ConfidenceCertain {
		t.Fatalf("detect = %+v", report)
	}
	if len(report.EvidenceOf("section")) == 0 {
		t.Fatalf("missing section evidence: %+v", report.Evidence)
	}

	importsOnly := &core.Artifact{Kind: core.KindNative, Image: &core.Image{
		Sections: []core.Section{{Name: "__TEXT,__text", FileSize: 4}},
		Symbols:  []symbol.Symbol{{Name: "objc_msgSend", Imported: true}},
	}}
	report = (ObjectiveC{}).Detect(importsOnly)
	if report == nil || report.Language != core.LanguageObjectiveC || report.Confidence != core.ConfidenceLikely {
		t.Fatalf("import-only detect = %+v", report)
	}
	imageInfoOnly := &core.Artifact{Kind: core.KindNative, Image: &core.Image{
		Sections: []core.Section{{Name: "__DATA_CONST,__objc_imageinfo", FileSize: 8}},
	}}
	report = (ObjectiveC{}).Detect(imageInfoOnly)
	if report == nil || report.Language != core.LanguageObjectiveC || report.Confidence != core.ConfidenceLikely {
		t.Fatalf("imageinfo-only detect = %+v, want likely", report)
	}
	imageInfoWithMsgSend := &core.Artifact{Kind: core.KindNative, Image: &core.Image{
		Sections: []core.Section{{Name: "__DATA_CONST,__objc_imageinfo", FileSize: 8}},
		Symbols:  []symbol.Symbol{{Name: "_objc_msgSend", Imported: true}},
	}}
	report = (ObjectiveC{}).Detect(imageInfoWithMsgSend)
	if report == nil || report.Language != core.LanguageObjectiveC || report.Confidence != core.ConfidenceCertain {
		t.Fatalf("imageinfo+msgSend detect = %+v, want certain", report)
	}
	plain := &core.Artifact{Kind: core.KindNative, Image: &core.Image{Sections: []core.Section{{Name: ".text"}}}}
	if got := (ObjectiveC{}).Detect(plain); got != nil {
		t.Fatalf("plain C detected as Objective-C: %+v", got)
	}
}

func TestObjectiveCParserSurvivesMalformedMetadata(t *testing.T) {
	artifact, buf := buildFixture(t)
	// Point the classlist entry at an unmapped address and corrupt the first
	// method list's entsize. The parser must return a partial report and record
	// a warning instead of panicking or following the bad count.
	artifact.Image.Relocations[0] = core.Relocation{
		Address: fxClassList, Value: 0xfffffff0, HasValue: true, State: core.RelocStateResolved,
	}
	binary.LittleEndian.PutUint32(buf[fxProtoOptMeth:], 0) // invalid relative method-list entsize
	artifact.Reader = mustReader(t, buf)
	_, report, err := (ObjectiveC{}).RecoverWithReport(artifact)
	if err != nil {
		t.Fatal(err)
	}
	if report == nil {
		t.Fatal("nil report")
	}
	// The category still resolves, the malformed classlist entry was skipped,
	// and the invalid method list produced a warning rather than a panic.
	if len(report.Categories) != 1 || report.Categories[0].Name != "DemoCategory" {
		t.Fatalf("category metadata = %+v", report.Categories)
	}
	for _, class := range report.Classes {
		if class.Name == "Demo" {
			t.Fatal("unmapped classlist entry was decoded")
		}
	}
	if len(report.Warnings) == 0 {
		t.Fatal("malformed method list produced no warning")
	}
}

func mustReader(t *testing.T, data []byte) *core.ByteReader {
	t.Helper()
	reader, err := core.NewByteReader("objc-fixture-mutated", bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	return reader
}

func TestRecoverObjectiveCMetadata32Bit(t *testing.T) {
	buf := make([]byte, 0x1800)
	put32 := func(address uint32, value uint32) {
		binary.LittleEndian.PutUint32(buf[address:address+4], value)
	}
	putString := func(address uint32, value string) {
		copy(buf[address:], value)
		buf[address+uint32(len(value))] = 0
	}
	// 32-bit layout: class_t and class_ro_t use 4-byte words.
	const (
		classList     = 0x1000
		imageInfo     = 0x1004
		class         = 0x1100
		meta          = 0x1120
		classRO       = 0x1200
		metaRO        = 0x1230
		classListAddr = 0x1300
		metaListAddr  = 0x1320
		methodNames   = 0x1400
		methodTypes   = 0x1500
		text          = 0x1600
	)
	put32(imageInfo, 0)
	put32(imageInfo+4, 0x50)
	put32(classList, class)
	put32(class, meta)
	put32(class+16, classRO) // data offset 4 words
	put32(meta+16, metaRO)
	// class_ro_t: flags/start/size, ivarLayout, name, baseMethods, ...
	put32(classRO, 0x10)
	put32(classRO+4, 8)
	put32(classRO+8, 16)
	put32(classRO+16, methodNames) // name at 4*word
	put32(classRO+20, classListAddr)
	// meta_ro_t
	put32(metaRO, 0x11)
	put32(metaRO+4, 40)
	put32(metaRO+8, 40)
	put32(metaRO+16, methodNames)
	put32(metaRO+20, metaListAddr)
	// 32-bit pointer method lists: entsize 12 (3 words), count 1.
	put32(classListAddr, 12)
	put32(classListAddr+4, 1)
	put32(classListAddr+8, methodNames+0x10) // greet32:
	put32(classListAddr+12, methodTypes)     // v16@0:8
	put32(classListAddr+16, text)
	put32(metaListAddr, 12)
	put32(metaListAddr+4, 1)
	put32(metaListAddr+8, methodNames+0x20) // class32
	put32(metaListAddr+12, methodTypes+8)   // @16@0:8
	put32(metaListAddr+16, text+16)
	putString(methodNames, "Demo32")
	putString(methodNames+0x10, "greet32:")
	putString(methodNames+0x20, "class32")
	putString(methodTypes, "v16@0:8")
	putString(methodTypes+8, "@16@0:8")

	artifact := &core.Artifact{
		Kind: core.KindNative, Format: core.FormatMachO,
		Target: core.Target{OS: core.OSDarwin, Architecture: core.Arch386, Bits: 32, ByteOrder: core.LittleEndian},
		Image: &core.Image{
			Base: 0x1000,
			Sections: []core.Section{
				fixtureSection("__DATA_CONST,__objc_classlist", classList, 4),
				fixtureSection("__DATA_CONST,__objc_imageinfo", imageInfo, 8),
				fixtureSection("__DATA,__objc_data", class, 0x60),
				fixtureSection("__DATA,__objc_const", classRO, 0x140),
				fixtureSection("__TEXT,__objc_methname", methodNames, 0x100),
				fixtureSection("__TEXT,__objc_methtype", methodTypes, 0x40),
				fixtureSection("__TEXT,__text", text, 0x20),
			},
		},
	}
	artifact.Reader = mustReader(t, buf)
	symbols, report, err := (ObjectiveC{}).RecoverWithReport(artifact)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Classes) != 1 {
		t.Fatalf("classes = %+v", report.Classes)
	}
	classInfo := report.Classes[0]
	if classInfo.Name != "Demo32" || classInfo.Metaclass == nil || classInfo.Metaclass.Address != meta ||
		len(classInfo.Methods) != 1 || classInfo.Methods[0].Name != "greet32:" ||
		classInfo.Methods[0].Address != text ||
		len(classInfo.ClassMethods) != 1 || classInfo.ClassMethods[0].Name != "class32" ||
		classInfo.ClassMethods[0].Address != text+16 {
		t.Fatalf("32-bit class = %+v", classInfo)
	}
	if len(symbols) != 2 {
		t.Fatalf("32-bit symbols = %+v", symbols)
	}
}

func TestParseAMD64MsgSendStubs(t *testing.T) {
	artifact, buf := buildFixture(t)
	artifact.Target.Architecture = core.ArchAMD64
	for index := 0; index < 0x40; index++ {
		buf[fxStubs+index] = 0
	}
	// mov rsi, [rip+disp32]: load selector pointer from __objc_selrefs slot.
	disp := int32(fxSelRefs - (fxStubs + 7))
	buf[fxStubs], buf[fxStubs+1], buf[fxStubs+2] = 0x48, 0x8b, 0x35
	binary.LittleEndian.PutUint32(buf[fxStubs+3:], uint32(disp))
	// lea rsi, [rip+disp32]: point directly at a selector string.
	leaAddr := uint32(fxStubs + 16)
	disp2 := int32((fxMethodName + 0x10) - (leaAddr + 7))
	buf[leaAddr], buf[leaAddr+1], buf[leaAddr+2] = 0x48, 0x8d, 0x35
	binary.LittleEndian.PutUint32(buf[leaAddr+3:], uint32(disp2))
	artifact.Reader = mustReader(t, buf)
	_, report, err := (ObjectiveC{}).RecoverWithReport(artifact)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.MsgSendStubs) != 2 {
		t.Fatalf("stubs = %+v", report.MsgSendStubs)
	}
	if report.MsgSendStubs[0].Address != fxStubs || report.MsgSendStubs[0].Selector != "doThing:" ||
		report.MsgSendStubs[1].Address != uint64(leaAddr) || report.MsgSendStubs[1].Selector != "classThing" {
		t.Fatalf("stubs = %+v", report.MsgSendStubs)
	}
}
