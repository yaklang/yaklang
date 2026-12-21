package bpf

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestBPFClassicPacketLoads(t *testing.T) {
	code := []byte{
		0x30, 0x00, 0x00, 0x00, 0x0e, 0x00, 0x00, 0x00, // ldabsb [skb+0xe]
		0x28, 0x00, 0x00, 0x00, 0x0c, 0x00, 0x00, 0x00, // ldabsh [skb+0xc]
		0x20, 0x00, 0x00, 0x00, 0x10, 0x00, 0x00, 0x00, // ldabsw [skb+0x10]
		0x40, 0x10, 0x00, 0x00, 0x04, 0x00, 0x00, 0x00, // ldindw [skb+r1+0x4]
		0x95, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, // exit
	}
	rd, err := core.NewByteReader("bpf-pkt", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	res, err := (Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:       core.Target{Architecture: core.ArchBPF, Bits: 64, ByteOrder: core.LittleEndian},
		Address:      0x1000,
		Reader:       rd,
		WithAssembly: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range res.Diagnostics {
		if d.Code == "bpf-unsupported-opcode" {
			t.Fatalf("unexpected diagnostic: %+v", d)
		}
	}
	for _, want := range []string{"ldabsb [skb+0xe]", "ldabsh [skb+0xc]", "ldabsw [skb+0x10]", "ldindw [skb+r1+0x4]"} {
		if !strings.Contains(res.Assembly, want) {
			t.Errorf("missing %q in assembly:\n%s", want, res.Assembly)
		}
	}
	var seen []string
	for _, blk := range res.IR.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			if ins.Kind == core.OpIntrinsic && len(ins.Operands) > 0 {
				seen = append(seen, ins.Operands[0].Name)
			}
		}
	}
	joined := strings.Join(seen, ",")
	for _, want := range []string{"bpf.ldabs.b", "bpf.ldabs.h", "bpf.ldabs.w", "bpf.ldind.w"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in lifted intrinsics: %s", want, joined)
		}
	}
}
