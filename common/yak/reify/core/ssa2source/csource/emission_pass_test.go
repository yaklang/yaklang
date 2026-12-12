package csource

import (
	"strings"
	"testing"
)

// A pointer consumed by integer operations triggers a second emission.
// The unrelated sum still needs its definition in the final body.
func TestIntegerViewsKeepComputedDefinition(t *testing.T) {
	text := renderControlFlow(t, `block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  v2:ptr64 = copy v1
  0x1002  v3:i64 = read_register %rsi
  0x1003  v4:i64 = constant 0x7
  0x1004  v5:i64 = add v3, v4
  0x1005  v6:i64 = and v2, v5
  0x1006  v7:i64 = or v2, v5
  0x1007  v8:i64 = xor v2, v5
  0x1008  v9:i64 = lshr v2, v5
  0x1009  v10:i64 = add v6, v7
  0x100a  v11:i64 = add v8, v9
  0x100b  v12:i64 = add v10, v11
  0x100c  return v12
`)
	if strings.Count(text, "p1 + 0x7ULL") != 1 {
		t.Fatalf("missing or repeated sum:\n%s", text)
	}
}

func TestIntegerViewsKeepHoistedDefinition(t *testing.T) {
	text := renderControlFlow(t, `block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  v2:ptr64 = copy v1
  0x1002  v3:i64 = read_register %rsi
  0x1003  v4:i64 = constant 0x7
  0x1004  branch v3 -> b2, b3
block b2 @ 0x1005
  0x1005  v5:i64 = add v3, v4
  0x1006  v6:i64 = and v2, v5
  0x1007  v7:i64 = or v2, v5
  0x1008  v8:i64 = xor v2, v5
  0x1009  v9:i64 = lshr v2, v5
  0x100a  v10:i64 = add v6, v7
  0x100b  v11:i64 = add v8, v9
  0x100c  v12:i64 = add v10, v11
  0x100d  return v12
block b3 @ 0x100e
  0x100e  v13:i64 = add v3, v4
  0x100f  v14:i64 = and v2, v13
  0x1010  v15:i64 = or v2, v13
  0x1011  v16:i64 = xor v2, v13
  0x1012  v17:i64 = lshr v2, v13
  0x1013  v18:i64 = add v14, v15
  0x1014  v19:i64 = add v16, v17
  0x1015  v20:i64 = xor v18, v19
  0x1016  return v20
`)
	pos := strings.Index(text, "p1 + 0x7ULL")
	if pos < 0 || pos >= strings.Index(text, "if (") || strings.Count(text, "p1 + 0x7ULL") != 1 {
		t.Fatalf("common sum must dominate both branches:\n%s", text)
	}
}
