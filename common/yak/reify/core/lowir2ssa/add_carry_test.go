package lowir2ssa

import (
	"context"
	"fmt"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestX86AddCarryConditions(t *testing.T) {
	for _, bits := range []uint{8, 16, 32, 64} {
		max := uint64(1)<<bits - 1
		for _, pair := range [][2]uint64{
			{0, 0}, {max, 0}, {max, 1}, {max, max}, {max >> 1, 1},
		} {
			a, b := pair[0], pair[1]
			carry := a > max-b
			zero := (a+b)&max == 0
			text := fmt.Sprintf(x86Header+`function carry @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i%[1]d = constant 0x%[2]x
  0x1001  v2:i%[1]d = constant 0x%[3]x
  0x1002  v3:i%[1]d = add v1, v2
  0x1003  v4:i64 = intrinsic @flags.add, v1, v2, v3
  0x1004  v5:i1 = intrinsic @cond.b, v4
  0x1005  v6:i1 = intrinsic @cond.ae, v4
  0x1006  v7:i1 = intrinsic @cond.be, v4
  0x1007  v8:i1 = intrinsic @cond.a, v4
  0x1008  v9:i1 = intrinsic @cond.c, v4
  0x1009  v10:i1 = intrinsic @cond.nc, v4
  0x100a  v11:i1 = intrinsic @cond.e, v4
  0x100b  return v5, v6, v7, v8, v9, v10, v11`, bits, a, b)
			ir, err := lowirtext.Parse(text)
			if err != nil {
				t.Fatal(err)
			}
			res, err := Convert(context.Background(), ir)
			if err != nil {
				t.Fatal(err)
			}
			values := explicitReturns(res.Program.GetFunction("carry", ""))
			want := []bool{carry, !carry, carry || zero, !carry && !zero, carry, !carry, zero}
			if len(values) != len(want) {
				t.Fatalf("missing conditions:\n%s", Text(res.Program))
			}
			for i, v := range values {
				got, ok := ssa.ToConstInst(v)
				if !ok || got.GetRawValue() != want[i] {
					t.Errorf("i%d %#x + %#x, %s: got %v, want %t", bits, a, b, []string{"b", "ae", "be", "a", "c", "nc", "e"}[i], v, want[i])
				}
			}
		}
	}
}
