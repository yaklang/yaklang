package preprocess

import (
	"strings"
	"testing"
)

func BenchmarkMacroExpansionShape(b *testing.B) {
	tables := ScanMacroTablesFromSource("#define DISCARD(x) 1\n#define F(x) ((x)+1)\n")
	for _, tc := range []struct{ name, src, want string }{
		{"NoChange", strings.Repeat("x+7;", 1024), strings.Repeat("x+7;", 1024)},
		{"DiscardArgument", "DISCARD(" + strings.Repeat("x+", 2048) + "x)", "1"},
		{"FunctionCalls", strings.Repeat("F(x);", 128), strings.Repeat("((x)+1);", 128)},
		{"SingleLongComment", "/*" + strings.Repeat("a", 32768) + "*/", "/*" + strings.Repeat("a", 32768) + "*/"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				env := newMacroEnvFromTables(tables)
				got := env.expandSource(tc.src)
				if env.err != nil || got != tc.want {
					b.Fatalf("output len=%d expected=%d err=%v", len(got), len(tc.want), env.err)
				}
			}
		})
	}
}
