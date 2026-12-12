package csource

import (
	"strings"
	"testing"
)

func TestExternDeclarationsGroupOnlyUnknownSignatures(t *testing.T) {
	text := renderControlFlow(t, `block b1 @ 0x1000
  0x1000  call @alpha [call]
  0x1001  call @rand [call]
  0x1002  call @beta [call]
  0x1003  call @alpha [call]
  0x1004  call @puts [call]
  0x1005  return
`)
	prefix, _, _ := strings.Cut(text, "/* ABI ")
	for _, want := range []string{"#include <stdio.h>", "int rand(void);", "uint64_t alpha(), beta();"} {
		if !strings.Contains(prefix, want) {
			t.Fatalf("missing %q in:\n%s", want, text)
		}
	}
	if strings.Count(prefix, "alpha()") != 1 || strings.Contains(prefix, "puts()") || strings.Contains(prefix, "rand()") {
		t.Fatalf("duplicate or conflicting prototype:\n%s", text)
	}
}

func TestExternDeclarationWidth(t *testing.T) {
	first := strings.Repeat("a", maxSourceLine-len("uint64_t (), b();"))
	var out strings.Builder
	writeExternDeclarations(&out, []string{first, "b", "c"})
	want := "uint64_t " + first + "(), b();\nuint64_t c();\n"
	if out.String() != want {
		t.Fatalf("declarator split at the wrong boundary:\n%s", out.String())
	}
}
