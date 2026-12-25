package csource

import (
	"strings"
	"testing"
)

func TestTailCompoundClonesReturnAndNestedGoto(t *testing.T) {
	body := `{
    if (x) goto L_a;
    y = 0;
L_a: ;
    if (c) goto L_b;
    return 0;
L_b: ;
    return 1;
}`
	edits := tailCompoundGotoEditsMasked(body, body, 32, 2048, 100000)
	out := applyTextEdits(body, edits)
	if strings.Contains(out, "goto L_a") || strings.Contains(out, "goto L_b") {
		t.Fatalf("tail gotos were not cloned:\n%s", out)
	}
	if !strings.Contains(out, "if (c) { return 1; }") {
		t.Fatalf("nested goto tail was not expanded:\n%s", out)
	}
}

func TestTailCompoundRejectsLoopTarget(t *testing.T) {
	body := `{
    if (x) goto L_loop;
L_loop: ;
    while (1) { if (y) break; }
    return 0;
}`
	edits := tailCompoundGotoEditsMasked(body, body, 32, 2048, 100000)
	if len(edits) != 0 {
		t.Fatalf("loop target must not be cloned: %#v", edits)
	}
}
