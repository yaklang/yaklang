package arm

import (
	"bytes"
	"encoding/binary"
	"testing"

	"golang.org/x/arch/arm/armasm"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	sym "github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

func TestThumb2BLXAlignmentInBlocksAndLifter(t *testing.T) {
	cases := []struct {
		name   string
		addr   uint64
		hw1    uint16
		hw2    uint16
		target uint64
	}{
		{
			name:   "dbgTool_system_at_mod4_eq_2",
			addr:   0x11832,
			hw1:    0xf7ff,
			hw2:    0xea5e, // ff f7 5e ea -> blx -0xb44
			target: 0x10cf0,
		},
		{
			name:   "dbgTool_system_at_mod4_eq_0",
			addr:   0x11830,
			hw1:    0xf7ff,
			hw2:    0xea5e,
			target: 0x10cf0,
		},
		{
			name:   "camel_execl_at_mod4_eq_2",
			addr:   0x2b1b82,
			hw1:    0xf577,
			hw2:    0xeaf0, // 77 f5 f0 ea -> blx -0x288a20
			target: 0x29164,
		},
		{
			name:   "camel_system_at_mod4_eq_2",
			addr:   0x2b4c52,
			hw1:    0xf574,
			hw2:    0xeab4, // 74 f5 b4 ea -> blx -0x28ba98
			target: 0x291bc,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code := thumbBytes(tc.hw1, tc.hw2, 0x4770) // blx <target>; bx lr
			result := parseThumbAt(t, tc.addr, code)
			var callTargets []uint64
			for _, block := range result.IR.Functions[0].Blocks {
				for _, ins := range block.Instructions {
					if ins.Kind == core.OpCall && len(ins.Operands) == 1 && ins.Operands[0].Kind == core.OperandConstant && len(ins.Operands[0].Literal) == 4 {
						callTargets = append(callTargets, uint64(binary.LittleEndian.Uint32(ins.Operands[0].Literal)))
					}
				}
			}
			if len(callTargets) != 1 || callTargets[0] != tc.target {
				t.Fatalf("BLX at 0x%x lifted call targets = %#x, want [%#x]", tc.addr, callTargets, tc.target)
			}
		})
	}
}

func TestThumb32BranchBLXClearsBit0WithoutAffectingBL(t *testing.T) {
	// BLX with bit 0 (H) set must clear bit 0 so displacement stays 4-byte aligned.
	blxEven, ok := thumb32Branch(0xf7ff, 0xea5e)
	if !ok || baseOp(blxEven.inst.Op) != armasm.BLX {
		t.Fatalf("expected BLX decode for 0xf7ff 0xea5e, got ok=%v op=%v", ok, blxEven.inst.Op)
	}
	blxOdd, ok := thumb32Branch(0xf7ff, 0xea5f)
	if !ok || baseOp(blxOdd.inst.Op) != armasm.BLX {
		t.Fatalf("expected BLX decode for 0xf7ff 0xea5f, got ok=%v op=%v", ok, blxOdd.inst.Op)
	}
	offEven, ok1 := pcRelative(blxEven.inst.Args[0])
	offOdd, ok2 := pcRelative(blxOdd.inst.Args[0])
	if !ok1 || !ok2 || offEven != -0xb44 || offOdd != -0xb44 {
		t.Fatalf("BLX offsets = (%#x, %#x), want (-0xb44, -0xb44)", offEven, offOdd)
	}

	// BL keeps halfword-aligned bit 0 intact (imm11<<1, not (imm11&^1)<<1).
	blFwd, ok := thumb32Branch(0xf000, 0xf801)
	if !ok || baseOp(blFwd.inst.Op) != armasm.BL {
		t.Fatalf("expected BL decode for 0xf000 0xf801, got ok=%v op=%v", ok, blFwd.inst.Op)
	}
	offBL, ok := pcRelative(blFwd.inst.Args[0])
	if !ok || offBL != 2 {
		t.Fatalf("BL forward offset = %d, want 2", offBL)
	}
}

func TestThumbBoundaryMappingSymbolModeAndDedup(t *testing.T) {
	// Function at 0x1000: push {lr}; pop {pc}
	var buf bytes.Buffer
	for _, hw := range []uint16{0xb500, 0xbd00} {
		_ = binary.Write(&buf, binary.LittleEndian, hw)
	}
	code := buf.Bytes()
	reader, err := core.NewByteReader("thumb_map", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	image := &core.Image{
		Symbols: []sym.Symbol{
			{Name: "thumb_fn", Address: 0x1000, Size: 4, Kind: sym.SymbolFunction},
			{Name: "thumb_fn", Address: 0x1001, Size: 4, Kind: sym.SymbolFunction},
			{Name: "$t", Address: 0x1000, Kind: sym.SymbolUnknown},
		},
	}
	hints := core.BoundaryHints{
		ExecSections: []core.Region{{Address: 0x1000, Offset: 0, Size: uint64(len(code))}},
	}
	res, err := Parser{}.DiscoverBoundaries(reader, hints, image)
	if err != nil {
		t.Fatalf("DiscoverBoundaries failed: %v", err)
	}
	if len(res.Functions) != 1 {
		t.Fatalf("expected 1 deduplicated boundary, got %d: %+v", len(res.Functions), res.Functions)
	}
	fn := res.Functions[0]
	if fn.Address != 0x1000 || fn.Mode != "thumb" {
		t.Fatalf("boundary = {addr=0x%x mode=%q}, want {addr=0x1000 mode=\"thumb\"}", fn.Address, fn.Mode)
	}
}
