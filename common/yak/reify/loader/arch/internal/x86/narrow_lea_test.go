package x86

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestNarrowLEA(t *testing.T) {
	for _, tc := range []struct {
		name    string
		profile Profile
		code    []byte
		// A zero width requests a real address calculation.
		truncate uint16
	}{
		{"increment", Profile64(), []byte{0x8d, 0x56, 0x01}, 32},
		{"decrement", Profile64(), []byte{0x8d, 0x70, 0xff}, 32},
		{"scaled index", Profile64(), []byte{0x8d, 0x54, 0x8e, 0xff}, 32},
		{"word", Profile32(), []byte{0x66, 0x8d, 0x56, 0x01}, 16},
		{"pointer", Profile64(), []byte{0x48, 0x8d, 0x56, 0x01}, 0},
		{"load", Profile64(), []byte{0x8b, 0x56, 0x01}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ins, _, err := decodeInstruction(tc.profile, tc.code, 0x1000)
			if err != nil {
				t.Fatal(err)
			}
			l := &lifter{profile: tc.profile, values: make([]core.ValueType, 1), diagnostics: &diagnostics{}}
			l.lift(ins)
			var sum, trunc core.Value
			for _, op := range l.instructions {
				if tc.truncate != 0 {
					for _, value := range op.Results {
						if value.Type.Kind == core.TypePointer {
							t.Fatalf("narrow sum introduced a pointer: %+v", op)
						}
					}
				}
				switch op.Kind {
				case core.OpAdd:
					sum = op.Results[0]
				case core.OpTruncate:
					if op.Operands[0].Value != sum.ID {
						t.Fatal("truncation must follow the full sum")
					}
					trunc = op.Results[0]
				}
			}
			if sum.Type.Bits != tc.profile.Bits || (sum.Type.Kind == core.TypePointer) != (tc.truncate == 0) {
				t.Fatalf("sum type %+v", sum.Type)
			}
			if trunc.Type.Bits != tc.truncate {
				t.Fatalf("truncation width %d, want %d", trunc.Type.Bits, tc.truncate)
			}
		})
	}
}

func TestLEAZeroExtendsAddressAfterAddition(t *testing.T) {
	for _, tc := range []struct {
		name     string
		profile  Profile
		code     []byte
		addrBits uint16
	}{
		{"amd64", Profile64(), []byte{0x67, 0x48, 0x8d, 0x46, 0x01}, 32},
		{"386", Profile32(), []byte{0x67, 0x8d, 0x44, 0x01}, 16},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ins, _, err := decodeInstruction(tc.profile, tc.code, 0x1000)
			if err != nil {
				t.Fatal(err)
			}
			l := &lifter{profile: tc.profile, values: make([]core.ValueType, 1), diagnostics: &diagnostics{}}
			l.lift(ins)
			// An all-ones base plus one wraps to zero before widening.
			// Extending the base alone would retain a carry from the sum.
			defs := make(map[core.ValueID]core.Instruction)
			var written core.ValueID
			for _, op := range l.instructions {
				for _, r := range op.Results {
					defs[r.ID] = op
				}
				if op.Kind == core.OpWriteRegister {
					written = op.Operands[1].Value
				}
			}
			wide := defs[written]
			if wide.Kind != core.OpZeroExtend || wide.Results[0].Type.Bits != tc.profile.Bits {
				t.Fatalf("expected a zero-extended result, got %+v", wide)
			}
			low := defs[wide.Operands[0].Value]
			if low.Kind != core.OpTruncate || low.Results[0].Type.Bits != tc.addrBits ||
				defs[low.Operands[0].Value].Kind != core.OpAdd {
				t.Fatalf("expected truncation of the sum to %d bits, got %+v", tc.addrBits, low)
			}
		})
	}
}
