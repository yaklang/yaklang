package riscv32

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestScanXrefsRISCV32CompressedJAL(t *testing.T) {
	const base = uint64(0x8000)
	buf := make([]byte, 6)
	// 0x8000: c.jal +0x10 (funct3=1, op=1, imm[4]=1 -> bit11=1 -> 0x2801)
	binary.LittleEndian.PutUint16(buf[0:2], 0x2801)
	// 0x8002: jal ra, +0x20 -> 0x8022
	binary.LittleEndian.PutUint32(buf[2:6], ((0x20>>1)<<21)|(1<<7)|0x6F)

	reader, err := core.NewByteReader("riscv32", bytes.NewReader(buf), int64(len(buf)))
	if err != nil {
		t.Fatal(err)
	}
	refs, err := (Parser{}).ScanXrefs(context.Background(), core.XrefRequest{
		Target:  core.Target{Architecture: core.ArchRISCV32, Bits: 32},
		Address: base,
		Reader:  reader,
	})
	if err != nil {
		t.Fatalf("ScanXrefs RISCV32 failed: %v", err)
	}
	if len(refs) != 2 || refs[0].To != 0x8010 || refs[0].Kind != core.XrefCall || refs[1].To != 0x8022 || refs[1].Kind != core.XrefCall {
		t.Fatalf("RISCV32 xrefs = %+v, want calls to 0x8010 and 0x8022", refs)
	}
}
