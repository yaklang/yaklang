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
