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

func TestDefaultParameter(t *testing.T) {
	const pick = "    v1 = (p0 == 0) ? 0x12ULL : p0;\n"
	const use = "    save(v1);\n"
	check := func(src, want string, debug bool) {
		t.Helper()
		e := copyTestEmitter()
		e.params = []*Local{{Name: "p0", Type: unsignedType(8)}}
		e.model = &Model{HasDWARF: debug}
		e.body.WriteString(src)
		if want != "" {
			offset := 0
			for _, part := range []string{"p0", "0x12ULL", "p0", "v1"} {
				pos := offset + strings.Index(src[offset:], part)
				offset = pos + len(part)
				e.sourceRanges = append(e.sourceRanges, sourceRange{start: pos, end: offset})
			}
		} else {
			want = src
		}
		e.defaultParameters(0)
		got := e.body.String()
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
		for i, r := range e.sourceRanges {
			expected := "p0"
			if i == 1 {
				expected = "0x12ULL"
			}
			if got[r.start:r.end] != expected {
				t.Fatalf("range %d lost %s in %q", i, expected, got)
			}
		}
	}
	check(pick+use, "    if (p0 == 0) p0 = 0x12ULL;\n    save(p0);\n", false)
	check(pick+use, "", true)
	for _, src := range []string{
		pick + use + "    return p0;\n", "    save(&p0);\n" + pick + use,
		pick + use + use, pick + "    save(&v1);\n",
		"    goto L_after;\n" + pick + "L_after: ;\n" + use,
		strings.Replace(pick, ": p0", ": p1", 1) + use,
		"    if (ok) {\n    " + pick + "    }\n" + use,
	} {
		check(src, "", false)
	}
}
