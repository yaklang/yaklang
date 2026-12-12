package csource

import "testing"

// A branch that only skips over the block printed next becomes braces: the arm
// runs under the condition, and the other path falls out where it used to land.
// The run is only accepted when it owns every block between the branch and the
// join and nothing in it jumps to the join, because the join's copies follow
// the braces.
func TestLeavingArmRunOwnsTheBlocksBetweenBranchAndJoin(t *testing.T) {
	graph := func(preds, succs map[int64][]int64) (func(int64) []int64, func(int64) []int64) {
		return func(id int64) []int64 { return preds[id] },
			func(id int64) []int64 { return succs[id] }
	}
	anything := func(int64) bool { return true }
	cases := []struct {
		name     string
		seq      []int64
		index    int
		arm      int64
		join     int64
		preds    map[int64][]int64
		succs    map[int64][]int64
		usable   func(int64) bool
		bareJoin bool
		want     []int64
		position int
	}{
		{
			name: "two blocks leave together",
			seq:  []int64{1, 2, 3, 4, 5}, index: 0, arm: 2, join: 4,
			preds: map[int64][]int64{2: {1}, 3: {1, 2}, 4: {1}},
			succs: map[int64][]int64{2: {3}, 3: {9}},
			want:  []int64{2, 3}, position: 3,
		},
		{
			name: "single block arm",
			seq:  []int64{1, 2, 3}, index: 0, arm: 2, join: 3,
			preds: map[int64][]int64{2: {1}, 3: {1}},
			succs: map[int64][]int64{2: {7}},
			want:  []int64{2}, position: 2,
		},
		{
			name: "outside entry keeps the jump",
			seq:  []int64{1, 2, 3, 4}, index: 0, arm: 2, join: 4,
			preds: map[int64][]int64{2: {1}, 3: {6}},
			succs: map[int64][]int64{2: {3}, 3: {9}},
		},
		{
			name: "arm that enters the join would skip its copies",
			seq:  []int64{1, 2, 3, 4}, index: 0, arm: 2, join: 4,
			preds: map[int64][]int64{2: {1}, 3: {2}},
			succs: map[int64][]int64{2: {3}, 3: {4}},
		},
		{
			name: "arm may enter a bare join",
			seq:  []int64{1, 2, 3, 4}, index: 0, arm: 2, join: 4,
			preds:    map[int64][]int64{2: {1}, 3: {2}},
			succs:    map[int64][]int64{2: {3}, 3: {4}},
			bareJoin: true, want: []int64{2, 3}, position: 3,
		},
		{
			name: "run ends without reaching the join",
			seq:  []int64{1, 2, 3}, index: 0, arm: 2, join: 4,
			preds: map[int64][]int64{2: {1}, 3: {2}},
			succs: map[int64][]int64{2: {3}, 3: {9}},
		},
		{
			name: "arm not printed next",
			seq:  []int64{1, 3, 2, 4}, index: 0, arm: 2, join: 4,
			preds: map[int64][]int64{2: {1}},
			succs: map[int64][]int64{2: {9}},
		},
		{
			name: "block already printed keeps the jump",
			seq:  []int64{1, 2, 3, 4}, index: 0, arm: 2, join: 4,
			preds:  map[int64][]int64{2: {1}, 3: {2}},
			succs:  map[int64][]int64{2: {3}, 3: {9}},
			usable: func(id int64) bool { return id != 3 },
		},
		{
			name: "empty run keeps the jump",
			seq:  []int64{1, 2, 3}, index: 0, arm: 2, join: 2,
			preds: map[int64][]int64{2: {1}},
			succs: map[int64][]int64{2: {9}},
		},
	}
	for _, test := range cases {
		usable := test.usable
		if usable == nil {
			usable = anything
		}
		preds, succs := graph(test.preds, test.succs)
		position, run, ok := leavingArmRun(test.seq, test.index, test.seq[test.index], test.arm, test.join, test.bareJoin, preds, succs, usable)
		if test.want == nil {
			if ok {
				t.Fatalf("%s: accepted run %v at %d, want rejection", test.name, run, position)
			}
			continue
		}
		if !ok {
			t.Fatalf("%s: rejected, want run %v", test.name, test.want)
		}
		if position != test.position {
			t.Fatalf("%s: join position %d, want %d", test.name, position, test.position)
		}
		if len(run) != len(test.want) {
			t.Fatalf("%s: run %v, want %v", test.name, run, test.want)
		}
		for index := range run {
			if run[index] != test.want[index] {
				t.Fatalf("%s: run %v, want %v", test.name, run, test.want)
			}
		}
	}
}
