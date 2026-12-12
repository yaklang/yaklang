package csource

import (
	"strings"
	"testing"
)

func TestSelectAssignments(t *testing.T) {
	for _, tc := range []struct{ yes, no, want string }{
		{"v2 = v1;", "v2 = (*((int32_t *)(g())));", "v2 = (f()) ? v1 : (*((int32_t *)(g())));"},
		{"v2 = 0x8ULL;", "v2 = v1;", "v2 = (f()) ? 0x8ULL : v1;"},
		{"v2 = (v1 & 0xffffffffULL);", "v2 = (*((uint32_t *)(g())));", "v2 = (f()) ? (v1 & 0xffffffffULL) : (*((uint32_t *)(g())));"},
		{"v2 = (*((int32_t *)(g())));", "v2 = (v1 & 0xffULL);", "v2 = (f()) ? (*((int32_t *)(g()))) : (v1 & 0xffULL);"},
		{"v2 = (v3 & 0xffffffffULL);", "v2 = (*((uint32_t *)(g())));", ""},
		{"v2 = (v9 & 0xffffffffULL);", "v2 = (*((uint32_t *)(g())));", ""},
		{"v2 = (v1 & 0xffffffffULL);", "v2 = p0;", ""},
		{"v2 = (v1 & 0xffffffffULL);", "v2 = g();", ""},
		{"v3 = (void *)(0x8ULL);", "v3 = v1;", ""},
		{"v3 = (void *)(0x8ULL);", "v3 = p0;", "v3 = (f()) ? (void *)(0x8ULL) : p0;"},
		{"v2 = v1;", "v4 = v1;", ""},
		{"v2 = v1;", "v2 = g();", ""},
		{"v2 = v1;", "v2 = v1;\n        g();", ""},
		{"v2 = v1;", "v2 = v1;\nL_x: ;", ""},
	} {
		e := &ssaEmitter{declNameTypes: map[string]*CType{
			"v1": unsignedType(8), "v2": unsignedType(8),
			"v3": voidPointerCType(), "p0": voidPointerCType(),
		}}
		body := "    if (f()) {\n        " + tc.yes + "\n    } else {\n        " + tc.no + "\n    }\n"
		e.body.WriteString(body)
		start := strings.Index(body, "f()")
		e.sourceRanges = []sourceRange{{start: start, end: start + 3}}
		e.selectAssignments(0)
		want := body
		if tc.want != "" {
			want = "    " + tc.want + "\n"
		}
		got, r := e.body.String(), e.sourceRanges[0]
		if got != want || got[r.start:r.end] != "f()" {
			t.Fatalf("got %q, expected %q, range %v", got, want, r)
		}
	}
}
