package reify

import (
	"encoding/binary"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestFunctionJumpTablesSkipsPLTAndKeepsTextSwitchTable(t *testing.T) {
	// Layout:
	//   .plt     VA 0x1000..0x1040 (file off 0x000, size 0x40) - executable
	//   .text    VA 0x2000..0x2080 (file off 0x040, size 0x80) - executable
	//   .rodata  VA 0x3000..0x3040 (file off 0x0c0, size 0x40) - read-only switch table
	//   .got.plt VA 0x4000..0x4040 (file off 0x100, size 0x40) - writable GOT slots pointing to PLT0
	raw := make([]byte, 0x140)
	// Switch table at .rodata 0x3000: 4 absolute code targets in .text
	targets := []uint32{0x2020, 0x2030, 0x2040, 0x2050}
	for i, target := range targets {
		binary.LittleEndian.PutUint32(raw[0x0c0+i*4:], target)
	}
	// GOT slots at .got.plt 0x4000: 4 entries all pointing to PLT0 (0x1000)
	for i := 0; i < 4; i++ {
		binary.LittleEndian.PutUint32(raw[0x100+i*4:], 0x1000)
	}

	reader, err := core.NewSliceReader("arm-plt-and-switch.elf", raw)
	require.NoError(t, err)

	artifact := &core.Artifact{
		Format: core.FormatELF,
		Target: core.Target{
			OS:           core.OSLinux,
			Architecture: core.ArchARM,
			Bits:         32,
			ByteOrder:    core.LittleEndian,
			Mode:         "thumb",
		},
		Image: &core.Image{
			ObjectType: "ET_EXEC",
			Sections: []core.Section{
				{Name: ".plt", FileOffset: 0x000, FileSize: 0x40, VirtualAddress: 0x1000, MemorySize: 0x40},
				{Name: ".text", FileOffset: 0x040, FileSize: 0x80, VirtualAddress: 0x2000, MemorySize: 0x80},
				{Name: ".rodata", FileOffset: 0x0c0, FileSize: 0x40, VirtualAddress: 0x3000, MemorySize: 0x40},
				{Name: ".got.plt", FileOffset: 0x100, FileSize: 0x40, VirtualAddress: 0x4000, MemorySize: 0x40, Writable: true},
			},
		},
		Hints: &core.BoundaryHints{
			ExecSections: []core.Region{
				{Address: 0x1000, Size: 0x40},
				{Address: 0x2000, Size: 0x80},
			},
		},
		Reader: reader,
	}

	t32 := core.ValueType{Kind: core.TypeInteger, Bits: 32}
	p32 := core.ValueType{Kind: core.TypePointer, Bits: 32}
	u32 := func(v uint64) []byte {
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], uint32(v))
		return b[:]
	}
	regs := core.RegisterModel{
		Naming:    core.RegisterNamingPlain,
		Width:     32,
		Arguments: []string{"r0", "r1", "r2", "r3"},
	}

	buildIndexedJumpFn := func(name string, addr uint64, boundary core.BoundarySource, tableBase uint64) core.Function {
		return core.Function{
			ID:       1,
			Name:     name,
			Address:  addr,
			Boundary: boundary,
			Blocks: []core.Block{
				{
					ID:      1,
					Address: addr,
					Instructions: []core.Instruction{
						{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "r0", Type: t32}}, Results: []core.Value{{ID: 1, Type: t32}}, Address: addr},
						{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: u32(2), Type: t32}}, Results: []core.Value{{ID: 2, Type: t32}}, Address: addr + 4},
						{Kind: core.OpShl, Operands: []core.Operand{{Kind: core.OperandValue, Value: 1, Type: t32}, {Kind: core.OperandValue, Value: 2, Type: t32}}, Results: []core.Value{{ID: 3, Type: t32}}, Address: addr + 8},
						{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: u32(tableBase), Type: p32}}, Results: []core.Value{{ID: 4, Type: p32}}, Address: addr + 12},
						{Kind: core.OpAdd, Operands: []core.Operand{{Kind: core.OperandValue, Value: 4, Type: p32}, {Kind: core.OperandValue, Value: 3, Type: t32}}, Results: []core.Value{{ID: 5, Type: p32}}, Address: addr + 16},
						{Kind: core.OpLoad, Operands: []core.Operand{{Kind: core.OperandValue, Value: 5, Type: p32}}, Results: []core.Value{{ID: 6, Type: p32}}, Effects: core.EffectReadMemory, Address: addr + 20},
						{Kind: core.OpJump, Operands: []core.Operand{{Kind: core.OperandValue, Value: 6, Type: p32}}, Address: addr + 24},
					},
				},
			},
		}
	}

	// 1. BoundaryPLT stub must be skipped.
	pltByBoundary := buildIndexedJumpFn("system", 0x1014, core.BoundaryPLT, 0x3000)
	require.Empty(t, functionJumpTables(artifact, regs, pltByBoundary))

	// 2. Any function living inside .plt section (even with BoundaryScan) must be skipped.
	pltBySection := buildIndexedJumpFn("sub_0x1014", 0x1014, core.BoundaryScan, 0x3000)
	require.Empty(t, functionJumpTables(artifact, regs, pltBySection))

	// 3. Real switch function in .text must still recover its jump table.
	textSwitch := buildIndexedJumpFn("dispatch", 0x2000, core.BoundarySymbol, 0x3000)
	tables := functionJumpTables(artifact, regs, textSwitch)
	require.Len(t, tables, 1)
	require.Equal(t, uint64(0x3000), tables[0].Base)
	require.Equal(t, []uint64{0x2020, 0x2030, 0x2040, 0x2050}, tables[0].Entries)
}

func TestIsPLTSectionName(t *testing.T) {
	for _, plt := range []string{".plt", ".plt.got", ".plt.sec", "__stubs", "__TEXT,__stubs", "__stub_helper", "__TEXT,__stub_helper", ".MIPS.stubs"} {
		require.True(t, isPLTSectionName(plt), "expected %q to be recognized as PLT section", plt)
	}
	for _, nonPLT := range []string{".text", ".text.hot", ".rodata", ".init", ".fini", "__TEXT,__text"} {
		require.False(t, isPLTSectionName(nonPLT), "expected %q not to be recognized as PLT section", nonPLT)
	}
}
