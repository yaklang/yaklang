package test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestRubyIfElsifUnlessCase(t *testing.T) {
	code := `
x = 1
if x == 0
  x = 10
elsif x == 1
  x = 20
else
  x = 30
end
puts x

y = false
unless y
  y = 7
end
puts y

puts(if x > 10 then "big" else "small" end)

z = case x
when 20
  "twenty"
when 30
  "thirty"
else
  "other"
end
puts z
`
	prog := parseRubyCode(t, code)
	require.GreaterOrEqual(t, countRubyInstructions(prog, func(inst ssa.Instruction) bool {
		return inst.GetOpcode() == ssa.SSAOpcodeIf
	}), 3, "elsif/unless/case should lower to conditional CFG branches")
	checkSyntaxFlowContain(t, code, `println(* #-> * as $source)`, map[string][]string{
		"source": {"10", "20", "30", "7", `"big"`, `"small"`, `"twenty"`, `"thirty"`, `"other"`},
	})
}

func TestRubyLoopsAndIterators(t *testing.T) {
	code := `
i = 0
while i < 3
  i = i + 1
end
puts i

j = 0
until j == 2
  j = j + 1
end
puts j

for k in 1..3
  puts k
end

for m in 1...3
  puts m
end

3.times do |n|
  puts n
end

[4, 5].each do |item|
  puts item
end
`
	prog := parseRubyCode(t, code)
	require.GreaterOrEqual(t, countRubyInstructions(prog, func(inst ssa.Instruction) bool {
		return inst.GetOpcode() == ssa.SSAOpcodeLoop
	}), 6, "while/until/for/times/each should lower to loops")
	require.GreaterOrEqual(t, countRubyInstructions(prog, func(inst ssa.Instruction) bool {
		return inst.GetOpcode() == ssa.SSAOpcodePhi
	}), 3, "loop-carried variables should produce phi instructions")
	checkSyntaxFlowContain(t, code, `println(* #-> * as $source)`, map[string][]string{
		"source": {"0", "1", "4", "5"},
	})
}

func TestRubyPostfixModifiers(t *testing.T) {
	code := `
value = 1
value = 2 if true
value = 3 unless false
value += 7
puts value
`
	prog := parseRubyCode(t, code)
	require.NotZero(t, countRubyInstructions(prog, func(inst ssa.Instruction) bool {
		return inst.GetOpcode() == ssa.SSAOpcodeBinOp
	}), "compound assignment should emit a binary addition")
	checkSyntaxFlowContain(t, code, `println(* #-> * as $source)`, map[string][]string{
		"source": {"2", "3", "7"},
	})
}
