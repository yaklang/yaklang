package asp

import (
	"sync"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
	aspparser "github.com/yaklang/yaklang/common/yak/csharp/asp/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

type aspPooledCache struct {
	cache *ssa.AntlrCache
	uses  int
	bytes int
}

var aspCachePool = sync.Pool{
	New: func() any {
		return &aspPooledCache{
			cache: ssa.NewAntlrCacheFromSerialized(
				aspparser.GetASPLexerSerializedATN(),
				aspparser.GetASPParserSerializedATN(),
			),
		}
	},
}

func Front(code string) (aspparser.IAspDocumentsContext, error) {
	pooled := aspCachePool.Get().(*aspPooledCache)
	defer func() {
		pooled.uses++
		pooled.bytes += len(code)
		if pooled.uses >= 32 || pooled.bytes >= 4*1024*1024 {
			pooled.cache.ResetRuntimeCaches()
			pooled.uses = 0
			pooled.bytes = 0
		}
		aspCachePool.Put(pooled)
	}()

	var setup func(*aspparser.ASPLexer, *aspparser.ASPParser)
	if !pooled.cache.Empty() {
		setup = func(lexer *aspparser.ASPLexer, parser *aspparser.ASPParser) {
			ssa.ParserSetAntlrCache(parser, lexer, pooled.cache)
		}
	}

	ast, err := antlr4util.ParseASTWithSLLFirst(
		code,
		aspparser.NewASPLexer,
		aspparser.NewASPParser,
		nil,
		setup,
		func(parser *aspparser.ASPParser) aspparser.IAspDocumentsContext {
			return parser.AspDocuments()
		},
	)
	if err != nil {
		return nil, utils.Errorf("parse ASP AST FrontEnd error: %v", err)
	}
	return ast, nil
}
