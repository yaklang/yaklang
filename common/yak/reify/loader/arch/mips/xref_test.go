package mips

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestScanXrefsMIPS(t *testing.T) {
	const base = uint64(0x00400000)
	words := []uint32{
		(0x0F << 26) | (4 << 16) | 0x0041,                  // 0x00400000: lui $a0, 0x0041
		(0x09 << 26) | (4 << 21) | (4 << 16) | 0x0120,      // 0x00400004: addiu $a0, $a0, 0x0120 -> 0x00410120
		(0x0F << 26) | (5 << 16) | 0x0042,                  // 0x00400008: lui $a1, 0x0042
		(0x23 << 26) | (5 << 21) | (2 << 16) | 0x0010,      // 0x0040000c: lw $v0, 0x0010($a1) -> 0x00420010
		(0x2B << 26) | (5 << 21) | (2 << 16) | 0x0014,      // 0x00400010: sw $v0, 0x0014($a1) -> 0x00420014
		(0x03 << 26) | ((0x00400200 >> 2) & 0x03FFFFFF),    // 0x00400014: jal 0x00400200
		0x00000000,                                         // 0x00400018: nop (delay slot)
		(0x04 << 26) | (4 << 21) | (5 << 16) | 4,           // 0x0040001c: beq $a0, $a1, +0x10 -> 0x00400030
		0x00000000,                                         // 0x00400020: nop (delay slot)
		(0x0F << 26) | (25 << 16) | 0x0040,                 // 0x00400024: lui $t9, 0x0040
		(0x0D << 26) | (25 << 21) | (25 << 16) | 0x0300,    // 0x00400028: ori $t9, $t9, 0x0300 -> 0x00400300
		(25 << 21) | (31 << 11) | 0x09,                     // 0x0040002c: jalr $ra, $t9 -> 0x00400300 (call)
		0x00000000,                                         // 0x00400030: nop
		(0x01 << 26) | (0x11 << 16) | 1,                    // 0x00400034: bal .+8 (PIC idiom - skipped)
		0x00000000,                                         // 0x00400038: nop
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

		reader, err := core.NewByteReader("mips", bytes.NewReader(buf), int64(len(buf)))
		if err != nil {
			t.Fatal(err)
		}
		refs, err := (Parser{}).ScanXrefs(context.Background(), core.XrefRequest{
			Target:  core.Target{Architecture: core.ArchMIPS, Bits: 32, ByteOrder: endian},
			Address: base,
			Reader:  reader,
		})
		if err != nil {
			t.Fatalf("ScanXrefs MIPS (%v) failed: %v", endian, err)
		}

		type edge struct {
			to   uint64
			kind core.XrefKind
		}
		got := make(map[edge]bool, len(refs))
		for _, r := range refs {
			got[edge{to: r.To, kind: r.Kind}] = true
			if r.To == 0x0040003c {
				t.Errorf("MIPS (%v) should skip bal .+8 PIC idiom, got xref %+v", endian, r)
			}
		}

		want := []edge{
			{0x00410120, core.XrefAbsolute},
			{0x00420010, core.XrefRIPRead},
			{0x00420014, core.XrefRIPWrite},
			{0x00400200, core.XrefCall},
			{0x00400030, core.XrefJump},
			{0x00400300, core.XrefAbsolute},
			{0x00400300, core.XrefCall},
		}
		for _, e := range want {
			if !got[e] {
				t.Errorf("MIPS (%v) missing xref to=0x%x kind=%v (got=%+v)", endian, e.to, e.kind, refs)
			}
		}
	}
}
