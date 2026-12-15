package ssautil

import (
	"slices"
	"testing"
)

func TestSpinBindingsOrdered(t *testing.T) {
	owner := &dummySSAValue{id: 12}
	field := &dummySSAValue{id: 80}
	second := &dummySSAValue{id: 105}
	for _, names := range [][]string{{"owner", "field", "child", "alias"}, {"alias", "child", "owner", "field"}, {"child", "field", "owner", "alias"}} {
		all := map[string]*dummySSAValue{"owner": owner, "field": field, "child": second, "alias": field}
		bindings := map[string]*dummySSAValue{}
		for _, name := range names {
			bindings[name] = all[name]
		}
		var got []string
		visitSpinBindings(bindings, func(name string, v *dummySSAValue) {
			if all[name] != v {
				t.Errorf("mismatched binding %s", name)
			}
			got = append(got, name)
		})
		if !slices.Equal(got, []string{"child", "alias", "field", "owner"}) {
			t.Fatalf("binding order %v", got)
		}
	}
}
