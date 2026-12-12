package csource

import (
	"strings"
	"testing"
)

const crossedBody = `    if (flag()) {
        v1 = a();
        if (v1 == 0) goto L_null;
L_value: ;
        consume(v1);
        finish();
    } else {
        v1 = b();
        if (v1 != 0) goto L_value;
L_null: ;
        reset();
    }
    tail();
`

func TestCrossedArmsWithCompoundLiteral(t *testing.T) {
	const store = "memcpy(v1, (struct node *[]){ v2 }, sizeof v2);"
	e := &ssaEmitter{}
	e.body.WriteString(strings.Replace(crossedBody, "consume(v1);", store, 1))
	e.joinCrossedArms(0)
	if s := e.body.String(); strings.Contains(s, "goto ") || strings.Count(s, store) != 1 || !strings.Contains(s, "if (v1 != 0) {\n        "+store) {
		t.Fatal(s)
	}
	for _, s := range []string{"{ call(); }", "consume((void *[]){ v1, v2 });\n", "consume((void *[]){ v2 );\n", "consume((T[]){ v2 }{});\n"} {
		if !armHasBlock(s) {
			t.Errorf("unexpected initializer: %s", s)
		}
	}
}

func TestCrossedArmsReuseTheSelectedValue(t *testing.T) {
	const want = `    if (flag()) {
        v1 = a();
    } else {
        v1 = b();
    }
    if (v1 != 0) {
        consume(v1);
        finish();
    } else {
        reset();
    }
    tail();
`
	e := &ssaEmitter{}
	e.body.WriteString(crossedBody)
	parts := []string{"v1 = a();", "if (v1 == 0)", "consume(v1);", "finish();", "v1 = b();", "if (v1 != 0)", "reset();", "tail();"}
	for _, s := range parts {
		pos := strings.Index(crossedBody, s)
		e.sourceRanges = append(e.sourceRanges, sourceRange{start: pos, end: pos + len(s)})
	}
	e.joinCrossedArms(0)
	got := e.body.String()
	if got != want {
		t.Fatal(got)
	}
	for i, r := range e.sourceRanges {
		part := parts[i]
		if strings.HasPrefix(part, "if (") {
			part = "    if (v1 != 0) {"
		}
		if got[r.start:r.end] != part {
			t.Fatalf("lost %q: %s", part, got)
		}
	}
}

func TestCrossedArmsKeepExternalAndDifferentPaths(t *testing.T) {
	for _, body := range []string{
		"    goto L_null;\n" + crossedBody,
		strings.Replace(crossedBody, "v1 != 0", "v1 == 0", 1),
		strings.Replace(crossedBody, "v1 != 0", "v2 != 0", 1),
		strings.Replace(crossedBody, "v1 != 0", "v1 != p0", 1),
		strings.Replace(crossedBody, "L_value: ;", "L_other: ;", 1),
		strings.Replace(crossedBody, "reset();", "if (f()) return;", 1),
		strings.Replace(crossedBody, "finish();", "goto L_exit;", 1),
		strings.Replace(crossedBody, "consume(v1);", "consume(\n            v1);", 1),
	} {
		e := &ssaEmitter{}
		e.body.WriteString(body)
		e.joinCrossedArms(0)
		if e.body.String() != body {
			t.Fatal(e.body.String())
		}
	}
}
