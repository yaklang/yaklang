package csource

import (
	"slices"
	"testing"
)

func TestReturningEdgeCopy(t *testing.T) {
	word := unsignedType(8)
	e := &ssaEmitter{declNameTypes: map[string]*CType{"v1": word, "v2": unsignedType(4), "v3": voidPointerCType()}}
	for _, tc := range []struct {
		last, jump, want string
	}{
		{"v1 = fetch(v1);", "return v1;", "return fetch(v1);"},
		{"v1 = v4;", "return v1;", "return v4;"},
		{"v2 = v4;", "return v2;", ""},
		{"v3 = v4;", "return v3;", ""},
		{"v1 = v4;", "return v4;", ""},
	} {
		copies := []string{"v4 = old_value();", tc.last}
		got := e.returnTransfer(copies, tc.jump, word)
		want := tc.jump
		if tc.want != "" {
			want = tc.want
			copies = copies[:1]
		}
		if !slices.Equal(got.copies, copies) || got.jump != want {
			t.Errorf("%s %s: %+v", tc.last, tc.jump, got)
		}
	}
}
