package cpp

import (
	"strings"
	"testing"
	"time"
)

func TestDemangleSubstitutionBombBounded(t *testing.T) {
	// Classic Itanium substitution bomb: repeated templates referencing prior
	// substitutions can expand exponentially without MaxLength.
	bomb := "_Z1fI1AI1AI1AI1AI1AI1AI1AI1AI1AI1AI1AI1AI1AI1AI1AI1AI1AiEEEEEEEEEEEEEEEEEES_S_S_S_S_S_S_S_S_S_S_S_S_S_S_S_S_S_S_S_" +
		strings.Repeat("S0_", 40)
	start := time.Now()
	got := Demangle(bomb)
	elapsed := time.Since(start)
	if elapsed > 200*time.Millisecond {
		t.Fatalf("Demangle took %v on substitution bomb", elapsed)
	}
	if len(got) > 1<<17 {
		t.Fatalf("Demangle output unbounded: %d bytes", len(got))
	}
}
