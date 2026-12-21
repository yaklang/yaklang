package mips64

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestMIPSCop0Cop2AndBC1FL(t *testing.T) {
	words := []uint32{
		0x400c8002, // mfc0 t4, $16, 2
		0x408c8002, // mtc0 t4, $16, 2
		0x402c8002, // dmfc0 t4, $16, 2
		0x40ac8002, // dmtc0 t4, $16, 2
		0x480c8002, // mfc2 t4, $16, 2
		0x488c8002, // mtc2 t4, $16, 2
		0x45060002, // bc1fl $fcc1, +12
		0x00000000, // nop (delay slot)
		0x00000000, // nop
		0x03e00008, // jr ra
		0x00000000, // nop
	}
	var buf bytes.Buffer
	for _, w := range words {
		_ = binary.Write(&buf, binary.BigEndian, w)
	}
	rd, err := core.NewByteReader("mips64-cop", bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	res, err := (Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:  core.Target{Architecture: core.ArchMIPS64, Bits: 64, ByteOrder: core.BigEndian},
		Address: 0x1000,
		Reader:  rd,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range res.Diagnostics {
		if d.Code == "decode-error" || d.Code == "unsupported-instruction" {
			t.Fatalf("unexpected diagnostic: %+v", d)
		}
	}
}
