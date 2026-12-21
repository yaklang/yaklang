package tricore

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestTriCore16BitAddAndCMov(t *testing.T) {
	code := []byte{
		0x12, 0x00, // add d0, d15, d0
		0x1a, 0x00, // add d15, d0, d0
		0x16, 0x01, // and d15, 1
		0x2a, 0x00, // cmov d0, d15, d0
		0xaa, 0x00, // cmov d0, d15, 0
		0x00, 0x90, // ret
	}
	rd, err := core.NewByteReader("tc-short-alu", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	res, err := (Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:       core.Target{Architecture: core.ArchTriCore, Bits: 32, ByteOrder: core.LittleEndian},
		Address:      0x1000,
		Reader:       rd,
		WithAssembly: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range res.Diagnostics {
		if d.Code == "tricore-unsupported-opcode" {
			t.Fatalf("unexpected diagnostic: %+v", d)
		}
	}
	for _, want := range []string{"add d0, d15, d0", "add d15, d0, d0", "and d15, 1", "cmov d0, d15, d0", "cmov d0, d15, 0"} {
		if !strings.Contains(res.Assembly, want) {
			t.Errorf("missing %q in assembly:\n%s", want, res.Assembly)
		}
	}
}
