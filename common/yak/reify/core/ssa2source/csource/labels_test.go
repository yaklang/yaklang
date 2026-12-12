package csource

import (
	"strings"
	"testing"
)

func TestStripUnusedLabelsKeepsNamedOnes(t *testing.T) {
	const body = "    if (a) {\n        goto L_used;\n    }\nL_used: ;\n    x = 1;\nL_dead: ;\n    return x;\n"
	start := strings.Index(body, "return x;")
	e := &ssaEmitter{}
	e.body.WriteString(body)
	e.sourceRanges = []sourceRange{{start: start, end: start + len("return x;")}}
	e.stripUnusedLabels(0)
	text := e.body.String()
	if strings.Contains(text, "L_dead") || !strings.Contains(text, "L_used") {
		t.Fatalf("kept the wrong labels:\n%s", text)
	}
	if got := text[e.sourceRanges[0].start:e.sourceRanges[0].end]; got != "return x;" {
		t.Fatalf("source range moved: %q", got)
	}
}

func TestBodyEditsLeaveEarlierFunctionsInPlace(t *testing.T) {
	const body = "L_unused: ;\n    if (a) {\n        goto L_x;\n    }\n    if (b) {\n        goto L_x;\n    }\nL_x: ;\n    return x;\n"
	e := &ssaEmitter{}
	e.body.WriteString(body)
	start := strings.Index(body, "return x;")
	e.sourceRanges = []sourceRange{{start: 200, end: 220}, {start: start, end: start + len("return x;")}}
	e.stripUnusedLabels(1)
	e.mergeGotoArms(1)
	prev, current := e.sourceRanges[0], e.sourceRanges[1]
	if prev.start != 200 || prev.end != 220 || e.body.String()[current.start:current.end] != "return x;" {
		t.Fatalf("incorrect prior or current function offsets: %v", e.sourceRanges)
	}
}
