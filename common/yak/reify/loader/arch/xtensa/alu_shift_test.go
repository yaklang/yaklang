package xtensa

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestXtensaUnaryAndScaledALU(t *testing.T) {
	code := []byte{
		0x60, 0x51, 0x60, // abs a5, a6
		0x30, 0x10, 0x60, // neg a1, a3
		0x50, 0x21, 0x90, // addx2 a1, a2, a5
		0x60, 0x31, 0xa0, // addx4 a1, a3, a6
		0x70, 0x41, 0xb0, // addx8 a1, a4, a7
		0x50, 0x21, 0xd0, // subx2 a1, a2, a5
		0x60, 0x31, 0xe0, // subx4 a1, a3, a6
		0x70, 0x41, 0xf0, // subx8 a1, a4, a7
		0x0d, 0xf0, // ret.n
	}
	rd, err := core.NewByteReader("xt-alu-shift", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	res, err := (Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:       core.Target{Architecture: core.ArchXtensa, Bits: 32, ByteOrder: core.LittleEndian},
		Address:      0x1000,
		Reader:       rd,
		WithAssembly: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range res.Diagnostics {
		if d.Code == "xtensa-unsupported-opcode" {
			t.Fatalf("unexpected diagnostic: %+v", d)
		}
	}
	for _, want := range []string{"abs a5, a6", "neg a1, a3", "addx2", "addx4", "addx8", "subx2", "subx4", "subx8"} {
		if !strings.Contains(res.Assembly, want) {
			t.Errorf("missing %q in assembly:\n%s", want, res.Assembly)
		}
	}
}
