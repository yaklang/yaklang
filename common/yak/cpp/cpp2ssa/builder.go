package cpp2ssa

import (
	"context"
	"github.com/yaklang/yaklang/common/yak/cfamily"
	"io/fs"
	"path/filepath"
	"strings"
	"sync"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/filesys"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/antlr4util/seeddfa"
	"github.com/yaklang/yaklang/common/yak/cfamily/cunit"
	"github.com/yaklang/yaklang/common/yak/cfamily/preprocess"
	cppparser "github.com/yaklang/yaklang/common/yak/cpp/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// SSABuilder is the C++ language builder. It shares the C macro/include
// preprocessor (common/yak/cfamily/preprocess) and the SSA core with c2ssa, and
// keeps its own grammar and visitor.
type SSABuilder struct {
	*ssa.PreHandlerBase
	headerUnits bool
	mu          sync.Mutex
	functions   map[functionKey]*ssa.Function
}

func (s *SSABuilder) Clearup() {
	s.mu.Lock()
	s.functions = nil
	s.headerUnits = false
	s.mu.Unlock()
	s.PreHandlerBase.Clearup()
}

var _ ssa.Builder = (*SSABuilder)(nil)

// compiledExtensions are the file kinds compiled as translation units. Headers
// are not translation units: their declarations enter the SSA through the
// #include inlining done by the preprocessor, which avoids emitting every
// header twice. In a header-only project each header is a source unit.
var compiledExtensions = map[string]bool{
	".cpp": true,
	".cc":  true,
	".cxx": true,
}

// These suffixes also identify C++ for language detection and rule scoping.
// A .h is eligible as a standalone file only in C++ header-only projects.
var headerExtensions = map[string]bool{
	".hpp": true,
	".hxx": true,
	".hh":  true,
}

func CreateBuilder() ssa.Builder {
	builder := &SSABuilder{PreHandlerBase: ssa.NewPreHandlerBase(func(fb *ssa.FunctionBuilder) {
		if fb != nil {
			fb.InitDefaultExterns(cppBuildIn, nil, nil)
		}
	})}
	builder.WithLanguageConfigOpts(
		ssa.WithLanguageConfigBind(true),
		ssa.WithLanguageConfigVirtualImport(true),
		// C++ class instances keep the blueprint as their type, so member
		// lookup and virtual/member call binding see GetNormalMethod.
		ssa.WithLanguageConfigSupportClass(true),
		ssa.WithLanguageBuilder(builder),
	)
	return builder
}

func (s *SSABuilder) GetLanguage() ssaconfig.Language {
	return ssaconfig.CPP
}

// CompileCapabilities reports a complete static include graph for C++ units.
func (*SSABuilder) CompileCapabilities() ssa.CompileCapabilities {
	return ssa.CompileCapabilities{DependencyGraphComplete: true}
}

var cppCompileUnitPlanner = planscan.NewPlanner(func() planscan.PlannerConfig {
	cfg := cunit.PlannerConfig(
		ssaconfig.CPP,
		[]string{".cpp", ".cc", ".cxx", ".hpp", ".hxx", ".hh", ".h"},
		cunit.IncludeExtCandidates,
	)
	cfg.Syntax.CppRaw = true
	return cfg
}())

// PlanCompileUnits groups C++ sources and header units by directory. Include
// edges are scanned only when dependencies are requested.
func (*SSABuilder) PlanCompileUnits(fs fi.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	return cppCompileUnitPlanner.PlanWithHooks(fs, files, opts, cunit.PlannerHooks(false))
}

// GetRuleLanguages also enables C rules on C++ programs.
func (s *SSABuilder) GetRuleLanguages() []ssaconfig.Language {
	return []ssaconfig.Language{ssaconfig.C}
}

// Only an explicitly selected C++ project can claim .h as a standalone
// source, and only when no translation unit survives the compile filters.
func (s *SSABuilder) ConfigureProjectFiles(ctx context.Context, tree fi.FileSystem, root string, exclude func(string) bool) {
	unit, header := false, false
	err := filesys.Recursive(root, filesys.WithContext(ctx), filesys.WithFileSystem(tree),
		filesys.WithDirStat(func(path string, _ fs.FileInfo) error {
			if exclude != nil && exclude(path) {
				return filesys.SkipDir
			}
			return nil
		}),
		filesys.WithFileStat(func(path string, info fs.FileInfo) error {
			if info.Size() == 0 || exclude != nil && exclude(path) {
				return nil
			}
			if compiledExtensions[strings.ToLower(filepath.Ext(path))] {
				unit = true
				return filesys.SkipAll
			}
			header = header || isHeaderUnit(path)
			return nil
		}))
	s.headerUnits = err == nil && header && !unit
}

func isHeaderUnit(path string) bool {
	return IsCppHeaderExtension(path) || strings.EqualFold(filepath.Ext(path), ".h")
}

func (s *SSABuilder) FilterFile(path string) bool {
	return compiledExtensions[strings.ToLower(filepath.Ext(path))] || s.headerUnits && isHeaderUnit(path)
}

func (s *SSABuilder) FilterParseAST(path string) bool {
	return s.FilterFile(path)
}

func (s *SSABuilder) FilterPreHandlerFile(path string) bool {
	return s.FilterFile(path)
}

// IsCppHeaderExtension reports whether path is a C++ header by extension. The
// .h extension is not included: it stays owned by C, and a C++ translation
// unit still sees its declarations through #include inlining.
func IsCppHeaderExtension(path string) bool {
	return headerExtensions[strings.ToLower(filepath.Ext(path))]
}

// DefaultPreprocessConfig is the C++ preprocessing profile. System includes are
// dropped instead of failing, project includes are inlined, and no external C
// header pack is fetched.
func DefaultPreprocessConfig() preprocess.PreprocessConfig {
	config := preprocess.PreprocessConfig{
		SkipSystemIncludes:          true,
		ResolveProjectAngleIncludes: true,
		HeaderExtensions:            []string{".h", ".hpp", ".hxx", ".hh", ".inl", ".ipp", ".tpp"},
		InlineProjectHeaders:        true,
		MaxIncludeDepth:             64,
		ExternalIncludeDirs:         []string{},
		Defines: map[string]string{
			"__cplusplus": "201402L",
		},
	}
	return config
}

func (s *SSABuilder) newCppPreprocessFS(underlying fi.FileSystem) fi.FileSystem {
	project := preprocess.BuildProject(underlying, DefaultPreprocessConfig())
	hookFS := filesys.NewHookFS(underlying)
	hookFS.AddReadHook(&filesys.ReadHook{
		Matcher: filesys.HookMatcherFunc(s.FilterFile),
		AfterRead: func(ctx *filesys.ReadHookContext, data []byte) ([]byte, error) {
			if s.headerUnits && isHeaderUnit(ctx.Name) {
				out, err := project.PreprocessHeaderUnitChecked(ctx.Name, string(data))
				return []byte(out), err
			}
			out, err := project.PreprocessTU(ctx.Name, string(data))
			if err != nil {
				return nil, err
			}
			return []byte(out), nil
		},
	})
	return hookFS
}

func (s *SSABuilder) WrapWithPreprocessedFS(fs fi.FileSystem, _ bool) fi.FileSystem {
	return s.newCppPreprocessFS(fs)
}

func (s *SSABuilder) GetAntlrCache() *ssa.AntlrCache {
	return s.GetAntlrCacheForProject(0)
}

func (s *SSABuilder) GetAntlrCacheForProject(sourceBytes int64) *ssa.AntlrCache {
	return seeddfa.NewCache(cppparser.GetCPPLexerATN(), cppparser.GetCPPParserATN(), cppparser.GetCPPParserSerializedATN(), seeddfa.CPP.ForProject(sourceBytes))
}

func (s *SSABuilder) ParseAST(src string, cache *ssa.AntlrCache) (ssa.FrontAST, error) {
	tree, err := Frontend(src, cache)
	if tree != nil {
		tree.GetParser().(*cppparser.CPPParser).ReleaseParseState()
	}
	return tree, err
}

func (s *SSABuilder) BuildFromAST(raw ssa.FrontAST, builder *ssa.FunctionBuilder) error {
	ast, ok := raw.(cppparser.ITranslationUnitContext)
	if !ok || ast == nil {
		return utils.Errorf("invalid C++ AST type: %T", raw)
	}
	b := &singleFileBuilder{
		FunctionBuilder: builder,
		project:         s,
		typeAliases:     make(map[string]string),
		templateTypes:   make(map[string]ssa.Type),
		usingNamespaces: make([]string, 0),
	}
	builder.EnsureDefaultExterns(cppBuildIn, nil, nil)
	b.visitTranslationUnit(ast)
	return nil
}

// cppBuildIn lists the names the C++ frontend resolves without a declaration.
// println/print are the test helpers the C builder also provides, so SSA tests
// can assert values with ssatest.CheckPrintlnValue. Standard-library types and
// members come from the blueprint placeholders in stdlib.go.
var cppBuildIn = map[string]any{
	"println": func(args ...any) {},
	"print":   func(args ...any) {},
	// Legacy headers can declare gets. Keep its calls visible when the
	// preprocessor has no system headers to resolve the declaration.
	"gets": func(buffer *byte) *byte { return nil },
}

// singleFileBuilder carries the C++-only scopes: namespace path, the class body
// being visited, template parameters, using-declarations and typedef names.
type aggregateField struct {
	name      string
	typ       ssa.Type
	reference bool
}

type singleFileBuilder struct {
	literals cfamily.StringLiterals
	*ssa.FunctionBuilder

	project           *SSABuilder
	visible           map[string][]overload
	pointerMembers    map[ssa.Value]*ssa.Variable
	references        map[*ssa.Variable]ssa.Value
	aggregateFields   map[*ssa.Blueprint][]aggregateField
	recordReferences  map[*ssa.Function]bool
	virtualMethods    map[*ssa.Function]bool
	internal          map[functionKey]*ssa.Function
	unnamed           int
	namespace         []string
	class             *ssa.Blueprint
	typeAliases       map[string]string
	templateTypes     map[string]ssa.Type
	usingNamespaces   []string
	usingDeclarations map[string]string
}

func (b *singleFileBuilder) qualifiedName(name string) string {
	if len(b.namespace) == 0 {
		return name
	}
	return strings.Join(b.namespace, "::") + "::" + name
}
