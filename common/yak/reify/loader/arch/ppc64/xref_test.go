package ppc64

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestScanXrefsPPC64(t *testing.T) {
	const base = uint64(0x10000)
	words := []uint32{
		(15 << 26) | (3 << 21) | 0x0002,                  // 0x10000: lis r3, 0x0002
		(58 << 26) | (4 << 21) | (3 << 16) | 0x0020,      // 0x10004: ld r4, 0x20(r3) -> 0x20020
		(62 << 26) | (4 << 21) | (3 << 16) | 0x0028,      // 0x10008: std r4, 0x28(r3) -> 0x20028
		(18 << 26) | 0x40 | 1,                            // 0x1000c: bl +0x40 -> 0x1004c
		(1 << 26) | (1 << 20),                            // 0x10010: Power10 prefix R=1 hi=0
		(14 << 26) | (5 << 21) | 0x1234,                  //          pla r5, 0x1234 -> 0x11244
		(1 << 26) | (1 << 20),                            // 0x10018: Power10 prefix R=1 hi=0
		(57 << 26) | (6 << 21) | 0x2000,                  //          pld r6, 0x2000 -> 0x12018
	}

	for _, endian := range []core.ByteOrder{core.LittleEndian, core.BigEndian} {
		buf := make([]byte, len(words)*4)
		var order binary.ByteOrder = binary.LittleEndian
		if endian == core.BigEndian {
			order = binary.BigEndian
		}
		for i, w := range words {
			order.PutUint32(buf[i*4:(i+1)*4], w)
		}

		reader, err := core.NewByteReader("ppc64", bytes.NewReader(buf), int64(len(buf)))
		if err != nil {
			t.Fatal(err)
		}
		refs, err := (Parser{}).ScanXrefs(context.Background(), core.XrefRequest{
			Target:  core.Target{Architecture: core.ArchPPC64, Bits: 64, ByteOrder: endian},
			Address: base,
			Reader:  reader,
		})
		if err != nil {
			t.Fatalf("ScanXrefs PPC64 (%v) failed: %v", endian, err)
		}

		got := make(map[uint64]core.XrefKind, len(refs))
		for _, r := range refs {
			got[r.To] = r.Kind
		}
		want := map[uint64]core.XrefKind{
			0x20020: core.XrefRIPRead,
			0x20028: core.XrefRIPWrite,
			0x1004c: core.XrefCall,
			0x11244: core.XrefRIPAddress,
			0x12018: core.XrefRIPRead,
		}
		for addr, kind := range want {
			if g, ok := got[addr]; !ok || g != kind {
				t.Errorf("PPC64 (%v) missing xref to 0x%x kind=%v (got ok=%v kind=%v; all=%+v)", endian, addr, kind, ok, g, refs)
			}
		}
	}
}
