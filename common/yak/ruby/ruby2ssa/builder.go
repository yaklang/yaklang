package ruby2ssa

import (
	"path/filepath"
	"strings"

	"github.com/yaklang/yaklang/common/utils"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/antlr4ast"
	rubyparser "github.com/yaklang/yaklang/common/yak/ruby/ruby2ssa/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

type SSABuilder struct {
	*ssa.PreHandlerBase
}

var _ ssa.Builder = (*SSABuilder)(nil)

func CreateBuilder() ssa.Builder {
	builder := &SSABuilder{PreHandlerBase: ssa.NewPreHandlerBase()}
	builder.WithLanguageConfigOpts(
		ssa.WithLanguageConfigBind(true),
		ssa.WithLanguageConfigSupportClass(true),
		ssa.WithLanguageConfigVirtualImport(true),
		ssa.WithLanguageBuilder(builder),
	)
	return builder
}

var rubyExts = map[string]bool{".rb": true, ".rake": true, ".gemspec": true, ".ru": true}

func (s *SSABuilder) FilterFile(path string) bool {
	return rubyExts[strings.ToLower(filepath.Ext(path))]
}
func (s *SSABuilder) FilterParseAST(path string) bool                               { return s.FilterFile(path) }
func (s *SSABuilder) FilterPreHandlerFile(path string) bool                         { return s.FilterFile(path) }
func (s *SSABuilder) GetLanguage() ssaconfig.Language                               { return ssaconfig.RUBY }
func (*SSABuilder) CompileUnitDependencyGraphComplete() bool                        { return false }
func (*SSABuilder) GetRuleLanguages() []ssaconfig.Language                          { return nil }
func (s *SSABuilder) WrapWithPreprocessedFS(fs fi.FileSystem, _ bool) fi.FileSystem { return fs }
func (s *SSABuilder) GetAntlrCache() *ssa.AntlrCache {
	return s.GetAntlrCacheForProject(0)
}

func (s *SSABuilder) GetAntlrCacheForProject(_ int64) *ssa.AntlrCache {
	return ssa.NewAntlrCacheFromATN(rubyparser.GetRubyLexerATN(), rubyparser.GetRubyParserATN())
}
func (s *SSABuilder) ParseAST(src string, cache *ssa.AntlrCache) (ssa.FrontAST, error) {
	tree, err := Frontend(src, cache)
	if tree != nil {
		if parser, ok := tree.GetParser().(*rubyparser.RubyParser); ok && parser != nil {
			parser.ReleaseParseState()
		}
	}
	return tree, err
}

func (s *SSABuilder) BuildFromAST(raw ssa.FrontAST, builder *ssa.FunctionBuilder) error {
	ast, ok := raw.(rubyparser.IProgramContext)
	if !ok || ast == nil {
		return utils.Errorf("invalid Ruby AST type: %T", raw)
	}
	v := &rubyVisitor{FunctionBuilder: builder, root: builder.Function, ast: antlr4ast.Convert(ast)}
	v.visitRoot()
	return nil
}

type rubyVisitor struct {
	*ssa.FunctionBuilder
	root *ssa.Function
	ast  *antlr4ast.Node
}
