package lua2ssa

import (
	luaparser "github.com/yaklang/yaklang/common/yak/antlr4Lua/parser"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Frontend parses Lua source into the existing ANTLR4 Lua chunk context.
func Frontend(src string, caches ...*ssa.AntlrCache) (luaparser.IChunkContext, error) {
	var cache *ssa.AntlrCache
	if len(caches) > 0 {
		cache = caches[0]
	}
	return antlr4util.ParseASTWithSLLFirstAndLexerSetup(
		src,
		luaparser.NewLuaLexer,
		luaparser.NewLuaParser,
		nil,
		func(lexer *luaparser.LuaLexer) { ssa.LexerSetAntlrCache(lexer, cache) },
		func(parser *luaparser.LuaParser) { cache.BindParser(parser) },
		func(parser *luaparser.LuaParser) luaparser.IChunkContext {
			return parser.Chunk()
		},
	)
}
