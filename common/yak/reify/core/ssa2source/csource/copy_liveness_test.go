package csource

import (
	"context"
	"strings"
	"testing"
)

func TestMergeCopyNamesAcrossBranches(t *testing.T) {
	for _, tc := range []struct {
		name       string
		body, want []string
	}{
		{"two writers",
			[]string{"if (p0) {", "v2 = a();", "v1 = v2;", "} else {", "v3 = b();", "v1 = v3;", "}", "return v1;"},
			[]string{"if (p0) {", "v1 = a();", "} else {", "v1 = b();", "}", "return v1;"}},
		{"wrapped assignment",
			[]string{"v1 = a();", "v3 = (v4 +", "    p0);", "v2 = v1;", "return v2;"},
			[]string{"v2 = a();", "v3 = (v4 +", "    p0);", "return v2;"}},
		{"fallthrough and jump",
			[]string{"v1 = a();", "if (p0) {", "goto L_done;", "}", "v2 = b();", "v1 = v2;", "L_done: ;", "return v1;"},
			[]string{"v1 = a();", "if (p0) {", "goto L_done;", "}", "v1 = b();", "L_done: ;", "return v1;"}},
		{"loop carried value",
			[]string{"v1 = a();", "while (1) {", "v2 = v1;", "if (done(v2)) {", "break;", "}", "v1 = next(v2);", "}", "return v2;"},
			[]string{"v2 = a();", "while (1) {", "if (done(v2)) {", "break;", "}", "v2 = next(v2);", "}", "return v2;"}},
		{"empty true branch",
			[]string{"v1 = a();", "v2 = v1;", "if (test()) {", "v2 = v1;", "} else {", "v2 = b();", "}", "return v2;"},
			[]string{"v2 = a();", "if (!(test())) {", "v2 = b();", "}", "return v2;"}},
		{"empty false branch",
			[]string{"v1 = a();", "if (test()) {", "v2 = b();", "} else {", "v2 = v1;", "}", "return v2;"},
			[]string{"v2 = a();", "if (test()) {", "v2 = b();", "}", "return v2;"}},
		{"empty branches retain condition",
			[]string{"v1 = a();", "if (test(v1)) {", "v2 = v1;", "} else {", "v2 = v1;", "}", "return v2;"},
			[]string{"v2 = a();", "(void)(test(v2));", "return v2;"}},
		{"incompatible transitive group",
			[]string{"v1 = a();", "v2 = v1;", "v3 = v2;", "v3 = inc(v3);", "return sum(v1, v3);"},
			[]string{"v2 = a();", "v3 = v2;", "v3 = inc(v3);", "return sum(v2, v3);"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := copyTestEmitter()
			for _, line := range tc.body {
				e.writeStatement(line)
			}
			e.mergeCopyNames(0)
			if got, want := e.body.String(), strings.Join(tc.want, "\n")+"\n"; got != want {
				t.Fatalf("want:\n%sgot:\n%s", want, got)
			}
		})
	}
}

func TestMergeCopyNamesKeepsConflicts(t *testing.T) {
	for _, tc := range []struct {
		name string
		body []string
	}{
		{"old value in else", []string{"v2 = a();", "v1 = b();", "if (p0) {", "v2 = v1;", "} else {", "use(v2);", "}", "return v2;"}},
		{"true bypasses else", []string{"v1 = a();", "v2 = v1;", "if (p0) {", "v1 = b();", "} else {", "return 0;", "}", "return v2;"}},
		{"jump skips write", []string{"v1 = a();", "v2 = v1;", "v1 = b();", "goto L_done;", "v2 = c();", "L_done: ;", "return v2;"}},
		{"continue", []string{"v1 = a();", "v2 = v1;", "while (1) {", "use(v2);", "v1 = b();", "continue;", "}"}},
		{"loop end", []string{"v1 = a();", "v2 = v1;", "while (1) {", "use(v2);", "v1 = b();", "}"}},
		{"break", []string{"v1 = a();", "v2 = v1;", "while (1) {", "v1 = b();", "break;", "}", "return v2;"}},
		{"parallel swap", []string{"v1 = a();", "v2 = b();", "v3 = v1;", "v1 = v2;", "v2 = v3;", "return pair(v1, v2);"}},
		{"uninitialized read", []string{"if (p0) {", "v1 = a();", "}", "v2 = v1;", "return v2;"}},
		{"self read", []string{"v1 = inc(v1);", "v2 = v1;", "return v2;"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := copyTestEmitter()
			for _, line := range tc.body {
				e.writeStatement(line)
			}
			before := e.body.String()
			e.mergeCopyNames(0)
			if got := e.body.String(); got != before {
				t.Fatalf("lost distinct values:\n%sbecame:\n%s", before, got)
			}
		})
	}
}

func TestMergeCopyNamesUnknownForms(t *testing.T) {
	for _, stmt := range []string{"save(&v1);", "observe(p0->v2);", "if (p0) return v2;", "while (p0) {", "goto L_missing;", "L_dup: ;\nL_dup: ;", "continue;", "} else {", "if (p0) {", "foo(\n    v1);", "v1++;", "v1 += 2;", "f(v1 = g());", "v3 = (v1 +\n    p0);", "v3 = (p0 +\n    v1);", "v3 = (p0 +", "v1 = a(); v2 = b();", "for (;;) break;", "different types", "canceled"} {
		t.Run(stmt, func(t *testing.T) {
			e := copyTestEmitter()
			if stmt == "different types" {
				e.declNameTypes["v1"] = unsignedType(4)
			}
			if stmt == "canceled" {
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				e.ctx = ctx
			}
			e.writeStatement("v1 = a();")
			e.writeStatement("v2 = v1;")
			if stmt != "different types" && stmt != "canceled" {
				e.writeStatement(stmt)
			}
			e.writeStatement("return v2;")
			before := e.body.String()
			e.mergeCopyNames(0)
			if got := e.body.String(); got != before {
				t.Fatalf("unexpected edit:\n%sbecame:\n%s", before, got)
			}
		})
	}
}

func TestMergeCopyNamesRemapsSource(t *testing.T) {
	e := copyTestEmitter()
	e.sourceRanges = []sourceRange{{start: 20, end: 55}}
	e.written[100] = "v100"
	e.declNameTypes["v100"] = e.declNameTypes["v1"]
	for _, line := range []string{"v100 = x();", "v1 = v100;", "if (test()) {", "v1 = v100;", "}", "return v1;"} {
		start := e.body.Len()
		e.writeStatement(line)
		e.sourceRanges = append(e.sourceRanges, sourceRange{start: start, end: e.body.Len()})
	}
	e.mergeCopyNames(1)
	if r := e.sourceRanges[0]; r.start != 20 || r.end != 55 {
		t.Fatalf("moved previous body: %+v", r)
	}
	for i, want := range []string{"v1 = x();\n", "", "(void)(test());\n", "", "", "return v1;\n"} {
		r := e.sourceRanges[i+1]
		if got := e.body.String()[r.start:r.end]; got != want {
			t.Fatalf("range %d got %q want %q", i, got, want)
		}
	}
	e.writeTempDeclarations()
	if got := e.out.String(); got != "    uint64_t v1;\n" {
		t.Fatalf("declarations: %q", got)
	}
}

func TestHasScalarCopy(t *testing.T) {
	const stores = "    v1 = p0;\n    v3 = 0;\n    base[0] = v1;\n    p0->v4 = v3;\n"
	if hasScalarCopy(stores) || !hasScalarCopy(stores+"    v42 = v1;\n") {
		t.Fatal("distinguish scalar copies from stores")
	}
}
