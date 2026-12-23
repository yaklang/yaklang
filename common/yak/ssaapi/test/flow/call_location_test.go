package flow_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestJavaCallAfterNullComparison(t *testing.T) {
	const src = `class Entity {
    Object getId() { return null; }
    boolean isNew() {
        return null == getId();
    }
}`
	flow.WithProgram(t, ssaconfig.JAVA, func(t *testing.T, opts ...ssaconfig.Option) (*ssaapi.Program, error) {
		return ssaapi.Parse(src, opts...)
	}, func(t *testing.T, prog *ssaapi.Program) {
		res, err := prog.SyntaxFlowWithError("getId() as $calls")
		require.NoError(t, err)
		calls := res.GetValues("calls")
		require.Len(t, calls, 1)
		r := calls[0].GetRange()
		require.NotNil(t, r)
		require.Equal(t, 4, r.GetStart().GetLine())
		require.Equal(t, "getId()", r.GetText())
	})
}

// Reports deduplicate by location. Two calls to the same function must keep
// distinct lines, even after reopening the program. The comment is a decoy.
func TestCallLocations(t *testing.T) {
	for _, tc := range []struct {
		lang      ssaconfig.Language
		file      string
		code      string
		firstLine int
	}{
		{ssaconfig.Yak, "sample.yak", `func probeMark(x) { return x }
// probeMark(303)
probeMark(101)
probeMark(202)`, 3},
		{ssaconfig.PYTHON, "sample.py", `def probeMark(x): return x
# probeMark(303)
probeMark(101)
probeMark(202)`, 3},
		{ssaconfig.LUA, "sample.lua", `local function probeMark(x) return x end
-- probeMark(303)
probeMark(101)
probeMark(202)`, 3},
		{ssaconfig.BASH, "sample.sh", `#!/bin/bash
probeMark() { :; }
# probeMark 303
probeMark 101
probeMark 202`, 4},
		{ssaconfig.BASH, "unicode.sh", `#!/bin/bash
probeMark() { :; }
# 多字节注释不能影响后续命令的位置 probeMark 303
probeMark 中文101
probeMark 202`, 4},
		{ssaconfig.TS, "sample.ts", `function probeMark(x: number): number { return x; }
// probeMark(303)
probeMark(101);
probeMark(202);`, 3},
		{ssaconfig.TS, "sample.js", `function probeMark(x) { return x; }
// probeMark(303)
probeMark(101);
probeMark(202);`, 3},
		{ssaconfig.PHP, "sample.php", `<?php
function probeMark($x) { return $x; }
// probeMark(303)
probeMark(101);
probeMark(202);`, 4},
		{ssaconfig.C, "sample.c", `int probeMark(int x) { return x; }
int main(void) {
    // probeMark(303)
    probeMark(101);
    probeMark(202);
    return 0;
}`, 4},
		{ssaconfig.CPP, "sample.cpp", `int probeMark(int x) { return x; }
int main() {
    // probeMark(303)
    probeMark(101);
    probeMark(202);
}`, 4},
		{ssaconfig.GO, "sample.go", `package main
func probeMark(x int) int { return x }
func main() {
    // probeMark(303)
    probeMark(101)
    probeMark(202)
}`, 5},
		{ssaconfig.RUST, "sample.rs", `fn probeMark(x: i32) -> i32 { x }
fn main() {
    // probeMark(303)
    probeMark(101);
    probeMark(202);
}`, 4},
		{ssaconfig.KOTLIN, "Sample.kt", `fun probeMark(x: Int): Int { return x }
fun main() {
    // probeMark(303)
    probeMark(101)
    probeMark(202)
}`, 4},
		{ssaconfig.SCALA, "Sample.scala", `object Sample {
  def probeMark(x: Int): Int = x
  def use(): Unit = {
    // probeMark(303)
    probeMark(101)
    probeMark(202)
  }
}`, 5},
		{ssaconfig.JAVA, "Sample.java", `class Sample {
    static int probeMark(int x) { return x; }
    static void use() {
        // probeMark(303)
        probeMark(101);
        probeMark(202);
    }
}`, 5},
		{ssaconfig.CSHARP, "Sample.cs", `class Sample {
    static int probeMark(int x) { return x; }
    static void Use() {
        // probeMark(303)
        probeMark(101);
        probeMark(202);
    }
}`, 5},
	} {
		t.Run(tc.file, func(t *testing.T) {
			flow.WithProgram(t, tc.lang, func(t *testing.T, opts ...ssaconfig.Option) (*ssaapi.Program, error) {
				fs := filesys.NewVirtualFs()
				fs.AddFile(tc.file, tc.code)
				programs, err := ssaapi.ParseProjectWithFS(fs, opts...)
				require.NoError(t, err)
				require.Len(t, programs, 1)
				return programs[0], nil
			}, func(t *testing.T, p *ssaapi.Program) {
				result, err := p.SyntaxFlowWithError("probeMark(* as $args) as $calls")
				require.NoError(t, err)
				require.Empty(t, result.GetErrors())
				require.False(t, result.IsIncomplete())
				var lines []int
				var texts []string
				for _, call := range result.GetValues("calls") {
					r := call.GetRange()
					require.NotNil(t, r)
					line := r.GetStart().GetLine()
					require.Equal(t, line, r.GetEnd().GetLine())
					lines = append(lines, line)
					if tc.lang == ssaconfig.BASH {
						texts = append(texts, r.GetText())
					}
				}
				require.ElementsMatch(t, []int{tc.firstLine, tc.firstLine + 1}, lines)
				if tc.lang == ssaconfig.BASH {
					require.ElementsMatch(t, strings.Split(tc.code, "\n")[tc.firstLine-1:], texts)
				}
			})
		})
	}
}
