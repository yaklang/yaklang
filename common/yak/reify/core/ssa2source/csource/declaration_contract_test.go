package csource

import (
	"strings"
	"testing"
)

func TestTempDeclarationUsesBodyPlan(t *testing.T) {
	e := &ssaEmitter{
		written:       map[int64]string{3: "v3", 8: "v3", 9: "v9"},
		declNameTypes: map[string]*CType{"v3": {Kind: TypePointer, Elem: signedType(1)}},
	}
	e.body.WriteString("    v9 = *v3;\n")
	e.writeTempDeclarations()
	if text := e.out.String(); !strings.Contains(text, "int8_t *v3;") || !strings.Contains(text, "uint64_t v9;") {
		t.Fatalf("declarations disagree with body plan:\n%s", text)
	}
	if got := CTypeName(e.declaredType("v9")); got != "uint64_t" {
		t.Fatalf("unplanned temporary: got %s", got)
	}
}
