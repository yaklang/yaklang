package csource

import (
	"strings"
	"testing"
)

func TestLoopByteDistance(t *testing.T) {
	const body = `block b1 @ 0x1000
  0x1000  v1:ptr64 = read_register %rdi
  0x1001  v2:ptr64 = read_register %rsi
  0x1002  v3:ptr64 = sub v2, v1
  0x1003  write_register %rbx, v3
  0x1004  jump -> b2
block b2 @ 0x1005
  0x1005  v4:ptr64 = read_register %rbx
  0x1006  v5:ptr64 = add v1, v4
  0x1007  v6:i8 = load v5 [read_memory]
  0x1008  v7:ptr64 = copy v4
  0x1009  v8:i64 = constant 0xffffffffffffffff
  0x100a  v9:ptr64 = add v7, v8
  0x100b  write_register %rbx, v9
  0x100c  branch v6 -> b2, b3
block b3 @ 0x100d
  0x100d  v10:ptr64 = call @__memcpy_chk, v2, v1, v4, v4 [call]
  0x100e  return v10`
	text := renderControlFlow(t, body)
	if !strings.Contains(text, "void *__memcpy_chk(void *, const void *, size_t, size_t);") ||
		!strings.Contains(text, "= (p1 - p0);") || !strings.Contains(text, " - 0x1ULL);") ||
		strings.Contains(text, "void *v") || strings.Contains(text, "(uint64_t)(") {
		t.Fatalf("expected a numeric length and decrement:\n%s", text)
	}
	// The same register now also supplies the destination address.
	other := renderControlFlow(t, strings.Replace(body, "v2, v1, v4, v4", "v4, v1, v4, v4", 1))
	if !strings.Contains(other, "__memcpy_chk((void *)(") || !strings.Contains(other, "= (void *)((") {
		t.Fatalf("expected explicit conversions at pointer uses:\n%s", other)
	}
}

func TestMaskedLoopFlag(t *testing.T) {
	const body = `block b1 @ 0x1000
  0x1000  v1:ptr64 = constant 0x0
  0x1001  write_register %rbx, v1
  0x1002  jump -> b2
block b2 @ 0x1003
  0x1003  v2:ptr64 = read_register %rbx
  0x1004  v3:i64 = constant 0xff
  0x1005  v4:i64 = and v2, v3
  0x1006  branch v4 -> b4, b3
block b3 @ 0x1007
  0x1007  v5:ptr64 = constant 0x1
  0x1008  write_register %rbx, v5
  0x1009  jump -> b2
block b4 @ 0x100a
  0x100a  return v4`
	if text := renderControlFlow(t, body); !strings.Contains(text, " = 0x1ULL;") || strings.Contains(text, "(uint64_t)(") {
		t.Fatalf("masked flag gained pointer casts:\n%s", text)
	}
	other := strings.Replace(body, "constant 0x1", "read_register %rdi", 1)
	if text := renderControlFlow(t, other); !strings.Contains(text, "void *v") || !strings.Contains(text, " = p0;") {
		t.Fatalf("pointer input lost its declaration:\n%s", text)
	}
}

func TestByteCursorStep(t *testing.T) {
	const body = `block b1 @ 0x1000
  0x1000  v1:ptr64 = read_register %rdi
  0x1001  write_register %rbx, v1
  0x1002  jump -> b2
block b2 @ 0x1003
  0x1003  v2:ptr64 = read_register %rbx
  0x1004  v3:i64 = constant 0x1
  0x1005  v4:ptr64 = add v2, v3
  0x1006  v5:i8 = load v4 [read_memory]
  0x1007  store v2, v5 [write_memory]
  0x1008  v6:ptr64 = add v2, v3
  0x1009  write_register %rbx, v6
  0x100a  branch v5 -> b2, b3
block b3 @ 0x100b
  0x100b  return`
	if text := renderControlFlow(t, body); !strings.Contains(text, "uint8_t *v") || !strings.Contains(text, "[1];") || strings.Contains(text, "(uint8_t *)") {
		t.Fatalf("expected byte cursor and typed subscript:\n%s", text)
	}
	wide := strings.Replace(body, "v5:i8", "v5:i32", 1)
	if text := renderControlFlow(t, wide); strings.Contains(text, "uint8_t *v") || !strings.Contains(text, "uint32_t *") {
		t.Fatalf("changed access width:\n%s", text)
	}
}
