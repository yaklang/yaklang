package x86

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// TestExtractXrefsReportsRIPDataReads is the regression for annotate: a plain
// lea was resolved, but a load that names its operand through a rip-relative
// memory address (mov r8, [rip+0x10]) is the same data reference. Both must be
// reported, and the kind must say read rather than address.
func TestExtractXrefsReportsRIPDataReads(t *testing.T) {
	// 0x1000: mov r8, [rip+0x10] -> 0x1017
	// 0x1007: lea r9, [rip+0x12]  -> 0x1020
	code := []byte{
		0x4c, 0x8b, 0x05, 0x10, 0x00, 0x00, 0x00,
		0x4c, 0x8d, 0x0d, 0x12, 0x00, 0x00, 0x00,
		0xc3,
	}
	reader, err := core.NewByteReader("rip-read", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	refs, err := ExtractXrefs(context.Background(), Profile64(), core.XrefRequest{
		Target:  core.Target{OS: core.OSLinux, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Address: 0x1000,
		Reader:  reader,
	})
	if err != nil {
		t.Fatal(err)
	}
	kinds := make(map[uint64]core.XrefKind)
	text := make(map[uint64]string)
	for _, ref := range refs {
		kinds[ref.To] = ref.Kind
		text[ref.To] = ref.Instruction
	}
	if kinds[0x1017] != core.XrefRIPRead {
		t.Fatalf("mov r8,[rip+0x10] kind = %q (%q), want %q", kinds[0x1017], text[0x1017], core.XrefRIPRead)
	}
	if !strings.Contains(text[0x1017], "mov r8,") {
		t.Fatalf("instruction text = %q", text[0x1017])
	}
	if kinds[0x1020] != core.XrefRIPAddress {
		t.Fatalf("lea r9,[rip+0x12] kind = %q, want %q", kinds[0x1020], core.XrefRIPAddress)
	}
}
