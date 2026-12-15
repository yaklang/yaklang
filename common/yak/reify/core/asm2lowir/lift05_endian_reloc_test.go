package asm2lowir

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	sym "github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

func TestLift05BigEndianLiteralInEHAndRegionRelocations(t *testing.T) {
	// Big-endian s390x target calling __cxa_begin_catch at 0x1234.
	// LowIR OperandConstant.Literal is ALWAYS little-endian: 0x34, 0x12, 0x00...
	art := &core.Artifact{
		Target: core.Target{OS: core.OSLinux, Architecture: core.ArchS390X, Bits: 64, ByteOrder: core.BigEndian},
		Image: &core.Image{
			Sections: []core.Section{{
				Name: ".text", VirtualAddress: 0x1000, MemorySize: 0x100, FileSize: 0x100, Alloc: true,
			}},
			Symbols: []sym.Symbol{{
				Name: "__cxa_begin_catch", Address: 0x1234, Kind: sym.SymbolFunction,
			}},
			Relocations: []core.Relocation{
				// Resolved zero value in .text must be retained!
				{Address: 0x1010, Value: 0, State: core.RelocStateResolved, HasValue: true, Section: ".text", Type: "R_X86_64_PC32", Symbol: "zero_sym", Width: 4},
				// Unresolved symbol in .text must also be retained so lifter sees symbolic reloc!
				{Address: 0x1020, Value: 0, State: core.RelocStateUnresolved, Section: ".text", Type: "R_X86_64_PC32", Symbol: "ext_sym", Width: 4},
				// Relocation belonging to another section overlapping address range must be filtered out!
				{Address: 0x1030, Value: 0x2000, State: core.RelocStateResolved, HasValue: true, Section: ".rodata", Type: "R_X86_64_PC32", Symbol: "other_sec", Width: 4},
			},
		},
	}

	fn := &core.Function{
		Name:    "s390x_catch",
		Address: 0x1000,
		Blocks: []core.Block{{
			ID:      1,
			Address: 0x1000,
			Instructions: []core.Instruction{{
				Kind:    core.OpCall,
				Address: 0x1000,
				Operands: []core.Operand{{
					Kind:    core.OperandConstant,
					Type:    core.ValueType{Kind: core.TypePointer, Bits: 64},
					Literal: core.EncodeLiteral(0x1234, 64),
				}},
			}},
		}},
	}
	diag := diagnoseMissingExceptionTable(art, fn)
	if diag == nil || diag.Code != "eh-table-unrecoverable" {
		t.Fatalf("big-endian s390x call literal 0x1234 failed to resolve symbol: diag=%+v", diag)
	}

	rels := regionRelocations(art, core.Region{Address: 0x1000, Size: 0x100})
	if len(rels) != 2 {
		t.Fatalf("regionRelocations returned %d relocs (%+v), want 2 (resolved-zero + unresolved in .text only)", len(rels), rels)
	}
	if rels[0].Symbol != "zero_sym" || !rels[0].IsResolved() {
		t.Fatalf("rels[0] = %+v, want resolved zero_sym", rels[0])
	}
	if rels[1].Symbol != "ext_sym" || rels[1].IsResolved() {
		t.Fatalf("rels[1] = %+v, want unresolved ext_sym", rels[1])
	}
}
