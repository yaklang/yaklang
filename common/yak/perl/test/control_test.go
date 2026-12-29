package test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestPerlConditionalsAndLoops(t *testing.T) {
	code := `
my $x = 1;
if ($x < 3) {
  $x = 7;
} elsif ($x == 3) {
  $x = 8;
} else {
  $x = 9;
}
print $x;

my $y = 0;
unless ($y) {
  $y = 4;
} else {
  $y = 5;
}
print $y;

my $i = 0;
while ($i < 3) {
  $i = $i + 1;
}
print $i;

my $j = 0;
until ($j == 2) {
  $j = $j + 1;
}
print $j;

for (my $k = 0; $k < 2; $k = $k + 1) {
  print $k;
}

foreach my $v (1..3) {
  print $v;
}

my $last = 0;
foreach my $n (1..5) {
  last if ($n == 3);
  $last = $n;
}
print $last;
`
	prog := parsePerlCode(t, code)
	require.GreaterOrEqual(t, countPerlInstructions(prog, func(inst ssa.Instruction) bool {
		return inst.GetOpcode() == ssa.SSAOpcodeIf
	}), 2)
	require.GreaterOrEqual(t, countPerlInstructions(prog, func(inst ssa.Instruction) bool {
		return inst.GetOpcode() == ssa.SSAOpcodeLoop
	}), 5)
	require.GreaterOrEqual(t, countPerlInstructions(prog, func(inst ssa.Instruction) bool {
		return inst.GetOpcode() == ssa.SSAOpcodePhi
	}), 2)
	checkSyntaxFlowContain(t, code, `println(* #-> * as $source)`, map[string][]string{
		"source": {"7", "4"},
	})
}

func TestPerlGivenStatement(t *testing.T) {
	code := `
sub classify {
  my ($k) = @_;
  my $value = 0;
  given ($k) {
    when (1) { $value = 23; }
    when (2) { $value = 47; }
    default { $value = 99; }
  }
  return $value;
}
print classify(1);
my $k = 2;
given ($k) {
  when (1) { print 11; }
  when (2) { print 22; }
  default { print 33; }
}
`
	prog := parsePerlCode(t, code)
	require.Positive(t, countPerlInstructions(prog, func(inst ssa.Instruction) bool {
		return inst.GetOpcode() == ssa.SSAOpcodeSwitch
	}))
	require.Positive(t, countPerlInstructions(prog, func(inst ssa.Instruction) bool {
		return inst.GetOpcode() == ssa.SSAOpcodePhi
	}))
	checkSyntaxFlowContain(t, code, `println(* #-> * as $source)`, map[string][]string{
		"source": {"11", "22", "33"},
	})
}
