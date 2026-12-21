package loong64

import (
	"bytes"
	"context"
	"encoding/binary"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestLoong64VectorAndExtDecodeLift(t *testing.T) {
	words := []uint32{
		0x74604436, // xvabsd.b
		0x0c907d01, // vfcmp.caf.s
		0x2c800020, // xvld
		0x2cc00020, // xvst
		0x24000041, // ldptr.w
		0x4c000020, // jirl zero, ra, 0
	}
	var buf bytes.Buffer
	for _, w := range words {
		_ = binary.Write(&buf, binary.LittleEndian, w)
	}
	rd, err := core.NewByteReader("la64-vec", bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	res, err := (Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:       core.Target{Architecture: core.ArchLOONG64, Bits: 64, ByteOrder: core.LittleEndian},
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
	asmLower := strings.ToLower(res.Assembly)
	for _, want := range []string{"xvabsd", "vfcmp", "xvld", "xvst", "ldptr.w"} {
		if !strings.Contains(asmLower, want) {
			t.Errorf("missing %q in assembly:\n%s", want, res.Assembly)
		}
	}
}
