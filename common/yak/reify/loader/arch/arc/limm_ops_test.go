package arc

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestARCLimmLoadStoreAndBitScan(t *testing.T) {
	p := Parser{}
	target := core.Target{OS: core.OSLinux, Architecture: core.ArchARC, Bits: 32, ByteOrder: core.LittleEndian}
	cases := []struct {
		name string
		code []byte
		want string
		size uint32
	}{
		{"ld_limm", []byte{0x00, 0x16, 0x06, 0x70, 0x00, 0x00, 0xb0, 0xf9}, "ld r6, [63920]", 8},
		{"st_limm", []byte{0x00, 0x1e, 0xc0, 0x71, 0x00, 0x00, 0xb0, 0xf9}, "st r7, [63920]", 8},
		{"fls", []byte{0x2f, 0x28, 0x13, 0x00}, "fls r0, r0", 4},
		{"fls_f", []byte{0x2f, 0x28, 0x13, 0x80}, "fls.f r0, r0", 4},
		{"ffs", []byte{0x2f, 0x28, 0x12, 0x00}, "ffs r0, r0", 4},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rd, err := core.NewByteReader("arc", bytes.NewReader(tc.code), int64(len(tc.code)))
			if err != nil {
				t.Fatal(err)
			}
			rd, _ = rd.WithOrder(core.LittleEndian)
			res, err := p.Parse(context.Background(), core.ParseRequest{Target: target, Address: 0x1000, Reader: rd, WithAssembly: true})
			if err != nil {
				t.Fatal(err)
			}
			for _, d := range res.Diagnostics {
				if d.Code == "arc-unsupported-opcode" || d.Code == "arc-decode-error" {
					t.Fatalf("unexpected diagnostic: %+v", d)
				}
			}
			if !strings.Contains(strings.ToLower(res.Assembly), tc.want) {
				t.Fatalf("got %q, want %q", res.Assembly, tc.want)
			}
			dis, err := p.Disassemble(context.Background(), core.ParseRequest{Target: target, Address: 0x1000, Reader: rd})
			if err != nil {
				t.Fatal(err)
			}
			if len(dis.Lines) != 1 || dis.Lines[0].Size != tc.size {
				t.Fatalf("expected 1 insn of size %d, got %+v", tc.size, dis.Lines)
			}
		})
	}
	// Indirect jump j [r3] must lower to indirect control transfer without OpTrap.
	rd, _ := core.NewByteReader("arc_j", bytes.NewReader([]byte{0x20, 0x20, 0xc0, 0x00}), 4)
	rd, _ = rd.WithOrder(core.LittleEndian)
	res, err := p.Parse(context.Background(), core.ParseRequest{Target: target, Address: 0x1000, Reader: rd})
	if err != nil {
		t.Fatal(err)
	}
	for _, fn := range res.IR.Functions {
		for _, blk := range fn.Blocks {
			for _, ins := range blk.Instructions {
				if ins.Kind == core.OpTrap {
					t.Fatalf("unexpected trap for indirect j: %+v", ins)
				}
			}
		}
	}
}
