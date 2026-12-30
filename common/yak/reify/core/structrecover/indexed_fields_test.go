package structrecover

import (
	"fmt"
	"strings"
	"testing"
)

func TestIndexedMemberIsNotAnEmbeddedRecord(t *testing.T) {
	for _, tc := range []struct {
		name   string
		offset int
		stride int
		buffer bool
	}{
		{"same_field", 8, 8, true},
		{"mixed_fields", 16, 8, false},
		{"partial_stride", 8, 4, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ir := fmt.Sprintf(`target: linux/amd64 (64-bit, little-endian)
registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi,rsi,rdx,rcx return=rax
function probe @ 0x1000
block b1 @ 0x1000
  0x1000  v1:ptr64 = read_register %%rdi
  0x1001  v2:i64 = read_register %%rsi
  0x1002  v3:i64 = load v1 [read_memory]
  0x1003  v4:i64 = constant 0x8
  0x1004  v5:ptr64 = add v1, v4
  0x1005  v6:ptr64 = load v5 [read_memory]
  0x1006  write_register %%rax, v6
  0x1007  branch v3 -> b2, b3
block b2 @ 0x1008
  0x1008  v7:i64 = constant 0x%x
  0x1009  v8:ptr64 = add v1, v7
  0x100a  v9:ptr64 = load v8 [read_memory]
  0x100b  write_register %%rax, v9
  0x100c  jump -> b3
block b3 @ 0x100d
  0x100d  v10:ptr64 = read_register %%rax
  0x100e  v11:i64 = constant 0x%x
  0x100f  v12:i64 = mul v2, v11
  0x1010  v13:ptr64 = add v10, v12
  0x1011  v14:ptr64 = load v13 [read_memory]
  0x1012  call @free, v14 [call]
  0x1013  return v3`, tc.offset, tc.stride)
			layouts, _ := recoverFixture(t, fixture{LowIR: strings.Split(ir, "\n")})
			for _, layout := range layouts {
				if len(layout.Fields) < 2 || layout.Fields[1].Offset != 8 {
					continue
				}
				if (layout.Fields[1].Kind == KindPointer) != tc.buffer {
					t.Errorf("wrong buffer field: %s", describe(layouts))
				}
				if tc.buffer && (layout.Fields[0].Kind == KindPointer || len(layouts) != 1) {
					t.Errorf("array element changed owner: %s", describe(layouts))
				}
				return
			}
			t.Fatalf("record missing: %s", describe(layouts))
		})
	}
}
