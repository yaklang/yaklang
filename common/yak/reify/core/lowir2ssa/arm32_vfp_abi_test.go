package lowir2ssa

import (
	"context"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func arm32Facts() core.ArchFacts {
	return core.ArchFacts{
		Registers: core.RegisterModel{
			Naming:     core.RegisterNamingPlain,
			Width:      32,
			Flags:      "cpsr",
			FlagsWidth: 32,
			Arguments:  []string{"r0", "r1", "r2", "r3"},
			Return:     "r0",
		},
		Frame: core.FrameModel{
			StackPointer:  "sp",
			FramePointer:  "r11",
			ReturnAddress: "lr",
			Flags:         "cpsr",
			StackGrowth:   -1,
		},
	}
}

func convertSingleARM32(t *testing.T, fn core.Function) *ssa.Function {
	t.Helper()
	facts := arm32Facts()
	ir := &core.LowIR{
		Target:    core.Target{Architecture: core.ArchARM, Bits: 32, ByteOrder: core.LittleEndian},
		Frame:     facts.Frame,
		Registers: facts.Registers,
		Functions: []core.Function{fn},
	}
	res, err := Convert(context.Background(), ir)
	if err != nil {
		t.Fatalf("Convert failed: %v", err)
	}
	got, ok := res.Program.Funcs.Get(fn.Name)
	if !ok || got == nil {
		t.Fatalf("expected converted function %q", fn.Name)
	}
	return got
}

func TestARM32HardFloatAndSoftFPABI(t *testing.T) {
	f32 := core.ValueType{Kind: core.TypeFloat, Bits: 32}
	f64 := core.ValueType{Kind: core.TypeFloat, Bits: 64}
	i32 := core.ValueType{Kind: core.TypeInteger, Bits: 32}

	t.Run("hardfloat_f32_from_i32", func(t *testing.T) {
		fn := core.Function{
			Name:    "from_int",
			Address: 0x1000,
			Blocks: []core.Block{{
				ID:      1,
				Address: 0x1000,
				Instructions: []core.Instruction{
					{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "r0", Type: i32}}, Results: []core.Value{{ID: 1, Type: i32}}},
					{Kind: core.OpIntrinsic, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "fp.cvt.from_si"}, {Kind: core.OperandValue, Value: 1, Type: i32}}, Results: []core.Value{{ID: 2, Type: f32}}},
					{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "s0", Type: f32}, {Kind: core.OperandValue, Value: 2, Type: f32}}},
					{Kind: core.OpReturn},
				},
			}},
		}
		got := convertSingleARM32(t, fn)
		rets := explicitReturns(got)
		if len(rets) != 1 || !isFloatSSAType(rets[0].GetType()) || rets[0].GetType().String() != "f32" {
			t.Fatalf("expected f32 return, got %+v", rets)
		}
	})

	t.Run("hardfloat_i32_from_two_f32", func(t *testing.T) {
		fn := core.Function{
			Name:    "cmp_f32",
			Address: 0x1020,
			Blocks: []core.Block{{
				ID:      1,
				Address: 0x1020,
				Instructions: []core.Instruction{
					{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "s0", Type: f32}}, Results: []core.Value{{ID: 1, Type: f32}}},
					{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "s1", Type: f32}}, Results: []core.Value{{ID: 2, Type: f32}}},
					{Kind: core.OpIntrinsic, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "flags.arm64_fcmp"}, {Kind: core.OperandValue, Value: 1, Type: f32}, {Kind: core.OperandValue, Value: 2, Type: f32}}, Results: []core.Value{{ID: 3, Type: i32}}},
					{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "r0", Type: i32}, {Kind: core.OperandValue, Value: 3, Type: i32}}},
					{Kind: core.OpReturn},
				},
			}},
		}
		got := convertSingleARM32(t, fn)
		if len(got.Params) != 2 {
			t.Fatalf("params = %d, want 2", len(got.Params))
		}
		for i, pid := range got.Params {
			pv, ok := got.GetValueById(pid)
			if !ok || !isFloatSSAType(pv.GetType()) {
				t.Fatalf("param %d = %v, want float", i, pv)
			}
		}
		rets := explicitReturns(got)
		if len(rets) != 1 || isFloatSSAType(rets[0].GetType()) {
			t.Fatalf("expected integer return, got %+v", rets)
		}
	})

	t.Run("hardfloat_f64_add", func(t *testing.T) {
		fn := core.Function{
			Name:    "add_f64",
			Address: 0x1040,
			Blocks: []core.Block{{
				ID:      1,
				Address: 0x1040,
				Instructions: []core.Instruction{
					{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "d0", Type: f64}}, Results: []core.Value{{ID: 1, Type: f64}}},
					{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "d1", Type: f64}}, Results: []core.Value{{ID: 2, Type: f64}}},
					{Kind: core.OpAdd, Operands: []core.Operand{{Kind: core.OperandValue, Value: 1, Type: f64}, {Kind: core.OperandValue, Value: 2, Type: f64}}, Results: []core.Value{{ID: 3, Type: f64}}},
					{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "d0", Type: f64}, {Kind: core.OperandValue, Value: 3, Type: f64}}},
					{Kind: core.OpReturn},
				},
			}},
		}
		got := convertSingleARM32(t, fn)
		if len(got.Params) != 2 {
			t.Fatalf("params = %d, want 2", len(got.Params))
		}
		rets := explicitReturns(got)
		if len(rets) != 1 || !isFloatSSAType(rets[0].GetType()) || rets[0].GetType().String() != "f64" {
			t.Fatalf("expected f64 return, got %+v", rets)
		}
	})

	t.Run("softfp_preserves_r0_abi", func(t *testing.T) {
		fn := core.Function{
			Name:    "softfp_cvt",
			Address: 0x1060,
			Blocks: []core.Block{{
				ID:      1,
				Address: 0x1060,
				Instructions: []core.Instruction{
					{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "r0", Type: i32}}, Results: []core.Value{{ID: 1, Type: i32}}},
					{Kind: core.OpIntrinsic, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "fp.from_bits"}, {Kind: core.OperandValue, Value: 1, Type: i32}}, Results: []core.Value{{ID: 2, Type: f32}}},
					{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "s0", Type: f32}, {Kind: core.OperandValue, Value: 2, Type: f32}}},
					{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "s0", Type: f32}}, Results: []core.Value{{ID: 3, Type: f32}}},
					{Kind: core.OpIntrinsic, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "fp.to_bits"}, {Kind: core.OperandValue, Value: 3, Type: f32}}, Results: []core.Value{{ID: 4, Type: i32}}},
					{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "r0", Type: i32}, {Kind: core.OperandValue, Value: 4, Type: i32}}},
					{Kind: core.OpReturn},
				},
			}},
		}
		got := convertSingleARM32(t, fn)
		rets := explicitReturns(got)
		if len(rets) != 1 || isFloatSSAType(rets[0].GetType()) {
			t.Fatalf("softfp expected integer return, got %+v", rets)
		}
	})
}
