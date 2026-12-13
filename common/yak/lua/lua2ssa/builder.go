package lua2ssa

import (
	"path/filepath"
	"strings"

	"github.com/yaklang/yaklang/common/utils"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	luaparser "github.com/yaklang/yaklang/common/yak/antlr4Lua/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// SSABuilder builds SSA for Lua source files.
type SSABuilder struct {
	*ssa.PreHandlerBase
}

var _ ssa.Builder = (*SSABuilder)(nil)

func CreateBuilder() ssa.Builder {
	builder := &SSABuilder{
		PreHandlerBase: ssa.NewPreHandlerBase(),
	}
	builder.WithLanguageConfigOpts(
		ssa.WithLanguageConfigBind(true),
		ssa.WithLanguageConfigVirtualImport(true),
		ssa.WithLanguageBuilder(builder),
	)
	return builder
}

func (s *SSABuilder) FilterFile(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".lua")
}

func (s *SSABuilder) FilterParseAST(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".lua")
}

func (s *SSABuilder) FilterPreHandlerFile(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".lua")
}

func (s *SSABuilder) GetLanguage() ssaconfig.Language {
	return ssaconfig.LUA
}

// CompileUnitDependencyGraphComplete reports false: Lua module resolution
// depends on package.path at run time (`require("mod")`), which the scanned
// tree does not describe.
//
// TODO(entry-reachability): resolve literal require("mod") against the file
// path index and emit UnitRefKindDynamicAll for computed operands, then return
// true. Until then the engine compiles every Lua unit even when entry files are
// set.
func (*SSABuilder) CompileUnitDependencyGraphComplete() bool { return false }

func (*SSABuilder) GetRuleLanguages() []ssaconfig.Language {
	return nil
}

func (s *SSABuilder) WrapWithPreprocessedFS(fs fi.FileSystem, _ bool) fi.FileSystem {
	return fs
}

func (s *SSABuilder) GetAntlrCache() *ssa.AntlrCache {
	return ssa.NewAntlrCacheFromATN(luaparser.GetLuaLexerATN(), luaparser.GetLuaParserATN())
}

func (s *SSABuilder) ParseAST(src string, cache *ssa.AntlrCache) (ssa.FrontAST, error) {
	tree, err := Frontend(src, cache)
	if tree != nil {
		tree.GetParser().(*luaparser.LuaParser).ReleaseParseState()
	}
	return tree, err
}

func (s *SSABuilder) BuildFromAST(raw ssa.FrontAST, builder *ssa.FunctionBuilder) error {
	ast, ok := raw.(luaparser.IChunkContext)
	if !ok || ast == nil {
		return utils.Errorf("invalid Lua AST type: %T", raw)
	}
	b := &singleFileBuilder{FunctionBuilder: builder}
	b.VisitChunk(ast)
	return nil
}

type singleFileBuilder struct {
	*ssa.FunctionBuilder
	functionDepth  int
	chunkFunctions map[string]struct{}
}
