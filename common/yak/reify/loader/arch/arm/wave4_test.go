package arm

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"

	"golang.org/x/arch/arm/armasm"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestWave4ThumbPCAlignmentAndITParity(t *testing.T) {
	// Verify IT parity rule for odd condition (NE = 1):
	// itt ne: cond=1, mask=0xc -> [ne, ne]
	var st thumbState
	st.start(0xbf1c)
	if c0, c1 := st.next(), st.next(); c0 != 1 || c1 != 1 {
		t.Fatalf("itt ne yielded [%d, %d], want [1, 1]", c0, c1)
	}
	if suf := itSuffix(1, 0xc); suf != "t ne" {
		t.Fatalf("itSuffix(itt ne) = %q, want %q", suf, "t ne")
	}
	// ite ne: cond=1, mask=0x4 -> [ne, eq]
	st.start(0xbf14)
	if c0, c1 := st.next(), st.next(); c0 != 1 || c1 != 0 {
		t.Fatalf("ite ne yielded [%d, %d], want [1, 0]", c0, c1)
	}
	if suf := itSuffix(1, 0x4); suf != "e ne" {
		t.Fatalf("itSuffix(ite ne) = %q, want %q", suf, "e ne")
	}

	// Thumb stream starting at 0x1002:
	//   0x1002: add r0, pc          (0x4478) -> unaligned pc+4 = 0x1006
	//   0x1004: nop                 (0xbf00)
	//   0x1006: adr r1, #4          (0xa101) -> aligned ((0x1006+4)&^3) = 0x1008, + 4 (NO read_register %r1)
	//   0x1008: itt ne              (0xbf1c)
	//   0x100a: eor.w r0, r1, r2    (0xea81 0x0002) -> predicated EORNE inside IT
	//   0x100e: movs r0, #1         (0x2001) -> predicated MOVNE inside IT
	//   0x1010: bx lr               (0x4770)
	halfwords := []uint16{
		0x4478,         // 0x1002: add r0, pc
		0xbf00,         // 0x1004: nop
		0xa101,         // 0x1006: adr r1, #4
		0xbf1c,         // 0x1008: itt ne
		0xea81, 0x0002, // 0x100a: eor.w r0, r1, r2
		0x2001, // 0x100e: movs r0, #1
		0x4770, // 0x1010: bx lr
	}
	var buf bytes.Buffer
	for _, hw := range halfwords {
		_ = binary.Write(&buf, binary.LittleEndian, hw)
	}
	reader, err := core.NewByteReader("thumb_w4", bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	res, err := (Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:  core.Target{OS: core.OSLinux, Architecture: core.ArchARM, Bits: 32, ByteOrder: core.LittleEndian, Mode: "thumb"},
		Address: 0x1002,
		Reader:  reader,
	})
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	// Check decoded instruction at 0x100a got NE predicate.
	var itState thumbState
	raw := buf.Bytes()
	sawEorNE := false
	for off := 0; off < len(raw); {
		ins, n := decodeThumb(raw[off:], &itState)
		if n <= 0 {
			break
		}
		addr := uint64(0x1002 + off)
		if addr == 0x100a {
			if baseOp(ins.inst.Op) == armasm.EOR && condition(ins.inst.Op) == "ne" {
				sawEorNE = true
			} else {
				t.Fatalf("0x100a decoded as op=%v cond=%q, want EOR ne", ins.inst.Op, condition(ins.inst.Op))
			}
		}
		off += n
	}
	if !sawEorNE {
		t.Fatal("did not decode 32-bit eor.w at 0x100a")
	}

	var sawUnalignedPC, sawAlignedPC, sawADRReadR1 bool
	for _, blk := range res.IR.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			if ins.Address == 0x1006 && ins.Kind == core.OpReadRegister && len(ins.Operands) > 0 && ins.Operands[0].Name == "r1" {
				sawADRReadR1 = true
			}
			if ins.Kind == core.OpConstant && len(ins.Operands) > 0 && len(ins.Operands[0].Literal) == 4 {
				val := binary.LittleEndian.Uint32(ins.Operands[0].Literal)
				if ins.Address == 0x1002 && val == 0x1006 {
					sawUnalignedPC = true
				}
				if ins.Address == 0x1006 && val == 0x1008 {
					sawAlignedPC = true
				}
			}
		}
	}
	if sawADRReadR1 {
		t.Fatal("Thumb ADR at 0x1006 must not read destination register %r1")
	}
	if !sawUnalignedPC || !sawAlignedPC {
		t.Fatalf("expected unaligned pc=0x1006 @0x1002 and aligned pc=0x1008 @0x1006, got unaligned=%v aligned=%v", sawUnalignedPC, sawAlignedPC)
	}
}

func TestWave4CSmmulSmmlaSmmls(t *testing.T) {
	// ARM32 mode:
	//   0x1000: e752f211  smmul r2, r1, r2
	//   0x1004: e7501011  smmla r0, r1, r0, r1
	//   0x1008: e75342d1  smmls r3, r1, r2, r4
	//   0x100c: e12fff1e  bx lr
	words := []uint32{0xe752f211, 0xe7501011, 0xe75342d1, 0xe12fff1e}
	var buf bytes.Buffer
	for _, w := range words {
		_ = binary.Write(&buf, binary.LittleEndian, w)
	}
	reader, err := core.NewByteReader("arm_smm", bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	res, err := (Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:  core.Target{OS: core.OSLinux, Architecture: core.ArchARM, Bits: 32, ByteOrder: core.LittleEndian},
		Address: 0x1000,
		Reader:  reader,
	})
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	var sawMul, sawAdd, sawSub, sawIntrinsic bool
	for _, blk := range res.IR.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			if ins.Address >= 0x100c {
				continue
			}
			switch ins.Kind {
			case core.OpIntrinsic:
				sawIntrinsic = true
			case core.OpMul:
				sawMul = true
			case core.OpAdd:
				if ins.Address == 0x1004 {
					sawAdd = true
				}
			case core.OpSub:
				if ins.Address == 0x1008 {
					sawSub = true
				}
			}
		}
	}
	if sawIntrinsic {
		t.Fatal("smmul/smmla/smmls must lower to exact 64-bit arithmetic, not intrinsic")
	}
	if !sawMul || !sawAdd || !sawSub {
		t.Fatalf("expected mul=%v add=%v sub=%v", sawMul, sawAdd, sawSub)
	}

	// Thumb-2 mode:
	//   51 fb 00 f0  smmul r0, r1, r0
	//   52 fb 01 12  smmla r2, r2, r1, r1
	//   70 47        bx lr
	thumbHW := []uint16{0xfb51, 0xf000, 0xfb52, 0x1201, 0x4770}
	var tbuf bytes.Buffer
	for _, hw := range thumbHW {
		_ = binary.Write(&tbuf, binary.LittleEndian, hw)
	}
	tReader, err := core.NewByteReader("thumb_smm", bytes.NewReader(tbuf.Bytes()), int64(tbuf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	tRes, err := (Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:  core.Target{OS: core.OSLinux, Architecture: core.ArchARM, Bits: 32, ByteOrder: core.LittleEndian, Mode: "thumb"},
		Address: 0x2000,
		Reader:  tReader,
	})
	if err != nil {
		t.Fatalf("Thumb Parse failed: %v", err)
	}
	var tMul, tAdd, tIntrinsic bool
	for _, blk := range tRes.IR.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			if ins.Address >= 0x2008 {
				continue
			}
			switch ins.Kind {
			case core.OpIntrinsic:
				tIntrinsic = true
			case core.OpMul:
				tMul = true
			case core.OpAdd:
				if ins.Address == 0x2004 {
					tAdd = true
				}
			}
		}
	}
	if tIntrinsic || !tMul || !tAdd {
		t.Fatalf("Thumb smmul/smmla unexpected: intrinsic=%v mul=%v add=%v", tIntrinsic, tMul, tAdd)
	}
}

func TestWave4CARMAndThumbJumpTableBoundaries(t *testing.T) {
	// ARM32 switch via ldrls pc, [pc, r0, lsl #2]:
	//   0x1000: cmp r0, #1            (e3500001)
	//   0x1004: ldrls pc, [pc, r0, lsl #2] (979ff100) -> table at 0x100c
	//   0x1008: bx lr                 (e12fff1e)      -> default fallthrough
	//   0x100c: .word 0x1014
	//   0x1010: .word 0x101c
	//   0x1014: mov r0, #1; bx lr     (e3a00001 e12fff1e)
	//   0x101c: mov r0, #2; bx lr     (e3a00002 e12fff1e)
	armWords := []uint32{
		0xe3500001,
		0x979ff100,
		0xe12fff1e,
		0x00001014,
		0x0000101c,
		0xe3a00001,
		0xe12fff1e,
		0xe3a00002,
		0xe12fff1e,
	}
	var abuf bytes.Buffer
	for _, w := range armWords {
		_ = binary.Write(&abuf, binary.LittleEndian, w)
	}
	ar, err := core.NewByteReader("arm_jt_bnd", bytes.NewReader(abuf.Bytes()), int64(abuf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	entry := uint64(0x1000)
	resA, err := (Parser{}).DiscoverBoundaries(ar, core.BoundaryHints{
		ExecSections: []core.Region{{Address: 0x1000, Offset: 0, Size: uint64(abuf.Len())}},
	}, &core.Image{Entry: &entry})
	if err != nil {
		t.Fatalf("ARM DiscoverBoundaries failed: %v", err)
	}
	if len(resA.Functions) == 0 || resA.Functions[0].Size < uint64(abuf.Len()) {
		t.Fatalf("ARM ldrls jump-table walk truncated function: %+v (want size >= %d)", resA.Functions, abuf.Len())
	}

	// Thumb-2 switch via tbb [pc, r2]:
	//   0x2000: tbb [pc, r2]    (e8df f002) -> table at 0x2004
	//   0x2004: .byte 1, 2      (0201) -> targets 0x2006 and 0x2008
	//   0x2006: bx lr           (4770)
	//   0x2008: movs r0, #1     (2001)
	//   0x200a: bx lr           (4770)
	tHW := []uint16{0xe8df, 0xf002, 0x0201, 0x4770, 0x2001, 0x4770}
	var tbuf bytes.Buffer
	for _, hw := range tHW {
		_ = binary.Write(&tbuf, binary.LittleEndian, hw)
	}
	tr, err := core.NewByteReader("thumb_jt_bnd", bytes.NewReader(tbuf.Bytes()), int64(tbuf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	tEntry := uint64(0x2001) // odd = Thumb
	resT, err := (Parser{}).DiscoverBoundaries(tr, core.BoundaryHints{
		ExecSections: []core.Region{{Address: 0x2000, Offset: 0, Size: uint64(tbuf.Len())}},
	}, &core.Image{Entry: &tEntry})
	if err != nil {
		t.Fatalf("Thumb DiscoverBoundaries failed: %v", err)
	}
	if len(resT.Functions) == 0 || resT.Functions[0].Size < uint64(tbuf.Len()) {
		t.Fatalf("Thumb tbb jump-table walk truncated function: %+v (want size >= %d)", resT.Functions, tbuf.Len())
	}
}

func TestWave4DThumb32LoadStoreARMBlockModesAndPredicatedRun(t *testing.T) {
	// Thumb-2:
	//   0x1000: ldrd r0, r1, [r2, #-8]!  (e972 0102 -> pre=1, U=0, wb=1, offset=-8)
	//   0x1004: ldrd r0, r1, [r2], #8    (e8f2 0102 -> pre=0, U=1, wb=1, offset=+8)
	//   0x1008: ldrsb.w r0, [r2, r1, lsl #2] (f912 0021)
	//   0x100c: bx lr                    (4770)
	tHW := []uint16{0xe972, 0x0102, 0xe8f2, 0x0102, 0xf912, 0x0021, 0x4770}
	var tbuf bytes.Buffer
	for _, hw := range tHW {
		_ = binary.Write(&tbuf, binary.LittleEndian, hw)
	}
	tr, err := core.NewByteReader("thumb32_w4d", bytes.NewReader(tbuf.Bytes()), int64(tbuf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	tRes, err := (Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:  core.Target{OS: core.OSLinux, Architecture: core.ArchARM, Bits: 32, ByteOrder: core.LittleEndian, Mode: "thumb"},
		Address: 0x1000,
		Reader:  tr,
	})
	if err != nil {
		t.Fatalf("Thumb-2 Parse failed: %v", err)
	}
	var sawSubPre, sawAddPost, sawShl2, sawSextByte bool
	for _, blk := range tRes.IR.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			switch ins.Address {
			case 0x1000:
				if ins.Kind == core.OpSub {
					sawSubPre = true
				}
			case 0x1004:
				if ins.Kind == core.OpAdd {
					sawAddPost = true
				}
			case 0x1008:
				if ins.Kind == core.OpShl {
					sawShl2 = true
				}
				if ins.Kind == core.OpSignExtend {
					sawSextByte = true
				}
			}
		}
	}
	if !sawSubPre || !sawAddPost {
		t.Fatalf("Thumb-2 LDRD addressing modes broken: subPre=%v addPost=%v", sawSubPre, sawAddPost)
	}
	if !sawShl2 || !sawSextByte {
		t.Fatalf("Thumb-2 LDRSB reg-offset broken: shl2=%v sextByte=%v", sawShl2, sawSextByte)
	}

	// ARM32:
	//   0x2000: stmdb r0!, {r1, r2}  (e9200006 -> base - 8, writeback r0-8)
	//   0x2004: ldmib r0, {r3, r4}   (e9900018 -> base + 4)
	//   0x2008: cmp r0, #0           (e3500000)
	//   0x200c: moveq r1, #1         (03a01001)
	//   0x2010: addeq r0, r0, #2     (02800002)
	//   0x2014: streq r1, [r0]       (05801000)
	//   0x2018: bx lr                (e12fff1e)
	aWords := []uint32{0xe9200006, 0xe9900018, 0xe3500000, 0x03a01001, 0x02800002, 0x05801000, 0xe12fff1e}
	var abuf bytes.Buffer
	for _, w := range aWords {
		_ = binary.Write(&abuf, binary.LittleEndian, w)
	}
	ar, err := core.NewByteReader("arm_w4d", bytes.NewReader(abuf.Bytes()), int64(abuf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	aRes, err := (Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:  core.Target{OS: core.OSLinux, Architecture: core.ArchARM, Bits: 32, ByteOrder: core.LittleEndian},
		Address: 0x2000,
		Reader:  ar,
	})
	if err != nil {
		t.Fatalf("ARM32 Parse failed: %v", err)
	}
	var sawStmdbSub, sawLdmibAdd, sawPredBranch bool
	for _, blk := range aRes.IR.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			if ins.Address == 0x2000 && ins.Kind == core.OpSub {
				sawStmdbSub = true
			}
			if ins.Address == 0x2004 && ins.Kind == core.OpAdd {
				sawLdmibAdd = true
			}
			if (ins.Address == 0x200c || ins.Address == 0x2010) && ins.Kind == core.OpBranch {
				sawPredBranch = true
			}
		}
	}
	if !sawStmdbSub || !sawLdmibAdd {
		t.Fatalf("ARM32 LDM/STM modes broken: stmdbSub=%v ldmibAdd=%v", sawStmdbSub, sawLdmibAdd)
	}
	if !sawPredBranch {
		t.Fatal("expected contiguous eq-predicated run to lower via OpBranch")
	}
}

func TestWave4ESetsFlagsLoadsAndThumbITBridging(t *testing.T) {
	// ARM32: ldreq r1, [sp, #104] (0x059d1068) has bit 20 set (L bit), NOT S bit.
	// It must NOT break an eq-predicated run into separate branches.
	armWords := []uint32{
		0xe1500001, // 0x1000: cmp r0, r1
		0x059d1068, // 0x1004: ldreq r1, [sp, #104]
		0x00200001, // 0x1008: eoreq r0, r0, r1
		0x08bd8010, // 0x100c: popeq {r4, pc}
		0xeafffffe, // 0x1010: b .
	}
	var abuf bytes.Buffer
	for _, w := range armWords {
		_ = binary.Write(&abuf, binary.LittleEndian, w)
	}
	ar, err := core.NewByteReader("arm_w4e", bytes.NewReader(abuf.Bytes()), int64(abuf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	aRes, err := (Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:  core.Target{OS: core.OSLinux, Architecture: core.ArchARM, Bits: 32, ByteOrder: core.LittleEndian},
		Address: 0x1000,
		Reader:  ar,
	})
	if err != nil {
		t.Fatalf("ARM32 Parse failed: %v", err)
	}
	branchCount := 0
	for _, blk := range aRes.IR.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			if ins.Kind == core.OpBranch {
				branchCount++
			}
		}
	}
	if branchCount != 1 {
		t.Fatalf("ARM32 eq-predicated run with ldreq emitted %d OpBranch instructions, want 1", branchCount)
	}

	// Thumb-2: consecutive itttt eq / itt eq headers must bridge into ONE eq-predicated run.
	tHW := []uint16{
		0x4288,         // 0x2000: cmp r0, r1
		0xbf01,         // 0x2002: itttt eq
		0x991c,         // 0x2004: ldreq r1, [sp, #112]
		0x4048,         // 0x2006: eoreq r0, r1
		0x4370,         // 0x2008: muleq r0, r6, r0
		0x991d,         // 0x200a: ldreq r1, [sp, #116]
		0xbf04,         // 0x200c: itt eq
		0xb031,         // 0x200e: addeq sp, sp, #196
		0xe8bd, 0x8010, // 0x2010: ldmeq sp!, {r4, pc}
		0xe7fe, // 0x2014: b .
	}
	var tbuf bytes.Buffer
	for _, hw := range tHW {
		_ = binary.Write(&tbuf, binary.LittleEndian, hw)
	}
	tr, err := core.NewByteReader("thumb_w4e", bytes.NewReader(tbuf.Bytes()), int64(tbuf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	tRes, err := (Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:  core.Target{OS: core.OSLinux, Architecture: core.ArchARM, Bits: 32, ByteOrder: core.LittleEndian, Mode: "thumb"},
		Address: 0x2000,
		Reader:  tr,
	})
	if err != nil {
		t.Fatalf("Thumb-2 Parse failed: %v", err)
	}
	tBranches := 0
	for _, blk := range tRes.IR.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			if ins.Kind == core.OpBranch {
				tBranches++
			}
		}
	}
	if tBranches != 1 {
		t.Fatalf("Thumb-2 chained IT blocks emitted %d OpBranch instructions, want 1", tBranches)
	}
}
