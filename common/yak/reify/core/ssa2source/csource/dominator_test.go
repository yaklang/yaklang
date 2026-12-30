package csource

import (
	"math/big"
	"testing"
)

func TestLengauerTarjanMatchesCHK(t *testing.T) {
	for seed := 0; seed < 40; seed++ {
		n := 8 + seed%20
		succ := make([][]int, n)
		rng := uint32(seed*2654435761 + 1)
		for i := 0; i < n-1; i++ {
			rng = rng*1664525 + 1013904223
			succ[i] = append(succ[i], i+1)
			target := i + 1 + int(rng%uint32(n-i-1))
			if seed%2 == 0 {
				succ[target] = append(succ[target], i)
			}
			if rng&3 == 0 && i+2 < n {
				succ[i] = append(succ[i], i+2)
			}
		}
		got := lengauerTarjanDom(n, func(i int) []int { return succ[i] })
		dom := make([]*big.Int, n)
		universe := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), uint(n)), big.NewInt(1))
		for i := range dom {
			if i == 0 {
				dom[i] = big.NewInt(1)
			} else {
				dom[i] = new(big.Int).Set(universe)
			}
		}
		preds := make([][]int, n)
		for u := 0; u < n; u++ {
			for _, v := range succ[u] {
				preds[v] = append(preds[v], u)
			}
		}
		for changed := true; changed; {
			changed = false
			for v := 1; v < n; v++ {
				next := new(big.Int).Set(universe)
				for _, p := range preds[v] {
					next.And(next, dom[p])
				}
				next.SetBit(next, v, 1)
				if next.Cmp(dom[v]) != 0 {
					dom[v] = next
					changed = true
				}
			}
		}
		want := make([]int, n)
		want[0] = 0
		for v := 1; v < n; v++ {
			strict := new(big.Int).AndNot(dom[v], new(big.Int).Lsh(big.NewInt(1), uint(v)))
			id := -1
			for d := 0; d < n; d++ {
				if strict.Bit(d) == 0 {
					continue
				}
				eligible := true
				for other := 0; other < n; other++ {
					if other == d || strict.Bit(other) == 0 {
						continue
					}
					if dom[d].Bit(other) == 0 {
						eligible = false
						break
					}
				}
				if eligible {
					id = d
					break
				}
			}
			want[v] = id
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("seed %d node %d: got %d want %d", seed, i, got[i], want[i])
			}
		}
	}
}
