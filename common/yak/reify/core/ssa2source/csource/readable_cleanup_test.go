package csource

import (
	"strings"
	"testing"
)

func TestReadableBranchCleanupInvertsEmptyThenElse(t *testing.T) {
	text := `static void f(void) {
    if ((uint32_t)(x) == 0) {
    } else {
        y = 1;
    }
    if (flag) {
        z = 2;
    } else {
    }
}
`
	next, _ := applySimplifyEdits(text, nil, collectReadableBranchCleanupEdits(nil, text))
	if strings.Contains(next, "{\n    } else {") || strings.Contains(next, "else {\n    }") {
		t.Fatalf("empty branch survived cleanup:\n%s", next)
	}
	if !strings.Contains(next, "if ((uint32_t)(x) != 0) {") {
		t.Fatalf("expected inverted condition, got:\n%s", next)
	}
	if !strings.Contains(next, "if (flag) {") || !strings.Contains(next, "z = 2;") || strings.Contains(next, "else") {
		t.Fatalf("expected empty else removal, got:\n%s", next)
	}
}

func TestReadableDeadCodeAfterTerminalDropped(t *testing.T) {
	text := `static void f(void) {
    while (1) {
        if (x) {
            break;
            dead = 1;
        }
        goto done;
        dead_goto = 1;
    }
    return;
    unreachable = 2;
}
`
	next, _ := applySimplifyEdits(text, nil, collectReadableDeadCodeEdits(nil, text))
	if strings.Contains(next, "dead = 1") || strings.Contains(next, "dead_goto = 1") || strings.Contains(next, "unreachable = 2") {
		t.Fatalf("dead statements survived cleanup:\n%s", next)
	}
}

func TestReadableNativeMacrosLowerToExpressions(t *testing.T) {
	text := "x = __reify_load_u32(__reify_ptr(p));\n__reify_store_u64(__reify_byte_ptr(q), v);\ny = __reify_ptr_bits(r);\n"
	edits := collectReadableNativeMacroEdits(nil, text)
	if len(edits) != 1 {
		t.Fatalf("expected one native rewrite edit, got %d", len(edits))
	}
	got := edits[0].text
	for _, banned := range []string{"__reify_load_u32(", "__reify_store_u64(", "__reify_ptr(", "__reify_byte_ptr(", "__reify_ptr_bits("} {
		if strings.Contains(got, banned) {
			t.Fatalf("native rewrite left %s in:\n%s", banned, got)
		}
	}
	if !strings.Contains(got, "const __reify_u32 *") || !strings.Contains(got, "uint64_t *") {
		t.Fatalf("native rewrite did not emit typed dereferences:\n%s", got)
	}
}

func TestFinalLineWrapRespectsBoundAndIndent(t *testing.T) {
	longIdent := strings.Repeat("a", 500)
	text := "    " + longIdent + " = 0;\n" + strings.Repeat(" ", 160) + "return;\n"
	edits := collectReadableFinalIndentEdits(text)
	text, _ = applySimplifyEdits(text, nil, edits)
	text, _ = applySimplifyEdits(text, nil, collectReadableFinalLineWrapEdits(nil, text))
	for i, line := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if len(line) > finalSourceLine && !(trimmed == longIdent) {
			t.Fatalf("line %d length %d exceeds %d: %q", i, len(line), finalSourceLine, line)
		}
		if lead := len(line) - len(strings.TrimLeft(line, " ")); lead > maxFinalIndent {
			t.Fatalf("line %d indentation %d exceeds %d", i, lead, maxFinalIndent)
		}
	}
	if strings.Contains(text, "\\\n") {
		t.Fatalf("unexpected backslash continuation:\n%s", text)
	}
	joined := strings.ReplaceAll(text, "\n", "")
	if !strings.Contains(joined, longIdent) {
		t.Fatalf("line wrap changed identifier:\n%s", text)
	}
}

func TestReadableFallthroughGotoDropped(t *testing.T) {
	text := "int f(void) {\n    goto L_b1_2;\nL_b1_2: ;\n    return 0;\n}\n"
	edits := collectReadableFallthroughGotoEdits(nil, text)
	if len(edits) != 1 {
		t.Fatalf("edits = %+v", edits)
	}
	next, _ := applySimplifyEdits(text, nil, edits)
	if strings.Contains(next, "goto ") || !strings.Contains(next, "L_b1_2: ;") {
		t.Fatalf("got %q", next)
	}
}

func TestReadableFallthroughGotoAcrossClosingBrace(t *testing.T) {
	text := "int f(void) {\n    if (1) {\n        goto L_b2_2;\n    }\nL_b2_2: ;\n    return 0;\n}\n"
	edits := collectReadableFallthroughGotoEdits(nil, text)
	if len(edits) != 1 {
		t.Fatalf("edits = %+v", edits)
	}
	next, _ := applySimplifyEdits(text, nil, edits)
	if strings.Contains(next, "goto ") || !strings.Contains(next, "L_b2_2: ;") {
		t.Fatalf("got %q", next)
	}
}

func TestReadableUnusedLabelDropped(t *testing.T) {
	text := "int f(void) {\nL_b1_2: ;\n    goto L_b2_3;\nL_b2_3: ;\n    return 0;\n}\n"
	edits := collectReadableUnusedLabelEdits(nil, text)
	if len(edits) != 1 {
		t.Fatalf("edits = %+v", edits)
	}
	next, _ := applySimplifyEdits(text, nil, edits)
	if strings.Contains(next, "L_b1_2") || !strings.Contains(next, "L_b2_3: ;") {
		t.Fatalf("got %q", next)
	}
}
