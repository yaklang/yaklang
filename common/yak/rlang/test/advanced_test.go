package test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestRCollectionsAndIndexing(t *testing.T) {
	checkPrintlnValue(t, `
v <- c(10, 20, 30)
print(v[2])
print(v[[3]])
l <- list(a = 1, b = 2)
print(l$a)
print(l$b)
`, "20", "30", "1", "2")
}

func TestRAggregateArgumentEvaluatedOnce(t *testing.T) {
	checkSyntaxFlow(t, `
sampleValue <- function(x) x
items <- list(item = sampleValue(37))
print(items$item)
`, `sampleValue(* as $arg) as $calls
println(* #-> * as $source)`, map[string][]string{
		"arg": {"37"}, "calls": {"Function-sampleValue(37)"}, "source": {"37"},
	})
}

func TestRBuiltinsStringsAndPipes(t *testing.T) {
	checkPrintlnValue(t, `
print(toupper("ab"))
print(tolower("XY"))
print(nchar("hello"))
print(abs(-5))
print(sqrt(9))
x <- 4 |> paste0("!")
print(x)
y <- 7 |> paste0("?")
print(y)
`, `"AB"`, `"xy"`, "5", "5", "3", `"4!"`, `"7?"`)
}

func TestRSwitchAndLoopLowering(t *testing.T) {
	code := `
route <- function(k) switch(k, a = 23, b = 47, 99)
count <- function(n) {
  total <- 0
  for (i in 1:n) {
    if (i > 0) total <- total + 1
  }
  total
}
route("a")
count(3)
`
	prog, err := ssaapi.Parse(code, ssaapi.WithLanguage(ssaconfig.R), ssaapi.WithMemory())
	require.NoError(t, err)
	defer prog.Close()
	require.Positive(t, len(ssa.MatchInstructionByOpcodesResident(prog.Program, ssa.SSAOpcodeSwitch)))
	require.Positive(t, len(ssa.MatchInstructionByOpcodesResident(prog.Program, ssa.SSAOpcodeLoop)))
	require.Positive(t, len(ssa.MatchInstructionByOpcodesResident(prog.Program, ssa.SSAOpcodePhi)))
}
