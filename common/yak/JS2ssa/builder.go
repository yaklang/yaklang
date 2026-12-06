package js2ssa

import (
	"path/filepath"

	JS "github.com/yaklang/yaklang/common/yak/antlr4JS/parser"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

type SSABuild struct {
	*ssa.PreHandlerBase
}

// var Builder ssa.Builder = &SSABuild{}

// func (s *SSABuild) Create() ssa.Builder {
// 	return &SSABuild{
// 		PreHandlerInit: ssa.NewPreHandlerInit().WithLanguageConfigOpts(
// 			ssa.WithLanguageConfigBind(true),
// 			ssa.WithLanguageBuilder(s)),
// 	}
// }

func (*SSABuild) Build(src string, builder *ssa.FunctionBuilder) error {
	ast, err := ParseAST(src)
	if err != nil {
		return err
	}
	if !builder.SupportClosure {
		builder.SupportClosure = true
	}
	astBuilder := &astbuilder{
		FunctionBuilder: builder,
		lmap:            make(map[string]struct{}),
		cmap:            make(map[string]struct{}),
	}
	// log.Infof("ast: %s", ast.ToStringTree(ast.GetParser().GetRuleNames(), ast.GetParser()))
	astBuilder.build(ast)
	return nil
}

func (*SSABuild) FilterFile(path string) bool {
	return filepath.Ext(path) == ".js"
}

func (*SSABuild) GetLanguage() ssaconfig.Language {
	return ssaconfig.TS
}

type astbuilder struct {
	*ssa.FunctionBuilder
	lmap map[string]struct{}
	cmap map[string]struct{}
}

// ParseAST parses JavaScript for the legacy ANTLR SSA builder.
func ParseAST(src string) (*JS.ProgramContext, error) {
	tree, err := Frontend(src)
	if tree != nil {
		tree.GetParser().(*JS.JavaScriptParser).ReleaseParseState()
	}
	return tree, err
}

func Frontend(src string, _ ...*ssa.AntlrCache) (*JS.ProgramContext, error) {
	return antlr4util.ParseASTWithSLLFirst(
		src,
		JS.NewJavaScriptLexer,
		JS.NewJavaScriptParser,
		nil,
		nil,
		func(parser *JS.JavaScriptParser) *JS.ProgramContext {
			return parser.Program().(*JS.ProgramContext)
		},
	)
}

func (b *astbuilder) AddToCmap(key string) {
	b.cmap[key] = struct{}{}
}

func (b *astbuilder) GetFromCmap(key string) bool {
	if _, ok := b.cmap[key]; ok {
		return true
	} else {
		return false
	}
}

func (b *astbuilder) AddToLmap(key string) {
	b.lmap[key] = struct{}{}
}

func (b *astbuilder) GetFromLmap(key string) bool {
	if _, ok := b.lmap[key]; ok {
		return true
	} else {
		return false
	}
}
