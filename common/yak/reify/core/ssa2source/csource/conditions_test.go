package csource

import (
	"strings"
	"testing"
)

func TestJoinConditionsPreservesOrderAndRanges(t *testing.T) {
	const body = "    if (f() || g()) {\n        if (h()) {\n            if (i()) {\n                act();\n            }\n        }\n    }\n    done();\n"
	e := &ssaEmitter{}
	e.body.WriteString(body)
	parts := []string{"f() || g()", "h()", "i()", "act();", "done();"}
	for _, part := range parts {
		start := strings.Index(body, part)
		e.sourceRanges = append(e.sourceRanges, sourceRange{start: start, end: start + len(part)})
	}
	e.joinConditions(0)
	got := e.body.String()
	if got != "    if ((f() || g()) && (h()) && (i())) {\n        act();\n    }\n    done();\n" {
		t.Fatal(got)
	}
	for i, r := range e.sourceRanges {
		if got[r.start:r.end] != parts[i] {
			t.Fatalf("lost %q in %q", parts[i], got)
		}
	}
}

func TestJoinConditionsKeepsSeparateArms(t *testing.T) {
	for _, body := range []string{
		"    if (a) {\n        if (b) {\n            f();\n        }\n    } else {\n        g();\n    }\n",
		"    if (a) {\n        if (b) {\n            f();\n        } else {\n            g();\n        }\n    }\n",
		"    if (a) {\n        if (b) {\n            f();\n        }\n        g();\n    }\n",
		"    if (a) {\nL_x: ;\n        if (b) {\n            f();\n        }\n    }\n",
		"    if (a) {\n        if (" + strings.Repeat("v", 164) + ") {\n            f();\n        }\n    }\n",
	} {
		e := &ssaEmitter{}
		e.body.WriteString(body)
		e.joinConditions(0)
		if e.body.String() != body {
			t.Fatalf("incorrect merge:\n%s", e.body.String())
		}
	}
}
