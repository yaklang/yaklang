package csource

import (
	"strings"
	"testing"
)

func TestSharedCellPointer(t *testing.T) {
	const body = `    if (p0) {
        v1 = (void *)(get_cell());
        v2 = (*((uint32_t *)(v1)));
    } else {
        v1 = (void *)(get_cell());
        v2 = (*((uint32_t *)(v1)));
        memcpy((frame - 0x18), (void *[]){ v1 }, sizeof v1);
        work();
    }
    (*((uint32_t *)(v1))) = v2;
`
	render := func(src string, width int64, debug bool) (string, string) {
		e := &ssaEmitter{p: &platform{pointerSize: width}, model: &Model{HasDWARF: debug}, declNameTypes: map[string]*CType{"v1": voidPointerCType(), "v2": unsignedType(4)}}
		e.body.WriteString(src)
		e.recoverCellPointers(0)
		return e.body.String(), CTypeName(e.declNameTypes["v1"])
	}
	want := strings.ReplaceAll(body, "(void *)(get_cell())", "(uint32_t *)(get_cell())")
	want = strings.ReplaceAll(want, "(*((uint32_t *)(v1)))", "(*v1)")
	if got, typ := render(body, 8, false); got != want || typ != "uint32_t *" {
		t.Fatalf("expected a single access type, got %s:\n%s", typ, got)
	}
	for _, tc := range []struct {
		name, src string
		width     int64
		debug     bool
	}{
		{"debug info", body, 8, true},
		{"narrow pointers", body, 4, false},
		{"partial read", strings.Replace(body, "uint32_t", "uint16_t", 1), 8, false},
		{"other accessor", strings.Replace(body, "get_cell", "get_other", 1), 8, false},
		{"escaped copy", strings.Replace(body, "(frame - 0x18)", "p0", 1), 8, false},
		{"mismatched snapshot", strings.Replace(body, "sizeof v1", "sizeof v2", 1), 8, false},
		{"escaped address", body + "    use(v1);\n", 8, false},
		{"address arithmetic", body + "    v1 = (v1 + 4);\n", 8, false},
		{"unrelated alias", body + "    v3 = (void *)(get_cell());\n", 8, false},
		{"string literal", body + "    log(\"(*((uint32_t *)(v1)))\");\n", 8, false},
	} {
		if got, typ := render(tc.src, tc.width, tc.debug); got != tc.src || typ != "void *" {
			t.Errorf("%s: unexpected %s:\n%s", tc.name, typ, got)
		}
	}
}
