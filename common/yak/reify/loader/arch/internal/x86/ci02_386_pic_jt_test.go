package x86

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestCI02X86_32BitPICFusedAddAndThunkJumpTables(t *testing.T) {
	// Test fused 32-bit PIC switch pattern:
	//   0x1400: call 0x1405      (e8 00 00 00 00)
	//   0x1405: pop edx          (5a)
	//   0x1406: add edx, 0x2000  (81 c2 00 20 00 00) -> relBase = 0x3405
	//   0x140c: cmp esi, 2       (83 fe 02)
	//   0x140f: ja 0x1426        (77 15)
	//   0x1411: add edx, [edx + esi*4 - 0x1405] (03 94 b2 fb eb ff ff) -> tableAddr = 0x2000
	//   0x1418: jmp edx          (ff e2)
	//   0x141a: mov eax, 1; ret  (b8 01 00 00 00 c3) -> case 0 (0x141a)
	//   0x1420: xor eax, eax; ret (31 c0 c3) -> case 1 (0x1420) / default (0x1422 -> wait use 0x1423)
	code := []byte{
		0xe8, 0x00, 0x00, 0x00, 0x00, // 0x1400: call 0x1405
		0x5a,                               // 0x1405: pop edx
		0x81, 0xc2, 0x00, 0x20, 0x00, 0x00, // 0x1406: add edx, 0x2000 -> 0x3405
		0x83, 0xfe, 0x01, // 0x140c: cmp esi, 1
		0x77, 0x15, // 0x140f: ja 0x1426
		0x03, 0x94, 0xb2, 0xfb, 0xeb, 0xff, 0xff, // 0x1411: add edx, [edx+esi*4-0x1405] -> table=0x2000
		0xff, 0xe2, // 0x1418: jmp edx
		0xb8, 0x01, 0x00, 0x00, 0x00, 0xc3, // 0x141a: mov eax, 1; ret
		0xb8, 0x02, 0x00, 0x00, 0x00, 0xc3, // 0x1420: mov eax, 2; ret
		0x31, 0xc0, 0xc3, // 0x1426: xor eax, eax; ret
	}
	relBase := uint32(0x3405)
	table := make([]byte, 8)
	binary.LittleEndian.PutUint32(table[0:4], uint32(0x141a-relBase))
	binary.LittleEndian.PutUint32(table[4:8], uint32(0x1420-relBase))

	readMem := func(addr uint64, size int) ([]byte, bool) {
		if addr >= 0x2000 && addr+uint64(size) <= 0x2000+uint64(len(table)) {
			return table[addr-0x2000 : addr-0x2000+uint64(size)], true
		}
		if addr == 0x1500 && size == 4 {
			// __x86.get_pc_thunk.dx: mov edx, [esp]; ret
			return []byte{0x8b, 0x14, 0x24, 0xc3}, true
		}
		return nil, false
	}

	if got := getPCThunkTargetReg(0x1500, readMem); got != "rdx" {
		t.Fatalf("getPCThunkTargetReg(dx) = %q, want rdx", got)
	}

	reader, err := core.NewByteReader("pic386", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	res, err := Parse(context.Background(), Profile32(), core.ParseRequest{
		Target:     core.Target{OS: core.OSLinux, Architecture: core.Arch386, Bits: 32, ByteOrder: core.LittleEndian},
		Address:    0x1400,
		Reader:     reader,
		ReadMemory: readMem,
	})
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if len(res.IR.Functions) != 1 {
		t.Fatalf("functions=%d, want 1", len(res.IR.Functions))
	}
	// Verify the indirect jmp at 0x1418 was materialized into explicit conditional branches.
	hasBranch := false
	for _, blk := range res.IR.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			if ins.Address == 0x1418 && ins.Kind == core.OpBranch {
				hasBranch = true
			}
			if ins.Address == 0x1418 && ins.Kind == core.OpJump && len(ins.Targets) == 0 {
				t.Fatalf("32-bit PIC jump table at 0x1418 was not resolved")
			}
		}
	}
	if !hasBranch {
		t.Fatal("expected materialized switch OpBranch at 0x1418")
	}
}
