package csource

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestSizeParameterView(t *testing.T) {
	const ir = `block b1 @ 0x1000
  0x1000  v1:ptr64 = read_register %rdi
  0x1001  v2:ptr64 = read_register %rsi
  0x1002  v3:ptr64 = read_register %rdx
  0x1003  v4:ptr64 = call @__memcpy_chk, v1, v2, v3, v3 [call]
  0x1004  return v4`
	for _, tc := range []struct{ name, extra, want string }{
		{"size", "", "uintptr_t p2"},
		{"dereference", "v5:i64 = load v3 [read_memory]", "void *p2"},
		{"unknown call", "call @observe, v3 [call]", "void *p2"},
		{"pointer argument", "call @free, v3 [call]", "void *p2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := ir
			if tc.extra != "" {
				src = strings.Replace(src, "return v4", tc.extra+"\n  0x1005  return v4", 1)
			}
			text := renderControlFlow(t, src)
			if !strings.Contains(text, tc.want) {
				t.Fatalf("want %s:\n%s", tc.want, text)
			}
		})
	}
}

func TestByteOffsetParameterView(t *testing.T) {
	const ir = `block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  v2:ptr64 = read_register %rsi
  0x1002  v3:ptr64 = read_register %rdx
  0x1003  branch v1 -> b2, b3
block b2 @ 0x1004
  0x1004  v4:ptr64 = constant 0x8000
  0x1005  write_register %rax, v4
  0x1006  jump -> b4
block b3 @ 0x1007
  0x1007  v5:ptr64 = load v3 [read_memory]
  0x1008  write_register %rax, v5
  0x1009  jump -> b4
block b4 @ 0x100a
  0x100a  v6:ptr64 = read_register %rax
  0x100b  v7:ptr64 = add v6, v2
  0x100c  v8:i64 = constant 0x4
  0x100d  v9:ptr64 = call @memcpy, v3, v7, v8 [call]
  0x100e  return v9`
	a := &core.Artifact{Format: core.FormatELF, Image: &core.Image{Sections: []core.Section{{VirtualAddress: 0x8000, MemorySize: 256, Alloc: true}}}}
	if text := renderControlFlowIn(t, a, ir); !strings.Contains(text, "uintptr_t p1") || !strings.Contains(text, " + p1)") {
		t.Fatalf("offset into selected buffer:\n%s", text)
	}
	if text := renderControlFlow(t, ir); !strings.Contains(text, "void *p1") {
		t.Fatalf("unconfirmed base changed parameter:\n%s", text)
	}
}
