package rust2ssa

import (
	"path/filepath"
	"strings"

	"github.com/yaklang/yaklang/common/utils"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/antlr4util/seeddfa"
	rustparser "github.com/yaklang/yaklang/common/yak/rust/parser"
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
		ssa.WithLanguageConfigResolveGlobalOnDemand(true),
		ssa.WithLanguageBuilder(builder),
	)
	return builder
}

func (s *SSABuilder) FilterFile(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".rs")
}

func (s *SSABuilder) FilterParseAST(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".rs")
}

func (s *SSABuilder) FilterPreHandlerFile(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".rs")
}

func (s *SSABuilder) GetLanguage() ssaconfig.Language {
	return ssaconfig.RUST
}

// Source module declarations do not describe all Cargo targets or
// conditional compilation. Do not use this partial graph to prune files.
func (*SSABuilder) CompileUnitDependencyGraphComplete() bool { return false }

func (*SSABuilder) GetRuleLanguages() []ssaconfig.Language {
	return nil
}

func (s *SSABuilder) WrapWithPreprocessedFS(fs fi.FileSystem, _ bool) fi.FileSystem {
	return fs
}

func (s *SSABuilder) GetAntlrCache() *ssa.AntlrCache {
	return s.GetAntlrCacheForProject(0)
}

func (s *SSABuilder) GetAntlrCacheForProject(sourceBytes int64) *ssa.AntlrCache {
	return seeddfa.NewCache(rustparser.GetRustLexerATN(), rustparser.GetRustParserATN(), rustparser.GetRustParserSerializedATN(), seeddfa.Rust.ForProject(sourceBytes))
}

func (s *SSABuilder) ParseAST(src string, cache *ssa.AntlrCache) (ssa.FrontAST, error) {
	tree, err := Frontend(src, cache)
	if tree != nil {
		tree.GetParser().(*rustparser.RustParser).ReleaseParseState()
	}
	return tree, err
}

func (s *SSABuilder) BuildFromAST(raw ssa.FrontAST, builder *ssa.FunctionBuilder) error {
	ast, ok := raw.(rustparser.ICrateContext)
	if !ok || ast == nil {
		return utils.Errorf("invalid Rust AST type: %T", raw)
	}
	b := &singleFileBuilder{FunctionBuilder: builder}
	if project := projectFor(builder.GetProgram(), false); project != nil && builder.GetEditor() != nil {
		project.mu.Lock()
		b.module = project.files[modulePath(builder.GetEditor())]
		project.mu.Unlock()
	}
	b.VisitCrate(ast)
	return nil
}

type singleFileBuilder struct {
	breakTarget *breakTarget
	*ssa.FunctionBuilder
	borrowed     map[int64]*ssa.Variable
	dir          string
	edges        []moduleEdge
	localImports []moduleImports
	imports      []string
	modules      []string
	module       *moduleScope
	owner        associatedOwner
	receivers    map[int64]receiverType
	indexed      ssa.IndexedCollections
	repeated     map[int64]ssa.Value
}
