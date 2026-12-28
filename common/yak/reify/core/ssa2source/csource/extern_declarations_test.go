package csource

import (
	"strings"
	"testing"
)

func TestExternDeclarationWidth(t *testing.T) {
	first := strings.Repeat("a", maxSourceLine-len("uint64_t (), b();"))
	var out strings.Builder
	writeExternDeclarations(&out, []string{first, "b", "c"})
	want := "uint64_t " + first + "(), b();\nuint64_t c();\n"
	if out.String() != want {
		t.Fatalf("declarator split at the wrong boundary:\n%s", out.String())
	}
}
