package lowir2ssa

import (
	"strings"
	"testing"
)

func TestPostCallMemory(t *testing.T) {
	const frame = "0x1000  v1:i64 = read_register %rsp\n  0x1000  v2:i64 = constant 0x18\n  0x1000  v3:ptr64 = sub v1, v2"
	for _, tc := range []struct {
		name, address, call string
		reload              bool
	}{
		{"pointee", "0x1000  v3:i64 = read_register %rdi", "call @modify, v3 [call]", true},
		{"global", "0x1000  v3:i64 = constant 0x8000", "call @modify [call]", true},
		{"local", frame, "call @modify [call]", false},
		{"escaped", frame, "call @modify, v3 [call]", true},
		{"retained", frame, "call @save, v3 [call]\n  0x1003  store v3, v4 [write_memory]\n  0x1003  call @modify [call]", true},
		{"published", frame, "v8:i64 = constant 0x8000\n  0x1003  store v8, v3 [write_memory]\n  0x1003  call @modify [call]", true},
		{"other", frame, "v7:ptr64 = sub v3, v2\n  0x1003  call @modify, v7 [call]", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text, _, _ := convertAndRender(t, x86Header+`function change @ 0x1000
block b1 @ 0x1000
  `+tc.address+`
  0x1001  v4:i64 = constant 0x7
  0x1002  store v3, v4 [write_memory]
  0x1003  `+tc.call+`
  0x1004  v5:i64 = load v3 [read_memory]
  0x1005  return v5
`)
			if !strings.Contains(text, "ret <i64>") || strings.Contains(text, "ret <i64> 7") == tc.reload {
				t.Errorf("reload=%v:\n%s", tc.reload, text)
			}
		})
	}
}
