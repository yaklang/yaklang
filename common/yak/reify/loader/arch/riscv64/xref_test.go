package riscv64

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestScanXrefsRISCV64(t *testing.T) {
	const base = uint64(0x10000)
	// Build a mixed 32-bit + 16-bit compressed RISC-V sequence:
	// 0x10000: auipc a0, 0x2         -> base = 0x12000 (rd=10, opcode=0x17)
	// 0x10004: addi  a0, a0, 0x100   -> 0x12100 (XrefRIPAddress)
	// 0x10008: auipc a1, 0x3         -> base = 0x13008 (rd=11)
	// 0x1000c: ld    a2, 0x20(a1)    -> 0x13028 (XrefRIPRead)
	// 0x10010: sd    a2, 0x28(a1)    -> 0x13030 (XrefRIPWrite)
	// 0x10014: jal   ra, +0x40       -> 0x10054 (XrefCall)
	// 0x10018: beq   a0, a1, +0x10   -> 0x10028 (XrefJump)
	// 0x1001c: auipc t1, 0x1         -> base = 0x1101c (rd=6)
	// 0x10020: jalr  ra, t1, 0x14    -> 0x11030 (XrefCall)
	// 0x10024: c.j   +0x8            -> 0x1002c (XrefJump, 2-byte compressed)
	buf := make([]byte, 0, 40)
	put32 := func(w uint32) {
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], w)
		buf = append(buf, b[:]...)
	}
	put16 := func(h uint16) {
		var b [2]byte
		binary.LittleEndian.PutUint16(b[:], h)
		buf = append(buf, b[:]...)
	}

	put32((2 << 12) | (10 << 7) | 0x17)                                                                           // auipc a0, 2
	put32((0x100 << 20) | (10 << 15) | (0 << 12) | (10 << 7) | 0x13)                                              // addi a0, a0, 0x100
	put32((3 << 12) | (11 << 7) | 0x17)                                                                           // auipc a1, 3
	put32((0x20 << 20) | (11 << 15) | (3 << 12) | (12 << 7) | 0x03)                                               // ld a2, 0x20(a1)
	put32(((0x28 >> 5) << 25) | (12 << 20) | (11 << 15) | (3 << 12) | ((0x28 & 0x1F) << 7) | 0x23)                // sd a2, 0x28(a1)
	put32(((0x40 >> 1) << 21) | (1 << 7) | 0x6F)                                                                  // jal ra, +0x40
	put32((((0x10 >> 5) & 0x3F) << 25) | (11 << 20) | (10 << 15) | (0 << 12) | (((0x10 >> 1) & 0xF) << 8) | 0x63) // beq a0, a1, +0x10
	put32((1 << 12) | (6 << 7) | 0x17)                                                                            // auipc t1, 1
	put32((0x14 << 20) | (6 << 15) | (0 << 12) | (1 << 7) | 0x67)                                                 // jalr ra, t1, 0x14
	put16(0xA021)                                                                                                 // c.j +8 (imm[3:1]=4 -> bit5=1 -> 0xA021)

	reader, err := core.NewByteReader("riscv64", bytes.NewReader(buf), int64(len(buf)))
	if err != nil {
		t.Fatal(err)
	}
	refs, err := (Parser{}).ScanXrefs(context.Background(), core.XrefRequest{
		Target:  core.Target{Architecture: core.ArchRISCV64, Bits: 64},
		Address: base,
		Reader:  reader,
	})
	if err != nil {
		t.Fatalf("ScanXrefs RISCV64 failed: %v", err)
	}
	want := map[uint64]core.XrefKind{
		0x12100: core.XrefRIPAddress,
		0x13028: core.XrefRIPRead,
		0x13030: core.XrefRIPWrite,
		0x10054: core.XrefCall,
		0x10028: core.XrefJump,
		0x11030: core.XrefCall,
		0x1002c: core.XrefJump,
	}
	got := make(map[uint64]core.XrefKind, len(refs))
	for _, r := range refs {
		got[r.To] = r.Kind
	}
	for addr, kind := range want {
		if g, ok := got[addr]; !ok || g != kind {
			t.Errorf("RISCV64 missing xref to 0x%x kind=%v (got ok=%v kind=%v; all=%+v)", addr, kind, ok, g, refs)
		}
	}
}
