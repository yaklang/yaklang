package mips64

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestScanXrefsMIPS64(t *testing.T) {
	const base = uint64(0x00010000)
	words := []uint32{
		(0x0F << 26) | (4 << 16) | 0x0002,                  // 0x10000: lui $a0, 0x0002
		(4 << 21) | (28 << 16) | (4 << 11) | 0x2D,          // 0x10004: daddu $a0, $a0, $gp (Go non-PIE idiom)
		(0x19 << 26) | (4 << 21) | (4 << 16) | 0x0040,      // 0x10008: daddiu $a0, $a0, 0x0040 -> 0x20040
		(0x0F << 26) | (5 << 16) | 0x0003,                  // 0x1000c: lui $a1, 0x0003
		(0x37 << 26) | (5 << 21) | (6 << 16) | 0x0018,      // 0x10010: ld $a2, 0x0018($a1) -> 0x30018
		(0x3F << 26) | (5 << 21) | (6 << 16) | 0x0020,      // 0x10014: sd $a2, 0x0020($a1) -> 0x30020
		(0x03 << 26) | ((0x00010100 >> 2) & 0x03FFFFFF),    // 0x10018: jal 0x10100
		0x00000000,                                         // 0x1001c: nop
		(0x05 << 26) | (4 << 21) | (5 << 16) | 4,           // 0x10020: bne $a0, $a1, +0x10 -> 0x10034
		0x00000000,                                         // 0x10024: nop
	}

	for _, endian := range []core.ByteOrder{core.BigEndian, core.LittleEndian} {
		buf := make([]byte, len(words)*4)
		var order binary.ByteOrder = binary.BigEndian
		if endian == core.LittleEndian {
			order = binary.LittleEndian
		}
		for i, w := range words {
			order.PutUint32(buf[i*4:(i+1)*4], w)
		}

		reader, err := core.NewByteReader("mips64", bytes.NewReader(buf), int64(len(buf)))
		if err != nil {
			t.Fatal(err)
		}
		refs, err := (Parser{}).ScanXrefs(context.Background(), core.XrefRequest{
			Target:  core.Target{Architecture: core.ArchMIPS64, Bits: 64, ByteOrder: endian},
			Address: base,
			Reader:  reader,
		})
		if err != nil {
			t.Fatalf("ScanXrefs MIPS64 (%v) failed: %v", endian, err)
		}

		got := make(map[uint64]core.XrefKind, len(refs))
		for _, r := range refs {
			got[r.To] = r.Kind
		}
		want := map[uint64]core.XrefKind{
			0x20040: core.XrefAbsolute,
			0x30018: core.XrefRIPRead,
			0x30020: core.XrefRIPWrite,
			0x10100: core.XrefCall,
			0x10034: core.XrefJump,
		}
		for addr, kind := range want {
			if g, ok := got[addr]; !ok || g != kind {
				t.Errorf("MIPS64 (%v) missing xref to 0x%x kind=%v (got ok=%v kind=%v; all=%+v)", endian, addr, kind, ok, g, refs)
			}
		}
	}
}
