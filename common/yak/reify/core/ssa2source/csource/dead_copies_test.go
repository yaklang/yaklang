package csource

import (
	"strings"
	"testing"
)

func copyTestEmitter() *ssaEmitter {
	word := unsignedType(8)
	return &ssaEmitter{
		// Coalescing can give a phi another value's spelling.
		phiValues:     map[int64]bool{11: true, 12: true, 13: true},
		written:       map[int64]string{11: "v1", 12: "v2", 13: "v3", 4: "v4"},
		declNameTypes: map[string]*CType{"v1": word, "v2": word, "v3": word, "v4": word, "p0": word},
	}
}

func TestDeadCopiesUseFinalBodyOffsets(t *testing.T) {
	for _, skipMap := range []bool{false, true} {
		e := copyTestEmitter()
		e.skipSourceMap = skipMap
		e.params = []*Local{{Name: "p0", Type: unsignedType(8)}}
		const header = "L_entry: ;\n    consume(p0);\n"
		const kept = "        return v4;\n"
		e.frameStorage = "frame_data"
		e.out.WriteString(header)
		s := &cStructurer{e: e}
		for _, store := range []string{"    *((uint64_t *)(frame - 0x8)) = p0;", "    frame_data.u64[17] = p0;"} {
			s.emitIndentedInst("    ", func() {
				start := e.out.Len()
				e.out.WriteString(store + "\n")
				e.recordCopySite(start, e.out.Len(), store)
			})
		}
		e.out.WriteString("        v1 = v2;\n")
		start := e.out.Len()
		e.out.WriteString(kept)
		e.body.WriteString(e.out.String())
		if !skipMap {
			e.sourceRanges = []sourceRange{{start: start, end: e.body.Len()}}
		}
		e.collectBodyCopySites()
		e.stripDeadPhiCopies(0)
		if got := e.body.String(); got != header+kept {
			t.Fatalf("skipSourceMap=%t: unexpected text after removing copies: %q", skipMap, got)
		}
		if !skipMap {
			r := e.sourceRanges[0]
			if r.start != len(header) || r.end != len(header+kept) {
				t.Fatalf("unexpected return range: %+v", r)
			}
		}
	}
}

func TestDeadCopiesKeepObservableFrameStores(t *testing.T) {
	for _, body := range []string{
		"frame_data.u64[next()] = p0;\n",
		"other.u64[17] = p0;\n",
		"frame_data.u64[17] = p0;\nreturn frame_data.u64[17];\n",
		"frame_data.u64[17] = p0;\nconsume(frame);\n",
	} {
		e := copyTestEmitter()
		e.frameStorage = "frame_data"
		e.params = []*Local{{Name: "p0", Type: unsignedType(8)}}
		e.body.WriteString(body)
		e.collectBodyCopySites()
		e.stripDeadPhiCopies(0)
		if got := e.body.String(); got != body {
			t.Fatalf("changed observable frame store %q to %q", body, got)
		}
	}
}

func TestDeadPhiCopiesRemoveUnobservedCycle(t *testing.T) {
	e := copyTestEmitter()
	for _, line := range []string{
		"    v1 = p0;",
		"    while (1) {",
		"        v2 = (uint64_t)(v1);",
		"        v1 = v2;",
		"        v3 = 0x5ULL;",
		"        v4 = 0;",
		"        if (v4) {",
		"            break;",
		"        }",
		"    }",
		"    return v4;",
	} {
		e.writeStatement(line)
	}
	e.stripDeadPhiCopies(0)
	e.writeTempDeclarations()
	if got := e.out.String(); got != "    uint64_t v4;\n" {
		t.Fatalf("declarations after dead cycle: %q", got)
	}
	if got := e.body.String(); strings.Contains(got, "v1") || strings.Contains(got, "v2") || strings.Contains(got, "v3") || !strings.Contains(got, "v4 = 0;") {
		t.Fatalf("unexpected surviving copies:\n%s", got)
	}
}

func TestDeadPhiCopiesKeepAllLiveEdges(t *testing.T) {
	e := copyTestEmitter()
	for _, line := range []string{
		"    v1 = p0;",
		"L_top: ;",
		"    v2 = v1;",
		"    if (v4) {",
		"        v1 = v3;",
		"        goto L_top;",
		"    }",
		"    return v2;",
	} {
		e.writeStatement(line)
	}
	before := e.body.String()
	e.stripDeadPhiCopies(0)
	if got := e.body.String(); got != before {
		t.Fatalf("lost a writer on the backedge:\n%s", got)
	}
}

func TestDeadPhiCopiesKeepEffectsAndEscapes(t *testing.T) {
	for _, line := range []string{
		"v1 = f();", "v1 = (*p0);", "v1 = (p0 / v4);", "v1 = (uint64_t)(f());", "v1 = v99;",
		"v4 = p0;", "p0 = v4;", "v1 = v4++;", "v1 = p0; /* keep */",
		"/* text\n    v1 = 0;\n*/", `f("v1 = 0;");`,
	} {
		e := copyTestEmitter()
		e.writeStatement(line)
		before := e.body.String()
		e.stripDeadPhiCopies(0)
		if got := e.body.String(); got != before {
			t.Errorf("unexpected edit: %q -> %q", before, got)
		}
	}
	e := copyTestEmitter()
	e.declNameTypes["p0"] = &CType{Kind: TypeUInt, Alias: "volatile uint64_t"}
	e.writeStatement("v2 = p0;")
	e.writeStatement("v1 = 0;")
	e.writeStatement("f(&v1);")
	before := e.body.String()
	e.stripDeadPhiCopies(0)
	if got := e.body.String(); got != before {
		t.Fatalf("volatile read or address-taken write disappeared:\n%s", got)
	}
}

func TestDeadPhiCopiesRemapOnlyCurrentBody(t *testing.T) {
	e := copyTestEmitter()
	e.declNameTypes["v1"] = voidPointerCType()
	e.writeStatement(`    v1 = "message \"with quotes\"";`)
	n := e.body.Len()
	const kept = "    return v4;"
	e.writeStatement(kept)
	prev := sourceRange{start: 21, end: 78}
	e.sourceRanges = []sourceRange{prev, {start: 0, end: n}, {start: n, end: e.body.Len()}}
	e.stripDeadPhiCopies(1)
	if got := e.body.String(); got != kept+"\n" {
		t.Fatalf("unexpected body: %q", got)
	}
	a, b, c := e.sourceRanges[0], e.sourceRanges[1], e.sourceRanges[2]
	if a.start != prev.start || a.end != prev.end || b.start != b.end || c.start != 0 || c.end != e.body.Len() {
		t.Fatalf("incorrect source ranges: %+v", e.sourceRanges)
	}
}
