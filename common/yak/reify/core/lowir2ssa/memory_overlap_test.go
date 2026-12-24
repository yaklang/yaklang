package lowir2ssa

import (
	"strings"
	"testing"
)

func TestMemoryStoreOverlap(t *testing.T) {
	const frame = "v1:ptr64 = read_register %rsp\n  0x1000  v2:i64 = constant 0x20\n  0x1000  v3:ptr64 = sub v1, v2"
	const global = "v3:ptr64 = constant 0x8000"
	for _, tc := range []struct {
		name, start, next string
		forward           bool
	}{
		{"frame tail", frame, "v6:ptr64 = add v3, v5", false},
		{"frame head", frame, "v6:ptr64 = sub v3, v5", false},
		{"frame adjacent", frame, "v6:ptr64 = sub v3, v2", true},
		{"global tail", global, "v6:ptr64 = constant 0x8004", false},
		{"global head", global, "v6:ptr64 = constant 0x7ffc", false},
		{"global adjacent", global, "v6:ptr64 = constant 0x8008", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text, _, _ := convertAndRender(t, x86Header+`function update @ 0x1000
block b1 @ 0x1000
  0x1000  `+tc.start+`
  0x1001  v4:i64 = constant 0x7
  0x1002  store v3, v4 [write_memory]
  0x1003  v5:i64 = constant 0x4
  0x1004  `+tc.next+`
  0x1005  store v6, v5 [write_memory]
  0x1006  v7:i64 = load v3 [read_memory]
  0x1007  return v7
`)
			if !strings.Contains(text, "ret <i64>") || strings.Contains(text, "ret <i64> 7") != tc.forward {
				t.Fatalf("forward=%v:\n%s", tc.forward, text)
			}
		})
	}
}

func TestMemoryReloadWidth(t *testing.T) {
	for _, tc := range []struct {
		store, load string
		forward     bool
	}{
		{"i8", "i64", false},
		{"i64", "i8", true},
	} {
		t.Run(tc.store+" to "+tc.load, func(t *testing.T) {
			text, _, _ := convertAndRender(t, x86Header+`function update @ 0x1000
block b1 @ 0x1000
  0x1000  v1:ptr64 = read_register %rdi
  0x1001  v2:`+tc.store+` = constant 0x7
  0x1002  store v1, v2 [write_memory]
  0x1003  v3:`+tc.load+` = load v1 [read_memory]
  0x1004  return v3
`)
			got := strings.Contains(text, "ret <"+tc.load+"> 7")
			if !strings.Contains(text, "ret <"+tc.load+">") || got != tc.forward {
				t.Fatalf("forward=%v load reused a different width:\n%s", tc.forward, text)
			}
		})
	}
}
