package csource

import (
	"strings"
	"testing"
)

func TestDirectPhiWriteKeepsOrderAndReaders(t *testing.T) {
	e := copyTestEmitter()
	e.written[400] = "v400"
	e.declNameTypes["v400"] = e.declNameTypes["v1"]
	e.sourceRanges = []sourceRange{{start: 10, end: 22}}
	for _, line := range []string{
		"    v400 = produce();",
		"    observe(v400);",
		"    /* stride 0x18 */",
		"    v1 = v400;",
		"    return v1;",
	} {
		start := e.body.Len()
		e.writeStatement(line)
		e.sourceRanges = append(e.sourceRanges, sourceRange{start: start, end: e.body.Len()})
	}
	e.directPhiWrites(1)
	body := e.body.String()
	if body != "    v1 = produce();\n    observe(v1);\n    /* stride 0x18 */\n    return v1;\n" {
		t.Fatalf("unexpected result:\n%s", body)
	}
	if r := e.sourceRanges[0]; r.start != 10 || r.end != 22 {
		t.Fatalf("moved earlier range: %+v", r)
	}
	if r := e.sourceRanges[2]; body[r.start:r.end] != "    observe(v1);\n" {
		t.Fatalf("reader range: %+v", r)
	}
	if r := e.sourceRanges[4]; r.start != r.end {
		t.Fatalf("removed copy range: %+v", r)
	}
	e.writeTempDeclarations()
	if strings.Contains(e.out.String(), "v400") {
		t.Fatal(e.out.String())
	}
}

func TestDirectPhiWriteRetainsCopyOrigin(t *testing.T) {
	e := copyTestEmitter()
	e.writeStatement("    v4 = produce();")
	start := e.body.Len()
	e.writeStatement("    v1 = v4;")
	r := sourceRange{start: start, end: e.body.Len()}
	r.origin.ID = 2
	e.sourceRanges = []sourceRange{r}
	e.directPhiWrites(0)
	got := e.sourceRanges[0]
	if body := e.body.String(); body != "    v1 = produce();\n" || body[got.start:got.end] != "v1" || got.origin.ID != 2 {
		t.Fatalf("copy origin lost: %+v in %q", got, body)
	}
}

func TestDirectPhiWriteKeepsIndependentNames(t *testing.T) {
	for _, tc := range []struct{ name, before, between, after string }{
		{"previous read", "observe(v4);", "", ""},
		{"later read", "", "", "observe(v4);"},
		{"old destination", "", "observe(v1);", ""},
		{"overwritten destination", "", "v1 = next();", ""},
		{"branch", "", "if (p0) return v3;", ""},
		{"goto", "", "goto L_end;", ""},
		{"label", "", "L_end: ;", ""},
		{"scope", "", "} else {", ""},
		{"address taken", "save(&(v1));", "", ""},
		{"wrapped address", "save(&(\n        v1));", "", ""},
		{"address passed", "", "save(&v4);", ""},
		{"string", "", "observe(\"v4\");", ""},
		{"field", "", "observe(p0->v4);", ""},
		{"self read", "", "", ""},
		{"different width", "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := copyTestEmitter()
			if tc.name == "different width" {
				e.declNameTypes["v4"] = unsignedType(4)
			}
			def := "v4 = produce();"
			if tc.name == "self read" {
				def = "v4 = produce(v4);"
			}
			for _, line := range []string{tc.before, def, tc.between, "v1 = v4;", tc.after, "return v1;"} {
				if line != "" {
					e.writeStatement("    " + line)
				}
			}
			original := e.body.String()
			e.directPhiWrites(0)
			if got := e.body.String(); got != original {
				t.Fatalf("rewrote:\n%s\nas:\n%s", original, got)
			}
		})
	}
}
