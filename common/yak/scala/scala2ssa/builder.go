package scala2ssa

import (
	"path/filepath"
	"strings"

	"github.com/yaklang/yaklang/common/utils"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	scalaparser "github.com/yaklang/yaklang/common/yak/scala/parser"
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

func (s *SSABuilder) FilterFile(path string) bool {
	return strings.ToLower(filepath.Ext(path)) == ".scala"
}

func (s *SSABuilder) FilterParseAST(path string) bool {
	return s.FilterFile(path)
}

func (s *SSABuilder) FilterPreHandlerFile(path string) bool {
	return s.FilterFile(path)
}

func (s *SSABuilder) GetLanguage() ssaconfig.Language {
	return ssaconfig.SCALA
}

// The source dependencies are scheduling hints. Imports can also depend
// on external classpaths, so reachability pruning remains disabled.
func (*SSABuilder) CompileUnitDependencyGraphComplete() bool { return false }

func (*SSABuilder) GetRuleLanguages() []ssaconfig.Language {
	return nil
}

func (s *SSABuilder) WrapWithPreprocessedFS(fs fi.FileSystem, _ bool) fi.FileSystem {
	return fs
}

func (s *SSABuilder) GetAntlrCache() *ssa.AntlrCache {
	return ssa.NewAntlrCacheFromATN(scalaparser.GetScalaLexerATN(), scalaparser.GetScalaParserATN())
}

func (s *SSABuilder) ParseAST(src string, cache *ssa.AntlrCache) (ssa.FrontAST, error) {
	tree, err := Frontend(src, cache)
	if tree != nil {
		tree.GetParser().(*scalaparser.ScalaParser).ReleaseParseState()
	}
	return tree, err
}

func (s *SSABuilder) BuildFromAST(raw ssa.FrontAST, builder *ssa.FunctionBuilder) error {
	ast, ok := raw.(scalaparser.ICompilationUnitContext)
	if !ok || ast == nil {
		return utils.Errorf("invalid Scala AST type: %T", raw)
	}
	b := &singleFileBuilder{FunctionBuilder: builder}
	b.VisitCompilationUnit(ast)
	return nil
}

type singleFileBuilder struct {
	interpolation interpolationState
	inFunction    bool
	blockDepth    int
	*ssa.FunctionBuilder
	pkg                string
	owner              string
	definitions        map[int]*ssa.Function
	symbols            *objectIndex
	selectors          *importScope
	classFields        map[string]ssa.Value
	suppressValueBlock bool
	indexed            ssa.IndexedCollections
	shapes             map[int64]valueShape
	yields             map[int64]yieldValue
	extensions         *extensionScope
	parameterTypes     map[int64]string
}
