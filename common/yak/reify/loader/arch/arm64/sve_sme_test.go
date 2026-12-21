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
		0x4e5ffc1f, // ARMv9 fdot v31.8h, v0.16b, v31.16b
		0x0ec01c00, // ARMv9 famax v0.4h, v0.4h, v0.4h
		0x0ebfdfff, // ARMv9 famax v31.2s, v31.2s, v31.2s
		0x2ebfdfff, // ARMv9 famin v31.2s, v31.2s, v31.2s
		0x2ec03c00, // ARMv9 fscale v0.4h, v0.4h, v0.4h
		0x0e5ff7ff, // ARMv9 fcvtn v31.8b, v31.4h, v31.4h
		0x2ea17800, // ARMv9 bf1cvtl v0.8h, v0.8b
		0x4e5fc400, // ARMv9 fmlalltt v0.4s, v0.16b, v31.16b
		0x4e801041, // ARMv9 luti2 v1.16b, {v2.16b}, v0[0]
		0x4e402041, // ARMv9 luti4 v1.16b, {v2.16b}, v0[0]
		0x4e9f729e, // ARMv9 luti2 v30.16b, {v20.16b}, v31[3]
		0x4ec00041, // ARMv9 luti2 v1.8h, {v2.8h}, v0[0]
		0x4e5f629e, // ARMv9 luti4 v30.16b, {v20.16b}, v31[1]
		0x4e401041, // ARMv9 luti4 v1.8h, {v2.8h, v3.8h}, v0[0]
		0x0fc0001f, // ARMv9 fmlalb v31.8h, v0.16b, v0.b[0]
		0x4ff8081f, // ARMv9 fmlalt v31.8h, v0.16b, v0.b[15]
		0x2f07801f, // ARMv9 fmlallbb v31.4s, v0.16b, v7.b[0]
		0x6f47801f, // ARMv9 fmlalltt v31.4s, v0.16b, v7.b[0]
		0x6f3f8be0, // ARMv9 fmlalltb v0.4s, v31.16b, v7.b[15]
		0x2f788be0, // ARMv9 fmlallbt v0.4s, v31.16b, v0.b[15]
		0xc09b03d3, // SME2 luti4 {z19.b, z23.b, z27.b, z31.b}, zt0, {z30, z31}
		0x80a00008, // SME fmopa za0.h, p0/m, p0/m, z0.b, z0.b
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
	for _, want := range []string{"ld1w", "st1w", "zero", "psel", "fdot", "famax", "famin", "fscale", "fcvtn", "bf1cvtl", "fmlalltt", "fmlalb", "fmlalt", "fmlallbb", "fmlallbt", "fmlalltb", "luti2", "luti4", "fmopa"} {
		if !strings.Contains(res.Assembly, want) {
			t.Errorf("missing %q in assembly:\n%s", want, res.Assembly)
		}
	}
}
