package riscv64

import (
	"bytes"
	"context"
	"encoding/binary"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestRISCVVectorAndBitmanipExt(t *testing.T) {
	words := []uint32{
		0x22457657, // vsetvli a2, a0, 548
		0x004a0457, // vadd.vv v8, v4, v20, v0.t
		0x61f35293, // rori t0, t1, 31
		0x00d00073, // wrs.nto
		0x0073128b, // th.addsl t0, t1, t2, 0
		0x007302fb, // cv.add.h t0, t1, t2
		0x00008067, // ret
	}
	var buf bytes.Buffer
	for _, w := range words {
		_ = binary.Write(&buf, binary.LittleEndian, w)
	}
	rd, err := core.NewByteReader("rv64-ext", bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	res, err := (Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:       core.Target{Architecture: core.ArchRISCV64, Bits: 64, ByteOrder: core.LittleEndian},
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
	for _, want := range []string{"vsetvli", "vadd", "rori", "wrs.nto", "th.addsl", "cv.add.h"} {
		if !strings.Contains(asmLower, want) {
			t.Errorf("missing %q in assembly:\n%s", want, res.Assembly)
		}
	}
}
