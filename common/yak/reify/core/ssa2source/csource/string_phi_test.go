package csource

import (
	"fmt"
	"strings"
	"testing"
)

func TestStringChoice(t *testing.T) {
	artifact, addr, _ := largeReadOnlyArtifact(t, false)
	render := func(other uint64) string {
		text := renderControlFlowIn(t, artifact, fmt.Sprintf(`block b1 @ 0x1000
  0x1000  v1:i64 = read_register %%rdi
  0x1001  branch v1 -> b2, b3
block b2 @ 0x1010
  0x1010  v2:i64 = constant %#x
  0x1011  write_register %%rax, v2
  0x1012  jump -> b4
block b3 @ 0x1020
  0x1020  v3:i64 = constant %#x
  0x1021  write_register %%rax, v3
  0x1022  jump -> b4
block b4 @ 0x1030
  0x1030  v4:i64 = read_register %%rax
  0x1031  v5:i64 = call @process, v4 [call]
  0x1032  return v5
`, addr, other))
		_, body, _ := strings.Cut(text, "reify_probe(")
		return body
	}
	if text := render(addr + 1); !strings.Contains(text, "char *v") ||
		!(strings.Contains(text, `? "hello" : "ello"`) ||
			(strings.Contains(text, `"hello"`) && strings.Contains(text, `"ello"`))) {
		t.Fatalf("expected two strings to stay pointers:\n%s", text)
	}
	if text := render(7); strings.Contains(text, "char *v") {
		t.Fatalf("unrelated integer became a string:\n%s", text)
	}
}

func TestStringTableDifferenceUsesOneBase(t *testing.T) {
	artifact, addr, _ := largeReadOnlyArtifact(t, false)
	text := renderControlFlowIn(t, artifact, fmt.Sprintf(`block b1 @ 0x1000
  0x1000  v1:ptr64 = read_register %%rdi
  0x1001  v2:ptr64 = constant %#x
  0x1002  v3:i64 = sub v1, v2
  0x1003  call @observe, v2 [call]
  0x1004  return v3`, addr))
	_, body, _ := strings.Cut(text, "reify_probe(")
	if strings.Contains(body, `"hello"`) || strings.Count(body, "__reify_data_") < 2 {
		t.Fatalf("subtraction lost the shared object:\n%s", body)
	}
}
