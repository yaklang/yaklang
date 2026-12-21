package s390x

import (
	"bytes"
	"context"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestTruncatedAndVectorInstructionsDoNotPanic(t *testing.T) {
	cases := [][]byte{
		{0xb0, 0xff},
		{0xc0, 0xff, 0xff},
		{0xe7, 0x23, 0x00, 0x00, 0x08, 0x5c},
		{0xe7, 0x23, 0x00, 0x00, 0x08, 0x5c, 0xe7, 0x23, 0x40, 0x00, 0xba, 0x82},
	}
	target := core.Target{OS: core.OSLinux, Architecture: core.ArchS390X, Bits: 64, ByteOrder: core.BigEndian}
	p := Parser{}
	for _, code := range cases {
		rd, err := core.NewByteReader("test", bytes.NewReader(code), int64(len(code)))
		if err != nil {
			t.Fatal(err)
		}
		rd, err = rd.WithOrder(core.BigEndian)
		if err != nil {
			t.Fatal(err)
		}
		req := core.ParseRequest{Target: target, Address: 0x1000, Reader: rd, WithAssembly: true}
		if _, err := p.Parse(context.Background(), req); err != nil {
			t.Fatalf("Parse(%x) error: %v", code, err)
		}
		rd2, err := core.NewByteReader("test", bytes.NewReader(code), int64(len(code)))
		if err != nil {
			t.Fatal(err)
		}
		rd2, err = rd2.WithOrder(core.BigEndian)
		if err != nil {
			t.Fatal(err)
		}
		req.Reader = rd2
		if _, err := p.Disassemble(context.Background(), req); err != nil {
			t.Fatalf("Disassemble(%x) error: %v", code, err)
		}
	}
}
