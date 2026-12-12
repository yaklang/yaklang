package lowir2ssa

import (
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
)

func TestVectorMoveRejectsUnknownBytes(t *testing.T) {
	const load = "  0x1001  v2:i128 = intrinsic @x86.movdqu, %xmm0, v1\n"
	for _, tc := range []struct {
		name string
		body string
	}{
		{"no source", ""},
		{"narrow source", "  0x1001  v2:i64 = intrinsic @x86.movdqu, %xmm0, v1\n"},
		{"non-pointer", "  0x1001  v2:i64 = constant 0x7\n  0x1001  v3:i128 = intrinsic @x86.movups, %xmm0, v2\n"},
		{"other register", "  0x1001  v2:i128 = intrinsic @x86.movdqu, %xmm1, v1\n"},
		{"call", load + "  0x1002  call @overwrite [call]\n"},
		{"unknown operation", load + "  0x1002  intrinsic @x86.shuffle, %xmm0, %xmm2\n"},
		{"different block", load + "  0x1002  jump -> b2\nblock b2 @ 0x1003\n"},
		{"partial write", load + "  0x1002  v3:i64 = constant 0x7\n  0x1002  write_register %xmm0, v3\n"},
		{"different xor inputs", "  0x1001  v2:i128 = read_register %xmm0\n  0x1001  v3:i128 = read_register %xmm1\n  0x1001  v4:i128 = xor v2, v3\n  0x1001  write_register %xmm0, v4\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ir, err := lowirtext.Parse(x86Header + `function unknown @ 0x1000
block b1 @ 0x1000
  0x1000  v1:ptr64 = read_register %rdi
` + tc.body + `  0x1003  intrinsic @x86.movups, v1, %xmm0
  0x1004  return
`)
			if err != nil {
				t.Fatal(err)
			}
			res, err := Convert(context.Background(), ir, WithMachineModel())
			if err != nil {
				t.Fatal(err)
			}
			for _, effects := range res.Machine.Effects {
				for _, fx := range effects {
					if fx.Bytes != nil {
						t.Fatalf("invented vector contents: %+v", fx)
					}
				}
			}
		})
	}
}

func TestVectorStoreInvalidatesOverlappingScalar(t *testing.T) {
	for _, tc := range []struct {
		address string
		forward bool
	}{{"0x8000", false}, {"0x8008", false}, {"0x8010", true}} {
		t.Run(tc.address, func(t *testing.T) {
			text, _, _ := convertAndRender(t, x86Header+`function update @ 0x1000
block b1 @ 0x1000
  0x1000  v1:ptr64 = constant 0x8000
  0x1001  v2:ptr64 = constant `+tc.address+`
  0x1002  v3:i64 = constant 0x7
  0x1003  store v2, v3 [write_memory]
  0x1004  intrinsic @x86.movups, v1, %xmm0
  0x1005  v4:i64 = load v2 [read_memory]
  0x1006  return v4
`)
			if !strings.Contains(text, "ret <i64>") || strings.Contains(text, "ret <i64> 7") != tc.forward {
				t.Fatalf("incorrect scalar forwarding after a vector write:\n%s", text)
			}
		})
	}
}
