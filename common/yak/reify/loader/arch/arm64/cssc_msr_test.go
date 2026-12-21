package arm64

import (
	"bytes"
	"context"
	"encoding/binary"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestPStateAndCSSCDecodeLift(t *testing.T) {
	pstateCases := []struct {
		raw  uint32
		want string
	}{
		{0xd500407f, "msr uao, #0x0"},
		{0xd500419f, "msr pan, #0x1"},
		{0xd503413f, "msr ssbs, #0x1"},
		{0xd503415f, "msr dit, #0x1"},
		{0xd503419f, "msr tco, #0x1"},
		{0xd503477f, "smstart"},
		{0xd503467f, "smstop"},
		{0xd503437f, "smstart sm"},
		{0xd503447f, "smstop za"},
	}
	for _, tc := range pstateCases {
		ins, ok := pstateInstruction(tc.raw, 0x1000)
		if !ok || ins.text != tc.want {
			t.Errorf("pstate(0x%08x) = (%q, %v), want %q", tc.raw, ins.text, ok, tc.want)
		}
	}

	csscCases := []struct {
		raw  uint32
		want string
	}{
		{0x5ac02000, "abs w0, w0"},
		{0xdac02000, "abs x0, x0"},
		{0xdac01c41, "cnt x1, x2"},
		{0x5ac01883, "ctz w3, w4"},
		{0x1ac26020, "smax w0, w1, w2"},
		{0x9ac26420, "umax x0, x1, x2"},
		{0x1ac26820, "smin w0, w1, w2"},
		{0x9ac26c20, "umin x0, x1, x2"},
		{0x11c00000, "smax w0, w0, #0"},
		{0x11c3ffff, "smax wzr, wzr, #-1"},
		{0x91c7fc41, "umax x1, x2, #255"},
		{0x11c95555, "smin w21, w10, #85"},
		{0x91cc0400, "umin x0, x0, #1"},
	}
	var buf bytes.Buffer
	for _, tc := range csscCases {
		ins, ok := decodeCSSC(tc.raw, 0x1000)
		if !ok || ins.text != tc.want {
			t.Errorf("cssc(0x%08x) = (%q, %v), want %q", tc.raw, ins.text, ok, tc.want)
		}
		_ = binary.Write(&buf, binary.LittleEndian, tc.raw)
	}
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0xd65f03c0)) // ret
	rd, err := core.NewByteReader("cssc", bytes.NewReader(buf.Bytes()), int64(buf.Len()))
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
	if !strings.Contains(res.Assembly, "abs w0, w0") || !strings.Contains(res.Assembly, "umin x0, x1, x2") ||
		!strings.Contains(res.Assembly, "smax wzr, wzr, #-1") || !strings.Contains(res.Assembly, "umax x1, x2, #255") ||
		!strings.Contains(res.Assembly, "smin w21, w10, #85") || !strings.Contains(res.Assembly, "umin x0, x0, #1") {
		t.Fatalf("unexpected assembly:\n%s", res.Assembly)
	}
	var sawSLess, sawULess, sawSelect int
	for _, blk := range res.IR.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			switch ins.Kind {
			case core.OpSLess:
				sawSLess++
			case core.OpULess:
				sawULess++
			case core.OpSelect:
				sawSelect++
			}
		}
	}
	if sawSLess < 4 || sawULess < 4 || sawSelect < 9 {
		t.Fatalf("unexpected CSSC lift counts: slt=%d ult=%d select=%d", sawSLess, sawULess, sawSelect)
	}
}
