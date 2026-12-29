//go:build !irify_exclude

package perl_test

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestPerlValueFlow(t *testing.T) {
	const script = `
sub origin { return 13; }
sub observe { my ($value) = @_; }
sub pick { my ($first, $second) = @_; return $second; }
my $input = origin();
`
	for _, tc := range []struct {
		name, body string
		want       bool
	}{
		{"unpack second parameter", `observe(pick(7, $input));`, true},
		{"unused parameter", `observe(pick($input, 7));`, false},
		{"reference field", `my $ref = { item => $input, other => 7 }; observe($ref->{item});`, true},
		{"different field", `my $ref = { item => $input, other => 7 }; observe($ref->{other});`, false},
		{"push then pop", `my @items = (5, 7); push(@items, $input); observe(pop(@items));`, true},
		{"overwritten element", `my @items = ($input, 7); $items[0] = 5; observe($items[0]);`, false},
		{"overwritten field", `my %items = (item => $input); $items{item} = 5; observe($items{item});`, false},
		{"same name different sigil", `my @items = ($input, 7); my %items = (item => 5); observe($items{item});`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flow.CheckQueries(t, ssaconfig.PERL, "main.pl", script+tc.body, tc.want, flow.Backward, flow.Forward)
		})
	}
}
