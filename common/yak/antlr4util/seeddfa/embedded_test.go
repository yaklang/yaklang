//go:build !irify_exclude

package seeddfa

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/antlr/v4"
	cparser "github.com/yaklang/yaklang/common/yak/antlr4c/parser"
	goparser "github.com/yaklang/yaklang/common/yak/antlr4go/parser"
	cppparser "github.com/yaklang/yaklang/common/yak/cpp/parser"
	csharpparser "github.com/yaklang/yaklang/common/yak/csharp/parser"
	javaparser "github.com/yaklang/yaklang/common/yak/java/parser"
	kotlinparser "github.com/yaklang/yaklang/common/yak/kotlin/parser"
	rustparser "github.com/yaklang/yaklang/common/yak/rust/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestSnapshotsValidateATNFingerprints(t *testing.T) {
	cases := []struct {
		lang       string
		grammarG4  string
		snapshot   *Snapshot
		parserATN  func() *antlr.ATN
		serialized func() []int32
	}{
		{"c", "common/yak/antlr4c/CParser.g4", &C, cparser.GetParserATN, cparser.GetParserSerializedATN},
		{"cpp", "common/yak/cpp/CPPParser.g4", &CPP, cppparser.GetCPPParserATN, cppparser.GetCPPParserSerializedATN},
		{"csharp", "common/yak/csharp/CSharpParser.g4", &CSharp, csharpparser.GetCSharpParserATN, csharpparser.GetCSharpParserSerializedATN},
		{"golang", "common/yak/antlr4go/GoParser.g4", &Go, goparser.GetGoParserATN, goparser.GetGoParserSerializedATN},
		{"java", "common/yak/java/JavaParser.g4", &Java, javaparser.GetJavaParserATN, javaparser.GetJavaParserSerializedATN},
		{"kotlin", "common/yak/kotlin/KotlinParser.g4", &Kotlin, kotlinparser.GetKotlinParserATN, kotlinparser.GetKotlinParserSerializedATN},
		{"rust", "common/yak/rust/RustParser.g4", &Rust, rustparser.GetRustParserATN, rustparser.GetRustParserSerializedATN},
	}

	for _, tc := range cases {
		t.Run(tc.lang, func(t *testing.T) {
			serialized := tc.serialized()
			require.NotEmpty(t, serialized)

			// 1. Stale/mismatched serializedATN must be ignored cleanly without error
			// so a .g4 change without an updated .dfa.zst never breaks parsing.
			staleCache := ssa.NewAntlrCacheFromATN(nil, tc.parserATN())
			mismatch := slices.Clone(serialized)
			mismatch[len(mismatch)-1]++
			tc.snapshot.apply(mismatch, staleCache)
			for _, dfa := range staleCache.ParserDfaCache {
				require.Zero(t, dfa.Len())
			}

			// 2. Current generated parser serializedATN must match the embedded .dfa.zst.
			validCache := ssa.NewAntlrCacheFromATN(nil, tc.parserATN())
			tc.snapshot.apply(serialized, validCache)
			populated := 0
			for _, dfa := range validCache.ParserDfaCache {
				populated += dfa.Len()
			}
			require.Greaterf(t, populated, 0,
				"embedded seed asset common/yak/antlr4util/seeddfa/assets/%s.dfa.zst does not match current %s serializedATN; "+
					"runtime safely falls back to dynamic ATN, please regenerate via: "+
					"go test -count=1 -run ^TestGenerateSeedDFA$ ./common/yak/ssaapi -args -seeddfa.regen -seeddfa.lang=%s "+
					"(or go generate ./common/yak/antlr4util/seeddfa)",
				tc.lang, tc.grammarG4, tc.lang)
		})
	}
}

func TestSeedSelectionByProjectBytes(t *testing.T) {
	require.Same(t, &CSharp, CSharp.ForProject(1))
	for _, seed := range []*Snapshot{&C, &CPP, &Go, &Java, &Kotlin, &Rust} {
		require.Positive(t, seed.smallProjectBytes)
		require.Nil(t, seed.ForProject(1))
		require.Nil(t, seed.ForProject(seed.smallProjectBytes))
		require.Same(t, seed, seed.ForProject(0))
		require.Same(t, seed, seed.ForProject(-1))
		require.Same(t, seed, seed.ForProject(seed.smallProjectBytes+1))
	}
}
