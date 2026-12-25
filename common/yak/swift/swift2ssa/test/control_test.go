package test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func parseSwiftForTest(t *testing.T, code string) *ssaapi.Program {
	t.Helper()
	prog, err := ssaapi.Parse(swiftWithPrintln(code), ssaapi.WithLanguage(ssaconfig.SWIFT), ssaapi.WithMemory())
	require.NoError(t, err)
	return prog
}

func countInstructions(prog *ssaapi.Program, match func(ssa.Instruction) bool) int {
	count := 0
	if prog == nil || prog.Program == nil {
		return 0
	}
	prog.Program.Funcs.ForEach(func(_ string, fn *ssa.Function) bool {
		if fn == nil {
			return true
		}
		for _, blockID := range fn.Blocks {
			block, ok := fn.GetBasicBlockByID(blockID)
			if !ok || block == nil {
				continue
			}
			for _, instID := range block.Insts {
				inst, ok := fn.GetInstructionById(instID)
				if ok && inst != nil && match(inst) {
					count++
				}
			}
			for _, phiID := range block.Phis {
				inst, ok := fn.GetInstructionById(phiID)
				if ok && inst != nil && match(inst) {
					count++
				}
			}
		}
		return true
	})
	return count
}

func TestSwiftIfElseAndGuard(t *testing.T) {
	checkSyntaxFlow(t, `
func classify(_ n: Int) -> String {
    if n > 0 {
        return "positive"
    } else if n < 0 {
        return "negative"
    } else {
        return "zero"
    }
}
println(classify(3))
println(classify(-1))
println(classify(0))
`, `println(* #-> * as $source)`, map[string][]string{
		"source": {`"positive"`, `"negative"`, `"zero"`},
	})

	checkSyntaxFlow(t, `
func guarded(_ x: Int) -> Int {
    guard x > 0 else {
        return 0
    }
    return x
}
println(guarded(-5))
println(guarded(7))
`, `println(* #-> * as $source)`, map[string][]string{
		"source": {"0", "7"},
	})

	checkSyntaxFlow(t, `
let flag = true
let value = flag ? 10 : 20
println(value)
`, `println(* #-> * as $source)`, map[string][]string{
		"source": {"10", "20"},
	})
}

func TestSwiftLoopsLowerToLoopAndPhi(t *testing.T) {
	code := `
var sum = 0
var i = 0
while i < 4 {
    i = i + 1
    if i == 2 {
        continue
    }
    sum = sum + i
}
println(sum)
var total = 0
for n in 1...3 {
    total = total + n
}
println(total)
repeat {
    i = i - 1
} while i > 0
println(i)
`
	prog := parseSwiftForTest(t, code)
	require.GreaterOrEqual(t, countInstructions(prog, func(inst ssa.Instruction) bool {
		return inst.GetOpcode() == ssa.SSAOpcodeLoop
	}), 3, "while/for-in/repeat should lower to SSA loops")
	require.GreaterOrEqual(t, countInstructions(prog, func(inst ssa.Instruction) bool {
		return inst.GetOpcode() == ssa.SSAOpcodePhi
	}), 1, "loop-carried values should produce phi instructions")
	checkSyntaxFlow(t, code, `println(* #-> * as $source)`, map[string][]string{
		"source": {"0", "1"},
	})
}

func TestSwiftSwitchLowering(t *testing.T) {
	checkSyntaxFlow(t, `
func name(_ n: Int) -> String {
    switch n {
    case 1:
        return "one"
    case 2, 3:
        return "few"
    default:
        return "many"
    }
}
println(name(1))
println(name(2))
println(name(9))
`, `println(* #-> * as $source)`, map[string][]string{
		"source": {`"one"`, `"few"`, `"many"`},
	})
}

func TestSwiftDoCatchThrow(t *testing.T) {
	checkSyntaxFlow(t, `
func safeDivide(_ a: Int, _ b: Int) -> Int {
    do {
        if b == 0 {
            throw "zero"
        }
        return a / b
    } catch {
        return -1
    }
}
println(safeDivide(8, 2))
`, `println(* #-> * as $source)`, map[string][]string{
		"source": {"8", "2", "1"},
	})
}

func TestSwiftDeferLowering(t *testing.T) {
	prog := parseSwiftForTest(t, `
func run() {
    defer {
        println("cleanup")
    }
    println("body")
}
run()
`)
	require.NotEmpty(t, prog.Ref("run"))
	body := 0
	prog.Program.Funcs.ForEach(func(name string, fn *ssa.Function) bool {
		if fn != nil && name == "run" {
			body = len(fn.Blocks)
			require.Greater(t, fn.DeferBlock, int64(0), "defer should allocate a DeferBlock")
		}
		return true
	})
	require.NotZero(t, body)
}
