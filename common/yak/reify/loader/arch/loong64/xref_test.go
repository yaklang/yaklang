package loong64

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestScanXrefsLoong64(t *testing.T) {
	const base = uint64(0x10000)
	words := []uint32{
		// 0x10000: pcalau12i r4, 2        -> page = 0x12000
		(0x0D << 25) | (2 << 5) | 4,
		// 0x10004: addi.d r4, r4, 0x80    -> 0x12080 (XrefRIPAddress)
		(0x00B << 22) | (0x80 << 10) | (4 << 5) | 4,
		// 0x10008: pcalau12i r5, 3        -> page = 0x13000
		(0x0D << 25) | (3 << 5) | 5,
		// 0x1000c: ld.d r6, r5, 0x10      -> 0x13010 (XrefRIPRead)
		(0x0A3 << 22) | (0x10 << 10) | (5 << 5) | 6,
		// 0x10010: st.d r6, r5, 0x18      -> 0x13018 (XrefRIPWrite)
		(0x0A7 << 22) | (0x18 << 10) | (5 << 5) | 6,
		// 0x10014: bl +0x40 (offs26=0x10) -> 0x10054 (XrefCall)
		(0x15 << 26) | (0x10 << 10),
		// 0x10018: beq r4, r5, +0x20 (offs16=8) -> 0x10038 (XrefJump)
		(0x16 << 26) | (8 << 10) | (4 << 5) | 5,
		// 0x1001c: pcaddu18i r12, 1       -> 0x1001c + 0x40000 = 0x5001c
		(0x0F << 25) | (1 << 5) | 12,
		// 0x10020: jirl r1, r12, +0x10 (offs16=4) -> 0x5002c (XrefCall)
		(0x13 << 26) | (4 << 10) | (12 << 5) | 1,
		// 0x10024: pcaddi r7, +0x10       -> 0x10024 + 0x40 = 0x10064 (XrefRIPAddress)
		(0x0C << 25) | (0x10 << 5) | 7,
	}
	buf := make([]byte, len(words)*4)
	for i, w := range words {
		binary.LittleEndian.PutUint32(buf[i*4:], w)
	}
	reader, err := core.NewByteReader("loong64", bytes.NewReader(buf), int64(len(buf)))
	if err != nil {
		t.Fatal(err)
	}
	refs, err := (Parser{}).ScanXrefs(context.Background(), core.XrefRequest{
		Target:  core.Target{Architecture: architecture, Bits: 64, ByteOrder: core.LittleEndian},
		Address: base,
		Reader:  reader,
	})
	if err != nil {
		t.Fatalf("ScanXrefs loong64 failed: %v", err)
	}
	want := map[uint64]core.XrefKind{
		0x12080: core.XrefRIPAddress,
		0x13010: core.XrefRIPRead,
		0x13018: core.XrefRIPWrite,
		0x10054: core.XrefCall,
		0x10038: core.XrefJump,
		0x5002c: core.XrefCall,
		0x10064: core.XrefRIPAddress,
	}
	got := make(map[uint64]core.XrefKind, len(refs))
	for _, r := range refs {
		got[r.To] = r.Kind
	}
	for addr, kind := range want {
		if g, ok := got[addr]; !ok || g != kind {
			t.Errorf("loong64 missing xref to 0x%x kind=%v (got ok=%v kind=%v; all=%+v)", addr, kind, ok, g, refs)
		}
	}
}
