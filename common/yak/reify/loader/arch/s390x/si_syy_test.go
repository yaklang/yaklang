package s390x

import (
	"bytes"
	"context"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestSIYByteOpsLiftCleanly(t *testing.T) {
	code := []byte{
		0xeb, 0x2a, 0xf0, 0x00, 0x00, 0x57, // xiy 0(%r15), 42
		0xeb, 0x01, 0xf0, 0x00, 0x00, 0x56, // oiy 0(%r15), 1
		0xeb, 0x07, 0xf0, 0x00, 0x00, 0x55, // cliy 0(%r15), 7
		0xeb, 0x03, 0xf0, 0x00, 0x00, 0x51, // tmy 0(%r15), 3
		0x07, 0xfe, // br %r14
	}
	rd, err := core.NewByteReader("s390x-siy", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	res, err := (Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:  core.Target{Architecture: core.ArchS390X, Bits: 64, ByteOrder: core.BigEndian},
		Address: 0x1000,
		Reader:  rd,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range res.Diagnostics {
		if d.Code == "unsupported-instruction" {
			t.Fatalf("unexpected unsupported diagnostic: %+v", d)
		}
	}
	var sawXor, sawOr, sawStore int
	for _, blk := range res.IR.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			switch ins.Kind {
			case core.OpXor:
				sawXor++
			case core.OpOr:
				sawOr++
			case core.OpStore:
				sawStore++
			}
		}
	}
	if sawXor == 0 || sawOr == 0 || sawStore < 2 {
		t.Fatalf("unexpected SIY lift counts: xor=%d or=%d store=%d", sawXor, sawOr, sawStore)
	}
}
