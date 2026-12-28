package r2ssa

import (
	"path/filepath"
	"strings"

	"github.com/yaklang/yaklang/common/utils"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/antlr4ast"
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

func (s *SSABuilder) FilterFile(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".r")
}

func (s *SSABuilder) FilterParseAST(path string) bool       { return s.FilterFile(path) }
func (s *SSABuilder) FilterPreHandlerFile(path string) bool { return s.FilterFile(path) }

func (s *SSABuilder) GetLanguage() ssaconfig.Language { return ssaconfig.R }

func (*SSABuilder) CompileUnitDependencyGraphComplete() bool                        { return false }
func (*SSABuilder) GetRuleLanguages() []ssaconfig.Language                          { return nil }
func (s *SSABuilder) WrapWithPreprocessedFS(fs fi.FileSystem, _ bool) fi.FileSystem { return fs }
func (s *SSABuilder) GetAntlrCache() *ssa.AntlrCache                                { return nil }

func (s *SSABuilder) ParseAST(src string, _ *ssa.AntlrCache) (ssa.FrontAST, error) {
	return Frontend(src)
}

func (s *SSABuilder) BuildFromAST(raw ssa.FrontAST, builder *ssa.FunctionBuilder) error {
	ast, ok := raw.(*antlr4ast.AST)
	if !ok || ast == nil || ast.Context == nil {
		return utils.Errorf("invalid R AST type: %T", raw)
	}
	ast.Convert()
	v := &rVisitor{FunctionBuilder: builder, root: builder.Function, ast: ast, lang: antlr4ast.DefaultLanguage(), src: ast.Source}
	v.visitRoot()
	return nil
}

type rVisitor struct {
	*ssa.FunctionBuilder
	root *ssa.Function
	ast  *antlr4ast.AST
	lang *antlr4ast.Language
	src  []byte
}
