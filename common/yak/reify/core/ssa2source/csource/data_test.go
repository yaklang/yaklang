package csource

import (
	"bytes"
	"strings"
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

func TestInlineBudgetCountsOnlyInitializerRows(t *testing.T) {
	data := ssaData{blobs: []*dataBlob{
		{bytes: []byte{0, 1, 0}},
		{bytes: make([]byte, 100000)}, // all zero: a declaration, not 100000 byte literals
		{bytes: []byte{2, 0}},
	}}
	if got := data.initializerBytes(); got != 5 {
		t.Fatalf("initializer bytes = %d, want 5 across two objects", got)
	}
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

// TestDataDefinitionCodeOnlyDropsBytes keeps the symbol so references still
// render, but replaces the initializer with one comment line. A 428 KB source
// that is mostly data rows becomes readable code.
func TestDataDefinitionCodeOnlyDropsBytes(t *testing.T) {
	artifact, address, _ := largeReadOnlyArtifact(t, false)
	data := newSSAData(artifact, false)
	blob, _, ok := data.ensure(address)
	if !ok {
		t.Fatal("ensure returned no blob")
	}
	var inline strings.Builder
	data.definition(&inline, blob)
	if strings.Count(inline.String(), "0x") < 3 || strings.Count(inline.String(), "\n") < 3 {
		t.Fatalf("inline definition should carry bytes: %q", inline.String())
	}
	compactData := newSSAData(artifact, false)
	compactData.codeOnly = true
	compactBlob, _, ok := compactData.ensure(address)
	if !ok {
		t.Fatal("ensure returned no blob in code-only mode")
	}
	var compact strings.Builder
	compactData.definition(&compact, compactBlob)
	if strings.Contains(compact.String(), "0x68") {
		t.Fatalf("code-only definition still carries bytes: %q", compact.String())
	}
	// Round-5 G8: the note replaces the declaration, so the symbol name must
	// not survive and no array is declared.
	if strings.Contains(compact.String(), compactBlob.name) {
		t.Fatalf("code-only definition still names the data symbol: %q", compact.String())
	}
	if strings.Contains(compact.String(), "static uint8_t") {
		t.Fatalf("code-only definition still declares an array: %q", compact.String())
	}
	if !strings.Contains(compact.String(), "data omitted") {
		t.Fatalf("code-only definition lost the note: %q", compact.String())
	}
	if strings.Count(compact.String(), "\n") > 1 {
		t.Fatalf("code-only definition should be one line: %q", compact.String())
	}
}
