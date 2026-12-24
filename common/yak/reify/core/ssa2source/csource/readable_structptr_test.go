package csource

import (
	"bytes"
	"strings"
	"testing"
)

func TestReadableStructPointerCastEdits(t *testing.T) {
	e := &ssaEmitter{p: &platform{pointerSize: 8, bits: 64}, readableC: true}
	text := `static void reify_sub_0x10(struct recovered_0x11 *p0) {
    (struct recovered_0x11 *)(p0 + 0x10ULL)->field_0x0_arr[0] = 1;
    ((struct recovered_0x11 *)(p0 + 0x20ULL))->field_0x8 = 2;
}
`
	edits := collectReadableStructPointerCastEdits(e, text)
	out := applyTextEdits(text, edits)
	for _, want := range []string{
		"__reify_ptr_struct_recovered_0x11(p0 + 0x10ULL)->field_0x0_arr[0] = 1;",
		"(__reify_ptr_struct_recovered_0x11(p0 + 0x20ULL))->field_0x8 = 2;",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	var helper bytes.Buffer
	saved := e.out
	e.out = helper
	e.emitReadableStructPointerHelpers()
	h := e.out.String()
	e.out = saved
	for _, want := range []string{
		"#define __reify_ptr_struct_recovered_0x11(value) ((struct recovered_0x11 *)(uintptr_t)(value))",
	} {
		if !strings.Contains(h, want) {
			t.Errorf("missing helper %q in:\n%s", want, h)
		}
	}
}
