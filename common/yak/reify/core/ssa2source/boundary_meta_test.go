package ssa2source_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssa2source"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

func TestBoundaryMetadataPreservesFunctionDisplayNameAcrossSSAIRAndSource(t *testing.T) {
	t32 := core.ValueType{Kind: core.TypeInteger, Bits: 32}
	u32 := func(v uint64) []byte {
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], uint32(v))
		return b[:]
	}

	ir := &core.LowIR{
		Target: core.Target{
			OS:           core.OSLinux,
			Architecture: core.ArchARM,
			Bits:         32,
			ByteOrder:    core.LittleEndian,
		},
		Registers: core.RegisterModel{
			Naming:    core.RegisterNamingPlain,
			Width:     32,
			Arguments: []string{"r0", "r1", "r2", "r3"},
			Return:    "r0",
		},
		Frame: core.FrameModel{
			StackPointer: "sp",
			FramePointer: "fp",
			StackGrowth:  -1,
		},
		Functions: []core.Function{
			{
				ID:           1,
				Name:         "system",
				Address:      0x1014,
				Size:         12,
				Boundary:     core.BoundaryPLT,
				FrameCleanup: true,
				Blocks: []core.Block{
					{
						ID:      1,
						Address: 0x1014,
						Instructions: []core.Instruction{
							{Kind: core.OpReturn, Address: 0x1014},
						},
					},
				},
			},
			{
				ID:           2,
				Name:         "run_cmd",
				Address:      0x2000,
				Size:         16,
				Boundary:     core.BoundarySymbol,
				FrameCleanup: true,
				Blocks: []core.Block{
					{
						ID:      1,
						Address: 0x2000,
						Instructions: []core.Instruction{
							{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: u32(0), Type: t32}}, Results: []core.Value{{ID: 1, Type: t32}}, Address: 0x2000},
							{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "r0", Type: t32}, {Kind: core.OperandValue, Value: 1, Type: t32}}, Address: 0x2004},
							{Kind: core.OpCall, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "system"}}, Address: 0x2008},
							{Kind: core.OpReturn, Address: 0x200c},
						},
					},
				},
			},
		},
	}

	converted, err := lowir2ssa.Convert(context.Background(), ir, lowir2ssa.WithMachineModel())
	require.NoError(t, err)
	defer converted.Program.Close()

	// 1. Both PLT and normal functions retain real display names in VerboseName & DisasmValue.
	var systemFn, runCmdFn *ssa.Function
	converted.Program.Funcs.ForEach(func(_ string, fn *ssa.Function) bool {
		switch fn.GetName() {
		case "system":
			systemFn = fn
		case "run_cmd":
			runCmdFn = fn
		}
		return true
	})
	require.NotNil(t, systemFn)
	require.NotNil(t, runCmdFn)

	require.Equal(t, "system", systemFn.GetVerboseName())
	require.Equal(t, "Function-system", ssa.LineDisASM(systemFn))
	require.Contains(t, systemFn.GetBoundaryMeta(), "boundary: plt")

	require.Equal(t, "run_cmd", runCmdFn.GetVerboseName())
	require.Equal(t, "Function-run_cmd", ssa.LineDisASM(runCmdFn))
	require.Contains(t, runCmdFn.GetBoundaryMeta(), "boundary: symbol")

	// 2. ssadb.IrCode round-trip preserves both real display name and boundary metadata.
	irRow := &ssadb.IrCode{CodeID: systemFn.GetId()}
	require.NoError(t, ssa.Instruction2IrCode(systemFn, irRow))
	require.Equal(t, "system", irRow.Name)
	require.Equal(t, "system", irRow.VerboseName)
	reloaded := converted.Program.NewFunction("placeholder")
	converted.Program.Cache.IrCodeToInstruction(reloaded, irRow, converted.Program.Cache)
	require.Equal(t, "system", reloaded.GetName())
	require.Equal(t, "system", reloaded.GetVerboseName())
	require.Equal(t, "Function-system", ssa.LineDisASM(reloaded))
	require.Contains(t, reloaded.GetBoundaryMeta(), "boundary: plt")

	// Backwards compatibility: legacy function storing "boundary: ..." in VerboseName.
	legacy := converted.Program.NewFunction("legacy_plt")
	legacy.SetVerboseName("boundary: plt;frame-cleanup")
	require.Equal(t, "boundary: plt;frame-cleanup", legacy.GetBoundaryMeta())

	// 3. SSAIR text keeps "; boundary: ..." annotations.
	ssair := lowir2ssa.Text(converted.Program)
	require.Contains(t, ssair, "; boundary: plt")
	require.Contains(t, ssair, "; boundary: symbol")

	// 4. ssa2source.RenderFunctionTo keeps "// boundary: symbol" on run_cmd and skips PLT stub body.
	var runCmdSrc, pltSrc bytes.Buffer
	require.NoError(t, ssa2source.RenderFunctionTo(&runCmdSrc, runCmdFn))
	require.Contains(t, runCmdSrc.String(), "// boundary: symbol")
	require.Contains(t, runCmdSrc.String(), "run_cmd(")

	require.NoError(t, ssa2source.RenderFunctionTo(&pltSrc, systemFn))
	require.Empty(t, pltSrc.String(), "PLT stub must not be rendered as a source function body")

	// 5. Full ssa2source.Render (csource emitter) also skips the PLT stub while emitting run_cmd.
	rendered, err := ssa2source.Render(context.Background(), converted.Program, nil, converted.Machine)
	require.NoError(t, err)
	require.Contains(t, rendered, "run_cmd")
	require.NotContains(t, rendered, "reify_system(")
}
