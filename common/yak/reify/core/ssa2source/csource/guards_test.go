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

func TestEqualExitsShortCircuit(t *testing.T) {
	body := "    if (f(), x) {\n        return v1;\n    }\n    if (a ? b : c) {\n        return v1;\n    }\n    if (h()) {\n        return v1;\n    }\n    done();\n"
	e := &ssaEmitter{}
	e.body.WriteString(body)
	parts := []string{"f(), x", "return v1;", "a ? b : c", "return v1;", "h()", "return v1;", "done();"}
	offset := 0
	for _, part := range parts {
		start := offset + strings.Index(body[offset:], part)
		offset = start + len(part)
		e.sourceRanges = append(e.sourceRanges, sourceRange{start: start, end: offset})
	}
	e.compactGuards(0)
	got := e.body.String()
	if got != "    if ((f(), x) || (a ? b : c) || (h())) return v1;\n    done();\n" {
		t.Fatal(got)
	}
	for i, r := range e.sourceRanges {
		if got[r.start:r.end] != parts[i] {
			t.Fatalf("lost %q in %q", parts[i], got)
		}
	}
}

func TestKeepSeparateExits(t *testing.T) {
	guard := func(cond, stmt string) string {
		return "    if (" + cond + ") {\n        " + stmt + "\n    }\n"
	}
	for _, body := range []string{
		guard("a", "return v1;") + guard("b", "return v2;"),
		guard("a", "return v1;") + "L_join: ;\n" + guard("b", "return v1;"),
		guard("a", "return f();") + guard("b", "return f();"),
		guard(strings.Repeat("a", 60), "break;") + guard(strings.Repeat("b", 60), "break;"),
	} {
		e := &ssaEmitter{}
		e.body.WriteString(body)
		e.compactGuards(0)
		if got := e.body.String(); strings.Count(got, "if (") != 2 || strings.Contains(got, "{") {
			t.Fatal(got)
		}
	}
}
