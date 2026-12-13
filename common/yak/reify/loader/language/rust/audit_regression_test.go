package rust

import (
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestAuditV0DemangleAdversarialBombs guards REC-02:
// 1. Exponential constValue backreference chains (O(2^N))
// 2. Deep pointer chains ('P' * 30,000) without backref recursion
// 3. Large output amplification exceeding maxOutputSize
func TestAuditV0DemangleAdversarialBombs(t *testing.T) {
	// Bomb 1: chained array const backreferences — 63 nested A...B... where
	// constValue used to recurse without charging steps.
	var sb strings.Builder
	sb.WriteString("_RIC1a")
	for i := 0; i < 40; i++ {
		sb.WriteString("A")
	}
	sb.WriteString("h")
	for i := 0; i < 40; i++ {
		sb.WriteString("K")
		if i == 0 {
			sb.WriteString("h1_")
		} else {
			sb.WriteString("B_")
		}
	}
	sb.WriteString("E")

	// Bomb 2: 30,000 nested pointer prefixes ('P') without any backreference.
	deepPtr := "_RIC1a" + strings.Repeat("P", 30000) + "lE"

	// Bomb 3: Repeated backreference expansion trying to exceed 64 KiB output.
	var exp strings.Builder
	exp.WriteString("_RNvC4main3foo")
	exp.WriteString(strings.Repeat("I", 20))
	exp.WriteString("T")
	for i := 0; i < 20; i++ {
		exp.WriteString("B_")
	}
	exp.WriteString("E")

	cases := []struct {
		name string
		sym  string
	}{
		{"const_backref_chain", sb.String()},
		{"deep_pointer_chain", deepPtr},
		{"output_amplification", exp.String()},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var before, after runtime.MemStats
			runtime.GC()
			runtime.ReadMemStats(&before)
			start := time.Now()

			out, err := demangleV0(tc.sym)
			elapsed := time.Since(start)
			runtime.ReadMemStats(&after)

			if elapsed > 200*time.Millisecond {
				t.Fatalf("%s took %v (want < 200ms)", tc.name, elapsed)
			}
			allocDelta := after.TotalAlloc - before.TotalAlloc
			if allocDelta > 8<<20 {
				t.Fatalf("%s allocated %d bytes (want < 8 MiB)", tc.name, allocDelta)
			}
			if err == nil && len(out) > maxOutputSize {
				t.Fatalf("%s returned oversized output %d > %d", tc.name, len(out), maxOutputSize)
			}
		})
	}
}
