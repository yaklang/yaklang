package csource

import (
	"strings"
	"testing"
)

func TestShortExitKeepsSourceRanges(t *testing.T) {
	for _, stmt := range []string{"return f(x);", "break;", "continue;", "goto L_next;", "return;"} {
		body := "    if (p) {\n        " + stmt + "\n    }\n    g();\n"
		e := &ssaEmitter{}
		e.body.WriteString(body)
		expected := []string{"if (p)", stmt, "g();"}
		for _, part := range expected {
			start := strings.Index(body, part)
			e.sourceRanges = append(e.sourceRanges, sourceRange{start: start, end: start + len(part)})
		}
		e.compactGuards(0)
		got := e.body.String()
		if got != "    if (p) "+stmt+"\n    g();\n" {
			t.Fatal(got)
		}
		for i, r := range e.sourceRanges {
			if got[r.start:r.end] != expected[i] {
				t.Fatalf("lost %q in %q", expected[i], got)
			}
		}
	}
}

func TestShortExitKeepsBlocks(t *testing.T) {
	for _, body := range []string{
		"    if (p) {\n        return 1;\n    } else {\n        return 2;\n    }\n",
		"    if (p) {\n        x = 0;\n        break;\n    }\n",
		"    if (p) {\nL_next: ;\n        continue;\n    }\n",
		"    if (" + strings.Repeat("a", 110) + ") {\n        return 1;\n    }\n",
	} {
		e := &ssaEmitter{}
		e.body.WriteString(body)
		e.compactGuards(0)
		if e.body.String() != body {
			t.Fatalf("unexpected guard: %s", e.body.String())
		}
	}
}
