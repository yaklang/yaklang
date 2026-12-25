package csource

import (
	"reflect"
	"regexp"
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

func TestStatementMatchesPreserveSourceOffsets(t *testing.T) {
	// Include a nested candidate following a rejected outer one, multiple
	// occurrences on one line, absent capture groups and a final partial line.
	body := "noise if (a) if (b)\n    if (a) {\n        if (a && b) {\n            goto L_A;\n        }\n    }\n" +
		"\tL_A: ; \t\nL_B: ;\n    return v1;\n" +
		"    v1 = (*((int32_t *)(v2)));\n    (*((int32_t *)(v3))) = v4;"
	for _, tc := range []struct {
		literal string
		pattern *regexp.Regexp
	}{
		{"if (", gotoArmPattern},
		{"if (", shortExit},
		{": ;", labelLinePattern},
		{": ;", tailLabelPattern},
		{"(*((", cellPointerAccess},
	} {
		allLines := strings.Replace(tc.pattern.String(), "\\A", "^", 1)
		want := regexp.MustCompile("(?m)"+allLines).FindAllStringSubmatchIndex(body, -1)
		got := statementMatches(body, tc.literal, tc.pattern)
		if len(want) == 0 || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v, want %v", tc.pattern, got, want)
		}
	}
}

func TestLabelJumpBoundaries(t *testing.T) {
	const body = "goto L_; mygoto L_a; if (ok) goto L_bb;goto L_34_; πgoto L_x; goto L_y : goto L_z;"
	var jump labelJump
	for _, m := range labelTargetPattern.FindAllStringSubmatchIndex(body, -1) {
		if !jump.next(body) || jump.start != m[0] || jump.end != m[1] || jump.name != body[m[2]:m[3]] {
			t.Fatalf("got %+v, want %v", jump, m)
		}
	}
	if jump.next(body) {
		t.Fatalf("extra jump %+v", jump)
	}
}

func TestTrailingContinueEdits(t *testing.T) {
	body := "    while (x) {\n        work();\n        continue;\n    }\n" +
		"    do {\n        if (y) {\n            continue;\n        }\n        continue;\n    } while (z);\n" +
		"    while (a) {\n        switch (b) {\n        case 1:\n            continue;\n        }\n    }\n"
	out := applyTextEdits(body, trailingContinueEdits(body))
	if strings.Count(out, "continue;") != 2 {
		t.Fatalf("expected two loop-tail continues removed and two kept:\n%s", out)
	}
	if strings.Contains(out, "        continue;\n    }") {
		t.Fatalf("trailing loop continue was not removed:\n%s", out)
	}
}
