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
	// Replacing a complete code span that crosses a string literal is safe
	// when the replacement's literal/comment tokens are self-contained.
	e = &ssaEmitter{}
	_, _ = e.readableTextInfo(old)
	wrapStart := strings.Index(old, "x =")
	wrapEnd := strings.Index(old, "return y")
	if wrapStart < 0 || wrapEnd < 0 {
		t.Fatal("fixture missing wrap range")
	}
	wrapEdits := normalizeSimplifyEdits(old, []textEdit{{start: wrapStart, end: wrapEnd, text: `x = __wrap("a//b"); `}})
	buf = buf[:0]
	nextWrap, _ := applySimplifyEditsInto(old, nil, wrapEdits, &buf)
	if !e.updateReadableMaskAfterEdits(old, wrapEdits, nextWrap) {
		t.Fatal("multi-span edit with complete literal failed incremental update")
	}
	gotSpans2, got2 := e.readableTextInfo(nextWrap)
	wantSpans2 := codeSpans(nextWrap)
	want2 := maskRenderedC(nextWrap, wantSpans2)
	if got2 != want2 {
		t.Fatalf("multi-span mask mismatch:\n got %q\nwant %q", got2, want2)
	}
	if len(gotSpans2) != len(wantSpans2) {
		t.Fatalf("multi-span span count = %d, want %d", len(gotSpans2), len(wantSpans2))
	}
	for i := range gotSpans2 {
		if gotSpans2[i] != wantSpans2[i] {
			t.Fatalf("multi-span span %d = %+v, want %+v", i, gotSpans2[i], wantSpans2[i])
		}
	}
}
