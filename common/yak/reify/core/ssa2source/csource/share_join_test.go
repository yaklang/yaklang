package csource

import (
	"strings"
	"testing"
)

func TestShareJoinCopiesAndRanges(t *testing.T) {
	body := `    if (p) {
        f();
        v1 = v2;
        goto L_join;
    }
    g();
    v1 = v2;
    goto L_join;
L_join: ;
`
	want := `    if (p) {
        f();
    } else {
        g();
    }
    v1 = v2;
    goto L_join;
L_join: ;
`
	e := &ssaEmitter{}
	e.body.WriteString(body)
	parts := []string{"if (p)", "f();", "v1 = v2;", "goto L_join;", "g();", "v1 = v2;", "goto L_join;", "L_join: ;"}
	offset := 0
	for _, part := range parts {
		start := offset + strings.Index(body[offset:], part)
		offset = start + len(part)
		e.sourceRanges = append(e.sourceRanges, sourceRange{start: start, end: offset})
	}
	e.shareJoin(0)
	got := e.body.String()
	if got != want {
		t.Fatal(got)
	}
	for i, r := range e.sourceRanges {
		if got[r.start:r.end] != parts[i] {
			t.Fatalf("lost %q in %q", parts[i], got)
		}
	}
}

func TestShareJoinFallthroughLabel(t *testing.T) {
	for _, prefix := range []string{"", "    goto L_join;\n"} {
		e := &ssaEmitter{}
		body := prefix + "    if (f(), g()) {\n        goto L_join;\n    }\n    x();\nL_join: ;\n    y();\n"
		e.body.WriteString(body)
		cond := "f(), g()"
		start := strings.Index(body, cond)
		e.sourceRanges = []sourceRange{{start: start, end: start + len(cond)}}
		e.shareJoin(0)
		got := e.body.String()
		want := prefix + "    if (!(f(), g())) {\n        x();\n    }\n"
		if prefix != "" {
			want += "L_join: ;\n"
		}
		r := e.sourceRanges[0]
		if got != want+"    y();\n" || got[r.start:r.end] != cond {
			t.Fatal(got)
		}
	}
}

func TestShareJoinSkipsOtherPaths(t *testing.T) {
	for _, tail := range []string{
		"    x();\n    goto L_other;\n",
		"    x();\nL_other: ;\n    goto L_join;\n",
		"    x();\n    if (q) {\n        goto L_join;\n    }\n",
		"    x(\n        y);\n    goto L_join;\n",
		"    " + strings.Repeat("a", maxSourceLine-8) + "();\n    goto L_join;\n",
		"    x();\n    break;\n    goto L_join;\n",
	} {
		e := &ssaEmitter{}
		body := "    if (p) {\n        goto L_join;\n    }\n" + tail
		e.body.WriteString(body)
		e.shareJoin(0)
		if e.body.String() != body {
			t.Fatal(e.body.String())
		}
	}
}

func TestShareJoinAcrossConditionalClosures(t *testing.T) {
	body := `    if (a) {
        x();
    } else {
        if (b) {
            if (f() && g()) {
                goto L_error;
            }
            store();
            return result;
        }
    }
L_error: ;
    fail();
`
	want := `    if (a) {
        x();
    } else {
        if (b) {
            if (!(f() && g())) {
                store();
                return result;
            }
        }
    }
    fail();
`
	e := &ssaEmitter{}
	e.body.WriteString(body)
	parts := []string{"f() && g()", "store();", "return result;", "fail();"}
	for _, part := range parts {
		pos := strings.Index(body, part)
		e.sourceRanges = append(e.sourceRanges, sourceRange{start: pos, end: pos + len(part)})
	}
	e.shareJoin(0)
	got := e.body.String()
	if got != want {
		t.Fatal(got)
	}
	for i, r := range e.sourceRanges {
		if got[r.start:r.end] != parts[i] {
			t.Fatalf("lost %q in %q", parts[i], got)
		}
	}
}

func TestShareJoinRejectsLoopOrInterveningWork(t *testing.T) {
	const guard = "        if (f()) {\n            goto L_error;\n        }\n        return answer();\n"
	const label = "L_error: ;\n    fail();\n"
	for _, body := range []string{
		"    while (1) {\n" + guard + "    }\n" + label,
		"    if (a) {\n" + guard + "    }\n    work();\n" + label,
		"    if (a) {\n" + guard + "    } else {\n        work();\n    }\n" + label,
	} {
		e := &ssaEmitter{}
		e.body.WriteString(body)
		e.shareJoin(0)
		if e.body.String() != body {
			t.Fatal(e.body.String())
		}
	}
}

func TestShareTrailingCopy(t *testing.T) {
	const assign = "v1 = (v2 & 0x7fULL);"
	const body = `    if (v3 == 0) {
        v1 = (v2 & 0x7fULL);
    } else {
        slot_20 = (v2 & 0x7fULL);
        f();
        v1 = (v2 & 0x7fULL);
    }
`
	const want = `    if (v3 != 0) {
        slot_20 = (v2 & 0x7fULL);
        f();
    }
    v1 = (v2 & 0x7fULL);
`
	e := slotCopyEmitter()
	e.body.WriteString(body)
	for _, i := range []int{strings.Index(body, assign), strings.LastIndex(body, assign)} {
		e.sourceRanges = append(e.sourceRanges, sourceRange{start: i, end: i + len(assign)})
	}
	e.shareTrailingCopy(0)
	got := e.body.String()
	if got != want {
		t.Fatal(got)
	}
	for _, r := range e.sourceRanges {
		if got[r.start:r.end] != assign {
			t.Fatal(r)
		}
	}
	for _, other := range []string{strings.Replace(body, "v3 == 0", "v3 && v4 == 0", 1), strings.Replace(body, "v2 &", "v3 &", 1), strings.Replace(body, "        f();", "L_middle: ;", 1)} {
		e := slotCopyEmitter()
		e.body.WriteString(other)
		e.shareTrailingCopy(0)
		if e.body.String() != other {
			t.Fatal(e.body.String())
		}
	}
}

func TestShareTrailingCopyWithFrame(t *testing.T) {
	const body = `    if (v3 == (frame - 0x18)) {
        v1 = (v2 & 0xffffffffULL);
    } else {
        memcpy((frame - 0x20), (void *[]){ v3 }, sizeof v3);
        free(v3);
        v1 = (v2 & 0xffffffffULL);
    }
`
	const want = `    if (v3 != (frame - 0x18)) {
        memcpy((frame - 0x20), (void *[]){ v3 }, sizeof v3);
        free(v3);
    }
    v1 = (v2 & 0xffffffffULL);
`
	for _, tc := range []struct{ from, to string }{
		{"", ""},
		{"(frame - 0x18)", "(frame - index)"},
		{"(frame - 0x18)", "0 || v4 == 0"},
		{"free(v3);", "if (v4) { free(v3); }"},
	} {
		e := slotCopyEmitter()
		src := strings.Replace(body, tc.from, tc.to, 1)
		e.body.WriteString(src)
		e.shareTrailingCopy(0)
		expected := src
		if src == body {
			expected = want
		}
		if got := e.body.String(); got != expected {
			t.Fatal(got)
		}
	}
}
