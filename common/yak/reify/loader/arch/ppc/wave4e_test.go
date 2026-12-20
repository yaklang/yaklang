package ppc

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestWave4EIndexedUpdateStore(t *testing.T) {
	// Big-endian PPC32:
	//   0x102ac: 7c c3 21 6e  stwux r6, r3, r4
	//   0x102b0: 4e 80 00 20  blr
	words := []uint32{0x7cc3216e, 0x4e800020}
	var buf bytes.Buffer
	for _, w := range words {
		_ = binary.Write(&buf, binary.BigEndian, w)
	}
	r, err := core.NewByteReader("ppc_stwux", bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	res, err := (Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:  core.Target{OS: core.OSLinux, Architecture: core.ArchPPC, Bits: 32, ByteOrder: core.BigEndian},
		Address: 0x102ac,
		Reader:  r,
	})
	if err != nil {
		t.Fatalf("PPC Parse failed: %v", err)
	}
	var sawWriteR3, sawStore bool
	for _, blk := range res.IR.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			if ins.Address != 0x102ac {
				continue
			}
			if ins.Kind == core.OpWriteRegister && len(ins.Operands) > 0 && ins.Operands[0].Name == "r3" {
				sawWriteR3 = true
			}
			if ins.Kind == core.OpStore {
				sawStore = true
			}
		}
	}
	if !sawWriteR3 || !sawStore {
		t.Fatalf("stwux must write back base register r3 and emit OpStore, got writeR3=%v store=%v", sawWriteR3, sawStore)
	}
}
