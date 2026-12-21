package x86

import (
	"bytes"
	"context"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestX87IntegerArithLiftsWithoutUnsupported(t *testing.T) {
	// fisub [eax]; fisubr [eax]; fiadd [eax]; fimul [eax]; fidiv [eax]; ficom [eax]
	code := []byte{
		0xda, 0x20,
		0xda, 0x28,
		0xda, 0x00,
		0xda, 0x08,
		0xda, 0x30,
		0xda, 0x10,
	}
	rd, err := core.NewByteReader("x87_int", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	rd, _ = rd.WithOrder(core.LittleEndian)
	res, err := (Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:  core.Target{OS: core.OSLinux, Architecture: core.Arch386, Bits: 32, ByteOrder: core.LittleEndian},
		Address: 0x1000,
		Reader:  rd,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range res.Diagnostics {
		if d.Code == "unsupported-instruction" || d.Code == "decode-error" {
			t.Fatalf("unexpected diagnostic: %+v", d)
		}
	}
}
