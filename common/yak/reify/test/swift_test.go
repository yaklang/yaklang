package test

import (
	"bytes"
	"context"
	"debug/macho"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/loader/language/swift"
)

func swiftRel32(field, target uint32) uint32 {
	return uint32(int32(target) - int32(field))
}

func buildSwiftFixture(t *testing.T) []byte {
	t.Helper()
	const (
		base      = uint64(0x100000000)
		magicMain = uint32(0x80000028)
	)
	type sectionSpec struct {
		name  string
		off   uint64
		size  uint64
		flags uint32
	}
	sections := []sectionSpec{
		{"__text", 0x800, 0x20, 0x80000400},
		{"__swift5_types", 0x820, 4, 0},
		{"__constg_swiftt", 0x900, 0x100, 0},
		{"__cstring", 0xa00, 0x20, 0x2},
	}
	var commands bytes.Buffer
	write := func(value any) {
		if err := binary.Write(&commands, binary.LittleEndian, value); err != nil {
			t.Fatal(err)
		}
	}
	segment := macho.Segment64{
		Cmd: macho.LoadCmdSegment64, Len: 72 + uint32(len(sections))*80,
		Addr: base, Memsz: 0x2000, Offset: 0, Filesz: 0x1000,
		Maxprot: 7, Prot: 5, Nsect: uint32(len(sections)),
	}
	copy(segment.Name[:], "__TEXT")
	write(segment)
	for _, spec := range sections {
		sec := macho.Section64{
			Addr: base + spec.off, Size: spec.size, Offset: uint32(spec.off),
			Align: 3, Flags: spec.flags,
		}
		copy(sec.Name[:], spec.name)
		copy(sec.Seg[:], "__TEXT")
		write(sec)
	}
	write(struct {
		Cmd      uint32
		Len      uint32
		EntryOff uint64
		Stack    uint64
	}{Cmd: magicMain, Len: 24, EntryOff: 0x800})
	write(macho.SymtabCmd{
		Cmd: macho.LoadCmdSymtab, Len: 24,
		Symoff: 0xb00, Nsyms: 1, Stroff: 0xc00, Strsize: 24,
	})

	raw := make([]byte, 0x1200)
	header := macho.FileHeader{
		Magic: macho.Magic64, Cpu: macho.CpuArm64, SubCpu: 0, Type: macho.TypeExec,
		Ncmd: 3, Cmdsz: uint32(commands.Len()),
	}
	var headerBuf bytes.Buffer
	if err := binary.Write(&headerBuf, binary.LittleEndian, header); err != nil {
		t.Fatal(err)
	}
	if err := binary.Write(&headerBuf, binary.LittleEndian, uint32(0)); err != nil {
		t.Fatal(err)
	}
	copy(raw, headerBuf.Bytes())
	copy(raw[headerBuf.Len():], commands.Bytes())

	put32 := func(off uint32, value uint32) {
		binary.LittleEndian.PutUint32(raw[off:], value)
	}
	put64 := func(off uint32, value uint64) {
		binary.LittleEndian.PutUint64(raw[off:], value)
	}
	put32(0x800, 0x52800020) // mov w0, #1
	put32(0x804, 0xd65f03c0) // ret
	// Swift type metadata: module main and class Foo under module main.
	put32(0x900, 0)    // module kind
	put32(0x904, 0)    // parent
	put32(0x908, 0x40) // name -> 0x948
	copy(raw[0x948:], "main\x00")
	put32(0x920, 16) // class kind
	put32(0x924, swiftRel32(0x924, 0x900))
	put32(0x928, swiftRel32(0x928, 0x950))
	put32(0x92c, 0)
	put32(0x930, 0)
	put32(0x934, 0)
	copy(raw[0x950:], "Foo\x00")
	put32(0x820, swiftRel32(0x820, 0x920))
	copy(raw[0xa00:], "swift-hello\x00")
	_ = put64
	// One Swift symbol at the fixture function so inspect and lift exercise
	// demangled symbol lookup end to end.
	copy(raw[0xc00:], "\x00_$s4main3FooC3baryyF\x00")
	symbol := macho.Nlist64{Name: 1, Type: 0x0f, Sect: 1, Value: base + 0x800}
	var symBuf bytes.Buffer
	if err := binary.Write(&symBuf, binary.LittleEndian, symbol); err != nil {
		t.Fatal(err)
	}
	copy(raw[0xb00:], symBuf.Bytes())
	return raw
}

func TestSwiftInspectCheckStringsAndLift(t *testing.T) {
	path := filepath.Join(t.TempDir(), "swift_fixture")
	if err := os.WriteFile(path, buildSwiftFixture(t), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	artifact, _, err := reify.Inspect(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer artifact.Close()
	if artifact.Language == nil || artifact.Language.Language != core.LanguageSwift {
		t.Fatalf("inspect language = %+v", artifact.Language)
	}
	metadata, ok := artifact.Language.Detail("swift").(*swift.Report)
	if !ok || len(metadata.Types) != 1 {
		t.Fatalf("inspect language detail = %+v", artifact.Language.Details)
	}
	if metadata.Types[0].QualifiedName != "main.Foo" {
		t.Fatalf("swift type = %+v", metadata.Types[0])
	}
	symbol, ok := artifact.Image.SymbolByName("main.Foo.bar()")
	if !ok || symbol.Source != "swift-demangle" || symbol.Address != 0x100000800 {
		t.Fatalf("demangled Swift symbol missing: %+v", artifact.Image.Symbols)
	}
	if artifact.Language.Strings == nil {
		t.Fatalf("missing string model: %+v", artifact.Language)
	}
	if value, err := artifact.Language.Strings.Decode(artifact, 0x100000a00); err != nil || value != "swift-hello" {
		t.Fatalf("Swift string decode = %q, %v", value, err)
	}
	var text bytes.Buffer
	reify.WriteLanguage(&text, artifact.Language)
	for _, want := range []string{
		"Language: swift (certain)",
		"Swift: 1 types, 0 protocols, 0 conformances",
		"Swift modules: main",
		"Class main.Foo",
	} {
		if !strings.Contains(text.String(), want) {
			t.Fatalf("inspect text missing %q:\n%s", want, text.String())
		}
	}
	encoded, err := json.Marshal(artifact.Language)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encoded), `"swift"`) || !strings.Contains(string(encoded), `"layout":"nul-terminated"`) {
		t.Fatalf("language JSON = %s", encoded)
	}

	check, err := reify.Check(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if check.Language == nil || check.Language.Language != core.LanguageSwift {
		t.Fatalf("check language = %+v", check.Language)
	}
	checked, ok := check.Language.Detail("swift").(*swift.Report)
	if !ok || len(checked.Types) != 1 {
		t.Fatalf("check language detail = %+v", check.Language.Details)
	}

	lifted, err := reify.Lift(ctx, path, reify.WithMode(reify.ModeASM), reify.WithFunction("main.Foo.bar()"))
	if err != nil {
		t.Fatal(err)
	}
	defer lifted.Close()
	if !strings.Contains(lifted.Assembly, "mov w0, #0x1") {
		t.Fatalf("lift asm by Swift symbol = %q", lifted.Assembly)
	}
}
