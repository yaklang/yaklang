package yak2ssa

import (
	"path/filepath"
	"strconv"

	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
	yak "github.com/yaklang/yaklang/common/yak/antlr4yak/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

type SSABuilder struct {
	*ssa.PreHandlerBase
}

var _ ssa.Builder = (*SSABuilder)(nil)

// var Builder = &singleFileBuilder{}
func Biulder() *SSABuilder {
	return &SSABuilder{}
}

func CreateBuilder() ssa.Builder {
	builder := &SSABuilder{
		// InjectBuiltinSymbols makes print/len/die/make/... resolve while
		// compiling a standalone .yak file, before any file is built.
		PreHandlerBase: ssa.NewPreHandlerBase(
			func(fb *ssa.FunctionBuilder) {
				if fb != nil && !fb.SupportClosure {
					fb.SupportClosure = true
				}
			},
			InjectBuiltinSymbols,
		),
	}
	builder.WithLanguageConfigOpts(
		ssa.WithLanguageConfigShouldBuild(func(filename string) bool {
			return true
		}),
		ssa.WithLanguageBuilder(builder),
	)
	return builder
}

func (s *SSABuilder) GetAntlrCache() *ssa.AntlrCache {
	return ssa.NewAntlrCacheFromATN(yak.GetLexerATN(), yak.GetParserATN())
}

func (s *SSABuilder) FilterParseAST(path string) bool {
	extension := filepath.Ext(path)
	return extension == ".yak"
}

func (s *SSABuilder) ParseAST(src string, cache *ssa.AntlrCache) (ssa.FrontAST, error) {
	return FrontEnd(src, cache)
}

func (*SSABuilder) BuildFromAST(ast ssa.FrontAST, b *ssa.FunctionBuilder) error {
	if !b.SupportClosure {
		b.SupportClosure = true
	}
	astBuilder := &astbuilder{
		FunctionBuilder: b,
	}
	astBuilder.build(ast)
	return nil
}

func (s *SSABuilder) WrapWithPreprocessedFS(fs fi.FileSystem, _ bool) fi.FileSystem {
	return fs
}

func (*SSABuilder) FilterFile(path string) bool {
	a := filepath.Ext(path)
	_ = a
	return filepath.Ext(path) == ".yak"
}
func (*SSABuilder) FilterPreHandlerFile(path string) bool {
	return filepath.Ext(path) == ".yak" || filepath.Ext(path) == ".yaklang"
}

func (*SSABuilder) GetLanguage() ssaconfig.Language {
	return ssaconfig.Yak
}

// CompileUnitDependencyGraphComplete reports false: Yak's include operand is a
// runtime string, so a static graph would miss every dynamically constructed
// path and silently drop the included file.
//
// TODO(entry-reachability): extract literal `include "path"` edges and emit
// UnitRefKindDynamicAll for non-literal operands, then return true. Until then
// the engine keeps the existing "entry files are roots, include targets load on
// demand" behaviour and never prunes a Yak project.
func (*SSABuilder) CompileUnitDependencyGraphComplete() bool { return false }

func (*SSABuilder) GetRuleLanguages() []ssaconfig.Language {
	return nil
}

type astbuilder struct {
	*ssa.FunctionBuilder
	jumpTempSeq int
}

func (b *astbuilder) nextJumpTempName(base string) string {
	b.jumpTempSeq++
	return base + "#" + strconv.Itoa(b.jumpTempSeq)
}

func FrontEnd(src string, cache *ssa.AntlrCache) (yak.IProgramContext, error) {
	return antlr4util.ParseASTWithSLLFirstAndLexerSetup(
		src,
		yak.NewYaklangLexer,
		yak.NewYaklangParser,
		nil,
		func(lexer *yak.YaklangLexer) { ssa.LexerSetAntlrCache(lexer, cache) },
		func(parser *yak.YaklangParser) { cache.BindParser(parser) },
		func(parser *yak.YaklangParser) yak.IProgramContext {
			return parser.Program()
		},
	)
}
