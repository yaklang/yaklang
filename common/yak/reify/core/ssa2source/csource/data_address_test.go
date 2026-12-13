package csource

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestDataPointerAssignment(t *testing.T) {
	a, word, _ := largeReadOnlyArtifact(t, false)
	data := newSSAData(a, true)
	e := ssaEmitter{artifact: a, data: data, p: &platform{pointerSize: 8}, activeExpr: map[int64]int{}}
	b, offset, ok := data.ensure(word + 16)
	if !ok {
		t.Fatal("missing data reference")
	}
	dest := voidPointerCType()
	value := ssa.NewConst(word + 16)
	render := func() string { return assignText(dest, e.exprCType(value), e.assignmentText(value, dest)) }
	if got := render(); got != data.pointerExpr(b, offset) {
		t.Errorf("stored address as an integer: %s", got)
	}
	if got := e.assignmentText(value, unsignedType(8)); !strings.HasPrefix(got, "(uint64_t)(uintptr_t)") {
		t.Errorf("lost word representation: %s", got)
	}
	data.codeOnly = true
	if got := render(); !strings.Contains(got, "void *") || strings.Contains(got, b.name) {
		t.Errorf("missing pointer conversion: %s", got)
	}
}
