package csource

import (
	"strings"
	"testing"
)

func TestIntegerCount(t *testing.T) {
	const merged = `block b1 @ 0x1000
  0x1000  v1:ptr64 = read_register %rdi
  0x1001  v2:i64 = read_register %rsi
  0x1002  v3:ptr64 = load v1 [read_memory]
  0x1003  write_register %rbx, v3
  0x1004  branch v3 -> b3, b2
block b2 @ 0x1005
  0x1005  v4:i64 = constant 0x80
  0x1006  v5:ptr64 = udiv v4, v2
  0x1007  write_register %rbx, v5
  0x1008  jump -> b3
block b3 @ 0x1009
  0x1009  v6:ptr64 = read_register %rbx
  0x100a  v7:i64 = constant 0x0
  0x100b  v8:i64 = call @reallocarray, v7, v6, v2 [call]
  0x100c  store v1, v6 [write_memory]
  0x100d  return v8`
	code := renderControlFlow(t, merged)
	if !strings.Contains(code, "size_t field_0x0_count;") || !strings.Contains(code, "void *reallocarray(void *, size_t, size_t);") {
		t.Errorf("expected an allocation count and a typed allocator:\n%s", code)
	}
	conflict := strings.Replace(merged, "0x100d  return", "0x100c  store v1, v1 [write_memory]\n  0x100d  return", 1)
	if code := renderControlFlow(t, conflict); strings.Contains(code, "field_0x0_count") {
		t.Errorf("pointer write must prevent count inference:\n%s", code)
	}
	for _, use := range []string{"call @free, v3 [call]", "store v3, v2 [write_memory]"} {
		mixed := strings.Replace(merged, "0x1003  write_register", "0x1002  "+use+"\n  0x1003  write_register", 1)
		if code := renderControlFlow(t, mixed); strings.Contains(code, "field_0x0_count") {
			t.Errorf("address use must prevent count inference:\n%s", code)
		}
	}
	if !strings.Contains(code, "reallocarray(0, v") || strings.Contains(code, "(void *)((0x80ULL /") {
		t.Errorf("expected a numeric count on both inputs:\n%s", code)
	}
	mixed := strings.Replace(merged, "@reallocarray, v7, v6, v2", "@reallocarray, v6, v6, v2", 1)
	if code := renderControlFlow(t, mixed); !strings.Contains(code, "(void *)((0x80ULL /") {
		t.Errorf("conflicting pointer and count arguments:\n%s", code)
	}
	pointer := strings.Replace(merged, "@reallocarray, v7, v6, v2", "@realloc, v6, v2", 1)
	code = renderControlFlow(t, pointer)
	if !strings.Contains(code, "realloc(v") || !strings.Contains(code, "(void *)((0x80ULL /") {
		t.Errorf("a pointer parameter still needs a pointer:\n%s", code)
	}
}
