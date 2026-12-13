package x86_16

import (
	"bytes"
	"context"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestScanXrefsX86_16(t *testing.T) {
	const base = uint64(0x1000)
	// 0x1000: E8 0D 00   call +0x000d -> 0x1010 (XrefCall)
	// 0x1003: EB 05      jmp short +5 -> 0x100a (XrefJump)
	// 0x1005: 74 09      je  short +9 -> 0x1010 (XrefJump)
	// 0x1007: C3         ret
	code := []byte{
		0xE8, 0x0D, 0x00,
		0xEB, 0x05,
		0x74, 0x09,
		0xC3,
	}

	reader, err := core.NewByteReader("x86_16", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	refs, err := (Parser{}).ScanXrefs(context.Background(), core.XrefRequest{
		Target:  core.Target{Architecture: core.Arch8086, Bits: 16},
		Address: base,
		Reader:  reader,
	})
	if err != nil {
		t.Fatalf("ScanXrefs x86_16 failed: %v", err)
	}

	type edge struct {
		from uint64
		to   uint64
		kind core.XrefKind
	}
	got := make(map[edge]bool, len(refs))
	for _, r := range refs {
		got[edge{from: r.From, to: r.To, kind: r.Kind}] = true
	}

	want := []edge{
		{0x1000, 0x1010, core.XrefCall},
		{0x1003, 0x100a, core.XrefJump},
		{0x1005, 0x1010, core.XrefJump},
	}
	for _, e := range want {
		if !got[e] {
			t.Errorf("x86_16 missing xref %+v (got=%+v)", e, refs)
		}
	}
}
