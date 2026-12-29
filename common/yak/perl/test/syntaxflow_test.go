package test

import (
	"testing"

	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	ssatest "github.com/yaklang/yaklang/common/yak/ssaapi/test/ssatest"
)

func TestPerlSyntaxFlow(t *testing.T) {
	t.Run("basic dataflow reaches literal", func(t *testing.T) {
		checkSyntaxFlow(t, `
my $a = 7;
print $a;
`, `println(* #-> * as $source)`, map[string][]string{"source": {"7"}})
	})
	t.Run("condition and loop flow", func(t *testing.T) {
		checkSyntaxFlowContain(t, `
my $x = 1;
if ($x < 3) {
  $x = 7;
}
while ($x < 10) {
  $x = $x + 1;
}
print $x;
`, `println(* #-> * as $source)`, map[string][]string{"source": {"7"}})
	})
	t.Run("subroutine call", func(t *testing.T) {
		checkSyntaxFlowContain(t, `
sub id {
  my ($x) = @_;
  return $x;
}
my $v = id(9);
print $v;
`, `println(* #-> * as $source)`, map[string][]string{"source": {"9"}})
	})
	t.Run("multi file project", func(t *testing.T) {
		vf := filesys.NewVirtualFs()
		vf.AddFile("Report.pm", `package Report;
sub emit { my ($unused, $value) = @_; print $value; }
1;
`)
		vf.AddFile("main.pl", "use Report;\nReport::emit(7, 42);\n")
		ssatest.CheckSyntaxFlowWithFS(t, vf, `println(* #-> * as $source)`, map[string][]string{"source": {"42"}}, false, ssaapi.WithLanguage(ssaconfig.PERL), ssaapi.WithStrictMode(true))
	})
}
