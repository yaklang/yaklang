package csource

import (
	"strconv"
	"testing"
)

func TestDeclaredTypeCompoundIndex(t *testing.T) {
	word := unsignedType(8)
	pointer := voidPointerCType()
	e := &ssaEmitter{
		written:    map[int64]string{1: "count"},
		valueNames: map[int64]string{2: "cursor", 3: "(cursor + count)"},
		valueTypes: map[int64]*CType{1: word, 2: pointer, 3: pointer},
	}
	if e.declaredType("count") != word || e.declaredType("cursor") != pointer {
		t.Fatal("lost identifier type during declaration lookup")
	}
	const index = "(cursor + count)"
	if got := e.declaredType(index); got != nil {
		t.Fatalf("a compound index is not a declared name: %+v", got)
	}
	if got := e.indexText(index); got != "((uint64_t)((cursor + count)))" {
		t.Fatalf("lost pointer conversion in compound index: %s", got)
	}
}

func BenchmarkDeclaredTypeExpression(b *testing.B) {
	e := &ssaEmitter{valueNames: make(map[int64]string)}
	for i := int64(1); i <= 8192; i++ {
		e.valueNames[i] = "v" + strconv.FormatInt(i, 10)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if e.declaredType("(v977 & 0xffffffffULL)") != nil {
			b.Fatal("expression has a declaration")
		}
	}
}
