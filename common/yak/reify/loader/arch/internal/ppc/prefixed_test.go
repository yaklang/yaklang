package ppc

import (
	"bytes"
	"context"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestPrefixed8ByteAndTruncatedInstructions(t *testing.T) {
	prof := Profile{
		Name: "ppc64",
		Kind: core.ArchPPC64,
		Bits: 64,
	}
	targetBE := core.Target{OS: core.OSLinux, Architecture: core.ArchPPC64, Bits: 64, ByteOrder: core.BigEndian}
	targetLE := core.Target{OS: core.OSLinux, Architecture: core.ArchPPC64, Bits: 64, ByteOrder: core.LittleEndian}

	prefixed := []byte{0x06, 0x10, 0x00, 0x00, 0xc8, 0x20, 0x00, 0x10}
	truncated := []byte{0x06, 0x10, 0x00, 0x00}

	for _, tc := range []struct {
		name   string
		target core.Target
		code   []byte
	}{
		{"be_prefixed", targetBE, prefixed},
		{"be_truncated", targetBE, truncated},
		{"le_truncated", targetLE, []byte{0x00, 0x00, 0x10, 0x06}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			order := core.BigEndian
			if tc.target.ByteOrder == core.LittleEndian {
				order = core.LittleEndian
			}
			rd, err := core.NewByteReader("test", bytes.NewReader(tc.code), int64(len(tc.code)))
			if err != nil {
				t.Fatal(err)
			}
			rd, err = rd.WithOrder(order)
			if err != nil {
				t.Fatal(err)
			}
			res, err := disassemble(context.Background(), prof, core.ParseRequest{Target: tc.target, Address: 0x1000, Reader: rd, WithAssembly: true})
			if err != nil {
				t.Fatalf("disassemble failed: %v", err)
			}
			if len(res.Lines) == 0 {
				t.Fatal("expected at least one disassembly line")
			}
			if tc.name == "be_prefixed" && (res.Lines[0].Size != 8 || len(res.Lines[0].Bytes) != 8) {
				t.Fatalf("prefixed size/bytes = %d/%d, want 8/8", res.Lines[0].Size, len(res.Lines[0].Bytes))
			}
		})
	}
}
