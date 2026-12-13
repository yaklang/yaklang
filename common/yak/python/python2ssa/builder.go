package python2ssa

import (
	"errors"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/utils"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
	pythonparser "github.com/yaklang/yaklang/common/yak/python/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// ========================================== For SSAAPI ==========================================

// SSABuilder implements the ssa.Builder interface for Python code.
// It provides methods to parse Python source code and build SSA representation.
// Similar to java2ssa.SSABuilder, this builder handles Python-specific parsing and SSA construction.
type SSABuilder struct {
	*ssa.PreHandlerBase
}

var _ ssa.Builder = (*SSABuilder)(nil)

// CreateBuilder creates a new SSABuilder instance for Python.
// This function is used by the SSA API to create language-specific builders.
// Returns a builder configured for Python language features.
func CreateBuilder() ssa.Builder {
	builder := &SSABuilder{
		PreHandlerBase: ssa.NewPreHandlerBase(func(fb *ssa.FunctionBuilder) {
			if fb != nil {
				fb.SupportClosure = true
			}
		}),
	}
	builder.WithLanguageConfigOpts(
		ssa.WithLanguageConfigBind(true),
		ssa.WithLanguageConfigSupportClass(true),
		ssa.WithLanguageConfigIsSupportClassStaticModifier(true), // Python class attributes are readable via Class.attr
		ssa.WithLanguageConfigVirtualImport(true),
		ssa.WithLanguageBuilder(builder),
	)
	return builder
}

// FilterParseAST determines if a file should be parsed based on its extension.
// Returns true if the file has a .py extension.
func (s *SSABuilder) FilterParseAST(path string) bool {
	extension := filepath.Ext(path)
	return extension == ".py"
}

// GetAntlrCache returns the AntlrCache for Python parser and lexer.
// This cache improves parsing performance by reusing ATN data.
func (s *SSABuilder) GetAntlrCache() *ssa.AntlrCache {
	return ssa.NewAntlrCacheFromATN(pythonparser.GetPythonLexerATN(), pythonparser.GetPythonParserATN())
}

// ParseAST parses Python source code and returns the AST.
// It uses the provided cache if available to improve performance.
func (s *SSABuilder) ParseAST(src string, cache *ssa.AntlrCache) (ssa.FrontAST, error) {
	tree, err := FrontendWithCache(src, cache)
	if tree != nil {
		tree.GetParser().(*pythonparser.PythonParser).ReleaseParseState()
	}
	return tree, err
}

// BuildFromAST builds SSA representation from the parsed AST.
// This is the main entry point for converting Python AST to SSA.
func (*SSABuilder) BuildFromAST(raw ssa.FrontAST, b *ssa.FunctionBuilder) error {
	ast, ok := raw.(pythonparser.IRootContext)
	if !ok {
		return utils.Errorf("invalid AST type: %T, expected pythonparser.IRootContext", raw)
	}
	build := &singleFileBuilder{
		FunctionBuilder: b,
		constMap:        make(map[string]ssa.Value),
		globalNames:     make(map[string]bool),
	}
	// Nested defs use a fresh scope root per function; reading outer/module names goes through
	// getParentFunctionVariable, which is only active when SupportClosure is set (see ssa readValueEx).
	if !build.SupportClosure {
		build.SupportClosure = true
	}
	build.VisitRoot(ast)
	return nil
}

// WrapWithPreprocessedFS wraps the filesystem with preprocessing if needed.
// For Python, this is a no-op currently as Python doesn't need template preprocessing like Java.
func (s *SSABuilder) WrapWithPreprocessedFS(fs fi.FileSystem, _ bool) fi.FileSystem {
	// Python doesn't need special filesystem preprocessing like Java's template files (JSP, Freemarker, etc.)
	return fs
}

// FilterFile determines if a file should be processed based on its extension.
// Returns true if the file has a .py extension.
func (*SSABuilder) FilterFile(path string) bool {
	ext := filepath.Ext(path)
	return ext == ".py"
}

// GetLanguage returns the language identifier for Python.
func (*SSABuilder) GetLanguage() ssaconfig.Language {
	return ssaconfig.PYTHON
}

func (*SSABuilder) GetRuleLanguages() []ssaconfig.Language {
	return nil
}

func (*SSABuilder) UsesDeferredFileBuild() bool {
	return true
}

// ========================================== PreHandlerAnalyzer Implementation ==========================================

var _ ssa.PreHandlerAnalyzer = &SSABuilder{}

// FilterPreHandlerFile determines if a file should be preprocessed.
// For Python, we use a whitelist approach to only process Python-related files.
// This avoids conflicts with other language builders (e.g., Java's JSP files).
func (*SSABuilder) FilterPreHandlerFile(path string) bool {
	extension := filepath.Ext(path)
	// Whitelist: only process files that Python projects typically contain
	whiteList := []string{".py", ".pyi", ".pyw", ".yaml", ".yml", ".txt", ".toml", ".cfg", ".ini", ".json"}
	for _, ext := range whiteList {
		if extension == ext {
			return true
		}
	}
	return false
}

// PreHandlerFile handles preprocessing of a single file.
func (s *SSABuilder) PreHandlerFile(ast ssa.FrontAST, editor *memedit.MemEditor, builder *ssa.FunctionBuilder) {
	builder.GetProgram().GetApplication().Build(ast, editor, builder)
}

// PreHandlerProject handles preprocessing at the project level.
// For Python, this handles project-level configuration and dependencies.
func (s *SSABuilder) PreHandlerProject(fileSystem fi.FileSystem, ast ssa.FrontAST, fb *ssa.FunctionBuilder, editor *memedit.MemEditor) error {
	prog := fb.GetProgram()
	if prog == nil {
		return nil
	}
	if prog.ExtraFile == nil {
		prog.ExtraFile = make(map[string]string)
	}

	path := editor.GetUrl()
	ext := filepath.Ext(path)

	// Save extra file information
	saveExtraFile := func(path string) {
		if prog.GetProgramName() == "" {
			prog.ExtraFile[path] = editor.GetIrSourceHash()
		} else {
			prog.ExtraFile[path] = editor.GetIrSourceHash()
		}
	}

	switch ext {
	case ".py":
		return prog.Build(ast, editor, fb)
	case ".jpg", ".png", ".gif", ".jpeg", ".css", ".js", ".avi", ".mp4", ".mp3", ".pdf", ".doc":
		// Skip binary/media files
		return nil
	case ".yaml", ".yml":
		// Handle YAML configuration files (e.g., requirements.yaml, setup.yaml)
		saveExtraFile(path)
		if err := prog.ParseProjectConfig([]byte(editor.GetSourceCode()), path, ssa.PROJECT_CONFIG_YAML); err != nil {
			return err
		}
	case ".txt":
		// Handle requirements.txt
		if filepath.Base(path) == "requirements.txt" {
			saveExtraFile(path)
			// TODO: Parse requirements.txt for dependency information
		} else {
			saveExtraFile(path)
		}
	default:
		saveExtraFile(path)
	}
	return nil
}

// ========================================== Build Front End ==========================================

// singleFileBuilder handles the conversion of a single Python file's AST to SSA.
// It maintains state during the conversion process, including constants and function builders.
type singleFileBuilder struct {
	*ssa.FunctionBuilder
	constMap               map[string]ssa.Value
	globalNames            map[string]bool
	staticLoopControls     []*staticLoopControl
	staticLoopProduct      int
	wildcardImportPackages []string
	tryControls            []*tryControl
	conditionalValues      uint64
	comprehensionNames     map[string]string
	signatures             map[*ssa.Function][]pythonParameter
	bufferWrites           map[*ssa.Function][]bufferWrite
	bufferSlots            map[int64]string
	skeletonDefaults       map[pythonparser.IStmtContext][]pythonDefault
	skeletonStmt           pythonparser.IStmtContext
	// topLevelFuncShells maps each module-level funcdef AST node to its SSA function shell,
	// pre-created before bodies are built so later-defined callees resolve in earlier defs.
	topLevelFuncShells map[*pythonparser.FuncdefContext]*ssa.Function
	// includeDepth counts nested on-demand module builds active on this file
	// builder (python import fallback, see ensurePythonModuleBuilt).
	includeDepth int
}

type staticLoopControlState uint8

const (
	staticLoopControlNone staticLoopControlState = iota
	staticLoopControlBreak
	staticLoopControlContinue
)

type staticLoopControl struct {
	state staticLoopControlState
}

type tryControl struct {
	raised         bool
	lastRaised     ssa.Value
	lastRaisedType string
}

var (
	pythonSelfMemberPattern = regexp.MustCompile(`\bself\.([A-Za-z_][A-Za-z0-9_]*)`)
	pythonClsMemberPattern  = regexp.MustCompile(`\bcls\.([A-Za-z_][A-Za-z0-9_]*)`)
)

func (b *singleFileBuilder) pushStaticLoopControl() *staticLoopControl {
	control := &staticLoopControl{}
	b.staticLoopControls = append(b.staticLoopControls, control)
	return control
}

func (b *singleFileBuilder) popStaticLoopControl() {
	if len(b.staticLoopControls) == 0 {
		return
	}
	b.staticLoopControls = b.staticLoopControls[:len(b.staticLoopControls)-1]
}

func (b *singleFileBuilder) currentStaticLoopControl() *staticLoopControl {
	if len(b.staticLoopControls) == 0 {
		return nil
	}
	return b.staticLoopControls[len(b.staticLoopControls)-1]
}

func (b *singleFileBuilder) hasPendingStaticLoopControl() bool {
	control := b.currentStaticLoopControl()
	return control != nil && control.state != staticLoopControlNone
}

func (b *singleFileBuilder) shouldStopStatementWalk() bool {
	return b.IsBlockFinish() || b.hasPendingStaticLoopControl()
}

func (b *singleFileBuilder) addWildcardImportPackage(pkg string) {
	if pkg == "" {
		return
	}
	for _, existing := range b.wildcardImportPackages {
		if existing == pkg {
			return
		}
	}
	b.wildcardImportPackages = append(b.wildcardImportPackages, pkg)
}

// pythonDottedModuleFromEditor maps the compiling source file to the dotted name used as the
// virtual library key for imports: "db_manager.py" -> "db_manager", "helper/db_manager.py" -> "helper.db_manager".
func pythonDottedModuleFromEditor(editor *memedit.MemEditor) string {
	if editor == nil {
		return ""
	}
	p := strings.TrimSpace(editor.GetFilePath())
	if p == "" {
		p = strings.TrimSpace(editor.GetUrl())
	}
	p = filepath.ToSlash(p)
	p = strings.TrimPrefix(p, "/")
	if p == "" {
		return ""
	}
	base := filepath.Base(p)
	if strings.EqualFold(base, "__init__.py") {
		dir := filepath.Dir(p)
		if dir == "." || dir == "" {
			return ""
		}
		return strings.ReplaceAll(strings.TrimPrefix(filepath.ToSlash(dir), "/"), "/", ".")
	}
	if ext := filepath.Ext(p); strings.EqualFold(ext, ".py") {
		p = strings.TrimSuffix(p, ext)
	}
	return strings.ReplaceAll(p, "/", ".")
}

// syncPythonVirtualModuleExport publishes a top-level symbol to the per-module virtual library Program
// so `from <module> import <name>` (bindImportedName / GetOrCreateLibrary) sees the same Value as the merged Application IR.
func (b *singleFileBuilder) syncPythonVirtualModuleExport(exportName string, typ ssa.Type, val ssa.Value) {
	if b == nil || exportName == "" || val == nil {
		return
	}
	prog := b.GetProgram()
	if prog == nil {
		return
	}
	mod := pythonDottedModuleFromEditor(b.GetEditor())
	if mod == "" {
		return
	}
	lib, err := prog.GetOrCreateLibrary(mod)
	if err != nil || lib == nil {
		return
	}
	lib.SetExportValue(exportName, val)
	if typ != nil {
		lib.SetExportType(exportName, typ)
	}
}

// readVirtualModuleExport returns a top-level symbol from the current file's virtual module
// library so same-module calls use Function exports instead of closure FreeValues.
func (b *singleFileBuilder) readVirtualModuleExport(name string) ssa.Value {
	if b == nil || name == "" {
		return nil
	}
	prog := b.GetProgram()
	if prog == nil {
		return nil
	}
	mod := pythonDottedModuleFromEditor(b.GetEditor())
	if mod == "" {
		return nil
	}
	lib, ok := prog.GetLibrary(mod)
	if !ok || lib == nil {
		var err error
		lib, err = prog.GetOrCreateLibrary(mod)
		if err != nil || lib == nil {
			return nil
		}
	}
	v := lib.GetExportValue(name)
	if v == nil || isPythonImportPlaceholderValue(v) {
		return nil
	}
	return v
}

// resolvePythonSubmoduleImport builds an ExternLib for `from pkg import submod` when exports
// live on the child library (e.g. vulnerabilities.CommandInjection), not on pkg.
func (b *singleFileBuilder) resolvePythonSubmoduleImport(bindingName, sourceName, packagePath string) ssa.Value {
	if b == nil || bindingName == "" || sourceName == "" || sourceName == bindingName {
		return nil
	}
	wantSource := joinImportPath(packagePath, bindingName)
	if sourceName != wantSource {
		return nil
	}
	prog := b.GetProgram()
	if prog == nil {
		return nil
	}
	childLib, err := prog.GetOrCreateLibrary(sourceName)
	if err != nil || childLib == nil {
		return nil
	}
	if childLib.ExportValue.Count() == 0 {
		return nil
	}
	ex := ssa.NewExternLib(bindingName, b.FunctionBuilder, nil)
	ex.LibraryName = sourceName
	ex.SetExtern(true)
	childLib.ExportValue.ForEach(func(exportName string, exportVal ssa.Value) bool {
		if exportVal == nil || isPythonImportPlaceholderValue(exportVal) {
			return true
		}
		ex.AddMember(b.EmitConstInst(exportName), exportVal)
		return true
	})
	return ex
}

func (b *singleFileBuilder) newDynamicPlaceholder(name string) ssa.Value {
	if name == "" {
		name = "dynamic"
	}
	value := b.EmitUndefined(name)
	if value == nil {
		return nil
	}
	value.Kind = ssa.UndefinedValueValid
	if value.GetType() == nil ||
		value.GetType().GetTypeKind() == ssa.NullTypeKind ||
		value.GetType().GetTypeKind() == ssa.UndefinedTypeKind {
		value.SetType(ssa.CreateAnyType())
	}
	return value
}

func (b *singleFileBuilder) ensureDynamicValueType(value ssa.Value) ssa.Value {
	// EmitCall returns a nil *ssa.Call when the block has terminated.
	if utils.IsNil(value) {
		return nil
	}
	if value.GetType() == nil ||
		value.GetType().GetTypeKind() == ssa.NullTypeKind ||
		value.GetType().GetTypeKind() == ssa.UndefinedTypeKind {
		value.SetType(ssa.CreateAnyType())
	}
	return value
}

func (b *singleFileBuilder) ensureDynamicObjectType(value ssa.Value) ssa.Value {
	if utils.IsNil(value) {
		return nil
	}
	if value.GetType() == nil {
		return b.ensureDynamicValueType(value)
	}

	switch value.GetType().GetTypeKind() {
	case ssa.AnyTypeKind,
		ssa.ObjectTypeKind,
		ssa.StructTypeKind,
		ssa.MapTypeKind,
		ssa.SliceTypeKind,
		ssa.TupleTypeKind,
		ssa.BytesTypeKind,
		ssa.StringTypeKind,
		ssa.ClassBluePrintTypeKind:
		return value
	default:
		value.SetType(ssa.CreateAnyType())
		return value
	}
}

func (b *singleFileBuilder) shouldUseDynamicMemberFallback(value ssa.Value) bool {
	if value == nil {
		return true
	}
	switch value.GetName() {
	case "self", "cls":
		return true
	}
	switch value.GetOpcode() {
	case ssa.SSAOpcodeParameter,
		ssa.SSAOpcodeFreeValue,
		ssa.SSAOpcodeParameterMember,
		ssa.SSAOpcodePhi,
		ssa.SSAOpcodeUndefined,
		ssa.SSAOpcodeConstInst,
		// Imported modules (e.g. import sqlite3; sqlite3.connect(...)) are ExternLib values.
		// Use pkg.method as the call target name so SyntaxFlow have: 'sqlite3.connect' matches
		// the same qualified form as source, instead of only the short method name from ReadMemberCallMethod.
		ssa.SSAOpcodeExternLib:
		return true
	default:
		return false
	}
}

func (b *singleFileBuilder) hasBlueprintMemberOrMethod(blueprint *ssa.Blueprint, name string) bool {
	if blueprint == nil || name == "" {
		return false
	}
	return !utils.IsNil(blueprint.GetNormalMethod(name)) ||
		!utils.IsNil(blueprint.GetStaticMethod(name)) ||
		!utils.IsNil(blueprint.GetNormalMember(name)) ||
		!utils.IsNil(blueprint.GetStaticMember(name))
}

func (b *singleFileBuilder) ensureBlueprintConstructorSlot(blueprint *ssa.Blueprint) {
	if blueprint == nil || blueprint.Name == "" {
		return
	}
	if !utils.IsNil(blueprint.GetNormalMember(blueprint.Name)) || !utils.IsNil(blueprint.GetStaticMember(blueprint.Name)) {
		if !strings.Contains(blueprint.Name, ".") {
			return
		}
	}
	constructorSlot := b.newDynamicPlaceholder(blueprint.Name)
	if !blueprint.NormalMember.Have(blueprint.Name) {
		blueprint.RegisterNormalMember(blueprint.Name, constructorSlot, false)
	}
	if !blueprint.StaticMember.Have(blueprint.Name) {
		blueprint.RegisterStaticMember(blueprint.Name, constructorSlot, false)
	}
	if strings.Contains(blueprint.Name, ".") {
		simpleName := pythonBlueprintSimpleName(blueprint.Name)
		if simpleName != "" {
			if !blueprint.NormalMember.Have(simpleName) {
				blueprint.RegisterNormalMember(simpleName, constructorSlot, false)
			}
			if !blueprint.StaticMember.Have(simpleName) {
				blueprint.RegisterStaticMember(simpleName, constructorSlot, false)
			}
			b.syncBlueprintContainerMember(blueprint, simpleName, constructorSlot)
		}
		if blueprint.Constructor == nil {
			constructor := b.EmitUndefined(blueprint.Name + "-constructor")
			constructor.SetType(ssa.NewFunctionType(blueprint.Name+"-constructor", []ssa.Type{blueprint}, blueprint, true))
			blueprint.Constructor = constructor
			blueprint.MagicMethod.Set(ssa.Constructor, constructor)
		}
	}
}

func (b *singleFileBuilder) preRegisterInheritedBlueprintMembers(child, parent *ssa.Blueprint) {
	if child == nil || parent == nil {
		return
	}
	if parent.NormalMember != nil {
		parent.NormalMember.ForEach(func(name string, value []ssa.Value) bool {
			if name == "" || len(value) == 0 || shouldSkipInheritedBlueprintMember(parent, name) {
				return true
			}
			if child.NormalMember != nil && child.NormalMember.Have(name) {
				return true
			}
			for _, member := range value {
				if !utils.IsNil(member) {
					child.RegisterNormalMember(name, member, false)
				}
			}
			return true
		})
	}
	if parent.StaticMember != nil {
		parent.StaticMember.ForEach(func(name string, value []ssa.Value) bool {
			if name == "" || len(value) == 0 || shouldSkipInheritedBlueprintMember(parent, name) {
				return true
			}
			if child.StaticMember != nil && child.StaticMember.Have(name) {
				return true
			}
			for _, member := range value {
				if !utils.IsNil(member) {
					child.RegisterStaticMember(name, member, false)
				}
			}
			return true
		})
	}
	for name, fn := range parent.NormalMethod {
		if name == "" || fn == nil {
			continue
		}
		if !child.NormalMember.Have(name) {
			child.RegisterNormalMember(name, fn, false)
		}
	}
	for name, fn := range parent.StaticMethod {
		if name == "" || fn == nil {
			continue
		}
		if !child.StaticMember.Have(name) {
			child.RegisterStaticMember(name, fn, false)
		}
	}
}

func pythonBlueprintSimpleName(name string) string {
	if name == "" {
		return ""
	}
	if idx := strings.LastIndex(name, "."); idx >= 0 && idx+1 < len(name) {
		return name[idx+1:]
	}
	return name
}

func shouldSkipInheritedBlueprintMember(parent *ssa.Blueprint, name string) bool {
	if parent == nil || name == "" {
		return false
	}
	if name == string(ssa.BlueprintRelationParents) || name == string(ssa.BlueprintRelationInherit) {
		return true
	}
	if name == parent.Name {
		return true
	}
	if simpleName := pythonBlueprintSimpleName(parent.Name); simpleName != "" && name == simpleName {
		return true
	}
	return false
}

func (b *singleFileBuilder) preRegisterBlueprintMemberHints(blueprint *ssa.Blueprint, text string, static bool) {
	if blueprint == nil || text == "" {
		return
	}
	pattern := pythonSelfMemberPattern
	if static {
		pattern = pythonClsMemberPattern
	}
	matches := pattern.FindAllStringSubmatch(text, -1)
	for _, match := range matches {
		if len(match) < 2 {
			continue
		}
		name := match[1]
		if name == "" {
			continue
		}
		value := b.newDynamicPlaceholder(blueprint.Name + "." + name)
		if static {
			if !blueprint.StaticMember.Have(name) {
				blueprint.RegisterStaticMember(name, value, false)
			}
		} else {
			if !blueprint.NormalMember.Have(name) {
				blueprint.RegisterNormalMember(name, value, false)
			}
		}
	}
}

func (b *singleFileBuilder) normalizePythonCallArgument(value ssa.Value) ssa.Value {
	if value == nil {
		return nil
	}
	if value.GetType() == nil {
		return b.ensureDynamicValueType(value)
	}

	switch value.GetType().GetTypeKind() {
	case ssa.BooleanTypeKind,
		ssa.NumberTypeKind,
		ssa.StringTypeKind,
		ssa.BytesTypeKind,
		ssa.SliceTypeKind,
		ssa.MapTypeKind,
		ssa.TupleTypeKind:
		return value
	case ssa.ClassBluePrintTypeKind, ssa.FunctionTypeKind:
		return value
	}

	switch value.GetOpcode() {
	case ssa.SSAOpcodePhi,
		ssa.SSAOpcodeParameter,
		ssa.SSAOpcodeFreeValue,
		ssa.SSAOpcodeParameterMember:
		value.SetType(ssa.CreateAnyType())
	}
	return value
}

func (b *singleFileBuilder) ensureBlueprintMember(obj ssa.Value, name string) {
	if obj == nil || name == "" || obj.GetType() == nil {
		return
	}
	blueprint, ok := ssa.ToBluePrintType(obj.GetType())
	if !ok || blueprint == nil {
		return
	}
	if !utils.IsNil(blueprint.GetNormalMember(name)) || !utils.IsNil(blueprint.GetStaticMember(name)) {
		return
	}
	blueprint.RegisterNormalMember(name, b.newDynamicPlaceholder(name), false)
}

func (b *singleFileBuilder) ensureBlueprintCallableMember(obj ssa.Value, name string) {
	if obj == nil || name == "" || obj.GetType() == nil {
		return
	}
	blueprint, ok := ssa.ToBluePrintType(obj.GetType())
	if !ok || blueprint == nil {
		return
	}
	if !utils.IsNil(blueprint.GetNormalMethod(name)) ||
		!utils.IsNil(blueprint.GetStaticMethod(name)) ||
		!utils.IsNil(blueprint.GetNormalMember(name)) ||
		!utils.IsNil(blueprint.GetStaticMember(name)) {
		return
	}
	placeholder := b.NewFunc(blueprint.Name + "_" + name)
	placeholder.SetMethodName(name)
	placeholder.SetType(ssa.NewFunctionTypeDefine(name, nil, []ssa.Type{ssa.CreateAnyType()}, false))
	blueprint.RegisterNormalMethod(name, placeholder, false)
}

func (b *singleFileBuilder) syncBlueprintContainerMember(blueprint *ssa.Blueprint, name string, value ssa.Value) {
	if b == nil || blueprint == nil || name == "" || value == nil {
		return
	}
	container := blueprint.Container()
	if container == nil {
		return
	}
	member := b.CreateMemberCallVariable(container, b.EmitConstInst(name))
	if member == nil {
		return
	}
	b.AssignVariable(member, value)
}

func (b *singleFileBuilder) bindImportedPlaceholder(bindingName, sourceName string) ssa.Value {
	value := b.newDynamicPlaceholder(sourceName)
	if value == nil || bindingName == "" {
		return value
	}
	if imports := pythonImportPlaceholders(value.GetProgram()); imports != nil {
		imports.Store(value.GetId(), sourceName)
	}
	b.AssignVariable(b.createVar(bindingName), value)
	return value
}

func (b *singleFileBuilder) resolveWildcardImportName(name string) ssa.Value {
	if name == "" {
		return nil
	}

	prog := b.GetProgram()
	if prog == nil {
		return nil
	}

	for _, pkg := range b.wildcardImportPackages {
		if prog.GetCurrentEditor() == nil {
			return b.bindImportedPlaceholder(name, joinImportPath(pkg, name))
		}
		lib, err := prog.GetOrCreateLibrary(pkg)
		if err != nil || lib == nil {
			return b.bindImportedPlaceholder(name, joinImportPath(pkg, name))
		}

		value := lib.GetExportValue(name)
		if value == nil {
			libBuilder := lib.GetAndCreateFunctionBuilder(lib.PkgName, string(ssa.VirtualFunctionName))
			if libBuilder == nil {
				return b.bindImportedPlaceholder(name, joinImportPath(pkg, name))
			}
			value = b.newDynamicPlaceholder(joinImportPath(pkg, name))
			lib.SetExportValue(name, value)
		}

		if err := prog.ImportValueFromLib(lib, name); err != nil {
			return b.bindImportedPlaceholder(name, joinImportPath(pkg, name))
		}
		if _, ok := lib.GetExportType(name); ok {
			_ = prog.ImportTypeFromLib(lib, name, nil)
		}
		if imported, ok := prog.ReadImportValue(name); ok {
			return imported
		}
		if value != nil {
			return value
		}
	}

	return nil
}

func (b *singleFileBuilder) pushTryControl() *tryControl {
	control := &tryControl{}
	b.tryControls = append(b.tryControls, control)
	return control
}

func (b *singleFileBuilder) popTryControl() {
	if len(b.tryControls) == 0 {
		return
	}
	b.tryControls = b.tryControls[:len(b.tryControls)-1]
}

func (b *singleFileBuilder) currentTryControl() *tryControl {
	if len(b.tryControls) == 0 {
		return nil
	}
	return b.tryControls[len(b.tryControls)-1]
}

// SwitchFunctionBuilder saves the current FunctionBuilder state and switches to the stored one.
// Returns a function that restores the previous state when called.
// This is used in Blueprint lazy builders to ensure proper function context.
func (b *singleFileBuilder) SwitchFunctionBuilder(s *ssa.StoredFunctionBuilder) func() {
	t := b.StoreFunctionBuilder()
	b.LoadBuilder(s)
	return func() {
		b.LoadBuilder(t)
	}
}

// LoadBuilder restores the FunctionBuilder from a stored state.
func (b *singleFileBuilder) LoadBuilder(s *ssa.StoredFunctionBuilder) {
	b.FunctionBuilder = s.Current
	b.LoadFunctionBuilder(s)
}

// FrontendWithCache parses Python source code and returns the root AST node.
// It supports optional AntlrCache for improved parsing performance.
// Similar to java2ssa.Frontend, but for Python syntax.
func FrontendWithCache(src string, caches ...*ssa.AntlrCache) (pythonparser.IRootContext, error) {
	var cache *ssa.AntlrCache
	if len(caches) > 0 {
		cache = caches[0]
	}
	lexicalErrors := antlr4util.NewErrorListener()
	ast, err := antlr4util.ParseASTWithSLLFirstAndLexerSetup(
		src,
		func(input antlr.CharStream) *frontendPythonLexer {
			return &frontendPythonLexer{pythonparser.NewPythonLexer(input), lexicalErrors}
		},
		pythonparser.NewPythonParser,
		nil,
		func(lexer *frontendPythonLexer) { ssa.LexerSetAntlrCache(lexer, cache) },
		func(parser *pythonparser.PythonParser) {
			cache.BindParser(parser)
			parser.EnableRuleEntryContextReuse()
		},
		func(parser *pythonparser.PythonParser) pythonparser.IRootContext {
			return parser.Root()
		},
	)
	joined := errors.Join(err, lexicalErrors.Error())
	if joined != nil {
		if py2 := pythonparser.DetectUnsupportedPython2(src); py2 != nil {
			py2.Err = joined
			return nil, py2
		}
		if template := pythonparser.DetectUnsupportedTemplate(src); template != nil {
			template.Err = joined
			return nil, template
		}
	}
	return ast, joined
}

// Keep lexical diagnostics across the SLL to LL listener replacement. The LL
// pass reuses tokens, so it cannot rediscover characters discarded by the lexer.
type frontendPythonLexer struct {
	*pythonparser.PythonLexer
	lexicalErrors *antlr4util.ErrorListener
}

func (lexer *frontendPythonLexer) RemoveErrorListeners() {
	lexer.PythonLexer.RemoveErrorListeners()
	lexer.PythonLexer.AddErrorListener(lexer.lexicalErrors)
}

// Frontend parses Python source code and returns the root AST node.
// This is a convenience function that calls the Frontend function in builder.go.
// For better performance with caching, use the Frontend function in builder.go directly.
func Frontend(src string) (pythonparser.IRootContext, error) {
	return FrontendWithCache(src)
}
