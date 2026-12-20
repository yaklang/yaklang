package hexagon

import (
	"context"
	"encoding/binary"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func encodeWords(words ...uint32) []byte {
	buf := make([]byte, len(words)*4)
	for i, w := range words {
		binary.LittleEndian.PutUint32(buf[i*4:], w)
	}
	return buf
}

func mustReader(t *testing.T, raw []byte) *core.ByteReader {
	t.Helper()
	r, err := core.NewSliceReader("test", raw)
	if err != nil {
		t.Fatalf("NewSliceReader: %v", err)
	}
	return r
}

func TestWave4FHexagonDecodeDuplexAndExtender(t *testing.T) {
	// Packet 0: { immext(#0xffc0); r4 = and(r0, #...); DUP(r2 = #..., r0 = r3) }
	// Wait: use real words from k01_bitops_shifts.o:
	// 0x760141e4 (A2_andir), 0x000043ff (A4_ext), 0x2bf03003 (duplex pp=0 ends packet)
	raw := encodeWords(
		0x760141e4, 0x000043ff, 0x2bf03003,
		0xef824760, 0x529f4000, 0x7f004000, 0x7f00c000,
	)
	req := core.ParseRequest{
		Target:  core.Target{Architecture: core.ArchHexagon, Bits: 32, ByteOrder: core.LittleEndian},
		Address: 0x10060,
		Reader:  mustReader(t, raw),
	}
	res, err := (Parser{}).Parse(context.Background(), req)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	for _, d := range res.Diagnostics {
		if d.Code == "hexagon-unsupported-opcode" || d.Code == "hexagon-packet-unterminated" {
			t.Fatalf("unexpected diagnostic: %s: %s", d.Code, d.Message)
		}
	}
	if len(res.IR.Functions) != 1 || res.IR.Functions[0].MachineInstructions != 2 {
		t.Fatalf("expected 2 packets (duplex terminates first packet), got %d", res.IR.Functions[0].MachineInstructions)
	}
	dis, err := (Parser{}).Disassemble(context.Background(), req)
	if err != nil {
		t.Fatalf("Disassemble failed: %v", err)
	}
	if !strings.Contains(dis.Text, "immext(") || !strings.Contains(dis.Text, "jumpr r31") {
		t.Fatalf("unexpected disassembly: %s", dis.Text)
	}
}

func TestWave4FHexagonSubTrueISASemantics(t *testing.T) {
	// A2_sub: Rd = sub(Rt, Rs) = Rt - Rs (0xf320c102 => r2 = r1 - r0)
	s := decodeSlot32(0xf320c102, 0x1000, 0x1000, false, 0, 0)
	if s.op != opSub || s.rd != 2 || s.rs != 0 || s.rt != 1 {
		t.Fatalf("unexpected A2_sub decode: %+v", s)
	}
	if s.text != "r2 = sub(r1, r0)" {
		t.Fatalf("expected true ISA 'r2 = sub(r1, r0)', got %q", s.text)
	}
	raw := encodeWords(0xf320c102, 0x529fc000)
	res, err := (Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:  core.Target{Architecture: core.ArchHexagon, Bits: 32, ByteOrder: core.LittleEndian},
		Address: 0x1000,
		Reader:  mustReader(t, raw),
	})
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	foundSub := false
	for _, blk := range res.IR.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			if ins.Kind == core.OpSub {
				foundSub = true
			}
		}
	}
	if !foundSub {
		t.Fatal("expected OpSub for A2_sub")
	}
}

func TestWave4FHexagonDivCallLoweringAndAllocFrame(t *testing.T) {
	// Packet 0: { DUP(memd(r29+#-16)=r17:16, allocframe(#8)) }
	// Packet 1: { call __hexagon_divsi3; r1:0 = combine(...) }
	// Packet 2: { dealloc_return }
	raw := encodeWords(0x70604010, 0xebf41c10, 0x5a004000, 0xf511d000, 0x961ec01e)
	res, err := (Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:  core.Target{Architecture: core.ArchHexagon, Bits: 32, ByteOrder: core.LittleEndian},
		Address: 0x10070,
		Reader:  mustReader(t, raw),
		Relocations: []core.Relocation{
			{Address: 0x10078, Symbol: "__hexagon_divsi3", Type: "R_HEX_B22_PCREL"},
		},
	})
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	foundSDiv := false
	foundRet := false
	for _, blk := range res.IR.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			if ins.Kind == core.OpSDiv {
				foundSDiv = true
			}
			if ins.Kind == core.OpReturn {
				foundRet = true
			}
		}
	}
	if !foundSDiv || !foundRet {
		t.Fatalf("expected OpSDiv (%v) and OpReturn (%v)", foundSDiv, foundRet)
	}
}
