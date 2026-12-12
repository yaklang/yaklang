package csource

import (
	"strings"
	"testing"
)

// The repeated call arguments force a saved copy of the masked product.
// Its displacement must use that copy, even if the address was cached.
func TestNamedTruncatedAddress(t *testing.T) {
	text := renderControlFlow(t, `block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  v2:i64 = constant 0x12345
  0x1002  v3:i64 = mul v1, v2
  0x1003  v4:i32 = trunc v3
  0x1004  v5:i64 = zext v4
  0x1005  v6:ptr64 = copy v5
  0x1006  v7:i64 = constant 0x9
  0x1007  v8:ptr64 = add v6, v7
  0x1008  call @consume, v5, v5, v5, v8 [call]
  0x1009  return v5`)
	if strings.Count(text, "0x12345") != 1 || strings.Count(text, "0xffffffffULL") != 1 || !strings.Contains(text, " + 0x9") {
		t.Fatalf("expected one masked address and a displaced use:\n%s", text)
	}
}
