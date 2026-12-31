package asm2lowir_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/asm2lowir"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	sym "github.com/yaklang/yaklang/common/yak/reify/core/symbol"
	"github.com/yaklang/yaklang/common/yak/reify/loader/arch/arm64"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func encodeARM64Branch(pc, target uint64) uint32 {
	imm26 := int32(int64(target-pc) >> 2)
	return 0x14000000 | (uint32(imm26) & 0x03ffffff)
}

func TestARM64MachOStubTailCallStaysNamedCall(t *testing.T) {
	const (
		textAddr  = uint64(0x100003d00)
		stubsAddr = uint64(0x100003f00)
		textOff   = uint64(0x0)
		stubsOff  = uint64(0x200)
	)
	buf := make([]byte, 0x300)

	// Three caller functions in __TEXT,__text, each tail-jumping into __TEXT,__stubs:
	//   0x100003d00 vuln_format_string: b 0x100003f00 (_printf stub)
	//   0x100003d04 my_free_wrapper:    b 0x100003f0c (_free stub)
	//   0x100003d08 cpp_delete_tail:    b 0x100003f18 (__ZdlPv stub)
	binary.LittleEndian.PutUint32(buf[textOff+0:], encodeARM64Branch(textAddr+0, stubsAddr+0))
	binary.LittleEndian.PutUint32(buf[textOff+4:], encodeARM64Branch(textAddr+4, stubsAddr+12))
	binary.LittleEndian.PutUint32(buf[textOff+8:], encodeARM64Branch(textAddr+8, stubsAddr+24))

	// Populate three 12-byte ARM64 Mach-O __stubs trampolines:
	//   adrp x16, #0; ldr x16, [x16, #off]; br x16
	for i := 0; i < 3; i++ {
		off := stubsOff + uint64(i*12)
		binary.LittleEndian.PutUint32(buf[off+0:], 0x90000010)               // adrp x16, page
		binary.LittleEndian.PutUint32(buf[off+4:], 0xf9400210|uint32(i<<10)) // ldr x16, [x16, #i*8]
		binary.LittleEndian.PutUint32(buf[off+8:], 0xd61f0200)               // br x16
	}

	reader, err := core.NewByteReader("macho-arm64-tailcall", bytes.NewReader(buf), int64(len(buf)))
	if err != nil {
		t.Fatal(err)
	}
	artifact := &core.Artifact{
		Kind:   core.KindNative,
		Format: core.FormatMachO,
		Target: core.Target{
			OS:           core.OSDarwin,
			Architecture: core.ArchARM64,
			Bits:         64,
			ByteOrder:    core.LittleEndian,
			ABI:          "macho",
		},
		Parser: arm64.Parser{},
		Reader: reader,
		Image: &core.Image{
			Base: 0x100000000,
			Sections: []core.Section{
				{Name: "__TEXT,__text", FileOffset: textOff, FileSize: 12, VirtualAddress: textAddr, MemorySize: 12, Flags: 0x6, Alloc: true},
				{Name: "__TEXT,__stubs", FileOffset: stubsOff, FileSize: 36, VirtualAddress: stubsAddr, MemorySize: 36, Flags: 0x6, Alloc: true},
			},
			Symbols: []sym.Symbol{
				{Name: "vuln_format_string", Address: textAddr + 0, Size: 4, Kind: sym.SymbolFunction},
				{Name: "my_free_wrapper", Address: textAddr + 4, Size: 4, Kind: sym.SymbolFunction},
				{Name: "cpp_delete_tail", Address: textAddr + 8, Size: 4, Kind: sym.SymbolFunction},
				{Name: "printf", Address: stubsAddr + 0, Size: 12, Kind: sym.SymbolFunction, Imported: true},
				{Name: "free", Address: stubsAddr + 12, Size: 12, Kind: sym.SymbolFunction, Imported: true},
				{Name: "_ZdlPv", Address: stubsAddr + 24, Size: 12, Kind: sym.SymbolFunction, Imported: true},
			},
		},
		Hints: &core.BoundaryHints{
			ExecSections: []core.Region{
				{Address: textAddr, Offset: textOff, Size: 12},
				{Address: stubsAddr, Offset: stubsOff, Size: 36},
			},
			PLTTargets: []core.PLTEntry{
				{Address: stubsAddr + 0, Name: "printf"},
				{Address: stubsAddr + 12, Name: "free"},
				{Address: stubsAddr + 24, Name: "_ZdlPv"},
			},
		},
	}

	cases := []struct {
		fnName     string
		wantCallee string
	}{
		{"vuln_format_string", "printf"},
		{"my_free_wrapper", "free"},
		{"cpp_delete_tail", "_ZdlPv"},
	}

	for _, tc := range cases {
		t.Run(tc.fnName, func(t *testing.T) {
			parsed, err := asm2lowir.Parse(context.Background(), artifact, asm2lowir.WithFunction(tc.fnName))
			if err != nil {
				t.Fatalf("Parse(%s) failed: %v", tc.fnName, err)
			}
			if len(parsed.IR.Functions) != 1 {
				t.Fatalf("expected 1 function, got %d", len(parsed.IR.Functions))
			}
			fn := parsed.IR.Functions[0]
			if len(fn.Blocks) != 1 {
				t.Fatalf("expected 1 block (no inlined __stubs trampoline), got %d blocks", len(fn.Blocks))
			}
			last := fn.Blocks[0].Instructions[len(fn.Blocks[0].Instructions)-1]
			if last.Kind != core.OpJump || len(last.Operands) != 1 || last.Operands[0].Kind != core.OperandSymbol || last.Operands[0].Name != tc.wantCallee {
				t.Fatalf("tail jump = %+v, want OpJump to symbol %q", last, tc.wantCallee)
			}

			conv, err := lowir2ssa.Convert(context.Background(), parsed.IR, lowir2ssa.WithProgramCache(ssa.ProgramCacheMemory))
			if err != nil {
				t.Fatalf("Convert(%s) failed: %v", tc.fnName, err)
			}
			defer conv.Program.Close()

			foundNamedCall := false
			conv.Program.EachFunction(func(sf *ssa.Function) {
				if sf == nil || sf.GetName() != tc.fnName {
					return
				}
				for _, bid := range sf.Blocks {
					blk, _ := sf.GetBasicBlockByID(bid)
					for _, iid := range blk.Insts {
						inst, ok := sf.GetInstructionById(iid)
						if !ok {
							continue
						}
						call, ok := inst.(*ssa.Call)
						if !ok {
							continue
						}
						m, ok := sf.GetValueById(call.Method)
						if ok && m != nil && m.GetName() == tc.wantCallee && len(call.Args) >= 1 {
							foundNamedCall = true
						}
					}
				}
			})
			if !foundNamedCall {
				t.Fatalf("expected named tail call %q with >=1 arg in SSA:\n%s", tc.wantCallee, lowir2ssa.Text(conv.Program))
			}
		})
	}
}
