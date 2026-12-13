package ppc

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestScanXrefsPPC(t *testing.T) {
	const base = uint64(0x10000000)
	words := []uint32{
		(15 << 26) | (3 << 21) | 0x1002,                  // 0x10000000: lis r3, 0x1002
		(14 << 26) | (3 << 21) | (3 << 16) | 0x0080,      // 0x10000004: addi r3, r3, 0x80 -> 0x10020080
		(15 << 26) | (4 << 21) | 0x1003,                  // 0x10000008: lis r4, 0x1003
		(32 << 26) | (5 << 21) | (4 << 16) | 0x0010,      // 0x1000000c: lwz r5, 0x10(r4) -> 0x10030010
		(36 << 26) | (5 << 21) | (4 << 16) | 0x0014,      // 0x10000010: stw r5, 0x14(r4) -> 0x10030014
		(18 << 26) | 0x40 | 1,                            // 0x10000014: bl +0x40 -> 0x10000054
		(18 << 26) | 0x20,                                // 0x10000018: b +0x20 -> 0x10000038
		(16 << 26) | (20 << 21) | (31 << 16) | 4 | 1,     // 0x1000001c: bcl 20,31,.+4 (PIC idiom - skipped)
		(16 << 26) | (12 << 21) | (2 << 16) | 0x10,       // 0x10000020: beq +0x10 -> 0x10000030
	}

	buf := make([]byte, len(words)*4)
	for i, w := range words {
		binary.BigEndian.PutUint32(buf[i*4:(i+1)*4], w)
	}

	reader, err := core.NewByteReader("ppc", bytes.NewReader(buf), int64(len(buf)))
	if err != nil {
		t.Fatal(err)
	}
	refs, err := (Parser{}).ScanXrefs(context.Background(), core.XrefRequest{
		Target:  core.Target{Architecture: core.ArchPPC, Bits: 32, ByteOrder: core.BigEndian},
		Address: base,
		Reader:  reader,
	})
	if err != nil {
		t.Fatalf("ScanXrefs PPC failed: %v", err)
	}

	got := make(map[uint64]core.XrefKind, len(refs))
	for _, r := range refs {
		got[r.To] = r.Kind
		if r.To == 0x10000020 {
			t.Errorf("PPC should skip bcl 20,31,.+4 PIC idiom, got %+v", r)
		}
	}

	want := map[uint64]core.XrefKind{
		0x10020080: core.XrefAbsolute,
		0x10030010: core.XrefRIPRead,
		0x10030014: core.XrefRIPWrite,
		0x10000054: core.XrefCall,
		0x10000038: core.XrefJump,
		0x10000030: core.XrefJump,
	}
	for addr, kind := range want {
		if g, ok := got[addr]; !ok || g != kind {
			t.Errorf("PPC missing xref to 0x%x kind=%v (got ok=%v kind=%v; all=%+v)", addr, kind, ok, g, refs)
		}
	}
}
