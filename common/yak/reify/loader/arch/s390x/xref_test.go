package s390x

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestScanXrefsS390X(t *testing.T) {
	const base = uint64(0x10000)
	var code []byte
	add6 := func(b0, b1 byte, ri2 int32) {
		var ins [6]byte
		ins[0], ins[1] = b0, b1
		binary.BigEndian.PutUint32(ins[2:6], uint32(ri2))
		code = append(code, ins[:]...)
	}
	add4 := func(b0, b1 byte, ri2 int16) {
		var ins [4]byte
		ins[0], ins[1] = b0, b1
		binary.BigEndian.PutUint16(ins[2:4], uint16(ri2))
		code = append(code, ins[:]...)
	}

	// 0x10000: larl r2, +0x200 (ri2=0x100)  -> 0x10200 (XrefRIPAddress)
	add6(0xC0, 0x20, 0x100)
	// 0x10006: lgrl r3, +0x300 (ri2=0x180)  -> 0x10306 (XrefRIPRead)
	add6(0xC4, 0x38, 0x180)
	// 0x1000c: stgrl r3, +0x308 (ri2=0x184) -> 0x10314 (XrefRIPWrite)
	add6(0xC4, 0x3B, 0x184)
	// 0x10012: brasl r14, +0x100 (ri2=0x80) -> 0x10112 (XrefCall)
	add6(0xC0, 0xE5, 0x80)
	// 0x10018: brc 8, +0x20 (ri2=0x10)      -> 0x10038 (XrefJump)
	add4(0xA7, 0x84, 0x10)
	// 0x1001c: br 14 (2-byte 0x07FE)
	code = append(code, 0x07, 0xFE)

	reader, err := core.NewByteReader("s390x", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	refs, err := (Parser{}).ScanXrefs(context.Background(), core.XrefRequest{
		Target:  core.Target{Architecture: core.ArchS390X, Bits: 64, ByteOrder: core.BigEndian},
		Address: base,
		Reader:  reader,
	})
	if err != nil {
		t.Fatalf("ScanXrefs s390x failed: %v", err)
	}
	want := map[uint64]core.XrefKind{
		0x10200: core.XrefRIPAddress,
		0x10306: core.XrefRIPRead,
		0x10314: core.XrefRIPWrite,
		0x10112: core.XrefCall,
		0x10038: core.XrefJump,
	}
	got := make(map[uint64]core.XrefKind, len(refs))
	for _, r := range refs {
		got[r.To] = r.Kind
	}
	for addr, kind := range want {
		if g, ok := got[addr]; !ok || g != kind {
			t.Errorf("s390x missing xref to 0x%x kind=%v (got ok=%v kind=%v; all=%+v)", addr, kind, ok, g, refs)
		}
	}
}
