package amd64

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestFarCallRetSysMoveAndFMA3(t *testing.T) {
	code := []byte{
		0xc4, 0xe2, 0x51, 0xa8, 0xca, // vfmadd213ps xmm1, xmm5, xmm2
		0xc4, 0xe2, 0xd1, 0xb8, 0xca, // vfmadd231pd xmm1, xmm5, xmm2
		0xff, 0x18, // lcall [rax]
		0x0f, 0x22, 0x00, // mov cr0, rax
		0xcb, // lret
	}
	rd, err := core.NewByteReader("amd64-sys", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	res, err := (Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:       core.Target{Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Address:      0x1000,
		Reader:       rd,
		WithAssembly: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range res.Diagnostics {
		if d.Code == "unsupported-instruction" {
			t.Fatalf("unexpected unsupported diagnostic: %+v", d)
		}
	}
	for _, want := range []string{"vfmadd213ps", "vfmadd231pd"} {
		if !strings.Contains(res.Assembly, want) {
			t.Errorf("missing %q in assembly:\n%s", want, res.Assembly)
		}
	}
}
