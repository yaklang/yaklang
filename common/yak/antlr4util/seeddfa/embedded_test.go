//go:build !irify_exclude

package seeddfa

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
	cparser "github.com/yaklang/yaklang/common/yak/antlr4c/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestSnapshotIgnoresMismatchedATNFingerprint(t *testing.T) {
	serialized := cparser.GetParserSerializedATN()
	cache := ssa.NewAntlrCacheFromATN(nil, cparser.GetParserATN())
	mismatch := slices.Clone(serialized)
	mismatch[len(mismatch)-1]++
	C.apply(mismatch, cache)
	for _, dfa := range cache.ParserDfaCache {
		require.Zero(t, dfa.Len())
	}
	C.apply(serialized, cache)
	for _, dfa := range cache.ParserDfaCache {
		if dfa.Len() > 0 {
			return
		}
	}
	t.Fatal("valid seed did not populate any parser decisions")
}
