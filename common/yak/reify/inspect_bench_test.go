package reify_test

import (
	"context"
	"os"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify"
)

func benchInspect(b *testing.B, path string, options ...reify.Option) {
	b.Helper()
	if _, err := os.Stat(path); err != nil {
		b.Skip(path)
	}
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		a, _, err := reify.Inspect(ctx, path, options...)
		if err != nil {
			b.Fatal(err)
		}
		a.Close()
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		a, _, err := reify.Inspect(ctx, path, options...)
		if err != nil {
			b.Fatal(err)
		}
		a.Close()
	}
}

func BenchmarkInspectSunshine(b *testing.B) {
	const p = "/usr/bin/sunshine"
	b.Run("full", func(b *testing.B) { benchInspect(b, p) })
	b.Run("skip-relocs", func(b *testing.B) { benchInspect(b, p, reify.WithSkipRelocations()) })
	b.Run("skip-debug", func(b *testing.B) { benchInspect(b, p, reify.WithSkipDebug()) })
	b.Run("skip-symbols", func(b *testing.B) { benchInspect(b, p, reify.WithSkipSymbols()) })
	b.Run("lite", func(b *testing.B) {
		benchInspect(b, p, reify.WithSkipSymbols(), reify.WithSkipRelocations(), reify.WithSkipDebug())
	})
}

func BenchmarkInspectOpencode(b *testing.B) {
	const p = "/usr/bin/opencode"
	b.Run("full", func(b *testing.B) { benchInspect(b, p) })
	b.Run("skip-relocs", func(b *testing.B) { benchInspect(b, p, reify.WithSkipRelocations()) })
	b.Run("skip-debug", func(b *testing.B) { benchInspect(b, p, reify.WithSkipDebug()) })
	b.Run("skip-symbols", func(b *testing.B) { benchInspect(b, p, reify.WithSkipSymbols()) })
	b.Run("lite", func(b *testing.B) {
		benchInspect(b, p, reify.WithSkipSymbols(), reify.WithSkipRelocations(), reify.WithSkipDebug())
	})
}
