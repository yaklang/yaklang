package lowir2ssa

import "testing"

func TestKnownCalleeMinArgsItaniumMangled(t *testing.T) {
	cases := []struct {
		name string
		want int
	}{
		{"_ZL9invoke_opPK6OpBasej", 2},
		{"_ZNK3Foo3barEi", 2},
		{"_ZN3Foo3barEi", 1},
		{"_Z3mixid", 0},
		{"_Z3logPKcz", 0},
		{"plain_helper", 0},
	}
	for _, tc := range cases {
		if got := knownCalleeMinArgs(tc.name); got != tc.want {
			t.Errorf("knownCalleeMinArgs(%q) = %d, want %d", tc.name, got, tc.want)
		}
	}
}
