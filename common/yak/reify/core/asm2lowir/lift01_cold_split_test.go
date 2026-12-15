package asm2lowir

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	sym "github.com/yaklang/yaklang/common/yak/reify/core/symbol"
	"github.com/yaklang/yaklang/common/yak/reify/loader/arch/amd64"
)

type synthExecSec struct {
	name  string
	vaddr uint64
	data  []byte
}

func makeColdSplitArtifact(t *testing.T, secs []synthExecSec, syms []sym.Symbol) *core.Artifact {
	t.Helper()
	var fileBuf bytes.Buffer
	image := &core.Image{Symbols: syms}
	hints := &core.BoundaryHints{}
	for _, s := range secs {
		off := uint64(fileBuf.Len())
		fileBuf.Write(s.data)
		image.Sections = append(image.Sections, core.Section{
			Name:           s.name,
			VirtualAddress: s.vaddr,
			FileOffset:     off,
			FileSize:       uint64(len(s.data)),
			MemorySize:     uint64(len(s.data)),
			Flags:          0x6,
			Alloc:          true,
		})
		hints.ExecSections = append(hints.ExecSections, core.Region{
			Address: s.vaddr,
			Offset:  off,
			Size:    uint64(len(s.data)),
		})
	}
	raw := fileBuf.Bytes()
	reader, err := core.NewByteReader("cold-split-test", bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	return &core.Artifact{
		Kind:   core.KindNative,
		Format: core.FormatELF,
		Target: core.Target{OS: "linux", Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Image:  image,
		Hints:  hints,
		Reader: reader,
		Parser: amd64.Parser{},
	}
}

func rel32Bytes(srcNext, dst uint64) []byte {
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], uint32(int32(int64(dst)-int64(srcNext))))
	return b[:]
}

// TestLift01ColdSplitSlotExactReplacement verifies mergeColdFragments replaces
// only the exact matching branch slot (slot 0 taken vs slot 1 fallthrough)
// without inverting polarity or losing non-merged slots.
func TestLift01ColdSplitSlotExactReplacement(t *testing.T) {
	// Hot at 0x401000:
	//   0x401000: test edi, edi (85 ff)
	//   0x401002: jne 0x402000 (0f 85 <rel32>) -> cold fragment in .text.unlikely
	//   0x401008: xor eax, eax; ret (31 c0 c3)
	// Cold at 0x402000:
	//   0x402000: mov eax, 7; ret (b8 07 00 00 00 c3)
	hot := []byte{0x85, 0xff, 0x0f, 0x85}
	hot = append(hot, rel32Bytes(0x401008, 0x402000)...)
	hot = append(hot, 0x31, 0xc0, 0xc3)
	cold := []byte{0xb8, 0x07, 0x00, 0x00, 0x00, 0xc3}

	art := makeColdSplitArtifact(t,
		[]synthExecSec{
			{name: ".text", vaddr: 0x401000, data: hot},
			{name: ".text.unlikely", vaddr: 0x402000, data: cold},
		},
		[]sym.Symbol{
			{Name: "hot_fn", Address: 0x401000, Size: uint64(len(hot)), Kind: sym.SymbolFunction},
		},
	)

	res, err := Parse(context.Background(), art, WithFunction("hot_fn"))
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	fn := res.IR.Functions[0]
	addrByID := map[core.BlockID]uint64{}
	for _, b := range fn.Blocks {
		addrByID[b.ID] = b.Address
	}
	found := false
	for _, b := range fn.Blocks {
		for _, ins := range b.Instructions {
			if ins.Kind == core.OpBranch && ins.Address == 0x401002 {
				found = true
				slots := ins.ResolveBranchSlots()
				if slots[0].Kind != core.BranchSlotLocal || addrByID[slots[0].Block] != 0x402000 {
					t.Fatalf("taken slot = %+v (addr=0x%x), want merged Local(0x402000)", slots[0], addrByID[slots[0].Block])
				}
				if slots[1].Kind != core.BranchSlotLocal || addrByID[slots[1].Block] != 0x401008 {
					t.Fatalf("fallthrough slot = %+v (addr=0x%x), want Local(0x401008)", slots[1], addrByID[slots[1].Block])
				}
			}
		}
	}
	if !found {
		t.Fatal("OpBranch at 0x401002 not found")
	}

	// Reversed slot: fallthrough (slot 1) is cold at 0x401004 (in .text.unlikely immediately following hot),
	// taken (slot 0) is local 0x401000!
	hotRev := []byte{0x85, 0xff, 0x75, 0xfc} // 0x401000: test edi,edi; 0x401002: jne 0x401000 (next=0x401004 -> .text.unlikely!)
	artRev := makeColdSplitArtifact(t,
		[]synthExecSec{
			{name: ".text", vaddr: 0x401000, data: hotRev},
			{name: ".text.unlikely", vaddr: 0x401004, data: cold},
		},
		[]sym.Symbol{
			{Name: "hot_rev", Address: 0x401000, Size: uint64(len(hotRev)), Kind: sym.SymbolFunction},
		},
	)
	resRev, err := Parse(context.Background(), artRev, WithFunction("hot_rev"))
	if err != nil {
		t.Fatalf("Parse reversed failed: %v", err)
	}
	fnRev := resRev.IR.Functions[0]
	addrRev := map[core.BlockID]uint64{}
	for _, b := range fnRev.Blocks {
		addrRev[b.ID] = b.Address
	}
	for _, b := range fnRev.Blocks {
		for _, ins := range b.Instructions {
			if ins.Kind == core.OpBranch && ins.Address == 0x401002 {
				slots := ins.ResolveBranchSlots()
				if slots[0].Kind != core.BranchSlotLocal || addrRev[slots[0].Block] != 0x401000 {
					t.Fatalf("reversed taken slot = %+v (addr=0x%x), want Local(0x401000)", slots[0], addrRev[slots[0].Block])
				}
				if slots[1].Kind != core.BranchSlotLocal || addrRev[slots[1].Block] != 0x401004 {
					t.Fatalf("reversed fallthrough slot = %+v (addr=0x%x), want merged Local(0x401004)", slots[1], addrRev[slots[1].Block])
				}
			}
		}
	}
}

// TestLift01ColdSplitBudgetPLTAndDecodeFailure verifies budget exhaustion (>16
// cold targets), PLT exclusion, and undecodable cold targets all preserve the
// original External branch slot without crashing or corrupting other slots.
func TestLift01ColdSplitBudgetPLTAndDecodeFailure(t *testing.T) {
	t.Run("BudgetExceededPreservesRemainingExternalSlot", func(t *testing.T) {
		// Hot function has 18 sequential conditional jumps to 18 distinct cold blocks in .text.unlikely.
		// Budget maxMergedColdFragments=16 merges the first 16 and leaves #17 and #18 as External!
		const numCold = maxMergedColdFragments + 2
		var hot []byte
		coldBase := uint64(0x402000)
		var cold []byte
		for i := 0; i < numCold; i++ {
			coldAddr := coldBase + uint64(i*8)
			// In hot: cmp edi, i (83 ff <i>); je coldAddr (0f 84 <rel32>)
			hot = append(hot, 0x83, 0xff, byte(i), 0x0f, 0x84)
			nextPC := uint64(0x401000) + uint64(len(hot)+4)
			hot = append(hot, rel32Bytes(nextPC, coldAddr)...)
			// In cold: mov eax, i+1; ret; nop; nop (8 bytes)
			cblk := []byte{0xb8, byte(i + 1), 0x00, 0x00, 0x00, 0xc3, 0x90, 0x90}
			cold = append(cold, cblk...)
		}
		hot = append(hot, 0x31, 0xc0, 0xc3)

		art := makeColdSplitArtifact(t,
			[]synthExecSec{
				{name: ".text", vaddr: 0x401000, data: hot},
				{name: ".text.unlikely", vaddr: coldBase, data: cold},
			},
			[]sym.Symbol{{Name: "many_cold", Address: 0x401000, Size: uint64(len(hot)), Kind: sym.SymbolFunction}},
		)
		res, err := Parse(context.Background(), art, WithFunction("many_cold"))
		if err != nil {
			t.Fatalf("Parse failed: %v", err)
		}
		fn := res.IR.Functions[0]
		mergedLocal := 0
		keptExternal := 0
		for _, b := range fn.Blocks {
			for _, ins := range b.Instructions {
				if ins.Kind != core.OpBranch {
					continue
				}
				slots := ins.ResolveBranchSlots()
				if slots[1].Kind != core.BranchSlotLocal {
					t.Fatalf("branch at 0x%x lost local fallthrough slot: %+v", ins.Address, slots)
				}
				switch slots[0].Kind {
				case core.BranchSlotLocal:
					mergedLocal++
				case core.BranchSlotExternal:
					keptExternal++
				default:
					t.Fatalf("branch at 0x%x unexpected slot[0]: %+v", ins.Address, slots[0])
				}
			}
		}
		if mergedLocal != maxMergedColdFragments || keptExternal != 2 {
			t.Fatalf("budget result: mergedLocal=%d keptExternal=%d, want %d and 2", mergedLocal, keptExternal, maxMergedColdFragments)
		}
	})

	t.Run("PLTExcludedAndBadColdPreserved", func(t *testing.T) {
		// 0x401000: test edi, edi; je 0x403000 (.plt); jne 0x404000 (undecodable .text.unlikely); xor eax,eax; ret
		var hot []byte
		hot = append(hot, 0x85, 0xff, 0x0f, 0x84)
		hot = append(hot, rel32Bytes(0x401008, 0x403000)...)
		hot = append(hot, 0x0f, 0x85)
		hot = append(hot, rel32Bytes(0x40100e, 0x404000)...)
		hot = append(hot, 0x31, 0xc0, 0xc3)

		plt := []byte{0xc3}
		badCold := []byte{0x0f} // truncated 2-byte escape -> fails decode!

		art := makeColdSplitArtifact(t,
			[]synthExecSec{
				{name: ".text", vaddr: 0x401000, data: hot},
				{name: ".plt", vaddr: 0x403000, data: plt},
				{name: ".text.unlikely", vaddr: 0x404000, data: badCold},
			},
			[]sym.Symbol{{Name: "plt_and_bad_cold", Address: 0x401000, Size: uint64(len(hot)), Kind: sym.SymbolFunction}},
		)
		res, err := Parse(context.Background(), art, WithFunction("plt_and_bad_cold"))
		if err != nil {
			t.Fatalf("Parse failed: %v", err)
		}
		fn := res.IR.Functions[0]
		gotTargets := map[uint64]core.BranchSlot{}
		for _, b := range fn.Blocks {
			for _, ins := range b.Instructions {
				if ins.Kind == core.OpBranch {
					gotTargets[ins.Address] = ins.ResolveBranchSlots()[0]
				}
			}
		}
		if s := gotTargets[0x401002]; s.Kind != core.BranchSlotExternal || s.Address != 0x403000 {
			t.Fatalf("PLT branch slot = %+v, want External(0x403000)", s)
		}
		if s := gotTargets[0x401008]; s.Kind != core.BranchSlotExternal || s.Address != 0x404000 {
			t.Fatalf("undecodable cold branch slot = %+v, want External(0x404000)", s)
		}
	})
}

// TestLift01ColdSplitDuplicateAddressBlockRemapping verifies that when a second
// cold fragment decodes a shared block address already merged into blockByAddr,
// its edges remap to the existing BlockID rather than dangling at a skipped ID.
func TestLift01ColdSplitDuplicateAddressBlockRemapping(t *testing.T) {
	// Hot at 0x401000:
	//   cmp edi, 1; je coldA (0x402000)
	//   cmp edi, 2; je coldB (0x402010)
	//   xor eax, eax; ret
	// Cold in .text.unlikely at 0x402000:
	//   0x402000 (coldA): mov eax, 1; jmp shared (0x402020)
	//   0x402010 (coldB): mov eax, 2; jmp shared (0x402020)
	//   0x402020 (shared): add eax, 10; ret
	var hot []byte
	hot = append(hot, 0x83, 0xff, 0x01, 0x0f, 0x84)
	hot = append(hot, rel32Bytes(0x401009, 0x402000)...)
	hot = append(hot, 0x83, 0xff, 0x02, 0x0f, 0x84)
	hot = append(hot, rel32Bytes(0x401012, 0x402010)...)
	hot = append(hot, 0x31, 0xc0, 0xc3)

	cold := make([]byte, 0x30)
	// coldA @ +0x00: mov eax, 1 (5B); jmp +0x19 -> +0x20 (eb 19)
	copy(cold[0x00:], []byte{0xb8, 0x01, 0x00, 0x00, 0x00, 0xeb, 0x19})
	// coldB @ +0x10: mov eax, 2 (5B); jmp +0x09 -> +0x20 (eb 09)
	copy(cold[0x10:], []byte{0xb8, 0x02, 0x00, 0x00, 0x00, 0xeb, 0x09})
	// shared @ +0x20: add eax, 10 (83 c0 0a); ret (c3)
	copy(cold[0x20:], []byte{0x83, 0xc0, 0x0a, 0xc3})

	art := makeColdSplitArtifact(t,
		[]synthExecSec{
			{name: ".text", vaddr: 0x401000, data: hot},
			{name: ".text.unlikely", vaddr: 0x402000, data: cold},
		},
		[]sym.Symbol{{Name: "shared_cold", Address: 0x401000, Size: uint64(len(hot)), Kind: sym.SymbolFunction}},
	)
	res, err := Parse(context.Background(), art, WithFunction("shared_cold"))
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	fn := res.IR.Functions[0]
	validIDs := map[core.BlockID]bool{}
	sharedCount := 0
	for _, b := range fn.Blocks {
		validIDs[b.ID] = true
		if b.Address == 0x402020 {
			sharedCount++
		}
	}
	if sharedCount != 1 {
		t.Fatalf("expected shared cold block 0x402020 to appear once, got %d", sharedCount)
	}
	for _, b := range fn.Blocks {
		for _, ins := range b.Instructions {
			for _, tid := range ins.Targets {
				if !validIDs[tid] {
					t.Fatalf("block b%d (0x%x) inst %s has dangling target b%d not in valid block set %v",
						b.ID, b.Address, ins.Kind, tid, validIDs)
				}
			}
			for _, slot := range ins.BranchSlots {
				if slot.Kind == core.BranchSlotLocal && !validIDs[slot.Block] {
					t.Fatalf("block b%d (0x%x) branch slot has dangling block b%d", b.ID, b.Address, slot.Block)
				}
			}
		}
	}
}
