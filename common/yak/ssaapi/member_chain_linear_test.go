package ssaapi

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// memberChainCase is one front-end fixture for the repeated-member pattern: the
// same parameter member is read many times, and one chain walks several hops.
// Every front end reached the same SSA constructors, so the SSA-layer memo has
// to keep the member count flat for all of them.
type memberChainCase struct {
	language  ssaconfig.Language
	name      string
	source    string
	repeats   int
	maxMember int
}

// TestRepeatedParameterMemberReadsStayLinear feeds each front end a body that
// reads the same member N times. Before the memo every read appended another
// ParameterMember to the function; the assertion is that the count is bounded
// by the distinct member paths, not by N.
func TestRepeatedParameterMemberReadsStayLinear(t *testing.T) {
	cases := []memberChainCase{
		{
			language:  ssaconfig.GO,
			name:      "go",
			repeats:   24,
			maxMember: 12,
			source: `package main
type node struct{ left, right *node; name string }
func walk(n *node) {
` + repeatLines(24, "\tn.left;\n\tn.left.right;\n\tn.name;\n") + `}
func main() { walk(nil) }
`,
		},
		{
			language:  ssaconfig.JAVA,
			name:      "java",
			repeats:   24,
			maxMember: 12,
			source: `package demo;
class Node { Node left; Node right; String name; }
class Demo {
  static void walk(Node n) {
` + repeatLines(24, "    String a = n.left.name;\n    Node b = n.left.right;\n") + `  }
}
`,
		},
		{
			language:  ssaconfig.PHP,
			name:      "php",
			repeats:   24,
			maxMember: 12,
			source: `<?php
class Node { public $left; public $right; public $name; }
function walk($n) {
` + repeatLines(24, "    $a = $n->left->name;\n    $b = $n->left->right;\n") + `}
`,
		},
		{
			language:  ssaconfig.TS,
			name:      "js",
			repeats:   24,
			maxMember: 12,
			source: `function walk(n) {
` + repeatLines(24, "    const a = n.left.name;\n    const b = n.left.right;\n") + `}
`,
		},
		{
			language:  ssaconfig.PYTHON,
			name:      "python",
			repeats:   24,
			maxMember: 12,
			source: `def walk(n):
` + repeatLines(24, "    a = n.left.name\n    b = n.left.right\n") + `
`,
		},
		{
			language:  ssaconfig.C,
			name:      "c",
			repeats:   24,
			maxMember: 12,
			source: `struct node { struct node *left; struct node *right; char *name; };
void walk(struct node *n) {
` + repeatLines(24, "    char *a = n->left->name;\n    struct node *b = n->left->right;\n") + `}
`,
		},
		{
			language:  ssaconfig.BASH,
			name:      "bash",
			repeats:   24,
			maxMember: 12,
			source: `walk() {
  local n=$1
` + repeatLines(24, "  echo \"$n\"\n  echo \"$n\"\n") + `}
`,
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			prog, err := Parse(tc.source, WithLanguage(tc.language))
			require.NoError(t, err)

			largest, total, funcs := 0, 0, 0
			prog.Program.Funcs.ForEach(func(_ string, fn *ssa.Function) bool {
				if fn == nil {
					return true
				}
				funcs++
				if n := len(fn.ParameterMembers); n > largest {
					largest = n
				}
				total += len(fn.ParameterMembers)
				return true
			})
			require.Greater(t, funcs, 0, "fixture must produce at least one function")
			require.LessOrEqual(t, largest, tc.maxMember,
				"%s: %d repeated reads produced %d members on one function (total %d); the memo must keep this bounded by distinct paths",
				tc.name, tc.repeats, largest, total)
		})
	}
}

func repeatLines(n int, line string) string {
	return strings.Repeat(line, n)
}
