package csource

import (
	"strings"
	"testing"
)

func TestScaledIndexCounter(t *testing.T) {
	const body = `block b1 @ 0x1000
  0x1000  v1:ptr64 = read_register %rdi
  0x1001  v2:i64 = read_register %rsi
  0x1002  v3:i64 = read_register %rdx
  0x1003  v4:i32 = constant 0x0
  0x1004  write_register %ebx, v4
  0x1005  jump -> b2
block b2 @ 0x1006
  0x1006  v5:i64 = read_register %rbx
  0x1007  v6:ptr64 = copy v5
  0x1008  v7:ptr64 = add v6, v3
  0x1009  v8:i64 = constant 0x8
  0x100a  v9:i64 = mul v7, v8
  0x100b  v10:ptr64 = add v1, v9
  0x100c  v11:i64 = constant 0x0
  0x100d  store v10, v11 [write_memory]
  0x100e  v12:i64 = constant 0x1
  0x100f  v13:i64 = add v5, v12
  0x1010  write_register %rbx, v13
  0x1011  v14:i64 = intrinsic @flags.cmp, v13, v2
  0x1012  v15:i1 = intrinsic @cond.b, v14
  0x1013  branch v15 -> b2, b3
block b3 @ 0x1014
  0x1014  return`
	text := renderControlFlow(t, body)
	if !strings.Contains(text, " + p2)] = 0") || strings.Contains(text, "(uint64_t)(") {
		t.Errorf("integer index retained pointer casts:\n%s", text)
	}
	// Two accesses share the scaled sum i + 2*i.
	triple := strings.Replace(body, "v7:ptr64 = add v6, v3", `v16:i64 = constant 0x2
  0x1008  v17:i64 = mul v5, v16
  0x1008  v7:ptr64 = add v6, v17`, 1)
	triple = strings.Replace(triple, "v12:i64 = constant", `v18:i64 = mul v7, v8
  0x100e  v19:ptr64 = add v1, v18
  0x100e  v20:ptr64 = add v19, v8
  0x100e  store v20, v11 [write_memory]
  0x100e  v12:i64 = constant`, 1)
	if src := renderControlFlow(t, triple); strings.Contains(src, "(uint64_t)(") || strings.Count(src, " * 0x2ULL") != 2 {
		t.Errorf("composite index gained pointer arithmetic:\n%s", src)
	}
	// A pointer supplied by the caller is not a zero-based index.
	pointer := strings.Replace(body, "v4:i32 = constant 0x0", "v4:ptr64 = read_register %rcx", 1)
	pointer = strings.Replace(pointer, "%ebx, v4", "%rbx, v4", 1)
	if text := renderControlFlow(t, pointer); !strings.Contains(text, "void *v") || !strings.Contains(text, "(uint64_t)(") {
		t.Errorf("lost the incoming pointer:\n%s", text)
	}
}
