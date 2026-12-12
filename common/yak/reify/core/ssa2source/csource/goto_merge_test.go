package csource

import (
	"strings"
	"testing"
)

func TestMergeGotoArmsJoinsSameTarget(t *testing.T) {
	body := "    if ((a == 1)) {\n        goto L_x;\n    }\n    if ((a == 2)) {\n        goto L_x;\n    }\n    if ((a == 3)) {\n        goto L_y;\n    }\n"
	e := &ssaEmitter{}
	e.body.WriteString(body)
	e.mergeGotoArms(0)
	text := e.body.String()
	if !strings.Contains(text, "if ((a == 1) || (a == 2)) {") {
		t.Fatalf("did not join the same-target branches:\n%s", text)
	}
	if strings.Count(text, "goto L_x;") != 1 || strings.Count(text, "goto L_y;") != 1 {
		t.Fatalf("wrote the wrong jumps:\n%s", text)
	}
}

func TestApplyAndRemapEdits(t *testing.T) {
	const text = "abcdef"
	edits := []textEdit{{start: 2, end: 4, text: "XYZW"}}
	if got := applyTextEdits(text, edits); got != "abXYZWef" {
		t.Fatalf("apply: %q", got)
	}
	if got := remapEdited(5, edits); got != 7 {
		t.Fatalf("remap after: %d", got)
	}
	if got := remapEdited(3, edits); got != 2 {
		t.Fatalf("remap inside: %d", got)
	}
}
