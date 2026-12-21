package arc

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestARCBRccAndPredicatedALU(t *testing.T) {
	// 0x24: breq r2, r1, 0x50
	// 0x28: mov.eq r2, r6
	// 0x2c: add.lt.f r6, r6, 16
	code := []byte{
		0x2d, 0x0a, 0x40, 0x00,
		0xca, 0x22, 0x81, 0x01,
		0xc0, 0x26, 0x2b, 0x84,
	}
	rd, err := core.NewByteReader("arc-brcc", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	dis, err := (Parser{}).Disassemble(context.Background(), core.ParseRequest{
		Target:  core.Target{Architecture: core.ArchARC, Bits: 32, ByteOrder: core.LittleEndian},
		Address: 0x24,
		Reader:  rd,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"breq r2, r1, 0x50", "mov.eq r2, r6", "add.lt.f r6, r6, 16"} {
		if !strings.Contains(dis.Text, want) {
			t.Errorf("missing %q in disassembly:\n%s", want, dis.Text)
		}
	}
}
