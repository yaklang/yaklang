package asm2lowir

import (
	"encoding/binary"
	"testing"
)

func TestParseMachOCompactUnwindLSDA(t *testing.T) {
	// Minimal compact unwind v1 header (28 bytes) + 2 top-level index entries (24 bytes) + 2 LSDA entries (16 bytes).
	buf := make([]byte, 28+24+16)
	binary.LittleEndian.PutUint32(buf[0:4], 1)    // version
	binary.LittleEndian.PutUint32(buf[20:24], 28) // indexSectionOffset
	binary.LittleEndian.PutUint32(buf[24:28], 2)  // indexCount
	// top[0]: lsdaOffset = 52
	binary.LittleEndian.PutUint32(buf[28:32], 0x400)
	binary.LittleEndian.PutUint32(buf[32:36], 0)
	binary.LittleEndian.PutUint32(buf[36:40], 52)
	// top[1]: sentinel lsdaOffset = 68
	binary.LittleEndian.PutUint32(buf[40:44], 0x600)
	binary.LittleEndian.PutUint32(buf[44:48], 0)
	binary.LittleEndian.PutUint32(buf[48:52], 68)
	// lsda[0], lsda[1]
	binary.LittleEndian.PutUint32(buf[52:56], 0x530)
	binary.LittleEndian.PutUint32(buf[56:60], 0x6d4)
	binary.LittleEndian.PutUint32(buf[60:64], 0x56c)
	binary.LittleEndian.PutUint32(buf[64:68], 0x6e8)

	got := parseMachOCompactUnwindLSDA(buf, 0x100000000, binary.LittleEndian)
	if len(got) != 2 {
		t.Fatalf("got %d entries, want 2: %+v", len(got), got)
	}
	if got[0].Location != 0x100000530 || got[0].LSDA != 0x1000006d4 {
		t.Fatalf("entry[0] = %+v", got[0])
	}
	if got[1].Location != 0x10000056c || got[1].LSDA != 0x1000006e8 {
		t.Fatalf("entry[1] = %+v", got[1])
	}
	// Truncated input must never panic.
	if res := parseMachOCompactUnwindLSDA(buf[:12], 0x100000000, binary.LittleEndian); len(res) != 0 {
		t.Fatalf("expected nil/empty for truncated unwind_info, got %+v", res)
	}
}
