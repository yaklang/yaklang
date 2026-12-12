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
	e.stripUnusedLabels()
	text := e.body.String()
	if strings.Contains(text, "L_dead") || !strings.Contains(text, "L_used") {
		t.Fatalf("kept the wrong labels:\n%s", text)
	}
	if got := text[e.sourceRanges[0].start:e.sourceRanges[0].end]; got != "return x;" {
		t.Fatalf("source range moved: %q", got)
	}
}
