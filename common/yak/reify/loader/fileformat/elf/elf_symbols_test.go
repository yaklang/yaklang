package elf

import (
	"debug/elf"
	"encoding/binary"
	"os"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	sym "github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

// TestARMPltStubOffsets checks the ARM PLT reader. The linker does not space the
// stubs evenly: a four-byte Thumb trampoline is inserted where an import needs a
// shorter reach, so a fixed stride misses entries or lands inside one.
func TestARMPltStubOffsets(t *testing.T) {
	add := func(immediate uint32) uint32 { return 0xe28cc000 | immediate }
	payload := make([]byte, 0, 4*14)
	appendWord := func(word uint32) {
		payload = binary.LittleEndian.AppendUint32(payload, word)
	}
	// Header: the resolver stub, which must not be taken for an entry.
	appendWord(0xe52de004)
	appendWord(0xe59fe004)
	appendWord(0xe08fe00e)
	appendWord(0xe5bef008)
	// Two evenly spaced stubs, then one with a Thumb trampoline between.
	appendWord(0xe28fc600)
	appendWord(add(0x1e))
	appendWord(0xe5bcfcd0)
	appendWord(0xe28fc600)
	appendWord(add(0x1e))
	appendWord(0xe5bcfcc8)
	appendWord(0xe28fc600)
	appendWord(add(0x1e))
	appendWord(0xe5bcfcc0)

	offsets := armPLTStubOffsets(payload)
	want := []uint64{16, 28, 40}
	if len(offsets) != len(want) {
		t.Fatalf("offsets = %v, want %v", offsets, want)
	}
	for index := range want {
		if offsets[index] != want[index] {
			t.Fatalf("offsets = %v, want %v", offsets, want)
		}
	}
}

func TestELFSymbolsFromSystemBinary(t *testing.T) {
	path := "/bin/true"
	file, err := os.Open(path)
	if err != nil {
		t.Skipf("%s unavailable: %v", path, err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		t.Fatal(err)
	}
	reader, err := core.NewByteReader(path, file, info.Size())
	if err != nil {
		t.Fatal(err)
	}
	image, _, _, _, _, err := inspectELF(reader, core.LoadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(image.Symbols) == 0 {
		t.Skipf("%s has no symbols", path)
	}
	found := false
	for _, symbol := range image.Symbols {
		if symbol.Imported && symbol.Address != 0 && symbol.Kind == sym.SymbolFunction {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("no imported function symbol with an address in %s", path)
	}
}

// TestPLTStubOffsets checks where the first import stub starts on each
// architecture. A wrong header size names a resolver stub after an import, and
// every call to that import then reports a function that is not the one called.
func TestPLTStubOffsets(t *testing.T) {
	cases := []struct {
		machine elf.Machine
		want    []uint64
	}{
		{elf.EM_X86_64, []uint64{16, 32, 48}},
		{elf.EM_386, []uint64{16, 32, 48}},
		{elf.EM_ARM, []uint64{32, 48, 64}},
		{elf.EM_AARCH64, []uint64{32, 48, 64}},
		{elf.EM_RISCV, []uint64{32, 48, 64}},
		{elf.EM_LOONGARCH, []uint64{32, 48, 64}},
		{elf.EM_PPC64, []uint64{24, 48, 72}},
		{elf.EM_S390, []uint64{32, 64, 96}},
		{elf.EM_MIPS, nil},
	}
	for _, testCase := range cases {
		if testCase.want == nil {
			if _, ok := pltStubOffset(testCase.machine, 0); ok {
				t.Errorf("%v should not report a stub offset", testCase.machine)
			}
			continue
		}
		for index, want := range testCase.want {
			got, ok := pltStubOffset(testCase.machine, index)
			if !ok || got != want {
				t.Errorf("%v index %d = %#x (ok=%v), want %#x", testCase.machine, index, got, ok, want)
			}
		}
	}
}

// TestSystemELFWithoutOSABIReportsLinux guards the common Linux layout: OSABI
// is ELFOSABI_NONE and only the GNU ABI-tag note names the target OS.
func TestSystemELFWithoutOSABIReportsLinux(t *testing.T) {
	for _, path := range []string{"/bin/true", "/bin/ls"} {
		file, err := os.Open(path)
		if err != nil {
			t.Skipf("%s unavailable: %v", path, err)
		}
		info, err := file.Stat()
		if err != nil {
			file.Close()
			t.Fatal(err)
		}
		reader, err := core.NewByteReader(path, file, info.Size())
		if err != nil {
			file.Close()
			t.Fatal(err)
		}
		_, target, _, _, _, err := inspectELF(reader, core.LoadOptions{})
		file.Close()
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if target.ABI != "ELFOSABI_NONE" {
			continue
		}
		if target.OS != core.OSLinux {
			t.Fatalf("%s: OS = %q, want %q", path, target.OS, core.OSLinux)
		}
	}
}

// TestARM64PLTStride covers BTI-padded AArch64 PLT entries. A fixed 16-byte
// stride names the wrong stub for every import after the first, which turns a
// real call target into a fabricated sub_ boundary.
func TestARM64PLTStride(t *testing.T) {
	cases := []struct {
		pltSize uint64
		relocs  uint64
		want    uint64
		ok      bool
	}{
		{0x650, 66, 24, true},
		{0x17d0, 379, 16, true},
		{0x0, 10, 0, false},
		{0x651, 66, 0, false},
	}
	for _, testCase := range cases {
		got, ok := arm64PLTStrideFromSizes(testCase.pltSize, testCase.relocs)
		if got != testCase.want || ok != testCase.ok {
			t.Errorf("stride(%#x, %d) = %d (%v), want %d (%v)", testCase.pltSize, testCase.relocs, got, ok, testCase.want, testCase.ok)
		}
	}
	if got, ok := pltStubOffsetWithStride(elf.EM_AARCH64, 27, 24); !ok || got != 32+27*24 {
		t.Errorf("aarch64 padded stub offset = %#x (%v), want %#x", got, ok, 32+27*24)
	}
}

func TestELFPLTHintNameKeepsKnownAndSanitizesUnknown(t *testing.T) {
	if got := elfPLTHintName("malloc"); got != "malloc" {
		t.Fatalf("known import hint = %q, want malloc", got)
	}
	if got := elfPLTHintName("renameat"); got == "renameat" || got != "__reify_import_renameat" {
		t.Fatalf("unknown import hint = %q, want C-safe internal name", got)
	}
	if got := elfPLTHintName("foo@GLIBC_2.2.5"); got != "__reify_import_foo_GLIBC_2_2_5" {
		t.Fatalf("versioned hint = %q", got)
	}
}
