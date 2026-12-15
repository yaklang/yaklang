package kotlin2ssa

import (
	"path/filepath"
	"strings"

	"github.com/yaklang/yaklang/common/utils"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/antlr4util/seeddfa"
	kotlinparser "github.com/yaklang/yaklang/common/yak/kotlin/parser"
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
		ssa.WithLanguageConfigLexicalLocals(true),
		ssa.WithLanguageConfigResolveGlobalOnDemand(true),
		ssa.WithLanguageConfigSupportClass(true),
		ssa.WithLanguageConfigVirtualImport(true),
		ssa.WithLanguageBuilder(builder),
	)
	return builder
}

func (s *SSABuilder) FilterFile(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".kt" || ext == ".kts"
}

func (s *SSABuilder) FilterParseAST(path string) bool {
	return s.FilterFile(path)
}

func (s *SSABuilder) FilterPreHandlerFile(path string) bool {
	return s.FilterFile(path)
}

func (s *SSABuilder) GetLanguage() ssaconfig.Language {
	return ssaconfig.KOTLIN
}

// CompileUnitDependencyGraphComplete reports false: kotlin2ssa has no
// package/import graph, and a JVM classpath is resolved outside the scanned
// tree, so reachability cannot be computed without guessing.
//
// TODO(entry-reachability): derive package units and import edges the way
// java2ssa does, then return true. Until then the engine compiles every Kotlin
// unit even when entry files are set.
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
	return seeddfa.NewCache(kotlinparser.GetKotlinLexerATN(), kotlinparser.GetKotlinParserATN(), kotlinparser.GetKotlinParserSerializedATN(), seeddfa.Kotlin.ForProject(sourceBytes))
}

func (s *SSABuilder) ParseAST(src string, cache *ssa.AntlrCache) (ssa.FrontAST, error) {
	tree, err := Frontend(src, cache)
	if tree != nil {
		tree.GetParser().(*kotlinparser.KotlinParser).ReleaseParseState()
	}
	return tree, err
}

func (s *SSABuilder) ParseFileAST(path, src string, cache *ssa.AntlrCache) (ssa.FrontAST, error) {
	if !strings.EqualFold(filepath.Ext(path), ".kts") {
		return s.ParseAST(src, cache)
	}
	script, err := ScriptFrontend(src, cache)
	if script != nil {
		script.GetParser().(*kotlinparser.KotlinParser).ReleaseParseState()
	}
	return script, err
}

func (s *SSABuilder) BuildFromAST(raw ssa.FrontAST, builder *ssa.FunctionBuilder) error {
	b := &singleFileBuilder{FunctionBuilder: builder, root: builder}
	switch ast := raw.(type) {
	case kotlinparser.IKotlinFileContext:
		b.VisitKotlinFile(ast)
	case *kotlinparser.ScriptContext:
		b.visitHeader(ast.PackageHeader(), ast.ImportList())
		for _, stmt := range ast.AllStatement() {
			if b.IsStop() {
				break
			}
			b.visitStatement(stmt)
		}
	default:
		return utils.Errorf("invalid Kotlin AST type: %T", raw)
	}
	return nil
}

type singleFileBuilder struct {
	*ssa.FunctionBuilder
	root            *ssa.FunctionBuilder
	indexing        *sourceFile
	active          *activeFile
	depth           int
	locals          *localClass
	privateDefs     bool
	pkg             string
	symbols         *projectSymbols
	defs            map[int]*declaration
	aliases         map[string]string
	stars           []string
	classFields     map[string]ssa.Value
	self            ssa.Value
	indexed         ssa.IndexedCollections
	contexts        [][]contextValue
	parameterTypes  map[int64]string
	tuplePairs      map[int64][2]ssa.Value
	contextLiterals map[int64]*declaration
}
