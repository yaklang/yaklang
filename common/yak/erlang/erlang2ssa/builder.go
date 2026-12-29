package erlang2ssa

import (
	"path/filepath"
	"strings"

	"github.com/yaklang/yaklang/common/utils"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/utils/memedit"
	erlangparser "github.com/yaklang/yaklang/common/yak/erlang/parser"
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
		ssa.WithLanguageConfigVirtualImport(true),
		ssa.WithLanguageBuilder(builder),
	)
	return builder
}

var erlangExts = map[string]bool{".erl": true, ".hrl": true, ".escript": true}

func (s *SSABuilder) FilterFile(path string) bool {
	return erlangExts[strings.ToLower(filepath.Ext(path))]
}
func (s *SSABuilder) FilterParseAST(path string) bool                               { return s.FilterFile(path) }
func (s *SSABuilder) FilterPreHandlerFile(path string) bool                         { return s.FilterFile(path) }
func (s *SSABuilder) GetLanguage() ssaconfig.Language                               { return ssaconfig.ERLANG }
func (*SSABuilder) CompileUnitDependencyGraphComplete() bool                        { return false }
func (*SSABuilder) GetRuleLanguages() []ssaconfig.Language                          { return nil }
func (s *SSABuilder) WrapWithPreprocessedFS(fs fi.FileSystem, _ bool) fi.FileSystem { return fs }
func (s *SSABuilder) GetAntlrCache() *ssa.AntlrCache {
	return s.GetAntlrCacheForProject(0)
}

func (s *SSABuilder) GetAntlrCacheForProject(_ int64) *ssa.AntlrCache {
	return ssa.NewAntlrCacheFromATN(erlangparser.GetErlangLexerATN(), erlangparser.GetErlangParserATN())
}
func (s *SSABuilder) ParseAST(src string, cache *ssa.AntlrCache) (ssa.FrontAST, error) {
	tree, err := Frontend(src, cache)
	if tree != nil {
		if parser, ok := tree.GetParser().(*erlangparser.ErlangParser); ok && parser != nil {
			parser.ReleaseParseState()
		}
	}
	return tree, err
}

// Publish exported functions before lowering callers in other modules.
func (s *SSABuilder) PreHandlerProject(_ fi.FileSystem, raw ssa.FrontAST, fb *ssa.FunctionBuilder, editor *memedit.MemEditor) error {
	ast, ok := raw.(erlangparser.IFormsContext)
	if !ok || fb == nil || editor == nil {
		return nil
	}
	defer fb.SetEditor(fb.GetEditor())
	fb.SetEditor(editor)
	v := &erlangVisitor{FunctionBuilder: fb, ast: ast}
	v.declareFunctions(true)
	return nil
}

func (s *SSABuilder) BuildFromAST(raw ssa.FrontAST, builder *ssa.FunctionBuilder) error {
	ast, ok := raw.(erlangparser.IFormsContext)
	if !ok || ast == nil {
		return utils.Errorf("invalid Erlang AST type: %T", raw)
	}
	v := &erlangVisitor{FunctionBuilder: builder, ast: ast}
	v.visitRoot()
	return nil
}
