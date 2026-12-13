package csource

import (
	"strings"
	"testing"
)

func TestReturnedStringBuffer(t *testing.T) {
	const body = `    v1 = malloc(v3);
    if (v1 == 0) return 0;
    v2 = memcpy(v1, p0, v3);
    (*((uint8_t *)(v2))) = 0x41ULL;
    (*((uint8_t *)((v2 + v3)))) = 0;
    return v2;
`
	const want = `    v1 = malloc(v3);
    if (v1 == 0) return 0;
    v2 = memcpy(v1, p0, v3);
    v2[0] = 0x41ULL;
    v2[v3] = 0;
    return v2;
`
	for _, src := range []string{
		body,
		strings.Replace(body, "0x41ULL", "0xffULL", 1),
		strings.Replace(body, " = 0;", " = 1;", 1),
		strings.Replace(body, "return v2;", "return v1;", 1),
		strings.Replace(body, "memcpy(", "other(", 1),
		strings.Replace(body, "    return v2;", "    observe(v2);\n    return v2;", 1),
		"    observe(&v1);\n" + body,
	} {
		e := slotCopyEmitter()
		e.p = &platform{pointerSize: 8}
		e.declNameTypes["v1"] = voidPointerCType()
		e.declNameTypes["v2"] = voidPointerCType()
		e.body.WriteString(src)
		e.recoverStringBuffer(0)
		expected, typ := src, "void *"
		if src == body {
			expected, typ = want, "char *"
		}
		if got := e.body.String(); got != expected {
			t.Fatal(got)
		}
		for _, name := range []string{"v1", "v2"} {
			if got := CTypeName(e.declNameTypes[name]); got != typ {
				t.Fatal(got)
			}
		}
	}
}
