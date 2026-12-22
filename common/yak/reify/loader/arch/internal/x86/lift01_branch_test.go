package x86

import (
	"bytes"
	"context"
	"encoding/hex"
	"reflect"
	"sort"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func parseAMD64Bytes(t *testing.T, base uint64, code []byte, extra []uint64) *core.ParseResult {
	t.Helper()
	r, err := core.NewByteReader("lift01", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	res, err := Parse(context.Background(), Profile64(), core.ParseRequest{
		Target:           core.Target{OS: "linux", Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Address:          base,
		Reader:           r,
		ExtraEntries:     extra,
		RawIndirectJumps: true,
	})
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	return res
}

func blockAddrMap(fn core.Function) map[core.BlockID]uint64 {
	m := make(map[core.BlockID]uint64, len(fn.Blocks))
	for _, b := range fn.Blocks {
		m[b.ID] = b.Address
	}
	return m
}

func findBranchAt(fn core.Function, addr uint64) (core.Instruction, bool) {
	for _, b := range fn.Blocks {
		for _, ins := range b.Instructions {
			if ins.Kind == core.OpBranch && ins.Address == addr {
				return ins, true
			}
		}
	}
	return core.Instruction{}, false
}

// TestLift01SharedJccWithAndWithoutExtraEntries verifies f_jcc decodes and lifts
// identical reachable blocks and explicit branch slots whether or not +0xc is
// passed via ExtraEntries, with forcedJumps never suppressing +0xe.
func TestLift01SharedJccWithAndWithoutExtraEntries(t *testing.T) {
	// baseline/oracle/cases.S f_jcc:
	// +0x00: test edi, edi; je +0x8
	// +0x04: xor ecx, ecx; jmp +0xc
	// +0x08: test esi, esi; je +0x14
	// +0x0c: jne +0x14
	// +0x0e: mov eax, 1; ret
	// +0x14: xor eax, eax; ret
	code, err := hex.DecodeString("85ff740431c9eb0485f674087506b801000000c331c0c3")
	if err != nil {
		t.Fatal(err)
	}
	const base = uint64(0x1000)
	profile := Profile64()

	var baselineAddrs []uint64
	for _, extra := range [][]uint64{nil, {base + 0xc}} {
		r, err := core.NewByteReader("f_jcc", bytes.NewReader(code), int64(len(code)))
		if err != nil {
			t.Fatal(err)
		}
		prog, err := decodeReachable(context.Background(), profile, core.ParseRequest{
			Reader:           r,
			Address:          base,
			ExtraEntries:     extra,
			RawIndirectJumps: true,
		}, &diagnostics{profile: profile}, false)
		if err != nil {
			t.Fatalf("extra=%#x decodeReachable: %v", extra, err)
		}
		if len(prog.forcedJumps) != 0 {
			t.Fatalf("extra=%#x forcedJumps=%v, want empty", extra, prog.forcedJumps)
		}
		if _, ok := prog.byAddr[base+0xe]; !ok {
			t.Fatalf("extra=%#x return-one block at 0x%x was not decoded", extra, base+0xe)
		}
		if _, ok := prog.byAddr[base+0x14]; !ok {
			t.Fatalf("extra=%#x return-zero block at 0x%x was not decoded", extra, base+0x14)
		}

		parsed := parseAMD64Bytes(t, base, code, extra)
		fn := parsed.IR.Functions[0]
		addrByID := blockAddrMap(fn)
		br, ok := findBranchAt(fn, base+0xc)
		if !ok {
			t.Fatalf("extra=%#x missing OpBranch at 0x%x", extra, base+0xc)
		}
		slots := br.ResolveBranchSlots()
		if slots[0].Kind != core.BranchSlotLocal || addrByID[slots[0].Block] != base+0x14 {
			t.Fatalf("extra=%#x taken slot=%+v (addr=0x%x), want local 0x%x", extra, slots[0], addrByID[slots[0].Block], base+0x14)
		}
		if slots[1].Kind != core.BranchSlotLocal || addrByID[slots[1].Block] != base+0xe {
			t.Fatalf("extra=%#x fallthrough slot=%+v (addr=0x%x), want local 0x%x", extra, slots[1], addrByID[slots[1].Block], base+0xe)
		}

		addrs := make([]uint64, 0, len(fn.Blocks))
		for _, b := range fn.Blocks {
			addrs = append(addrs, b.Address)
		}
		sort.Slice(addrs, func(i, j int) bool { return addrs[i] < addrs[j] })
		if baselineAddrs == nil {
			baselineAddrs = addrs
		} else if !reflect.DeepEqual(addrs, baselineAddrs) {
			t.Fatalf("extra=%#x reachable block addresses=%#x != no-extra %#x", extra, addrs, baselineAddrs)
		}
	}
}

// TestLift01ComplementaryJccControlGroup verifies the control group where the
// second complementary Jcc has no external predecessor still preserves valid CFG.
func TestLift01ComplementaryJccControlGroup(t *testing.T) {
	// test edi, edi; je +0xa; jne +0x8; mov eax, 1; ret; xor eax, eax; ret
	code, _ := hex.DecodeString("85ff74087506b801000000c331c0c3")
	const base = uint64(0x2000)
	parsed := parseAMD64Bytes(t, base, code, nil)
	fn := parsed.IR.Functions[0]
	addrByID := blockAddrMap(fn)
	br, ok := findBranchAt(fn, base+0x4)
	if !ok {
		t.Fatalf("expected OpBranch at 0x%x", base+0x4)
	}
	slots := br.ResolveBranchSlots()
	if slots[0].Kind != core.BranchSlotLocal || addrByID[slots[0].Block] != base+0xc {
		t.Fatalf("taken slot = %+v (addr=0x%x), want local 0x%x", slots[0], addrByID[slots[0].Block], base+0xc)
	}
	if slots[1].Kind != core.BranchSlotLocal || addrByID[slots[1].Block] != base+0x6 {
		t.Fatalf("fallthrough slot = %+v (addr=0x%x), want local 0x%x", slots[1], addrByID[slots[1].Block], base+0x6)
	}
}

// TestLift01BranchSlotsExternalReversedAndDualExternal checks all four
// local/external slot combinations preserve exact (taken, fallthrough) polarity.
func TestLift01BranchSlotsExternalReversedAndDualExternal(t *testing.T) {
	t.Run("ExternalTaken_LocalFallthrough", func(t *testing.T) {
		// 0x1000: test edi, edi (2B); 0x1002: jne 0x4040 (6B, next=0x1008); 0x1008: xor eax,eax; ret
		// rel32 = 0x4040 - 0x1008 = 0x3038
		code := []byte{0x85, 0xff, 0x0f, 0x85, 0x38, 0x30, 0x00, 0x00, 0x31, 0xc0, 0xc3}
		parsed := parseAMD64Bytes(t, 0x1000, code, nil)
		fn := parsed.IR.Functions[0]
		addrByID := blockAddrMap(fn)
		br, ok := findBranchAt(fn, 0x1002)
		if !ok {
			t.Fatal("missing OpBranch at 0x1002")
		}
		slots := br.ResolveBranchSlots()
		if slots[0].Kind != core.BranchSlotExternal || slots[0].Address != 0x4040 {
			t.Fatalf("taken slot = %+v, want External(0x4040)", slots[0])
		}
		if slots[1].Kind != core.BranchSlotLocal || addrByID[slots[1].Block] != 0x1008 {
			t.Fatalf("fallthrough slot = %+v (addr=0x%x), want Local(0x1008)", slots[1], addrByID[slots[1].Block])
		}
	})

	t.Run("LocalTaken_ExternalFallthrough_Reversed", func(t *testing.T) {
		// 0x1000: xor eax, eax; ret (3B)
		// 0x1003 (entry? use entry=0x1000: test edi, edi; jne 0x1000 at end of region!)
		// 0x1000: test edi, edi (2B); 0x1002: jne 0x1000 (75 fc, 2B, next=0x1004 = regionEnd!)
		code := []byte{0x85, 0xff, 0x75, 0xfc}
		parsed := parseAMD64Bytes(t, 0x1000, code, nil)
		fn := parsed.IR.Functions[0]
		addrByID := blockAddrMap(fn)
		br, ok := findBranchAt(fn, 0x1002)
		if !ok {
			t.Fatal("missing OpBranch at 0x1002")
		}
		slots := br.ResolveBranchSlots()
		if slots[0].Kind != core.BranchSlotLocal || addrByID[slots[0].Block] != 0x1000 {
			t.Fatalf("taken slot = %+v (addr=0x%x), want Local(0x1000)", slots[0], addrByID[slots[0].Block])
		}
		if slots[1].Kind != core.BranchSlotExternal || slots[1].Address != 0x1004 {
			t.Fatalf("fallthrough slot = %+v, want External(0x1004)", slots[1])
		}
	})

	t.Run("DualExternal", func(t *testing.T) {
		// 0x1000: test edi, edi (2B); 0x1002: jne 0x4040 (6B, next=0x1008 = regionEnd!)
		code := []byte{0x85, 0xff, 0x0f, 0x85, 0x38, 0x30, 0x00, 0x00}
		parsed := parseAMD64Bytes(t, 0x1000, code, nil)
		fn := parsed.IR.Functions[0]
		br, ok := findBranchAt(fn, 0x1002)
		if !ok {
			t.Fatal("missing OpBranch at 0x1002")
		}
		slots := br.ResolveBranchSlots()
		if slots[0].Kind != core.BranchSlotExternal || slots[0].Address != 0x4040 {
			t.Fatalf("taken slot = %+v, want External(0x4040)", slots[0])
		}
		if slots[1].Kind != core.BranchSlotExternal || slots[1].Address != 0x1008 {
			t.Fatalf("fallthrough slot = %+v, want External(0x1008)", slots[1])
		}
		if len(br.Targets) != 0 {
			t.Fatalf("dual-external Targets = %v, want empty", br.Targets)
		}
		if br.Effects&core.EffectUnknown == 0 {
			t.Fatalf("dual-external branch missing EffectUnknown")
		}
	})
}

// TestLift01SameLocalSuccessorPreservesCondition checks `je +0` keeps condition
// computation intact and records both slots pointing to the same local block.
func TestLift01SameLocalSuccessorPreservesCondition(t *testing.T) {
	// 0x1000: test edi, edi (2B); 0x1002: je +0 (74 00 -> 0x1004); 0x1004: mov eax, 7; ret
	code := []byte{0x85, 0xff, 0x74, 0x00, 0xb8, 0x07, 0x00, 0x00, 0x00, 0xc3}
	parsed := parseAMD64Bytes(t, 0x1000, code, nil)
	fn := parsed.IR.Functions[0]
	addrByID := blockAddrMap(fn)
	br, ok := findBranchAt(fn, 0x1002)
	if !ok {
		t.Fatal("missing OpBranch at 0x1002")
	}
	slots := br.ResolveBranchSlots()
	if slots[0].Kind != core.BranchSlotLocal || slots[1].Kind != core.BranchSlotLocal ||
		slots[0].Block != slots[1].Block || addrByID[slots[0].Block] != 0x1004 {
		t.Fatalf("same-successor slots = %+v (addr0=0x%x), want both Local(0x1004)", slots, addrByID[slots[0].Block])
	}
	// Verify cond.e intrinsic was emitted before OpBranch (condition effects preserved).
	foundCond := false
	for _, ins := range fn.Blocks[0].Instructions {
		if ins.Kind == core.OpIntrinsic && len(ins.Operands) > 0 && ins.Operands[0].Name == "cond.e" {
			foundCond = true
		}
	}
	if !foundCond {
		t.Fatal("same-successor branch dropped condition computation")
	}
}

// TestLift01BlockSplitAndMidInstructionConflict verifies instruction-boundary
// jumps split existing blocks while mid-instruction jumps record conflicts and
// degrade only the conflicting slot.
func TestLift01BlockSplitAndMidInstructionConflict(t *testing.T) {
	t.Run("SplitAtInstructionBoundary", func(t *testing.T) {
		// 0x1000: nop (1B); 0x1001: test edi, edi (2B); 0x1003: jne 0x1001 (75 fc); 0x1005: ret
		code := []byte{0x90, 0x85, 0xff, 0x75, 0xfc, 0xc3}
		parsed := parseAMD64Bytes(t, 0x1000, code, nil)
		fn := parsed.IR.Functions[0]
		addrs := map[uint64]bool{}
		for _, b := range fn.Blocks {
			addrs[b.Address] = true
		}
		if !addrs[0x1000] || !addrs[0x1001] || !addrs[0x1005] {
			t.Fatalf("expected split blocks at 0x1000, 0x1001, 0x1005; got %v", addrs)
		}
	})

	t.Run("MidInstructionConflictDegradesSlot", func(t *testing.T) {
		// 0x1000: mov eax, 0x9090c3b8 (b8 b8 c3 90 90, 5B)
		// 0x1005: test edi, edi (2B)
		// 0x1007: jne 0x1001 (75 f8 -> targets inside 0x1000's 5-byte mov!)
		// 0x1009: ret (c3)
		code := []byte{0xb8, 0xb8, 0xc3, 0x90, 0x90, 0x85, 0xff, 0x75, 0xf8, 0xc3}
		parsed := parseAMD64Bytes(t, 0x1000, code, nil)
		fn := parsed.IR.Functions[0]
		br, ok := findBranchAt(fn, 0x1007)
		if !ok {
			t.Fatal("missing OpBranch at 0x1007")
		}
		slots := br.ResolveBranchSlots()
		if slots[0].Kind != core.BranchSlotUnresolved || slots[0].Address != 0x1001 {
			t.Fatalf("mid-instruction taken slot = %+v, want Unresolved(0x1001)", slots[0])
		}
		if slots[1].Kind != core.BranchSlotLocal {
			t.Fatalf("valid fallthrough slot = %+v, want Local", slots[1])
		}
		hasMisaligned := false
		for _, d := range parsed.Diagnostics {
			if d.Code == "branch-target-misaligned" {
				hasMisaligned = true
			}
		}
		if !hasMisaligned {
			t.Fatalf("expected branch-target-misaligned diagnostic, got %+v", parsed.Diagnostics)
		}
	})
}

// TestLift01TruncatedBytesDegradesOnlyAffectedPath verifies truncated bytes on
// one branch arm degrade that slot to Unresolved with an address diagnostic
// while keeping the valid arm decoded and lifted.
func TestLift01TruncatedBytesDegradesOnlyAffectedPath(t *testing.T) {
	// 0x1000: test edi, edi (2B)
	// 0x1002: je 0x1009 (74 05 -> truncated 0x0f at 0x1009)
	// 0x1004: mov eax, 9 (5B? wait: xor eax,eax (2B); inc eax (2B); ret (1B) -> 0x1004..0x1009)
	// 0x1009: 0x0f (truncated 2-byte opcode escape at end of buffer!)
	code := []byte{0x85, 0xff, 0x74, 0x05, 0x31, 0xc0, 0xff, 0xc0, 0xc3, 0x0f}
	parsed := parseAMD64Bytes(t, 0x1000, code, nil)
	fn := parsed.IR.Functions[0]
	addrByID := blockAddrMap(fn)
	br, ok := findBranchAt(fn, 0x1002)
	if !ok {
		t.Fatal("missing OpBranch at 0x1002")
	}
	slots := br.ResolveBranchSlots()
	if slots[0].Kind != core.BranchSlotUnresolved || slots[0].Address != 0x1009 {
		t.Fatalf("truncated taken slot = %+v, want Unresolved(0x1009)", slots[0])
	}
	if slots[1].Kind != core.BranchSlotLocal || addrByID[slots[1].Block] != 0x1004 {
		t.Fatalf("valid fallthrough slot = %+v (addr=0x%x), want Local(0x1004)", slots[1], addrByID[slots[1].Block])
	}
	hasTruncated := false
	for _, d := range parsed.Diagnostics {
		if d.Code == "decode-error" || d.Code == "branch-target-misaligned" {
			hasTruncated = true
		}
	}
	if !hasTruncated {
		t.Fatalf("expected a diagnostic for truncated bytes, got %+v", parsed.Diagnostics)
	}
}

// TestLift01OutOfOrderExtraEntriesDeterministic verifies arbitrary ExtraEntries
// ordering produces identical reachable block addresses and ordered branch slots.
func TestLift01OutOfOrderExtraEntriesDeterministic(t *testing.T) {
	code, _ := hex.DecodeString("85ff740431c9eb0485f674087506b801000000c331c0c3")
	const base = uint64(0x1000)

	snapshot := func(extra []uint64) ([]uint64, map[uint64][2]uint64) {
		parsed := parseAMD64Bytes(t, base, code, extra)
		fn := parsed.IR.Functions[0]
		addrByID := blockAddrMap(fn)
		addrs := make([]uint64, 0, len(fn.Blocks))
		branches := map[uint64][2]uint64{}
		for _, b := range fn.Blocks {
			addrs = append(addrs, b.Address)
			for _, ins := range b.Instructions {
				if ins.Kind == core.OpBranch {
					slots := ins.ResolveBranchSlots()
					branches[ins.Address] = [2]uint64{addrByID[slots[0].Block], addrByID[slots[1].Block]}
				}
			}
		}
		return addrs, branches
	}

	a1, b1 := snapshot([]uint64{base + 0x14, base + 0xc, base + 0x8})
	a2, b2 := snapshot([]uint64{base + 0x8, base + 0xc, base + 0x14})
	if !reflect.DeepEqual(a1, a2) || !reflect.DeepEqual(b1, b2) {
		t.Fatalf("out-of-order entries diverged:\n order1=%#x %#x\n order2=%#x %#x", a1, b1, a2, b2)
	}
}
