package seeddfa

import (
	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// NewCache makes an independent runtime cache and installs the grammar's seed
// before the caller publishes the cache to parser workers.
func NewCache(lexerATN, parserATN *antlr.ATN, serializedParserATN []int32, seed *Snapshot) *ssa.AntlrCache {
	cache := ssa.NewAntlrCacheFromATN(lexerATN, parserATN)
	if !cache.Empty() && seed != nil {
		seed.apply(serializedParserATN, cache)
	}
	return cache
}
