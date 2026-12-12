package csource

import (
	"strings"
	"testing"
)

func TestStandardCallsUseOneDeclarationFromTheirHeader(t *testing.T) {
	for _, tc := range []struct{ name, args, header string }{
		{"getchar", "", "stdio.h"},
		{"fopen", ", v1, v1", "stdio.h"},
		{"scanf", ", v1", "stdio.h"},
		{"strpbrk", ", v1, v1", "string.h"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text := renderControlFlow(t, `block b1 @ 0x1000
  0x1000  v1:i64 = constant 0x0
  0x1001  call @`+tc.name+tc.args+` [call]
  0x1002  return
`)
			prefix, _, _ := strings.Cut(text, "/* ABI ")
			if !strings.Contains(prefix, "#include <"+tc.header+">") || strings.Contains(prefix, tc.name+"()") {
				t.Fatalf("missing header or duplicate declaration:\n%s", text)
			}
		})
	}
}
