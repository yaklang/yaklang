package csource

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestPlanDeclNameTypesSharedName(t *testing.T) {
	e := &ssaEmitter{
		named:        map[int64]bool{8: true, 3: true},
		valueNames:   map[int64]string{8: "shared", 3: "shared", 9: "operand"},
		pointerViews: map[int64]bool{3: true, 9: true},
		derefViews:   map[int64]string{8: "char"},
	}
	e.planDeclNameTypes()
	if typ := e.declNameTypes["shared"]; len(e.declNameTypes) != 2 || !isVoidPointerCType(typ) || typ.Alias != "" || !isVoidPointerCType(e.declNameTypes["operand"]) {
		t.Fatalf("lost first owner or operand: %v", e.declNameTypes)
	}
	delete(e.valueNames, 9)
	delete(e.valueNames, 3)
	delete(e.named, 3)
	e.planDeclNameTypes()
	if typ := e.declNameTypes["shared"]; len(e.declNameTypes) != 1 || typ == nil || typ.Alias != "char *" {
		t.Fatalf("stale declarations after a new pass: %v", e.declNameTypes)
	}
}

func BenchmarkPlanDeclNameTypes(b *testing.B) {
	e := &ssaEmitter{
		named:        make(map[int64]bool),
		valueNames:   make(map[int64]string),
		pointerViews: make(map[int64]bool),
	}
	for id := int64(1); id <= 1024; id++ {
		e.named[id] = true
		e.valueNames[id] = "v" + strconv.FormatInt(id, 10)
		e.pointerViews[id] = true
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		e.planDeclNameTypes()
	}
}

func TestValueNameScanner(t *testing.T) {
	pattern := regexp.MustCompile(`\b(?:v[0-9]+|slot_[0-9a-f]+)\b`)
	for _, body := range []string{
		"", "v0", "slot_cafe", "slot_ v alpha_v0 2v8 v10u slot_0x4 .v34 ->slot_13",
		"v0 = slot_50 + v10; /* v005 */\nslot_f = v3; v4_v5 slot_1A",
		"v1234567890123456789012345+v1-v9", "πv42\xffslot_f3变量",
	} {
		var match valueNameScanner
		for _, loc := range pattern.FindAllStringIndex(body, -1) {
			if !match.next(body) || match.start != loc[0] || match.end != loc[1] {
				t.Fatalf("%q: expected offsets %v, got %+v", body, loc, match)
			}
		}
		if match.next(body) {
			t.Fatalf("%q: unexpected match %q", body, body[match.start:match.end])
		}
	}
}

func TestFoldDirectJoinReturns(t *testing.T) {
	body := "    if (test) {\n        v1 = left;\n    } else {\n        v1 = right;\n    }\n    return v1;"
	got := applyTextEdits(body, directJoinReturnEdits(body))
	if !strings.Contains(got, "return left;") || !strings.Contains(got, "return right;") || strings.Contains(got, "v1") {
		t.Fatalf("join was not folded: %s", got)
	}
	other := strings.Replace(body, "return v1;", "return other;", 1)
	if len(directJoinReturnEdits(other)) != 0 {
		t.Fatal("unrelated return was folded")
	}
}
