package arm64

import (
	"bytes"
	"context"
	"encoding/binary"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestSVESMEAndFP8DecodeLift(t *testing.T) {
	words := []uint32{
		0xe09f08c0, // SME ld1w {za0h.s[w12, 0]}, p2/z, [x6]
		0xe0a23141, // SME st1w {za0h.s[w13, 1]}, p4, [x10, x2, lsl #2]
		0xc0080055, // SME zero {za0.h}
		0x25714467, // SVE psel p7, p1, p3.s[w13, 1]
		0x25f8caa1, // SVE mov z1.d, #0x55
		0x0e40fc1f, // ARMv9 fdot v31.4h, v0.8b, v0.8b
		0x0ec01c00, // ARMv9 famax v0.4h, v0.4h, v0.4h
		0xd65f03c0, // ret
	}
	var buf bytes.Buffer
	for _, w := range words {
		_ = binary.Write(&buf, binary.LittleEndian, w)
	}
	rd, err := core.NewByteReader("arm64-vec", bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	res, err := (Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:       core.Target{Architecture: core.ArchARM64, Bits: 64, ByteOrder: core.LittleEndian},
		Address:      0x1000,
		Reader:       rd,
		WithAssembly: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range res.Diagnostics {
		if d.Code == "decode-error" || d.Code == "unsupported-instruction" {
			t.Fatalf("unexpected diagnostic: %+v", d)
		}
	}
	for _, want := range []string{"ld1w", "st1w", "zero", "psel", "fdot", "famax"} {
		if !strings.Contains(res.Assembly, want) {
			t.Errorf("missing %q in assembly:\n%s", want, res.Assembly)
		}
	}
}
