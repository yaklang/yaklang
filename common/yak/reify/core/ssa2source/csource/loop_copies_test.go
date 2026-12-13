package csource

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestLoopCopiesKeepExitOrigins(t *testing.T) {
	const body = `    while (1) {
        step();
        if (v1 == 0) {
            v2 = v1;
            v3 = v2;
            break;
        }
        v2 = v1;
        v3 = v2;
        if (v2 != p0) {
            v4 = p0;
        } else {
            v4 = p0;
            continue;
        }
        use(v3, v4);
    }
`
	const want = `    while (1) {
        step();
        v2 = v1;
        v3 = v2;
        if (v1 == 0) break;
        v4 = p0;
        if (v2 == p0) continue;
        use(v3, v4);
    }
`
	e := copyTestEmitter()
	e.body.WriteString(body)
	// Earlier functions already have translation-unit offsets.
	prev := sourceRange{start: 20, end: 30}
	e.sourceRanges = []sourceRange{prev}
	mark := func(id core.InstructionID, text string) {
		i := strings.Index(body, text)
		if i < 0 {
			t.Fatal(text)
		}
		e.sourceRanges = append(e.sourceRanges, sourceRange{start: i, end: i + len(text), origin: core.InstructionLocation{ID: id, Address: uint64(id)}})
	}
	mark(1, "step();\n")
	mark(2, "if (v1 == 0)")
	mark(3, "v2 = v1;\n            v3 = v2;\n            break;\n")
	mark(4, "v2 = v1;\n        v3 = v2;\n")
	mark(5, "if (v2 != p0)")
	mark(6, "v4 = p0;\n        } else")
	mark(7, "v4 = p0;\n            continue;\n")
	mark(8, "use(v3, v4);")
	e.shareLoopCopies(1)
	e.compactGuards(1)
	if e.body.String() != want || e.sourceRanges[0].start != prev.start || e.sourceRanges[0].end != prev.end {
		t.Fatalf("unexpected rewrite:\n%s", e.body.String())
	}
	expected := []string{"", "1", "34", "34", "23", "67", "57", "8", ""}
	for i, line := range buildSourceMap(want, e.sourceRanges[1:]) {
		var ids string
		for _, ins := range line.Instructions {
			ids += string('0' + rune(ins.ID))
		}
		if ids != expected[i] {
			t.Errorf("line %q got origins %s, want %s", line.Text, ids, expected[i])
		}
	}
}

func TestLoopCopiesRejectChangedConditionsAndEffects(t *testing.T) {
	for _, pair := range [][2]string{
		{"v1 = v2;", "v1 = v2;"},
		{"v2 = v1;", "v2 = v3;"},
		{"v2 = f();", "v2 = f();"},
		{"v2 = *v1;", "v2 = *v1;"},
		{"*v2 = v1;", "*v2 = v1;"},
		{"v2 = v9;", "v2 = v9;"},
		{"v2 = v1;", "L_join: ;\n    v2 = v1;"},
	} {
		e := copyTestEmitter()
		s := "    if (v1 == 0) {\n        " + pair[0] + "\n        break;\n    }\n    " + pair[1] + "\n"
		e.body.WriteString(s)
		e.shareLoopCopies(0)
		if e.body.String() != s {
			t.Errorf("changed %s", s)
		}
	}
}

func TestShareLoopSetup(t *testing.T) {
	const src = `    if (v1 != 0x4ULL) {
        v2 = p0;
        v3 = v1;
    } else {
        v2 = p0;
        while (1) {
            v3 = next(v2);
            if (v3 != 0x4ULL) break;
        }
    }
    return v3;
`
	render := func(input string, narrow bool) *ssaEmitter {
		e := copyTestEmitter()
		e.model = &Model{}
		if narrow {
			e.declNameTypes["v3"] = unsignedType(4)
		}
		e.body.WriteString(input)
		for _, text := range []string{"v1 != 0x4ULL", "v2 = p0;", "v3 = v1;", "v3 = next(v2)"} {
			p := strings.LastIndex(input, text)
			if p >= 0 {
				e.sourceRanges = append(e.sourceRanges, sourceRange{start: p, end: p + len(text)})
			}
		}
		e.shareLoopCopies(0)
		return e
	}
	const want = `    v2 = p0;
    v3 = v1;
    if (v1 == 0x4ULL) {
        while (1) {
            v3 = next(v2);
            if (v3 != 0x4ULL) break;
        }
    }
    return v3;
`
	e := render(src, false)
	if e.body.String() != want {
		t.Fatalf("unexpected loop:\n%s", e.body.String())
	}
	for i, part := range []string{"v1 == 0x4ULL", "v2 = p0;", "v3 = v1;", "v3 = next(v2)"} {
		r := e.sourceRanges[i]
		if !strings.Contains(want[r.start:r.end], part) {
			t.Errorf("lost source: %s", part)
		}
	}
	for _, other := range []string{
		strings.Replace(src, "next(v2)", "next(v3)", 1),
		strings.Replace(src, "v2 = p0", "v2 = v1", 1),
		strings.ReplaceAll(src, "v2 = p0", "v1 = p0"),
		"    escape(&v3);\n" + src,
		strings.Replace(src, "v3 = next(v2);", "consume(v2);", 1),
	} {
		if got := render(other, false).body.String(); got != other {
			t.Errorf("changed unsafe setup:\n%s", got)
		}
	}
	if got := render(src, true).body.String(); got != src {
		t.Error("accepted a narrowing copy")
	}
}

func TestGuardedStep(t *testing.T) {
	const before = `    v2 = (v1 - 0x1ULL);
    if (p0[v1]) break;
    v1 = v2;
`
	const after = `    if (p0[v1]) break;
    v1 = (v1 - 0x1ULL);
`
	e := slotCopyEmitter()
	e.body.WriteString(before)
	for _, s := range []string{"v2 = (v1 - 0x1ULL)", "if (p0[v1]) break", "v1 = v2"} {
		pos := strings.Index(before, s)
		e.sourceRanges = append(e.sourceRanges, sourceRange{start: pos, end: pos + len(s)})
	}
	e.guardedSteps(0)
	got := e.body.String()
	if got != after {
		t.Fatal(got)
	}
	for i, r := range e.sourceRanges {
		want := "v1 = (v1 - 0x1ULL)"
		if i == 1 {
			want = "if (p0[v1]) break"
		}
		if got[r.start:r.end] != want {
			t.Fatal(r)
		}
	}
	for _, src := range []string{
		before + "    read(v2);\n", "    save(&v1);\n" + before,
		strings.Replace(before, "p0[v1]", "p0[v1++]", 1),
		strings.Replace(before, "v1 = v2", "v3 = v2", 1),
	} {
		e := slotCopyEmitter()
		e.body.WriteString(src)
		e.guardedSteps(0)
		if e.body.String() != src {
			t.Fatal(e.body.String())
		}
	}
}
