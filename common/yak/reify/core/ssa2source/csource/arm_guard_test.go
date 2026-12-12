package csource

import (
	"context"
	"strings"
	"testing"
)

// A closed edge affects placement only. An arm must still start at the
// target selected by that branch, and no block may be lost or duplicated.
func TestRegionPreservesEntries(t *testing.T) {
	test := func(edges [][]int64) {
		t.Helper()
		e := ssaEmitter{ctx: context.Background()}
		var order []int64
		units := make(map[int64]*fragment)
		for i, out := range edges {
			id := int64(i + 1)
			order = append(order, id)
			units[id] = &fragment{blocks: []*flowBlock{{id: id}}, out: append([]int64(nil), out...)}
		}
		seq := e.reduceRegion(order, units)
		if len(seq) == 0 || seq[0].id != 1 {
			t.Fatalf("entry moved for %v", edges)
		}
		seen := map[int64]bool{}
		var walk func([]*flowBlock)
		walk = func(blocks []*flowBlock) {
			for _, b := range blocks {
				if seen[b.id] {
					t.Fatalf("block %d repeated for %v", b.id, edges)
				}
				seen[b.id] = true
				for j, arm := range b.arms {
					if len(arm) == 0 {
						continue
					}
					if out := edges[b.id-1]; len(out) != 2 || arm[0].id != out[j] {
						t.Fatalf("block %d arm %d starts at %d for %v", b.id, j, arm[0].id, edges)
					}
					walk(arm)
				}
			}
		}
		walk(seq)
		if len(seen) != len(edges) {
			t.Fatalf("missing block in %v for %v", seen, edges)
		}
	}
	// A leaving arm, an intervening block, an outside entry, a diamond
	// with a direct arm, a shared tail, and a cycle with two entries.
	test([][]int64{{2, 4}, {3}, {0}, {5}, nil})
	test([][]int64{{2, 4}, {4}, {2}, nil})
	test([][]int64{{3, 2}, {3}, {4}, nil})
	test([][]int64{{2, 4}, {3, 4}, {5}, {5}, nil})
	test([][]int64{{2, 3}, {3, 4}, {2, 4}, nil})
	// All three-block forks, including self edges and terminal transfers.
	for bits := 0; bits < 1<<12; bits++ {
		var edges [][]int64
		for i := 0; i < 3; i++ {
			x := bits >> (4 * i)
			edges = append(edges, []int64{int64(x & 3), int64((x >> 2) & 3)})
		}
		test(edges)
	}
}

func TestDirectJoinKeepsItsOwnAssignments(t *testing.T) {
	text := renderControlFlow(t, `block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  v2:i64 = constant 0xb
  0x1002  write_register %rax, v2
  0x1003  branch v1 -> b3, b2
block b2 @ 0x1004
  0x1004  v3:i64 = constant 0x16
  0x1005  write_register %rax, v3
  0x1006  jump -> b3
block b3 @ 0x1007
  0x1007  v4:i64 = read_register %rax
  0x1008  return v4
`)
	_, branches, ok := strings.Cut(text, "if (p0) {")
	yes, no, split := strings.Cut(branches, "}")
	if !ok || !split || !strings.Contains(yes, "0xbULL;") || !strings.Contains(yes, "return ") ||
		!strings.Contains(no, "0x16ULL;") || !strings.Contains(no, "return ") {
		t.Fatalf("the two edges must return their own value:\n%s", text)
	}
}

func TestJoinForwardsReturnThroughEmptyBlock(t *testing.T) {
	text := renderControlFlow(t, `block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  v2:i64 = read_register %rsi
  0x1002  branch v1 -> b4, b2
block b2 @ 0x1003
  0x1003  branch v2 -> b3, b4
block b3 @ 0x1004
  0x1004  v3:i64 = constant 0x2a
  0x1005  return v3
block b4 @ 0x1006
  0x1006  jump -> b5
block b5 @ 0x1007
  0x1007  return v1
`)
	if !strings.Contains(text, "return p0;") || !strings.Contains(text, "return 0x2aULL;") || strings.Contains(text, "goto ") {
		t.Fatalf("unexpected forwarded returns:\n%s", text)
	}
}
