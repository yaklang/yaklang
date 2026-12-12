package csource

import (
	"strings"
	"testing"
)

func TestFlattenElseChain(t *testing.T) {
	body := "    if (a) {\n        f();\n    } else {\n        if (b) {\n            g();\n        } else {\n            if (c) {\n                h();\n            }\n        }\n    }\n"
	want := "    if (a) {\n        f();\n    } else if (b) {\n        g();\n    } else if (c) {\n        h();\n    }\n"
	e := &ssaEmitter{}
	e.body.WriteString(body)
	previous := sourceRange{start: 90, end: 100}
	e.sourceRanges = []sourceRange{previous}
	parts := []string{"if (a)", "if (b)", "g();", "if (c)", "h();"}
	for _, part := range parts {
		start := strings.Index(body, part)
		e.sourceRanges = append(e.sourceRanges, sourceRange{start: start, end: start + len(part)})
	}
	e.flattenElse(1)
	got := e.body.String()
	if got != want || e.sourceRanges[0].start != previous.start || e.sourceRanges[0].end != previous.end {
		t.Fatalf("unexpected edit: %s, previous range %v", got, e.sourceRanges[0])
	}
	for i, r := range e.sourceRanges[1:] {
		if got[r.start:r.end] != parts[i] {
			t.Fatalf("lost %q in %q", parts[i], got)
		}
	}
}

func TestFlattenElseTerminalArm(t *testing.T) {
	for _, stmt := range []string{"return;", "return f();", "break;", "continue;", "goto L_next;"} {
		e := &ssaEmitter{}
		e.body.WriteString("    if (a) {\n        f();\n    } else {\n        if (b) {\n            " + stmt + "\n        } else {\nL_next: ;\n            g();\n        }\n    }\n")
		e.flattenElse(0)
		e.compactGuards(0)
		// Only the inner else can go away. g must remain guarded by !a.
		want := "    if (a) {\n        f();\n    } else {\n        if (b) " + stmt + "\nL_next: ;\n        g();\n    }\n"
		if e.body.String() != want {
			t.Fatal(e.body.String())
		}
	}
}

func TestFlattenElseKeepsBlocks(t *testing.T) {
	for _, body := range []string{
		"    if (a) {\n        f();\n    } else {\n        if (b) {\n            return;\n        }\n    }\n",
		"    if (a) {\n        if (b) {\n            return;\n        }\n    } else {\n        g();\n    }\n",
		"    if (a) {\n        f();\n    } else {\n        if (b) {\n            g();\n        }\n        h();\n    }\n",
		"    if (a) {\n        f();\n    } else {\n        if (" + strings.Repeat("b", maxSourceLine-15) + ") {\n            g();\n        }\n    }\n",
	} {
		e := &ssaEmitter{}
		e.body.WriteString(body)
		e.flattenElse(0)
		if e.body.String() != body {
			t.Fatal(e.body.String())
		}
	}
}
