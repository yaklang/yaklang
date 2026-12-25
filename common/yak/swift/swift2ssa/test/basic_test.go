package test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestSwiftBasicLiteralsAndOperators(t *testing.T) {
	checkPrintlnValue(t, `
let a = 1 + 2 * 3
let b = (10 - 4) * 2
let c = 17 % 5
let d = (1 << 4) | 3
let e = 20 >> 2
println(a)
println(b)
println(c)
println(d)
println(e)
println("hello\nswift")
println(1 < 2 && 3 >= 3)
println(1 == 2 || 4 != 5)
`, "7", "12", "2", "19", "5", `"hello\nswift"`, "true", "true")
}

func TestSwiftStringInterpolation(t *testing.T) {
	checkPrintlnValue(t, `
let name = "swift"
let version = 5
println("hello \(name) \(version + 1)")
println(#"raw \(name) work"#)
`, `"hello swift 6"`, `"raw \\(name) work"`)
}

func TestSwiftRangeSyntax(t *testing.T) {
	code := `
var total = 0
for n in 1...4 {
    total = total + n
}
println(total)
`
	prog := parseSwiftForTest(t, code)
	require.GreaterOrEqual(t, countInstructions(prog, func(inst ssa.Instruction) bool {
		return inst.GetOpcode() == ssa.SSAOpcodeLoop
	}), 1)
	require.GreaterOrEqual(t, countInstructions(prog, func(inst ssa.Instruction) bool {
		return inst.GetOpcode() == ssa.SSAOpcodePhi
	}), 1)
	checkSyntaxFlow(t, code, `println(* #-> * as $source)`, map[string][]string{
		"source": {"0", "1"},
	})
}
