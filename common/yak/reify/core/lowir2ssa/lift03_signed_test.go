package lowir2ssa

import (
	"math"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestLift03OrderedBinaryFoldsGuards(t *testing.T) {
	zero := ssa.NewConst(int64(0))
	neg1 := ssa.NewConst(int64(-1))
	ten := ssa.NewConst(int64(10))

	// Div/Mod by zero MUST NEVER fold to 0 (both signed and unsigned).
	for _, signed := range []bool{false, true} {
		for _, op := range []ssa.BinaryOpcode{ssa.OpDiv, ssa.OpMod} {
			for _, width := range []uint16{8, 16, 32, 64} {
				if v, ok := orderedBinaryFolds(op, signed, ten, zero, width); ok {
					t.Fatalf("div/mod by zero folded! op=%v signed=%v w=%d -> %d", op, signed, width, v)
				}
			}
		}
	}

	// Signed INT_MIN / -1 and INT_MIN % -1 MUST NOT fold at ANY width (8/16/32/64).
	mins := map[uint16]int64{8: -128, 16: -32768, 32: -2147483648, 64: math.MinInt64}
	for width, minV := range mins {
		cMin := ssa.NewConst(minV)
		for _, op := range []ssa.BinaryOpcode{ssa.OpDiv, ssa.OpMod} {
			if v, ok := orderedBinaryFolds(op, true, cMin, neg1, width); ok {
				t.Fatalf("INT_MIN/-1 folded at w=%d op=%v -> %d", width, op, v)
			}
		}
	}

	// Out-of-width shifts MUST NOT fold.
	for _, width := range []uint16{8, 16, 32, 64} {
		cW := ssa.NewConst(int64(width))
		for _, signed := range []bool{false, true} {
			if v, ok := orderedBinaryFolds(ssa.OpShr, signed, ten, cW, width); ok {
				t.Fatalf("out-of-width shr folded at w=%d signed=%v -> %d", width, signed, v)
			}
		}
	}

	// Valid in-range folds still work accurately.
	if v, ok := orderedBinaryFolds(ssa.OpDiv, true, ssa.NewConst(int64(-7)), ssa.NewConst(int64(3)), 8); !ok || v != -2 {
		t.Fatalf("(-7)/3 8-bit signed fold = (%d,%v), want (-2,true)", v, ok)
	}
	if v, ok := orderedBinaryFolds(ssa.OpMod, true, ssa.NewConst(int64(-7)), ssa.NewConst(int64(3)), 8); !ok || v != -1 {
		t.Fatalf("(-7)%%3 8-bit signed fold = (%d,%v), want (-1,true)", v, ok)
	}

	// Unsigned truncation must NOT sign-extend high bit.
	if got := truncateUnsigned(0x80, 8); got != 0x80 {
		t.Fatalf("truncateUnsigned(0x80, 8) = %d, want 128", got)
	}
	if got := truncateUnsigned(0xffffffff, 32); got != 0xffffffff {
		t.Fatalf("truncateUnsigned(0xffffffff, 32) = %d, want 4294967295", got)
	}
}
