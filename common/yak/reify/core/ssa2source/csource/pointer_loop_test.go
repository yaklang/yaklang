package csource

import (
	"strings"
	"testing"
)

func TestPointerLoop(t *testing.T) {
	const body = `    if (v1 != 0) {
        while (1) {
            v2 = next(v1);
            if (stop(v1)) return 1;
            if (v2 == 0) break;
            v1 = v2;
        }
    }
    return 0;
`
	emit := func(src string, next *CType) *ssaEmitter {
		e := copyTestEmitter()
		e.model = &Model{}
		e.declNameTypes["v1"] = voidPointerCType()
		e.declNameTypes["v2"] = next
		e.body.WriteString(src)
		for _, part := range []string{"v1 != 0", "v2 == 0", "v2 = next(v1)", "v1 = v2"} {
			if pos := strings.Index(src, part); pos >= 0 {
				e.sourceRanges = append(e.sourceRanges, sourceRange{start: pos, end: pos + len(part)})
			}
		}
		e.recoverPointerLoop(0)
		return e
	}
	const want = `    while (1) {
        if (v1 == 0) break;
        v2 = next(v1);
        if (stop(v1)) return 1;
        v1 = v2;
    }
    return 0;
`
	e := emit(body, voidPointerCType())
	if text := e.body.String(); text != want {
		t.Fatalf("unexpected pointer walk:\n%s", text)
	}
	for i, r := range e.sourceRanges {
		part := []string{"v1 == 0", "v1 == 0", "v2 = next(v1)", "v1 = v2"}[i]
		if !strings.Contains(want[r.start:r.end], part) {
			t.Errorf("missing origin: %s", part)
		}
	}
	for _, tc := range [][2]string{
		{"return 0;", "return v1;"},
		{"v1 = v2;", "v1 = v3;"},
		{"next(v1)", "next(&((v1)))"},
		{"return 1;", "continue;"},
		{"return 1;", "goto L_exit;"},
		{"v1 != 0", "v1 != 0 && valid(v1)"},
		{"v2 == 0", "v2 == 0 || stop(v1)"},
		{"v2 == 0", "v3 == 0"},
		{"v1 = v2;", "v1 = v2;\n            consume(v1);"},
		{"    return 0;", "    if (v1) consume(v1);"},
		{"    }\n    return", "    } else {\n        cleanup();\n    }\n    return"},
	} {
		src := strings.Replace(body, tc[0], tc[1], 1)
		if got := emit(src, voidPointerCType()).body.String(); got != src {
			t.Errorf("changed unsafe loop:\n%s", got)
		}
	}
	if got := emit(body, unsignedType(8)).body.String(); got != body {
		t.Fatalf("changed integer successor:\n%s", got)
	}
}
