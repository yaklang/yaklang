package reify

import (
	"bytes"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// TestStringsFromArtifactKeepsAddressesOnlyForAllocatedSections covers the
// pseudo-address defect: every non-allocated section starts at virtual address
// zero, so using VirtualAddress+offset gives .comment the address 0, .shstrtab
// the address 1, and so on. Those runs have a file offset, not an address.
func TestStringsFromArtifactKeepsAddressesOnlyForAllocatedSections(t *testing.T) {
	data := []byte("hello\x00world\x00GCC: (GNU)\x00rustc 1.99\x00")
	reader, err := core.NewByteReader("strings.bin", bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	artifact := &core.Artifact{
		Kind: core.KindNative, Format: core.FormatELF, Reader: reader,
		Image: &core.Image{Sections: []core.Section{
			{Name: ".rodata", FileOffset: 0, FileSize: 12, VirtualAddress: 0x4000, MemorySize: 12, Alloc: true},
			{Name: ".comment", FileOffset: 12, FileSize: uint64(len(data) - 12), VirtualAddress: 0, MemorySize: uint64(len(data) - 12)},
		}},
	}
	found := map[string]StringInfo{}
	for _, item := range StringsFromArtifact(artifact, StringOptions{MinLen: 4}) {
		found[item.Value] = item
	}
	for _, want := range []struct {
		value  string
		mapped bool
		addr   uint64
		offset uint64
	}{
		{"hello", true, 0x4000, 0},
		{"world", true, 0x4006, 6},
		{"GCC: (GNU)", false, 0, 0},
		{"rustc 1.99", false, 0, 11},
	} {
		item, ok := found[want.value]
		if !ok {
			t.Fatalf("string %q not found", want.value)
		}
		if item.Mapped != want.mapped || item.Address != want.addr || item.SectionOffset != want.offset {
			t.Fatalf("string %q = mapped=%v address=%#x section_offset=%d, want %v/%#x/%d",
				want.value, item.Mapped, item.Address, item.SectionOffset, want.mapped, want.addr, want.offset)
		}
	}
}
