package cpp

import (
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestAuditItaniumDemangleBombs guards REC-03:
// 1. Oversized input (5 MiB deep pointer chain) rejected immediately at entry.
// 2. Exponential variadic template pack expansion (8-layer Dp + JiiiiiiiiiiE).
// 3. Deep pointer nesting within input size cap bounded by depth limit.
func TestAuditItaniumDemangleBombs(t *testing.T) {
	oversized := "_Z1f" + strings.Repeat("P", 5<<20) + "i"
	deepPtrs := "_Z1f" + strings.Repeat("P", 10000) + "i"
	packBomb := "_Z1fIJiiiiiiiiiiEEv" + strings.Repeat("Dp", 8) + "T_"

	cases := []struct {
		name string
		sym  string
	}{
		{"oversized_5mb", oversized},
		{"deep_ptrs_10k", deepPtrs},
		{"pack_expansion_bomb", packBomb},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var before, after runtime.MemStats
			runtime.GC()
			runtime.ReadMemStats(&before)
			start := time.Now()

			_ = Demangle(tc.sym)
			elapsed := time.Since(start)
			runtime.ReadMemStats(&after)

			if elapsed > 200*time.Millisecond {
				t.Fatalf("%s took %v (want < 200ms)", tc.name, elapsed)
			}
			allocDelta := after.TotalAlloc - before.TotalAlloc
			if allocDelta > 8<<20 {
				t.Fatalf("%s allocated %d bytes (want < 8 MiB)", tc.name, allocDelta)
			}
		})
	}
}
