package csource

import (
	"bytes"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// largeReadOnlyArtifact builds a section larger than maxDataBlob whose byte at
// offset holds a short marker. The section is not writable, so its blob must be
// anchored at the reference rather than at the section base.
func largeReadOnlyArtifact(t *testing.T, writable bool) (*core.Artifact, uint64, int) {
	t.Helper()
	const sectionBase = uint64(0x100000)
	payload := make([]byte, 0x180000)
	const offset = 0xabc00
	copy(payload[offset:], "hello")
	reader, err := core.NewByteReader("test", bytes.NewReader(payload), int64(len(payload)))
	if err != nil {
		t.Fatalf("NewByteReader: %v", err)
	}
	artifact := &core.Artifact{
		Format: core.FormatELF,
		Image: &core.Image{Sections: []core.Section{{
			Name:           ".rodata",
			FileOffset:     0,
			FileSize:       uint64(len(payload)),
			VirtualAddress: sectionBase,
			MemorySize:     uint64(len(payload)),
			Writable:       writable,
		}}},
		Reader: reader,
	}
	return artifact, sectionBase + offset, offset
}

func TestSSADataAnchorsReadOnlySectionAtReference(t *testing.T) {
	artifact, address, offset := largeReadOnlyArtifact(t, false)
	data := newSSAData(artifact, false)
	blob, gotOffset, ok := data.ensure(address)
	if !ok {
		t.Fatal("ensure returned no blob for a reference inside a large read-only section")
	}
	wantBase := address &^ (dataWindow - 1)
	if blob.base != wantBase {
		t.Fatalf("blob base = %#x, want %#x (window around the reference)", blob.base, wantBase)
	}
	if blob.size != dataWindow {
		t.Fatalf("blob size = %#x, want %#x", blob.size, dataWindow)
	}
	if gotOffset != uint64(offset)&(dataWindow-1) {
		t.Fatalf("offset = %#x, want %#x", gotOffset, uint64(offset)&(dataWindow-1))
	}
	if got := string(blob.bytes[gotOffset : gotOffset+5]); got != "hello" {
		t.Fatalf("window bytes = %q, want %q", got, "hello")
	}
}

// TestSSADataKeepsWritableSectionPrefix checks that a writable section still
// uses one prefix blob, because globals in it may be addressed through offsets
// relative to the section base.
func TestSSADataKeepsWritableSectionPrefix(t *testing.T) {
	artifact, address, offset := largeReadOnlyArtifact(t, true)
	data := newSSAData(artifact, false)
	blob, gotOffset, ok := data.ensure(address)
	if !ok {
		t.Fatal("ensure returned no blob for a reference inside a large writable section")
	}
	if blob.base != artifact.Image.Sections[0].VirtualAddress {
		t.Fatalf("blob base = %#x, want section base %#x", blob.base, artifact.Image.Sections[0].VirtualAddress)
	}
	if blob.size != maxDataBlob {
		t.Fatalf("blob size = %#x, want %#x", blob.size, maxDataBlob)
	}
	if gotOffset != uint64(offset) {
		t.Fatalf("offset = %#x, want %#x", gotOffset, offset)
	}
}
