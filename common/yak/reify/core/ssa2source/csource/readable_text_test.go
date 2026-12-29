package csource

import (
	"strings"
	"testing"
)

func TestIncrementalMaskAfterEditsMatchesFreshMask(t *testing.T) {
	old := "int f(void) {\n    x = \"a//b\"; /* keep */\n    return y + 1;\n}\n"
	e := &ssaEmitter{}
	spans, masked := e.readableTextInfo(old)
	if len(spans) == 0 || len(masked) != len(old) {
		t.Fatalf("initial mask failed: spans=%d masked=%d", len(spans), len(old))
	}
	start := strings.Index(old, "y + 1")
	if start < 0 {
		t.Fatal("fixture missing expression")
	}
	edits := normalizeSimplifyEdits(old, []textEdit{{start: start, end: start + len("y + 1"), text: "(uint64_t)y +\n        1"}})
	var buf []byte
	next, _ := applySimplifyEditsInto(old, nil, edits, &buf)
	if next == old {
		t.Fatal("edit did not change text")
	}
	if !e.updateReadableMaskAfterEdits(old, edits, next) {
		t.Fatal("safe edit failed incremental update")
	}
	gotSpans, got := e.readableTextInfo(next)
	wantSpans := codeSpans(next)
	want := maskRenderedC(next, wantSpans)
	if got != want {
		t.Fatalf("mask mismatch:\n got %q\nwant %q", got, want)
	}
	if len(gotSpans) != len(wantSpans) {
		t.Fatalf("span count = %d, want %d", len(gotSpans), len(wantSpans))
	}
	for i := range gotSpans {
		if gotSpans[i] != wantSpans[i] {
			t.Fatalf("span %d = %+v, want %+v", i, gotSpans[i], wantSpans[i])
		}
	}
	// An edit inside a string must fall back to a full recompute.
	inString := strings.Index(old, "a//b")
	if inString < 0 {
		t.Fatal("fixture missing string")
	}
	badEdits := normalizeSimplifyEdits(old, []textEdit{{start: inString, end: inString + 4, text: "zzzz"}})
	buf = buf[:0]
	nextBad, _ := applySimplifyEditsInto(old, nil, badEdits, &buf)
	if e.updateReadableMaskAfterEdits(old, badEdits, nextBad) {
		t.Fatal("edit inside string must not update incrementally")
	}
}
