package main

import (
	"bytes"
	"debug/macho"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/loader"
)

func buildObjCFixture(t *testing.T) []byte {
	t.Helper()
	const (
		base      = uint64(0x100000000)
		magicMain = uint32(0x80000028)
		cmdFunc   = macho.LoadCmd(0x26)
	)
	type sectionSpec struct {
		name  string
		off   uint64
		size  uint64
		flags uint32
	}
	sections := []sectionSpec{
		{"__text", 0x800, 0x40, 0x80000400},
		{"__objc_methlist", 0x840, 0x20, 0},
		{"__objc_methname", 0x860, 0x20, 0x2},
		{"__objc_methtype", 0x880, 0x20, 0x2},
		{"__objc_classname", 0x8a0, 0x20, 0x2},
		{"__objc_classlist", 0x8c0, 8, 0},
		{"__objc_selrefs", 0x8c8, 8, 0},
		{"__objc_imageinfo", 0x8d0, 8, 0},
		{"__objc_data", 0x900, 0x80, 0},
		{"__objc_const", 0x980, 0xa0, 0},
		{"__cfstring", 0xa40, 0x20, 0},
		{"__cstring", 0xa60, 0x20, 0x2},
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
	write(struct {
		Cmd     macho.LoadCmd
		Len     uint32
		DataOff uint32
		DataLen uint32
	}{Cmd: cmdFunc, Len: 16, DataOff: 0x1200, DataLen: 4})

	raw := make([]byte, 0x1400)
	header := macho.FileHeader{
		Magic: macho.Magic64, Cpu: macho.CpuArm64, SubCpu: 0, Type: macho.TypeExec,
		Ncmd: 3, Cmdsz: uint32(commands.Len()),
	}
	// Write the header and load commands with explicit offsets.
	var headerBuf bytes.Buffer
	if err := binary.Write(&headerBuf, binary.LittleEndian, header); err != nil {
		t.Fatal(err)
	}
	if err := binary.Write(&headerBuf, binary.LittleEndian, uint32(0)); err != nil {
		t.Fatal(err)
	}
	copy(raw, headerBuf.Bytes())
	copy(raw[headerBuf.Len():], commands.Bytes())

	put64 := func(off uint64, value uint64) {
		binary.LittleEndian.PutUint64(raw[off:], value)
	}
	put32 := func(off uint64, value uint32) {
		binary.LittleEndian.PutUint32(raw[off:], value)
	}
	// Two tiny ARM64 functions: mov w0, #1; ret and mov w0, #2; ret.
	put32(0x800, 0x52800020)
	put32(0x804, 0xd65f03c0)
	put32(0x810, 0x52800040)
	put32(0x814, 0xd65f03c0)
	// Real Objective-C metadata with direct pointers.
	put32(0x8d0, 0)    // imageinfo version
	put32(0x8d4, 0x50) // imageinfo flags
	put64(0x8c0, base+0x900)
	put64(0x8c8, base+0x860)
	put32(0x840, 24) // pointer method list entry size
	put32(0x844, 1)
	put64(0x848, base+0x860) // selector "greet:"
	put64(0x850, base+0x880) // types "v16@0:8"
	put64(0x858, base+0x800) // IMP first function
	copy(raw[0x860:], "greet:\x00")
	copy(raw[0x880:], "v16@0:8\x00")
	copy(raw[0x8a0:], "Demo\x00")
	put64(0x900, base+0x940) // class isa -> metaclass
	put64(0x920, base+0x980) // class data -> class_ro_t
	put64(0x940, 0)          // metaclass isa
	put64(0x960, base+0x9c8) // metaclass data -> meta ro
	// class_ro_t at 0x980
	put32(0x980, 0x10)
	put32(0x984, 8)
	put32(0x988, 16)
	put64(0x998, base+0x8a0) // name "Demo"
	put64(0x9a0, base+0x840) // baseMethods
	// meta ro at 0x9c8
	put32(0x9c8, 0x11)
	put32(0x9cc, 40)
	put32(0x9d0, 40)
	put64(0x9e0, base+0x8a0) // name
	// __cfstring at 0xa40: isa, flags, char*, length.
	put64(0xa48, 0x7c8)
	put64(0xa50, base+0xa60)
	put64(0xa58, 5)
	copy(raw[0xa60:], "hello\x00")
	// LC_FUNCTION_STARTS: offsets from __TEXT base 0x800 and 0x810, then NUL.
	copy(raw[0x1200:], []byte{0x80, 0x10, 0x10, 0x00})
	return raw
}

func TestCLIObjectiveCInspectStringsAndLift(t *testing.T) {
	path := filepath.Join(t.TempDir(), "objc_fixture")
	if err := os.WriteFile(path, buildObjCFixture(t), 0o600); err != nil {
		t.Fatal(err)
	}

	code, out, errOut := runCLI("check", path)
	if code != 0 || errOut != "" {
		t.Fatalf("check: %d %q", code, errOut)
	}
	code, out, errOut = runCLI("check", "--json", path)
	if code != 0 || errOut != "" {
		t.Fatalf("check json: %d %q", code, errOut)
	}
	var checked struct {
		Check *loader.CheckResult `json:"check"`
	}
	if err := json.Unmarshal([]byte(out), &checked); err != nil {
		t.Fatal(err)
	}
	if checked.Check == nil || checked.Check.Language == nil ||
		checked.Check.Language.Language != core.LanguageObjectiveC ||
		checked.Check.Language.ObjectiveC == nil ||
		len(checked.Check.Language.ObjectiveC.Classes) != 1 {
		t.Fatalf("check json language = %+v", checked.Check)
	}
	code, out, errOut = runCLI("check", path)
	if code != 0 || errOut != "" || !strings.Contains(out, "Language: objective-c (certain)") ||
		!strings.Contains(out, "Objective-C: 1 classes") {
		t.Fatalf("check text: %d %q\n%s", code, errOut, out)
	}

	code, out, errOut = runCLI("inspect", path)
	if code != 0 || errOut != "" {
		t.Fatalf("inspect text: %d %q", code, errOut)
	}
	for _, want := range []string{
		"Language: objective-c (certain)",
		"Objective-C: 1 classes",
		"Class Demo",
		"-[Demo greet:]",
		"Selectors (1): greet:",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("inspect text missing %q:\n%s", want, out)
		}
	}

	code, out, errOut = runCLI("inspect", "--json", path)
	if code != 0 || errOut != "" {
		t.Fatalf("inspect json: %d %q", code, errOut)
	}
	var report struct {
		Artifact *core.Artifact `json:"artifact"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err)
	}
	if report.Artifact == nil || report.Artifact.Language == nil ||
		report.Artifact.Language.Language != core.LanguageObjectiveC ||
		report.Artifact.Language.ObjectiveC == nil {
		t.Fatalf("inspect json language = %+v", report.Artifact.Language)
	}
	metadata := report.Artifact.Language.ObjectiveC
	if len(metadata.Classes) != 1 || metadata.Classes[0].Name != "Demo" ||
		len(metadata.Classes[0].Methods) != 1 || metadata.Classes[0].Methods[0].Name != "greet:" {
		t.Fatalf("inspect json metadata = %+v", metadata)
	}
	if _, ok := report.Artifact.Image.SymbolByName("-[Demo greet:]"); !ok {
		t.Fatalf("Objective-C method symbol missing: %+v", report.Artifact.Image.Symbols)
	}

	// NSConstantString and a selector both decode through the Objective-C model.
	if code, out, errOut = runCLI("strings", "--at", fmt.Sprintf("0x%x", uint64(0x100000a40)), path); code != 0 || errOut != "" || !strings.Contains(out, `Value: "hello"`) {
		t.Fatalf("strings CFString: %d %q\n%s", code, errOut, out)
	}
	if code, out, errOut = runCLI("strings", "--at", fmt.Sprintf("0x%x", uint64(0x100000860)), path); code != 0 || errOut != "" || !strings.Contains(out, `Value: "greet:"`) {
		t.Fatalf("strings selector: %d %q\n%s", code, errOut, out)
	}

	code, out, errOut = runCLI("lift", "--mode", "asm", "--func", "-[Demo greet:]", path)
	if code != 0 || errOut != "" {
		t.Fatalf("lift asm: %d %q", code, errOut)
	}
	if !strings.Contains(out, "mov w0, #0x1") || !strings.Contains(out, "0x100000800") {
		t.Fatalf("lift asm output = %q", out)
	}
}
