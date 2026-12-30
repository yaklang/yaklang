package csource

import (
	"strings"
	"testing"
)

func TestWordLiteralConversions(t *testing.T) {
	for _, tc := range []struct {
		to         *CType
		text, want string
	}{
		{signedType(4), "0x5ULL", "0x5"},
		{signedType(4), "0x7fffffffULL", "0x7fffffff"},
		{unsignedType(4), "0x40000000ULL", "0x40000000U"},
		{unsignedType(4), "0xffffffffULL", "0xffffffffU"},
		{signedType(4), "0x80000000ULL", "(int32_t)(0x80000000ULL)"},
		{unsignedType(4), "0x100000000ULL", "(uint32_t)(0x100000000ULL)"},
		{unsignedType(2), "0x5ULL", "(uint16_t)(0x5ULL)"},
		{signedType(4), "0x5ULL + 0x1ULL", "(int32_t)(0x5ULL + 0x1ULL)"},
	} {
		if got := castText(tc.to, unsignedType(8), tc.text); got != tc.want {
			t.Errorf("expression %s: got %s, want %s", tc.text, got, tc.want)
		}
		if got := (&ssaEmitter{}).callArgText(tc.to, unsignedType(8), tc.text, nil); got != tc.want {
			t.Errorf("argument %s: got %s, want %s", tc.text, got, tc.want)
		}
	}
}

func TestLibraryCallPointerResults(t *testing.T) {
	for _, tc := range []struct {
		name, args string
		declared   bool
	}{
		{"malloc", ", v1", true},
		{"calloc", ", v1, v1", true},
		{"realloc", ", v2, v1", true},
		{"memcpy", ", v2, v2, v1", true},
		{"memmove", ", v2, v2, v1", true},
		{"memset", ", v2, v1, v1", true},
		{"memchr", ", v2, v1, v1", true},
		{"opaque_alloc", ", v1", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text := renderControlFlow(t, `block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  v2:ptr64 = read_register %rsi
  0x1002  v3:ptr64 = call @`+tc.name+tc.args+` [call]
  0x1003  store v3, v1 [write_memory]
  0x1004  return v3`)
			if !strings.Contains(text, "return ") || strings.Contains(text, "(void *)("+tc.name+"(") == tc.declared {
				t.Fatalf("call result does not match its declaration:\n%s", text)
			}
		})
	}
}
