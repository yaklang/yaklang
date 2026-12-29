//go:build !irify_exclude

package perl_test

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestPerlInterproceduralFlow(t *testing.T) {
	const script = `
sub origin { return 13; }
sub observe { my ($value) = @_; }
sub leaf { my ($value) = @_; return $value + 1; }
sub relay { my ($value) = @_; return leaf($value); }
sub choose {
    my ($n, $a, $b) = @_;
    my $result = 0;
    if ($n > 0) { $result = $a; } else { $result = $b; }
    return $result;
}
sub accumulate {
    my ($n, $value) = @_;
    my $total = 0;
    my $i = 0;
    while ($i < $n) {
        $total = $total + leaf($value);
        $i = $i + 1;
    }
    return $total;
}
sub route {
    my ($k, $a, $b) = @_;
    my $result = 0;
    if ($k == 1) { $result = 3; }
    elsif ($k == 2) { $result = $a; }
    else { $result = $b; }
    return $result;
}
sub given_route {
    my ($k, $a, $b) = @_;
    my $result = 0;
    given ($k) {
        when (1) { $result = 3; }
        when (2) { $result = $a; }
        default { $result = $b; }
    }
    return $result;
}
sub item { my ($ref) = @_; return $ref->{item}; }
my $input = origin();
my $left = relay($input);
my $right = relay(7);
`
	for _, tc := range []struct {
		name, expr string
		want       bool
	}{
		{"nested return", "$left", true},
		{"sibling call", "$right", false},
		{"if true", "choose(1, $input, 7)", true},
		{"if false", "choose(0, $input, 7)", false},
		{"else return", "choose(0, 7, $input)", true},
		{"loop back edge", "accumulate(3, $input)", true},
		{"zero iterations", "accumulate(0, $input)", false},
		{"first arm", "route(1, $input, 7)", false},
		{"elsif arm", "route(2, $input, 7)", true},
		{"default arm", "route(9, 7, $input)", true},
		{"unselected default", "route(2, 7, $input)", false},
		{"given first arm", "given_route(1, $input, 7)", false},
		{"given second arm", "given_route(2, $input, 7)", true},
		{"given default arm", "given_route(9, 7, $input)", true},
		{"unselected given default", "given_route(2, 7, $input)", false},
		{"reference field", "item({item => $input, other => 7})", true},
		{"unrelated field", "item({item => 7, other => $input})", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flow.CheckQueries(t, ssaconfig.PERL, "main.pl", script+"observe("+tc.expr+");\n", tc.want, flow.Backward, flow.Forward)
		})
	}
}
