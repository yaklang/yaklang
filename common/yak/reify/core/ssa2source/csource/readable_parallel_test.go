package csource

import (
	"strings"
	"testing"
)

func TestPartitionReadableChunksIgnoresBracesInStringsAndComments(t *testing.T) {
	text := strings.Join([]string{
		"/* top { comment */",
		"static void f0(void) {", // brace: opens function
		"    const char *s = \"}\"; /* } */",
		"    if (x) {",
		"        y = 1;",
		"    }",
		"}",
		"static void f1(void) {",
		"    z = 2;",
		"}",
		"",
	}, "\n")
	spans := codeSpans(text)
	masked := maskRenderedC(text, spans)
	chunks := partitionReadableChunks(text, masked, 8)
	if len(chunks) != 2 {
		t.Fatalf("expected two chunks, got %d: %#v", len(chunks), chunks)
	}
	joined := chunks[0] + chunks[1]
	if joined != text {
		t.Fatalf("chunks do not reassemble input:\n%q", joined)
	}
	if !strings.HasPrefix(chunks[0], "/* top") || !strings.HasSuffix(chunks[0], "}\n") {
		t.Fatalf("unexpected first chunk boundary: %q", chunks[0])
	}
	if !strings.HasPrefix(chunks[1], "static void f1") {
		t.Fatalf("unexpected second chunk start: %q", chunks[1])
	}
}

func TestPartitionReadableChunksRejectsUnbalancedBraces(t *testing.T) {
	text := "static void f(void) {\n    x = 1;\n"
	if chunks := partitionReadableChunks(text, text, 4); chunks != nil {
		t.Fatalf("unbalanced input split into %d chunks", len(chunks))
	}
}

func TestRunReadableGroupsParallelMatchesSequential(t *testing.T) {
	filler := strings.Repeat("    x = x + 1;\n", 6000)
	var b strings.Builder
	for i := 0; i < 3; i++ {
		b.WriteString("static void f")
		b.WriteByte(byte('0' + i))
		b.WriteString("(void) {\n")
		b.WriteString("L_unused_")
		b.WriteByte(byte('0' + i))
		b.WriteString(": ;\n")
		b.WriteString(filler)
		b.WriteString("}\n")
	}
	body := b.String()
	groups := []readableEditGroup{{
		rounds:     2,
		collectors: []readableEditCollector{collectReadableUnusedLabelEdits},
	}}
	seqE := &ssaEmitter{readableC: true, skipSourceMap: true}
	seqOut := seqE.runReadableEditGroups(body, groups)
	if strings.Contains(seqOut, "L_unused_") {
		t.Fatal("sequential cleanup did not remove unused labels")
	}
	parE := &ssaEmitter{readableC: true, skipSourceMap: true}
	parOut, ok := parE.runReadableGroupsParallel(body, groups)
	if !ok {
		t.Fatal("parallel cleanup did not split body")
	}
	if parOut != seqOut {
		t.Fatalf("parallel output differs from sequential output")
	}
}

func TestRunReadableGroupsParallelUsesGlobalParamSignatures(t *testing.T) {
	filler := strings.Repeat("    x = x + 1;\n", 6000)
	var b strings.Builder
	b.WriteString("static uint64_t callee(void *p0) {\n")
	b.WriteString(filler)
	b.WriteString("}\n")
	b.WriteString("static uint64_t caller(uint64_t p0) {\n")
	b.WriteString(filler)
	b.WriteString("    return callee(((uint64_t)(uintptr_t)(p0)));\n")
	b.WriteString("}\n")
	body := b.String()
	groups := []readableEditGroup{{
		rounds:     2,
		collectors: []readableEditCollector{collectReadableCallArgumentEdits},
	}}
	newEmitter := func() *ssaEmitter {
		return &ssaEmitter{
			readableC:     true,
			skipSourceMap: true,
			p:             &platform{bits: 64, pointerSize: 8},
			model:         &Model{},
		}
	}
	seqE := newEmitter()
	seqOut := seqE.runReadableEditGroups(body, groups)
	if !strings.Contains(seqOut, "__reify_ptr(((uint64_t)(uintptr_t)(p0)))") {
		t.Fatalf("fixture did not trigger pointer argument recovery")
	}
	parE := newEmitter()
	parOut, ok := parE.runReadableGroupsParallel(body, groups)
	if !ok {
		t.Fatal("parallel cleanup did not split body")
	}
	if parOut != seqOut {
		t.Fatal("parallel output differs from sequential output")
	}
}
