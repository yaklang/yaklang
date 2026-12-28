package fortran2ssa

import (
	"strings"

	"github.com/yaklang/yaklang/common/yak/antlr4util"
	fortranparser "github.com/yaklang/yaklang/common/yak/fortran/fortran2ssa/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// A free-form statement such as `call show(x)`, `contains` or `c = 1`
// must not turn the whole file into fixed form and lose its first six columns.
func looksLikeFixedFortran(src string) bool {
	for i, line := range strings.SplitN(src, "\n", 201) {
		if i == 200 {
			break
		}
		if strings.TrimSpace(line) == "" || strings.HasPrefix(strings.TrimSpace(line), "!") {
			continue
		}
		if line[0] == '*' || strings.HasPrefix(strings.ToLower(line), "ccc") || strings.HasPrefix(line, "     .") {
			return true
		}
		if line[0] == 'c' || line[0] == 'C' {
			return len(line) == 1 || (strings.ContainsRune(" \t*-!", rune(line[1])) && !strings.HasPrefix(strings.TrimSpace(line[1:]), "="))
		}
		if len(line) < 6 || strings.TrimSpace(line[:5]) != "" {
			return false
		}
	}
	return false
}

// Frontend parses logical statements in both fixed and free form. Even a
// large translation unit must go through the same structured entry rule.
func Frontend(src string, caches ...*ssa.AntlrCache) (fortranparser.ITranslation_unitContext, error) {
	src = string(preprocessFortran([]byte(src), 0, looksLikeFixedFortran(src)))
	if !strings.HasSuffix(src, "\n") {
		src += "\n"
	}
	var cache *ssa.AntlrCache
	if len(caches) > 0 {
		cache = caches[0]
	}
	var lexerSetup func(*fortranparser.FortranLexer)
	var parserSetup func(*fortranparser.FortranParser)
	if cache != nil {
		lexerSetup = func(lexer *fortranparser.FortranLexer) { ssa.LexerSetAntlrCache(lexer, cache) }
		parserSetup = func(parser *fortranparser.FortranParser) { cache.BindParser(parser) }
	}
	return antlr4util.ParseASTWithSLLFirstAndLexerSetup(
		src, fortranparser.NewFortranLexer, fortranparser.NewFortranParser, nil, lexerSetup, parserSetup,
		func(p *fortranparser.FortranParser) fortranparser.ITranslation_unitContext {
			return p.Translation_unit()
		},
	)
}
