package csource

import (
	"strings"
	"testing"
)

func TestGuardedCountedLoop(t *testing.T) {
	const body = `    if (p0->length == 0) {
        v2 = 0;
    } else {
        v2 = p0->data;
        v3 = 0;
        while (1) {
            consume(v2, v3);
            v3 = (v3 + 0x1ULL);
            if (v3 >= p0->length) break;
        }
    }
    return v2;
`
	emit := func(text string) *ssaEmitter {
		e := copyTestEmitter()
		e.model = &Model{Structs: map[string]*StructDef{"range_t": {Fields: []Field{{Name: "length", Type: signedType(8)}}}}}
		e.declNameTypes["p0"] = &CType{Kind: TypePointer, Elem: &CType{Kind: TypeStruct, Name: "range_t"}}
		e.declNameTypes["v2"] = voidPointerCType()
		e.declNameTypes["v3"] = integerViewType()
		e.body.WriteString(text)
		return e
	}
	e := emit(body)
	for _, part := range []string{"v3 = 0;", "v3 + 0x1ULL", "v3 >= p0->length"} {
		start := strings.Index(body, part)
		e.sourceRanges = append(e.sourceRanges, sourceRange{start: start, end: start + len(part)})
	}
	e.loopLocals = e.recoverCountedLoop(0)
	e.writeTempDeclarations()
	result := e.body.String()
	header := "for (uintptr_t v3 = 0; v3 < p0->length; ++v3)"
	if !strings.Contains(result, header) || !strings.Contains(result, "if (p0->length != 0)") ||
		!strings.Contains(e.out.String(), "void *v2 = 0;") || strings.Contains(e.out.String(), "v3") {
		t.Fatalf("unexpected loop declarations or bound:\n%s%s", e.out.String(), result)
	}
	for _, r := range e.sourceRanges {
		if !strings.Contains(result[r.start:r.end], header) {
			t.Fatalf("lost loop origin: %+v", r)
		}
	}
	for _, edit := range [][2]string{
		{"v3 >= p0->length", "v3 >= p0->capacity"},
		{"v2 = p0->data;", "v2 = prepare();"},
		{"v2 = p0->data;", "v1 = p0->data;"},
		{"consume(v2, v3);", "if (v2) continue;"},
		{"consume(v2, v3);", "consume(v2, &v3);"},
		{"return v2;", "return v3;"},
		{"0x1ULL", "0x2ULL"},
	} {
		text := strings.Replace(body, edit[0], edit[1], 1)
		e := emit(text)
		if locals := e.recoverCountedLoop(0); locals != (loopLocals{}) || e.body.String() != text {
			t.Errorf("unexpected rewrite after %q -> %q", edit[0], edit[1])
		}
	}
	e = emit(body)
	e.declNameTypes["v3"] = signedType(8)
	if e.recoverCountedLoop(0) != (loopLocals{}) {
		t.Fatal("signed counter changed")
	}
}
