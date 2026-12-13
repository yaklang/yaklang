package go2ssa

import (
	"path/filepath"
	"regexp"
	"strings"

	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
	"github.com/yaklang/yaklang/common/yak/antlr4util/seeddfa"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"

	gol "github.com/yaklang/yaklang/common/yak/antlr4go/parser"
)

type SSABuilder struct {
	*ssa.PreHandlerBase
}

const goInitFunctionName = "init"

// goIotaName is the predeclared identifier for const enumeration (like init for special functions).
const goIotaName = "iota"

var Builder = &SSABuilder{}

func CreateBuilder() ssa.Builder {
	builder := &SSABuilder{
		PreHandlerBase: ssa.NewPreHandlerBase(initHandler),
	}
	builder.WithLanguageConfigOpts(
		ssa.WithLanguageConfigBind(true),
		ssa.WithLanguageConfigVirtualImport(true),
		ssa.WithLanguageConfigResolveGlobalOnDemand(true),
		ssa.WithLanguageBuilder(builder),
	)
	return builder
}

func initHandler(fb *ssa.FunctionBuilder) {
	container := fb.EmitEmptyContainer()

	prog := fb.GetProgram()
	if prog.GlobalVariablesBlueprint != nil {
		prog.GlobalVariablesBlueprint.InitializeWithContainer(container)
	}
}

// AfterPreHandlerProject runs once the whole project has been pre-handled.
// Go init bodies must be built here, before any unit body: they initialize
// package globals that other functions read. The pass follows registration
// order; compile must not depend on it.
func (s *SSABuilder) AfterPreHandlerProject(builder *ssa.FunctionBuilder) {
	s.PreHandlerBase.AfterPreHandlerProject(builder)
	if prog := builder.GetProgram(); prog != nil {
		prog.BuildInitFunctions()
	}
}

func (*SSABuilder) FilterPreHandlerFile(path string) bool {
	extension := filepath.Ext(path)
	return extension == ".go" || extension == ".mod"
}

func (s *SSABuilder) PreHandlerFile(ast ssa.FrontAST, editor *memedit.MemEditor, builder *ssa.FunctionBuilder) {
	builder.GetProgram().GetApplication().Build(ast, editor, builder)
}

func (s *SSABuilder) PreHandlerProject(fileSystem fi.FileSystem, ast ssa.FrontAST, functionBuilder *ssa.FunctionBuilder, editor *memedit.MemEditor) error {
	prog := functionBuilder.GetProgram()
	if prog == nil {
		log.Errorf("program is nil")
		return nil
	}
	if prog.ExtraFile == nil {
		prog.ExtraFile = make(map[string]string)
	}

	filename := editor.GetFilename()
	// go.mod
	if strings.TrimLeft(filename, string(fileSystem.GetSeparators())) == "go.mod" {
		text := editor.GetSourceCode()
		pattern := `module(.*?)\n`
		re, err := regexp.Compile(pattern)
		if err != nil {
			log.Warnf("compile regexp error: %v", err)
			return nil
		}
		matches := re.FindAllString(text, -1)
		matche := strings.Split(matches[0], " ")
		if len(matches) > 0 {
			path := matche[1]
			prog.ExtraFile["go.mod"] = path[:len(path)-1]
		}
	}
	prog.Build(ast, editor, functionBuilder)
	prog.GetIncludeFiles()
	return nil
}

func (s *SSABuilder) FilterParseAST(path string) bool {
	extension := filepath.Ext(path)
	return extension == ".go"
}

func (s *SSABuilder) GetAntlrCache() *ssa.AntlrCache {
	return s.GetAntlrCacheForProject(0)
}

func (s *SSABuilder) GetAntlrCacheForProject(sourceBytes int64) *ssa.AntlrCache {
	return seeddfa.NewCache(gol.GetGoLexerATN(), gol.GetGoParserATN(), gol.GetGoParserSerializedATN(), seeddfa.Go.ForProject(sourceBytes))
}

func (s *SSABuilder) ParseAST(src string, cache *ssa.AntlrCache) (ssa.FrontAST, error) {
	tree, err := Frontend(src, cache)
	if tree != nil {
		tree.GetParser().(*gol.GoParser).ReleaseParseState()
	}
	return tree, err
}

func (s *SSABuilder) BuildFromAST(raw ssa.FrontAST, builder *ssa.FunctionBuilder) error {
	ast, ok := raw.(*gol.SourceFileContext)
	if !ok {
		return utils.Errorf("invalid AST type: expected *gol.SourceFileContext, got %T", raw)
	}

	SpecialTypes := map[string]ssa.Type{
		"comparable": ssa.CreateAnyType(),
		"error":      ssa.CreateErrorType(),
	}
	SpecialValue := map[string]interface{}{
		"nil":      nil,
		goIotaName: goIotaName,
		"true":     true,
		"false":    false,
	}

	if builder.SupportClosure {
		builder.SupportClosure = false
	}
	astBuilder := &astbuilder{
		FunctionBuilder: builder,
		cmap:            []map[string]struct{}{},
		importMap:       map[string]*PackageInfo{},
		result:          map[string][]string{},
		tpHandler:       map[string]func(){},
		labels:          map[string]*ssa.LabelBuilder{},
		specialValues:   SpecialValue,
		specialTypes:    SpecialTypes,
		pkgNameCurrent:  "",
	}
	// log.Infof("ast: %s", ast.ToStringTree(ast.GetParser().GetRuleNames(), ast.GetParser()))
	astBuilder.build(ast)
	log.Debugf("Program: %v done\n", astBuilder.pkgNameCurrent)
	return nil
}

func (s *SSABuilder) WrapWithPreprocessedFS(fs fi.FileSystem, _ bool) fi.FileSystem {
	return fs
}

func (*SSABuilder) FilterFile(path string) bool {
	return filepath.Ext(path) == ".go"
}

type astbuilder struct {
	*ssa.FunctionBuilder
	cmap           []map[string]struct{}
	importMap      map[string]*PackageInfo
	result         map[string][]string
	tpHandler      map[string]func()
	labels         map[string]*ssa.LabelBuilder
	specialValues  map[string]interface{}
	specialTypes   map[string]ssa.Type
	pkgNameCurrent string
	SetGlobal      bool
	stableNameSeq  int
}

func (b *astbuilder) nextGoStableName(prefix string) string {
	return ssa.NextStableName(prefix, &b.stableNameSeq, "tmp")
}

func Frontend(src string, cache *ssa.AntlrCache) (*gol.SourceFileContext, error) {
	return antlr4util.ParseASTWithSLLFirstAndLexerSetup(
		src,
		gol.NewGoLexer,
		gol.NewGoParser,
		nil,
		func(lexer *gol.GoLexer) { ssa.LexerSetAntlrCache(lexer, cache) },
		func(parser *gol.GoParser) { cache.BindParser(parser) },
		func(parser *gol.GoParser) *gol.SourceFileContext {
			return parser.SourceFile().(*gol.SourceFileContext)
		},
	)
}

func (b *astbuilder) AddToCmap(key string) {
	tcmap := make(map[string]struct{})
	tcmap[key] = struct{}{}
	b.cmap = append(b.cmap, tcmap)
}

func (b *astbuilder) GetFromCmap(key string) bool {
	for _, m := range b.cmap {
		if _, ok := m[key]; ok {
			return true
		}
	}
	return false
}

func (b *astbuilder) InCmapLevel() {
	b.cmap = append(b.cmap, make(map[string]struct{}))
}

func (b *astbuilder) OutCmapLevel() {
	b.cmap = b.cmap[:len(b.cmap)-1]
}

func (*SSABuilder) GetLanguage() ssaconfig.Language {
	return ssaconfig.GO
}

func (*SSABuilder) GetRuleLanguages() []ssaconfig.Language {
	return nil
}

func (*SSABuilder) UsesDeferredFileBuild() bool {
	return true
}

func (b *astbuilder) AddResultDefault(name string) {
	result := b.result[b.Function.GetName()]
	if result == nil {
		result = []string{name}
	} else {
		result = append(result, name)
	}
	b.result[b.Function.GetName()] = result
}

func (b *astbuilder) GetResultDefault() []string {
	return b.result[b.Function.GetName()]
}

func (b *astbuilder) SetImportPackage(useName, trueName string, path string, pos ssa.CanStartStopToken) {
	p := &PackageInfo{
		Name: trueName,
		Path: path,
		Pos:  pos,
	}
	b.importMap[useName] = p
}

func (b *astbuilder) CheckImportPackage(n string) bool {
	if _, ok := b.importMap[n]; ok {
		return true
	}
	return false
}

func (b *astbuilder) GetImportPackage(n string) (*ssa.Program, string) {
	prog := b.GetProgram()
	path := ""
	name := n

	if m, ok := b.importMap[n]; ok {
		path = m.Path
		name = m.Name
	}

	lib, _ := prog.GetOrCreateLibrary(name)
	return lib, path
}

func (b *astbuilder) GetImportPackageUser(n string) (*ssa.Program, string) {
	prog := b.GetProgram()
	path := ""
	name := n

	if m, ok := b.importMap[n]; ok {
		path = m.Path
		name = m.Name
	}

	lib, _ := prog.GetLibrary(name)
	return lib, path
}

func (b *astbuilder) GetLabelByName(name string) *ssa.LabelBuilder {
	if b.labels[name] == nil {
		b.labels[name] = b.BuildLabel(name)
	}

	return b.labels[name]
}

// ====================== Object type
func (b *astbuilder) AddStruct(name string, t ssa.Type) {
	b.GetProgram().SetExportType(name, t)
}

func (b *astbuilder) GetStructByStr(name string) ssa.Type {
	if t, ok := b.GetProgram().GetExportType(name); ok {
		return t
	}
	return nil
}

func (b *astbuilder) GetStructAll() map[string]ssa.Type {
	objs := make(map[string]ssa.Type)
	b.GetProgram().ExportType.ForEach(func(s string, o ssa.Type) bool {
		objs[s] = o
		return true
	})

	return objs
}

// ====================== Alias type
func (b *astbuilder) AddAlias(name string, t *ssa.AliasType) {
	b.GetProgram().SetExportType(name, t)
}

func (b *astbuilder) DelAliasByStr(name string) {
	b.GetProgram().ExportType.Delete(name)
}

func (b *astbuilder) GetAliasByStr(name string) ssa.Type {
	if t, ok := b.GetProgram().GetExportType(name); ok {
		if obj, ok := t.(*ssa.AliasType); ok {
			return obj
		}
	}
	return nil
}

func (b *astbuilder) GetAliasAll() map[string]*ssa.AliasType {
	var objs map[string]*ssa.AliasType = make(map[string]*ssa.AliasType)
	b.GetProgram().ExportType.ForEach(func(s string, o ssa.Type) bool {
		if o, ok := o.(*ssa.AliasType); ok {
			objs[s] = o
		}
		return true
	})

	return objs
}

// ====================== Special
func (b *astbuilder) GetSpecialTypeByStr(name string) ssa.Type {
	if b.specialTypes[name] == nil {
		return nil
	}
	return b.specialTypes[name]
}

func (b *astbuilder) CheckSpecialValueByStr(name string) (interface{}, bool) {
	key := b.specialValues[name]
	_ = key
	if b.specialValues[name] == nil {
		return key, false
	}
	return key, true
}

type PackageInfo struct {
	Name string
	Path string
	Pos  ssa.CanStartStopToken
}

type storedGoBuilder struct {
	*ssa.StoredFunctionBuilder
	declarationRange *memedit.Range
}

func (b *astbuilder) StoreFunctionBuilder() storedGoBuilder {
	return storedGoBuilder{b.FunctionBuilder.StoreFunctionBuilder(), b.CurrentRange}
}

func (b *astbuilder) SwitchFunctionBuilder(s storedGoBuilder) func() {
	previous := b.FunctionBuilder
	execution := s.NewExecutionBuilder()
	if execution == nil {
		return func() {}
	}
	b.FunctionBuilder = execution
	execution.CurrentRange = s.declarationRange
	return func() {
		s.CommitExecutionBuilder(execution)
		b.FunctionBuilder = previous
	}
}
