package x86

import (
	"bytes"
	"context"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestLift04RepMovsbAndStringOpsAndFences(t *testing.T) {
	// L4-a/b/c/d pattern: std; rep movsb; cld; ret
	codeStdRep := []byte{
		0xfd,       // std
		0xf3, 0xa4, // rep movsb
		0xfc, // cld
		0xc3, // ret
	}
	ir := parseAMD64Snippet(t, codeStdRep)
	fn := ir.Functions[0]
	// Entry + header + body + cont = 4 blocks.
	if len(fn.Blocks) != 4 {
		t.Fatalf("std; rep movsb; cld; ret produced %d blocks, want 4", len(fn.Blocks))
	}
	hasLoad, hasStore, hasDFSelect, hasCntGuard := false, false, false, false
	loadIdx, storeIdx, writeRsiIdx := -1, -1, -1
	for _, blk := range fn.Blocks {
		for idx, ins := range blk.Instructions {
			switch ins.Kind {
			case core.OpLoad:
				hasLoad = true
				loadIdx = idx
			case core.OpStore:
				hasStore = true
				storeIdx = idx
			case core.OpSelect:
				hasDFSelect = true
			case core.OpBranch:
				hasCntGuard = true
			case core.OpWriteRegister:
				if len(ins.Operands) > 0 && ins.Operands[0].Name == "rsi" {
					writeRsiIdx = idx
				}
			}
		}
	}
	if !hasLoad || !hasStore || !hasDFSelect || !hasCntGuard {
		t.Fatalf("rep movsb missing required loop elements: load=%v store=%v dfSelect=%v cntGuard=%v",
			hasLoad, hasStore, hasDFSelect, hasCntGuard)
	}
	if loadIdx < 0 || storeIdx < 0 || writeRsiIdx < 0 || !(loadIdx < storeIdx && storeIdx < writeRsiIdx) {
		t.Fatalf("rep movsb fault ordering violated: load=%d store=%d writeRsi=%d", loadIdx, storeIdx, writeRsiIdx)
	}

	// REP STOSB (f3 aa; ret): must write memory and NEVER emit OpLoad.
	irStos := parseAMD64Snippet(t, []byte{0xf3, 0xaa, 0xc3})
	for _, blk := range irStos.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			if ins.Kind == core.OpLoad {
				t.Fatal("rep stosb must not read source memory")
			}
		}
	}

	// REPNE SCASB (f2 ae; ret): must load memory, update flags.cmp, NEVER emit OpStore, and branch on ZF!
	irScas := parseAMD64Snippet(t, []byte{0xf2, 0xae, 0xc3})
	scasBranches, scasFlags := 0, false
	for _, blk := range irScas.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			if ins.Kind == core.OpStore {
				t.Fatal("repne scasb must not write memory")
			}
			if ins.Kind == core.OpBranch {
				scasBranches++
			}
			if ins.Kind == core.OpIntrinsic && len(ins.Operands) > 0 && ins.Operands[0].Name == "flags.cmp" {
				scasFlags = true
			}
		}
	}
	if scasBranches != 2 || !scasFlags {
		t.Fatalf("repne scasb expected 2 branches (cnt==0 + ZF) and flags.cmp, got branches=%d flags=%v", scasBranches, scasFlags)
	}

	// Unmodeled FS segment prefix on REP MOVSB (64 f3 a4; ret) must emit diagnostic & preserve opaque intrinsic!
	r, _ := core.NewByteReader("fs_rep", bytes.NewReader([]byte{0x64, 0xf3, 0xa4, 0xc3}), 4)
	resFS, err := Parse(context.Background(), Profile64(), core.ParseRequest{
		Target:  core.Target{OS: core.OSLinux, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Address: 0x1000,
		Reader:  r,
	})
	if err != nil {
		t.Fatalf("fs rep movsb parse failed: %v", err)
	}
	if !hasDiagCode(resFS, "string-op-unmodeled") {
		t.Fatalf("expected string-op-unmodeled diagnostic for fs: rep movsb, got %+v", resFS.Diagnostics)
	}

	// MFENCE (0f ae f0) + LFENCE (0f ae e8) + SFENCE (0f ae f8) must be preserved as observable intrinsics!
	irFence := parseAMD64Snippet(t, []byte{0x0f, 0xae, 0xf0, 0x0f, 0xae, 0xe8, 0x0f, 0xae, 0xf8, 0xc3})
	fences := 0
	for _, ins := range irFence.Functions[0].Blocks[0].Instructions {
		if ins.Kind == core.OpIntrinsic && core.InstructionHasObservableEffect(ins) {
			fences++
		}
	}
	if fences != 3 {
		t.Fatalf("expected 3 preserved observable fence intrinsics, got %d", fences)
	}
}
