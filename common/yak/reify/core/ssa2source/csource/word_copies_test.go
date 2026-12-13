package csource

import (
	"strings"
	"testing"
)

func TestMergedWordCopies(t *testing.T) {
	const input = `    v1 = (void *)(read_word(p0));
    if (p1) {
        v1 = (void *)(uintptr_t)(slot_10);
    }
    consume((uint32_t)(uintptr_t)(v1));
    return ((uint64_t)(v1) & 0xffULL);
`
	render := func(body string, size int64, debug bool) (string, *CType) {
		e := &ssaEmitter{p: &platform{pointerSize: size}, model: &Model{HasDWARF: debug}, wordExterns: []string{"read_word"}, declNameTypes: map[string]*CType{"v1": voidPointerCType()}}
		e.body.WriteString(body)
		e.recoverWordCopies(0)
		return e.body.String(), e.declNameTypes["v1"]
	}
	got, typ := render(input, 8, false)
	want := `    v1 = read_word(p0);
    if (p1) {
        v1 = (uintptr_t)(slot_10);
    }
    consume((uint32_t)v1);
    return (v1 & 0xffULL);
`
	if got != want || CTypeName(typ) != "uintptr_t" {
		t.Fatalf("unexpected word declaration %s:\n%s", CTypeName(typ), got)
	}
	// Mixed constants and negated low bits still represent a scalar when
	// no read treats the merged register as an address.
	const status = `    v1 = (void *)(0x10ULL);
    v1 = ((uint8_t *)((-((uint64_t)(v2) & 0xffffffffULL))));
    observe((uint32_t)(uintptr_t)(v1));
    return ((uint64_t)(v1) & 0xffULL);
`
	const scalar = `    v1 = 0x10ULL;
    v1 = (-((uint64_t)(v2) & 0xffffffffULL));
    observe((uint32_t)v1);
    return (v1 & 0xffULL);
`
	if got, typ := render(status, 8, false); got != scalar || CTypeName(typ) != "uintptr_t" {
		t.Errorf("lost scalar word: %s", got)
	}
	for _, expr := range []string{"((uint8_t *)(p0))", "((uint8_t *)((-v2)))", "((uint8_t *)((-((uint64_t)(v2) & 0xffffffffULL)))) + (1)", "(void *)(0x10000000000000000ULL)"} {
		body := strings.Replace(status, "(void *)(0x10ULL)", expr, 1)
		if got, typ := render(body, 8, false); got != body || !isVoidPointerCType(typ) {
			t.Errorf("changed an unproven word %s: %s", expr, got)
		}
	}
	other := strings.Replace(input, "read_word", "read_ptr", 1)
	if body, _ := render(other, 8, false); !strings.Contains(body, "v1 = (uintptr_t)(read_ptr(p0));") {
		t.Fatalf("lost conversion of unknown call result: %s", body)
	}
	for _, extra := range []string{
		"free(v1);",
		"v1 = p2;",
		"x = (int64_t)(v1);",
		"v1 = (void *)(f(p)) + (other);",
		"x = (uint64_t)(v1)[i];",
		"x = (uint64_t)(v1)->f;",
		"x = (uintptr_t)(v1) .field;",
		"x = (uintptr_t)(v1)(p0);",
		"x = (uintptr_t)(v1)++;",
		"x = (uintptr_t)(v1)--;",
		"x = (uintptr_t)(v1) [i];",
		"puts(\"(uintptr_t)(v1);\");",
	} {
		body := "    " + extra + "\n" + input
		if got, typ := render(body, 8, false); got != body || !isVoidPointerCType(typ) {
			t.Errorf("changed a mixed use %q:\n%s", extra, got)
		}
	}
	if got, _ := render(input, 4, false); got != input {
		t.Fatal("changed narrow target")
	}
	if got, _ := render(input, 8, true); got != input {
		t.Fatal("changed debug types")
	}
	once := strings.Replace(input, "    consume((uint32_t)(uintptr_t)(v1));\n", "", 1)
	if got, _ := render(once, 8, false); got != once {
		t.Fatal("changed a single use")
	}
}
