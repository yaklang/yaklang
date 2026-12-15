package memedit

import (
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
)

func TestRangeTextSnapshot(t *testing.T) {
	for _, text := range []string{"small text", strings.Repeat("中文\r\nA🙂", 1024), string([]byte{'a', 0xff, 'b', 'c'})} {
		for _, cached := range []bool{false, true} {
			e := NewMemEditor(text)
			if cached {
				_ = e.GetSourceCode()
			}
			n := e.safeSourceCode.Len()
			for _, indexes := range [][2]int{{0, n}, {1, n - 1}, {1, 1}, {n - 1, n}, {0, 2}} {
				r := e.GetRangeOffset(indexes[0], indexes[1])
				require.Equal(t, e.GetTextFromRange(r), r.GetText())
				require.Equal(t, e.GetTextFromOffset(indexes[0], indexes[1]), r.GetText())
			}
			require.Empty(t, e.GetTextFromOffset(n+1, n+3))
			require.Empty(t, e.GetTextFromOffset(-3, -1))
		}
	}
	e := NewMemEditor("before")
	original := e.GetRangeOffset(0, 6)
	require.Equal(t, "before", e.GetSourceCode())
	require.Equal(t, "before", original.GetText())
	e.safeSourceCode.bytes[0] = 'B'
	require.Equal(t, "Before", e.GetRangeOffset(0, 6).GetText())
	require.Equal(t, "before", original.GetText())
}

func BenchmarkRangeTextSnapshot(b *testing.B) {
	text := strings.Repeat("number = value;\n", 1<<14)
	e := NewMemEditor(text)
	_ = e.GetSourceCode()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		start := i % len(text) / 2
		if len(e.GetRangeOffset(start, start+32768).GetText()) != 32768 {
			b.Fatal("short range")
		}
	}
}
