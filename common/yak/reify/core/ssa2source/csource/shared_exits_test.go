package csource

import (
	"strings"
	"testing"
)

const sharedExitGraph = `block b1 @ 0x1000
  0x1000  v1:ptr64 = read_register %rdi
  0x1001  v2:i64 = read_register %rsi
  0x1002  v3:i64 = read_register %rdx
  0x1003  v4:i64 = read_register %rcx
  0x1004  jump -> b2
block b2 @ 0x1005
  0x1005  branch v2 -> b3, b4
block b3 @ 0x1006
  0x1006  branch v3 -> b6, b5
block b4 @ 0x1007
  0x1007  store v1, v2 [write_memory]
  0x1008  jump -> b8
block b5 @ 0x1009
  0x1009  store v1, v3 [write_memory]
  0x100a  jump -> b8
block b6 @ 0x100b
  0x100b  branch v4 -> b2, b7
block b7 @ 0x100c
  0x100c  call @private_exit [call]
  0x100d  return v4
block b8 @ 0x100e
  0x100e  call @after_loop [call]
  0x100f  return v3
`

func TestPrivateExitPathsWithCommonContinuation(t *testing.T) {
	text := renderControlFlow(t, sharedExitGraph)
	if strings.Count(text, "while (1)") != 1 || strings.Contains(text, "goto ") ||
		strings.Count(text, "break;") != 2 || strings.Count(text, " = p1;") != 1 ||
		strings.Count(text, " = p2;") != 1 || !strings.Contains(text, "private_exit();\n        return p3;\n    }\n    after_loop();") {
		t.Fatalf("want two stores on separate breaks and a private return inside the loop:\n%s", text)
	}
}

func TestPrivateExitWithExternalPredecessor(t *testing.T) {
	// An additional entry to b7 must stay outside the loop even when b4
	// and b5 can still break to their common continuation.
	blocks := strings.Replace(sharedExitGraph, "jump -> b2", "v5:i64 = read_register %r8\n  0x1004  branch v5 -> b2, b7", 1)
	text := renderControlFlow(t, blocks)
	_, body, _ := strings.Cut(text, "while (1) {")
	follow, exit := strings.Index(body, "after_loop();"), strings.Index(body, "private_exit();")
	if follow < 0 || exit <= follow || strings.Count(body, "private_exit();") != 1 ||
		strings.Count(body, "break;") != 2 || !strings.Contains(body[:follow], "goto ") {
		t.Fatalf("shared exit was moved inside the loop or duplicated:\n%s", text)
	}
}
