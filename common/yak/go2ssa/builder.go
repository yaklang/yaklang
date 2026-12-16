package go2ssa

import (
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
	"github.com/yaklang/yaklang/common/yak/antlr4util/seeddfa"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"golang.org/x/mod/modfile"

	gol "github.com/yaklang/yaklang/common/yak/antlr4go/parser"
)

type goLoopVarMode uint8

const (
	goLoopVarUnknown goLoopVarMode = iota
	goLoopVarShared                // Go <= 1.21: loop var shared across iterations
	goLoopVarPerIter               // Go >= 1.22: loop var fresh per iteration
)

type SSABuilder struct {
	*ssa.PreHandlerBase
	// Populated once by the project planner, then shared read-only by file builders.
	unitPackages  map[string]*unitPackages
	importedNames map[string]string
	goModMu       sync.RWMutex
	goModVersions map[string]string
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
		ssa.WithLanguageConfigLexicalLocals(true),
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
	return extension == ".go" || filepath.Base(path) == "go.mod"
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

	// Module paths belong to the directory-specific import index, not a
	// single mutable prefix shared by all files in a multi-module project.
	if fileSystem.Base(editor.GetFilename()) == "go.mod" {
		dir := ssa.CleanUnitPath(fileSystem, ssa.UnitDir(fileSystem, editor.GetFilename()))
		if ver := parseGoModVersion(editor.GetSourceCode()); ver != "" {
			s.recordGoModVersion(dir, ver)
		}
		return nil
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
	if err != nil && tree != nil {
		// Keep the original diagnostics for strict callers. For clients
		// that use partial ASTs, preserve statements after a missing ';'
		// only if a single retry with separators parses the entire file.
		if retry := gol.RecoverStatementSeparators(tree); retry != nil {
			repaired, retryErr := parseGo(src, cache, retry)
			if retryErr == nil && repaired != nil {
				tree = repaired
			}
		}
	}
	if tree != nil {
		p := tree.GetParser().(*gol.GoParser)
		p.Replayable = err == nil
		p.ReleaseParseState()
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
	var packages *unitPackages
	if len(s.unitPackages) > 0 && builder.GetProgram() != nil {
		packages = s.unitPackages[builder.GetProgram().CurrentCompileUnit()]
	}
	astBuilder := &astbuilder{
		packages: packages,

		importedNames:   s.importedNames,
		FunctionBuilder: builder,
		cmap:            []map[string]struct{}{},
		declaredVars:    []map[string]struct{}{},
		closedReceives:  map[int64]ssa.Type{},
		loopVarMode:     s.resolveLoopVarMode(builder),
		importMap:       map[string]*PackageInfo{},
		result:          make(map[*ssa.Function][]*ssa.Variable),
		deferred:        make(map[*ssa.Function][]deferredCall),
		tpHandler:       map[string]func(){},
		specialValues:   SpecialValue,
		specialTypes:    SpecialTypes,
		pkgNameCurrent:  "",
	}
	// log.Infof("ast: %s", ast.ToStringTree(ast.GetParser().GetRuleNames(), ast.GetParser()))
	if p, ok := ast.GetParser().(*gol.GoParser); ok && p != nil && p.Replayable {
		astBuilder.largeSource = deferLargeBodies(builder)
	}
	if f := astBuilder.largeSource; f != nil {
		if header := f.outline(ast); header != nil {
			ast = header
		} else {
			astBuilder.largeSource = nil
		}
	}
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
	channels       map[int64]*localChannel
	closedReceives map[int64]ssa.Type
	inSelect       bool
	largeSource    *goSourceBodies
	packages       *unitPackages
	importedNames  map[string]string
	*ssa.FunctionBuilder
	cmap           []map[string]struct{}
	declaredVars   []map[string]struct{}
	loopVarMode    goLoopVarMode
	importMap      map[string]*PackageInfo
	result         map[*ssa.Function][]*ssa.Variable
	deferred       map[*ssa.Function][]deferredCall
	tpHandler      map[string]func()
	specialValues  map[string]interface{}
	specialTypes   map[string]ssa.Type
	pkgNameCurrent string
	SetGlobal      bool
	stableNameSeq  int
}

func parseGoModVersion(src string) string {
	f, err := modfile.ParseLax("go.mod", []byte(src), nil)
	if err != nil || f == nil || f.Go == nil {
		return ""
	}
	return strings.TrimSpace(f.Go.Version)
}

func goVersionUsesPerIterLoopVar(ver string) goLoopVarMode {
	if ver == "" {
		return goLoopVarUnknown
	}
	ver = strings.TrimPrefix(strings.TrimSpace(ver), "go")
	parts := strings.Split(ver, ".")
	if len(parts) < 2 {
		return goLoopVarUnknown
	}
	major, err1 := strconv.Atoi(parts[0])
	minorStr := parts[1]
	if idx := strings.IndexAny(minorStr, "rcbetaalpha-+"); idx >= 0 {
		minorStr = minorStr[:idx]
	}
	minor, err2 := strconv.Atoi(minorStr)
	if err1 != nil || err2 != nil {
		return goLoopVarUnknown
	}
	if major > 1 || (major == 1 && minor >= 22) {
		return goLoopVarPerIter
	}
	return goLoopVarShared
}

func (s *SSABuilder) recordGoModVersion(dir, ver string) {
	if ver == "" {
		return
	}
	if dir == "" {
		dir = "."
	}
	s.goModMu.Lock()
	if s.goModVersions == nil {
		s.goModVersions = make(map[string]string)
	}
	s.goModVersions[dir] = ver
	s.goModMu.Unlock()
}

func (s *SSABuilder) resolveLoopVarMode(builder *ssa.FunctionBuilder) goLoopVarMode {
	var src string
	var dir string
	if ed := builder.GetEditor(); ed != nil {
		src = ed.GetSourceCode()
		if ed.GetFilename() != "" {
			clean := path.Clean(strings.ReplaceAll(ed.GetFilename(), "\\", "/"))
			dir = path.Dir(clean)
		}
	}
	// Go 1.21+ allows a file's //go:build line to pin its language version.
	// When present it applies to this file alone and overrides the module's
	// go directive (go/types uses max(fileVersion, go1.21)), so two files in
	// one module can lower `for ... := range` differently.
	if fileVersion := goBuildConstraintVersion(src); fileVersion != "" {
		if mode := goVersionUsesPerIterLoopVar(fileVersion); mode != goLoopVarUnknown {
			return mode
		}
		// A bare "go1" tag pins the file below go1.22.
		return goLoopVarShared
	}
	if dir == "" {
		if prog := builder.GetProgram(); prog != nil {
			unit := prog.CurrentCompileUnit()
			if strings.HasPrefix(unit, "dir:") {
				dir = strings.TrimPrefix(unit, "dir:")
			}
		}
	}
	return goVersionUsesPerIterLoopVar(s.moduleVersionForDir(dir))
}

// moduleVersionForDir returns the go directive of the nearest enclosing
// go.mod, or "" when the file is outside every registered module.
func (s *SSABuilder) moduleVersionForDir(dir string) string {
	s.goModMu.RLock()
	defer s.goModMu.RUnlock()
	if len(s.goModVersions) == 0 {
		return ""
	}
	if dir == "" {
		dir = "."
	}
	for parent := dir; ; parent = path.Dir(parent) {
		if ver, ok := s.goModVersions[parent]; ok {
			return ver
		}
		if parent == "." || parent == "/" || parent == "" {
			break
		}
	}
	if ver, ok := s.goModVersions["."]; ok {
		return ver
	}
	return ""
}

func (b *astbuilder) pushDeclScope() {
	b.declaredVars = append(b.declaredVars, make(map[string]struct{}))
}

func (b *astbuilder) popDeclScope() {
	if len(b.declaredVars) > 0 {
		b.declaredVars = b.declaredVars[:len(b.declaredVars)-1]
	}
}

func (b *astbuilder) markDeclared(name string) {
	if name == "" || name == "_" || len(b.declaredVars) == 0 {
		return
	}
	b.declaredVars[len(b.declaredVars)-1][name] = struct{}{}
}

func (b *astbuilder) isDeclaredInCurrentBlock(name string) bool {
	if name == "" || name == "_" || len(b.declaredVars) == 0 {
		return false
	}
	_, ok := b.declaredVars[len(b.declaredVars)-1][name]
	return ok
}

func (b *astbuilder) nextGoStableName(prefix string) string {
	return ssa.NextStableName(prefix, &b.stableNameSeq, "tmp")
}

func Frontend(src string, cache *ssa.AntlrCache) (*gol.SourceFileContext, error) {
	return parseGo(src, cache, nil)
}

func parseGo(src string, cache *ssa.AntlrCache, decorate func(antlr.TokenSource) antlr.TokenSource) (*gol.SourceFileContext, error) {
	return antlr4util.ParseASTWithSLLFirstAndLexerSetup(
		src,
		gol.NewGoLexer,
		gol.NewGoParser,
		decorate,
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
