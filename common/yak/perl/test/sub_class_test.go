package test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestPerlSubroutinesAndPackages(t *testing.T) {
	checkSyntaxFlowContain(t, `
sub identity {
  my ($x) = @_;
  return $x;
}
my $v = identity(13);
print $v;
`, `println(* #-> * as $source)`, map[string][]string{"source": {"13"}})

	code := `
sub add {
  my ($a, $b) = @_;
  my $sum = $a + $b;
  return $sum;
}
my $v = add(2, 5);
print $v;

sub implicit_ret {
  my ($x) = @_;
  $x + 3;
}
print implicit_ret(4);

package Greeter;
sub new {
  my ($class, $name) = @_;
  my $self = { name => $name };
  return bless($self, $class);
}
sub name {
  my ($self) = @_;
  return $self->{name};
}
sub greet {
  my ($self, $suffix) = @_;
  return $self->{name} . $suffix;
}

package main;
my $g = Greeter->new("hi");
print $g->name;
print $g->greet("!");
`
	prog := parsePerlCode(t, code)
	require.NotEmpty(t, prog.Ref("add"))
	require.NotEmpty(t, prog.Ref("Greeter"))
	require.GreaterOrEqual(t, countPerlInstructions(prog, func(inst ssa.Instruction) bool {
		return inst.GetOpcode() == ssa.SSAOpcodeCall
	}), 6)
}

func TestPerlOperatorsAndAssignment(t *testing.T) {
	code := `
my $a = 2;
$a += 4;
print $a;
my $pre = ++$a;
print $pre;
my $post = $a++;
print $post;
print $a;
my $s = "a";
$s .= "b";
print $s;
`
	checkPrintlnValue(t, code, "6", "7", "7", "8", `"ab"`)
}
