package structrecover

import "testing"

func TestPointerTargetIndependentOfLoadOrder(t *testing.T) {
	r := &recovery{
		uf:           newUnionFind(),
		objects:      make(map[int64]*objectEvidence),
		stringValues: map[int64]bool{51: true},
	}
	r.object(20).field(0).size = 8
	r.object(30).field(0).size = 8
	r.uf.union(20, 41)
	r.uf.union(20, 51)
	for _, tc := range []struct {
		name                string
		first, second, want int64
	}{
		{"accessed layout over bare address", 10, 20, 20},
		{"layout reached through alias", 10, 41, 20},
		{"string evidence on load", 41, 51, 51},
		{"two accessed layouts", 30, 41, 20},
		{"two bare addresses", 10, 11, 10},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, order := range [][2]int64{{tc.first, tc.second}, {tc.second, tc.first}} {
				var target int64
				for _, id := range order {
					target = r.selectPointerTarget(target, id)
				}
				if target != tc.want {
					t.Errorf("loads %v chose target %d, want %d", order, target, tc.want)
				}
			}
		})
	}
}
