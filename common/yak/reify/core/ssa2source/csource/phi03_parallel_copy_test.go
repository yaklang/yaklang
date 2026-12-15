package csource_test

import (
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa/pass"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssa2source/csource"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestPhi03CSourceRejectsCorruptPhiEdgeAndDuplicatePred(t *testing.T) {
	makeDiamond := func(t *testing.T) (*lowir2ssa.Result, *ssa.Function) {
		t.Helper()
		ir := &core.LowIR{
			Target: core.Target{OS: "linux", Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
			Frame:  core.FrameModel{StackPointer: "rsp", FramePointer: "rbp", Flags: "rflags", StackGrowth: -1},
			Registers: core.RegisterModel{
				Naming: core.RegisterNamingX86, Width: 64, Flags: "rflags", FlagsWidth: 64,
				Arguments: []string{"rdi"}, Return: "rax",
			},
			Functions: []core.Function{{
				Name:    "corrupt_phi",
				Address: 0x1000,
				Blocks: []core.Block{
					{ID: 1, Address: 0x1000, Instructions: []core.Instruction{
						{Kind: core.OpReadRegister, Address: 0x1000, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rdi", Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Results: []core.Value{{ID: 1, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}},
						{Kind: core.OpBranch, Address: 0x1004, Operands: []core.Operand{{Kind: core.OperandValue, Value: 1, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Targets: []core.BlockID{2, 3}},
					}},
					{ID: 2, Address: 0x1010, Instructions: []core.Instruction{
						{Kind: core.OpConstant, Address: 0x1010, Operands: []core.Operand{{Kind: core.OperandConstant, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}, Literal: []byte{10, 0, 0, 0, 0, 0, 0, 0}}}, Results: []core.Value{{ID: 2, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}},
						{Kind: core.OpWriteRegister, Address: 0x1012, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rax", Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}, {Kind: core.OperandValue, Value: 2, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}},
						{Kind: core.OpJump, Address: 0x1014, Targets: []core.BlockID{4}},
					}},
					{ID: 3, Address: 0x1020, Instructions: []core.Instruction{
						{Kind: core.OpConstant, Address: 0x1020, Operands: []core.Operand{{Kind: core.OperandConstant, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}, Literal: []byte{20, 0, 0, 0, 0, 0, 0, 0}}}, Results: []core.Value{{ID: 3, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}},
						{Kind: core.OpWriteRegister, Address: 0x1022, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rax", Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}, {Kind: core.OperandValue, Value: 3, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}},
						{Kind: core.OpJump, Address: 0x1024, Targets: []core.BlockID{4}},
					}},
					{ID: 4, Address: 0x1030, Instructions: []core.Instruction{
						{Kind: core.OpReadRegister, Address: 0x1030, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rax", Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Results: []core.Value{{ID: 4, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}},
						{Kind: core.OpReturn, Address: 0x1034, Operands: []core.Operand{{Kind: core.OperandValue, Value: 4, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}},
					}},
				},
			}},
		}
		res, err := lowir2ssa.Convert(context.Background(), ir,
			lowir2ssa.WithMachineModel(),
			lowir2ssa.WithLowIRPasses(pass.PassDropUnreachable, pass.PassReversePostorder),
		)
		if err != nil {
			t.Fatalf("Convert: %v", err)
		}
		var gotFn *ssa.Function
		res.Program.Funcs.ForEach(func(_ string, f *ssa.Function) bool {
			if f != nil && f.GetName() == "corrupt_phi" {
				gotFn = f
				return false
			}
			return true
		})
		if gotFn == nil {
			t.Fatal("corrupt_phi function not found")
		}
		return res, gotFn
	}

	t.Run("SingleEdgeBroadcastDisabled", func(t *testing.T) {
		res, fn := makeDiamond(t)
		defer res.Program.Close()
		b4, _ := fn.GetBasicBlockByID(fn.Blocks[3])
		v, _ := fn.GetValueById(b4.Phis[0])
		phi := v.(*ssa.Phi)
		phi.Edge = phi.Edge[:1] // Corrupt 2-pred phi down to 1 edge.

		rendered, err := csource.RenderSSAWithOptions(context.Background(), res.Program, nil, res.Machine, csource.RenderOptions{})
		if err != nil {
			t.Fatalf("RenderSSAWithOptions: %v", err)
		}
		if !rendered.Partial {
			t.Fatal("expected Partial=true on truncated PHI edge")
		}
		found := false
		for _, d := range rendered.Diagnostics {
			if d.Code == "csource-phi-edge-mismatch" {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected csource-phi-edge-mismatch diagnostic, got %+v", rendered.Diagnostics)
		}
		if !strings.Contains(rendered.Text, "__reify_unresolved_branch(") {
			t.Fatalf("expected unresolved branch call on corrupt phi edge:\n%s", rendered.Text)
		}
	})

	t.Run("DuplicatePredDiagnosed", func(t *testing.T) {
		res, fn := makeDiamond(t)
		defer res.Program.Close()
		b4, _ := fn.GetBasicBlockByID(fn.Blocks[3])
		b4.Preds = append(b4.Preds, b4.Preds[0])

		rendered, err := csource.RenderSSAWithOptions(context.Background(), res.Program, nil, res.Machine, csource.RenderOptions{})
		if err != nil {
			t.Fatalf("RenderSSAWithOptions: %v", err)
		}
		if !rendered.Partial {
			t.Fatal("expected Partial=true on duplicate predecessor")
		}
		found := false
		for _, d := range rendered.Diagnostics {
			if d.Code == "csource-phi-duplicate-pred" {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected csource-phi-duplicate-pred diagnostic, got %+v", rendered.Diagnostics)
		}
	})
}
