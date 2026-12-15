package java2ssa

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/javajive/classparser"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/filesys"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
	"github.com/yaklang/yaklang/common/yak/antlr4util/seeddfa"
	javaparser "github.com/yaklang/yaklang/common/yak/java/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

var INNER_CLASS_SPLIT = "$"

// ========================================== For SSAAPI ==========================================

type SSABuilder struct {
	*ssa.PreHandlerBase
	callables *javaCallableRegistry
}

var _ ssa.Builder = (*SSABuilder)(nil)

func CreateBuilder() ssa.Builder {
	builder := &SSABuilder{
		PreHandlerBase: ssa.NewPreHandlerBase(),
		callables:      newJavaCallableRegistry(),
	}
	builder.WithLanguageConfigOpts(
		ssa.WithLanguageConfigBind(true),
		ssa.WithLanguageConfigSupportClass(true),
		ssa.WithLanguageConfigIsSupportClassStaticModifier(true),
		ssa.WithLanguageConfigAllowStaticMemberAccessByInstance(true),
		ssa.WithLanguageConfigVirtualImport(true),
		ssa.WithLanguageBuilder(builder),
	)
	return builder
}

func (s *SSABuilder) FilterParseAST(path string) bool {
	extension := filepath.Ext(path)
	return extension == ".java"
}

func (s *SSABuilder) GetAntlrCache() *ssa.AntlrCache {
	return s.GetAntlrCacheForProject(0)
}

func (s *SSABuilder) GetAntlrCacheForProject(sourceBytes int64) *ssa.AntlrCache {
	return seeddfa.NewCache(javaparser.GetJavaLexerATN(), javaparser.GetJavaParserATN(), javaparser.GetJavaParserSerializedATN(), seeddfa.Java.ForProject(sourceBytes))
}

func (s *SSABuilder) ParseAST(src string, cache *ssa.AntlrCache) (ssa.FrontAST, error) {
	tree, err := Frontend(src, cache)
	if tree != nil {
		tree.GetParser().(*javaparser.JavaParser).ReleaseParseState()
	}
	return tree, err
}

func (s *SSABuilder) BuildFromAST(raw ssa.FrontAST, b *ssa.FunctionBuilder) error {
	ast, ok := raw.(javaparser.ICompilationUnitContext)
	if !ok {
		return utils.Errorf("invalid AST type: %T, expected javaparser.ICompilationUnitContext", raw)
	}
	build := &singleFileBuilder{
		FunctionBuilder:      b,
		constMap:             make(map[string]ssa.Value),
		fullTypeNameMap:      make(map[string][]string),
		allImportPkgSlice:    make([][]string, 0),
		selfPkgPath:          make([]string, 0),
		javaCallableRegistry: s.callables,
		stableNameCollision:  make(map[string]int),
	}
	build.initImport()
	build.VisitCompilationUnit(ast)
	return nil
}

// WrapWithPreprocessedFS gives the compile a tree it can read as Java source:
// archives become enterable directories and their class entries are presented
// under .java names. expandArchive is the caller's decision to allow that
// expansion at all; the incremental sequence turns it off so archive members
// stay out of the walk.
func (s *SSABuilder) WrapWithPreprocessedFS(fs fi.FileSystem, expandArchive bool) fi.FileSystem {
	if fs == nil || !expandArchive {
		return fs
	}
	if expanded, ok := fs.(*javaclassparser.ExpandedZipFS); ok {
		// SSA parses the rendered text. Keep a unique original member when javac
		// cannot recompile that spelling, instead of replacing the class with a
		// failure comment.
		expanded.SetRetainUnprovedSource(true)
		return fs
	}

	wrapped := javaclassparser.MaybeWrapExpandedArchiveFS(fs, expandArchive)
	if expanded, ok := wrapped.(*javaclassparser.ExpandedZipFS); ok {
		expanded.SetRetainUnprovedSource(true)
	}
	if wrapped == fs {
		return fs
	}
	// A caller that already presents class entries as source keeps its own view.
	if _, ok := fs.(*filesys.UnifiedFS); ok {
		return wrapped
	}
	return filesys.NewUnifiedFS(wrapped,
		filesys.WithUnifiedFsExtMap(".class", ".java"),
	)
}

func (*SSABuilder) FilterFile(path string) bool {
	ext := filepath.Ext(path)
	return ext == ".java"
}

func (*SSABuilder) GetLanguage() ssaconfig.Language {
	return ssaconfig.JAVA
}

func (*SSABuilder) GetRuleLanguages() []ssaconfig.Language {
	return nil
}

func (*SSABuilder) UsesDeferredFileBuild() bool {
	return true
}

// ========================================== Build Front End ==========================================

// Immutable bindings allow lazy method bodies to see the declaring scope,
// even after the enclosing method has left that block.
type javaLocalType struct {
	name      string
	class     *ssa.Blueprint
	parent    *javaLocalType
	enclosing *ssa.Blueprint
}

type singleFileBuilder struct {
	*ssa.FunctionBuilder
	constMap map[string]ssa.Value

	// for full type name
	fullTypeNameMap     map[string][]string
	deferredTypeImports map[string]string
	allImportPkgSlice   [][]string
	selfPkgPath         []string

	// framework support for spring boot
	currentUIModel ssa.Value
	isInController bool

	// java overload and stable naming
	*javaCallableRegistry
	stableNameCollision map[string]int
	callableDeclOrder   int
	stableTempCounter   int
	stableAnonClassSeq  int
	pendingLoopLabel    string
	yieldResult         func(ssa.Value)
	lambdaMethods       map[*ssa.Function]string
	nonNullResults      map[int64]struct{}
	collectionBlock     *ssa.BasicBlock
	localCollections    map[int64]*javaLocalCollection
	localTypes          *javaLocalType
	tryStack            []*javaTryFrame
	controlTargets      []javaControlTarget
}

// forkForLazyBuild gives a deferred task its own mutable frontend state. A
// file can contribute lazy functions to different libraries, which the unit
// scheduler may drain concurrently. Sharing FunctionBuilder between those
// tasks lets one task's SwitchFunctionBuilder/PopFunction clear another's
// active builder. The file-level lookup maps are copied after declaration
// pre-handling has finished, so lazy writes cannot race with sibling tasks.
func (b *singleFileBuilder) forkForLazyBuild() *singleFileBuilder {
	if b == nil {
		return nil
	}
	fork := *b
	fork.yieldResult = nil
	fork.lambdaMethods = nil
	fork.nonNullResults = nil
	fork.collectionBlock = nil
	fork.localCollections = nil
	fork.tryStack = nil
	fork.controlTargets = nil
	fork.constMap = make(map[string]ssa.Value, len(b.constMap))
	for key, value := range b.constMap {
		fork.constMap[key] = value
	}
	fork.fullTypeNameMap = make(map[string][]string, len(b.fullTypeNameMap))
	for key, values := range b.fullTypeNameMap {
		fork.fullTypeNameMap[key] = append([]string(nil), values...)
	}
	fork.allImportPkgSlice = make([][]string, len(b.allImportPkgSlice))
	for index, values := range b.allImportPkgSlice {
		fork.allImportPkgSlice[index] = append([]string(nil), values...)
	}
	fork.selfPkgPath = append([]string(nil), b.selfPkgPath...)
	return &fork
}

func Frontend(src string, caches ...*ssa.AntlrCache) (javaparser.ICompilationUnitContext, error) {
	// Treat a leading UTF-8 signature as whitespace. Keep its rune position
	// so the original editor and the parser agree on first-line columns.
	if strings.HasPrefix(src, "\uFEFF") {
		src = " " + src[len("\uFEFF"):]
	}
	src = preprocessJavaUnicodeEscapes(src)
	src = preprocessJavaRecordPatternSwitchCases(src)
	src = normalizeDecompiledJava(src)
	return parseFrontend(src, caches...)
}

// FrontendRaw checks generated Java without repairing decompiler output. Only
// Java's Unicode-escape translation is applied. Preparation/verification must
// not hide an upstream malformed signature or control-flow structure.
func FrontendRaw(src string, caches ...*ssa.AntlrCache) (javaparser.ICompilationUnitContext, error) {
	return parseFrontend(preprocessJavaUnicodeEscapes(src), caches...)
}

func parseFrontend(src string, caches ...*ssa.AntlrCache) (javaparser.ICompilationUnitContext, error) {
	var cache *ssa.AntlrCache
	if len(caches) > 0 {
		cache = caches[0]
	}
	lexicalErrors := antlr4util.NewErrorListener()
	ast, err := antlr4util.ParseASTWithSLLFirstAndLexerSetup(
		src,
		func(input antlr.CharStream) *frontendJavaLexer {
			return &frontendJavaLexer{javaparser.NewJavaLexer(input), lexicalErrors}
		},
		javaparser.NewJavaParser,
		nil,
		func(lexer *frontendJavaLexer) { ssa.LexerSetAntlrCache(lexer, cache) },
		func(parser *javaparser.JavaParser) {
			cache.BindParser(parser)
			parser.EnableRuleEntryContextReuse()
		},
		func(parser *javaparser.JavaParser) javaparser.ICompilationUnitContext {
			ast := parser.CompilationUnit()
			if parser.GetTokenStream().LA(1) != antlr.TokenEOF {
				parser.NotifyErrorListeners("unexpected trailing input after Java compilation unit", parser.GetCurrentToken(), nil)
			}
			return ast
		},
	)
	return ast, errors.Join(err, lexicalErrors.Error())
}

// The two-stage helper replaces listeners between SLL and LL, then reuses the
// already lexed tokens. Keep lexical errors independently, otherwise LL can
// accept a recovered token stream without seeing the original invalid source.
type frontendJavaLexer struct {
	*javaparser.JavaLexer
	lexicalErrors *antlr4util.ErrorListener
}

func (lexer *frontendJavaLexer) RemoveErrorListeners() {
	lexer.JavaLexer.RemoveErrorListeners()
	lexer.JavaLexer.AddErrorListener(lexer.lexicalErrors)
}

func (b *singleFileBuilder) AssignConst(name string, value ssa.Value) bool {
	if ConstValue, ok := b.constMap[name]; ok {
		log.Warnf("const %v has been defined value is %v", name, ConstValue.String())
		return false
	}

	b.constMap[name] = value
	return true
}

func (b *singleFileBuilder) ReadConst(name string) (ssa.Value, bool) {
	v, ok := b.constMap[name]
	return v, ok
}

func (b *singleFileBuilder) AssignClassConst(className, key string, value ssa.Value) {
	name := fmt.Sprintf("%s_%s", className, key)
	b.AssignConst(name, value)
}
func (b *singleFileBuilder) ReadClassConst(className, key string) (ssa.Value, bool) {
	name := fmt.Sprintf("%s_%s", className, key)
	return b.ReadConst(name)
}

func (b *singleFileBuilder) SwitchFunctionBuilder(s *ssa.StoredFunctionBuilder) func() {
	previous := b.FunctionBuilder
	execution, leave := s.EnterExecutionBuilder()
	b.FunctionBuilder = execution
	return func() {
		leave()
		b.FunctionBuilder = previous
	}
}

func (b *singleFileBuilder) LoadBuilder(s *ssa.StoredFunctionBuilder) {
	b.FunctionBuilder = s.NewExecutionBuilder()
}

func (b *singleFileBuilder) initImport() {
	b.allImportPkgSlice = append(b.allImportPkgSlice, []string{"java", "lang", "*"})
}
