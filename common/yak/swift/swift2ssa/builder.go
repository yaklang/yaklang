package swift2ssa

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/utils"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	swiftparser "github.com/yaklang/yaklang/common/yak/swift/parser"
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
	return strings.EqualFold(filepath.Ext(path), ".swift")
}

func (s *SSABuilder) FilterParseAST(path string) bool {
	return s.FilterFile(path)
}

func (s *SSABuilder) FilterPreHandlerFile(path string) bool {
	return s.FilterFile(path)
}

func (s *SSABuilder) GetLanguage() ssaconfig.Language {
	return ssaconfig.SWIFT
}

func (s *SSABuilder) GetRuleLanguages() []ssaconfig.Language {
	return nil
}

// CompileCapabilities reports an incomplete dependency graph: the Swift
// frontend does not build a module/import graph, so files stay in the full
// project compile scope instead of entry-reachability pruning.
func (*SSABuilder) CompileCapabilities() ssa.CompileCapabilities {
	return ssa.CompileCapabilities{}
}

// PlanCompileUnits keeps the default directory partition and emits no edges.
func (*SSABuilder) PlanCompileUnits(fs fi.FileSystem, files []string, _ ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	return ssa.DefaultPartitionCompileUnits(ssaconfig.SWIFT, fs, files), nil
}

func (s *SSABuilder) WrapWithPreprocessedFS(fs fi.FileSystem, _ bool) fi.FileSystem {
	return fs
}

func (s *SSABuilder) GetAntlrCache() *ssa.AntlrCache {
	return s.GetAntlrCacheForProject(0)
}

func (s *SSABuilder) GetAntlrCacheForProject(_ int64) *ssa.AntlrCache {
	return ssa.NewAntlrCacheFromATN(swiftparser.GetSwiftLexerATN(), swiftparser.GetSwiftParserATN())
}

func (s *SSABuilder) ParseAST(src string, cache *ssa.AntlrCache) (ssa.FrontAST, error) {
	tree, err := Frontend(src, cache)
	if tree != nil {
		if parser, ok := tree.GetParser().(*swiftparser.SwiftParser); ok && parser != nil {
			parser.ReleaseParseState()
		}
	}
	return tree, err
}

func (s *SSABuilder) BuildFromAST(raw ssa.FrontAST, fb *ssa.FunctionBuilder) error {
	ast, ok := raw.(swiftparser.ISwiftFileContext)
	if !ok || ast == nil {
		return utils.Errorf("invalid Swift AST type: %T", raw)
	}
	if fb == nil {
		return utils.Errorf("nil builder for Swift AST")
	}
	defs := s.indexSwiftFile(ast, fb, fb.GetEditor())
	path := ""
	if ed := fb.GetEditor(); ed != nil {
		path = ed.GetUrl()
	}
	b := newSwiftBuilder(fb, getProjectSymbols(fb), path, defs)
	b.project = s
	b.buildFile(ast)
	return nil
}

func newSwiftBuilder(fb *ssa.FunctionBuilder, syms *projectSymbols, path string, defs map[int]*declaration) *swiftBuilder {
	return &swiftBuilder{
		FunctionBuilder: fb,
		root:            fb,
		symbols:         syms,
		path:            path,
		defs:            defs,
		localNames:      make(map[string]bool),
		dictSizes:       make(map[int64]int),
	}
}

type swiftBuilder struct {
	*ssa.FunctionBuilder
	root          *ssa.FunctionBuilder
	project       *SSABuilder
	symbols       *projectSymbols
	path          string
	defs          map[int]*declaration
	currentOwner  *declaration
	self          ssa.Value
	localNames    map[string]bool
	indexed       ssa.IndexedCollections
	functionDepth int
	snippet       bool
	symbolLocked  bool
	dictSizes     map[int64]int
}

func (b *swiftBuilder) editorURL() string {
	if b.root != nil && b.root.GetEditor() != nil {
		return b.root.GetEditor().GetUrl()
	}
	return b.path
}

func (b *swiftBuilder) withRange(tree antlr.Tree) func() {
	if b.snippet || tree == nil {
		return func() {}
	}
	ctx, ok := tree.(antlr.ParserRuleContext)
	if !ok || ctx == nil || ctx.GetStart() == nil {
		return func() {}
	}
	return b.SetRange(ctx)
}

var swiftTempSeq atomic.Uint64

func swiftTempName(prefix string) string {
	return fmt.Sprintf("__swift_%s_%d", prefix, swiftTempSeq.Add(1))
}

func (b *swiftBuilder) lookupAliasText(name string) string {
	if b.symbols == nil {
		return ""
	}
	if b.symbolLocked {
		return b.symbols.lookupAliasLocked(name)
	}
	return b.symbols.lookupAlias(name)
}

func (b *swiftBuilder) resolveTypeText(text string) ssa.Type {
	base := canonicalTypeName(text)
	if base == "" {
		return ssa.CreateAnyType()
	}
	for depth := 0; depth < 8 && base != ""; depth++ {
		alias := strings.TrimSpace(b.lookupAliasText(base))
		if alias == "" {
			break
		}
		next := canonicalTypeName(alias)
		if next == "" || next == base {
			break
		}
		base = next
	}
	if strings.Contains(text, "->") || strings.HasPrefix(strings.TrimSpace(text), "(") {
		return ssa.CreateAnyType()
	}
	switch base {
	case "Int", "UInt", "Int8", "Int16", "Int32", "Int64", "Int128",
		"UInt8", "UInt16", "UInt32", "UInt64", "UInt128",
		"NSInteger", "NSUInteger", "CInt", "CLong", "CLongLong",
		"CDouble", "CFloat", "time_t", "off_t", "ssize_t", "size_t",
		"pid_t", "uid_t", "gid_t", "int", "long", "short", "unsigned":
		return ssa.CreateNumberType()
	case "Double", "Float", "CGFloat", "Float80", "Float16":
		return ssa.CreateFloatType()
	case "Bool", "Bool8", "ObjCBool":
		return ssa.CreateBooleanType()
	case "String", "Substring", "Character", "StaticString", "Unicode.Scalar":
		return ssa.CreateStringType()
	case "Any", "AnyObject", "Void", "Never":
		return ssa.CreateAnyType()
	}
	if b.symbols != nil {
		var d *declaration
		if b.symbolLocked {
			d = b.symbols.lookupTypeLocked(base)
		} else {
			d = b.symbols.lookupType(base)
		}
		if d != nil && d.bp != nil {
			return d.bp
		}
	}
	if bp := b.GetBluePrint(base); bp != nil {
		return bp
	}
	return ssa.CreateAnyType()
}

func (b *swiftBuilder) parameterType(p swiftParam) ssa.Type {
	if strings.TrimSpace(p.typeText) != "" {
		return b.resolveTypeText(p.typeText)
	}
	if p.typ != nil {
		return p.typ
	}
	return ssa.CreateAnyType()
}

func (b *swiftBuilder) installFunctionType(md *declaration) {
	if md == nil || md.fn == nil {
		return
	}
	paramTypes := make([]ssa.Type, 0, len(md.params)+1)
	if md.owner != nil && !md.static && md.owner.bp != nil {
		paramTypes = append(paramTypes, md.owner.bp)
	}
	for _, p := range md.params {
		paramTypes = append(paramTypes, b.parameterType(p))
	}
	ret := md.retType
	if strings.TrimSpace(md.retTypeText) != "" {
		ret = b.resolveTypeText(md.retTypeText)
		md.retType = ret
	}
	if ret == nil {
		ret = ssa.CreateAnyType()
	}
	md.fn.SetType(ssa.NewFunctionType(md.name, paramTypes, ret, false))
}

func (b *swiftBuilder) resolveTypeContext(ctx swiftparser.ITypeContext) ssa.Type {
	if ctx == nil {
		return ssa.CreateAnyType()
	}
	return b.resolveTypeText(ctx.GetText())
}

func (b *swiftBuilder) lookupTypeDecl(name string) *declaration {
	if b.symbols == nil {
		return nil
	}
	if b.symbolLocked {
		return b.symbols.lookupTypeLocked(name)
	}
	return b.symbols.lookupType(name)
}

func (b *swiftBuilder) lookupValue(name string) ssa.Value {
	if name == "" {
		return b.EmitUndefined("")
	}
	if b.localNames[name] {
		if v := b.ReadValue(name); v != nil {
			return v
		}
	}
	if b.self != nil && b.currentOwner != nil && b.currentOwner.bp != nil {
		bp := b.currentOwner.bp
		if bp.GetNormalMember(name) != nil {
			if v := b.ReadMemberCallValue(b.self, b.EmitConstInst(name)); v != nil {
				return v
			}
		}
	}
	if v := b.PeekValue(name); v != nil {
		return v
	}
	if prog := b.GetProgram(); prog != nil {
		if v := prog.GetExportValue(name); v != nil {
			return v
		}
	}
	if v := b.ReadValue(name); v != nil {
		return v
	}
	return b.EmitUndefined(name)
}

func (b *swiftBuilder) lookupGlobalValue(name string) ssa.Value {
	if v := b.PeekValue(name); v != nil {
		return v
	}
	if prog := b.GetProgram(); prog != nil {
		if v := prog.GetExportValue(name); v != nil {
			return v
		}
	}
	return nil
}

func (b *swiftBuilder) publishGlobal(name string, val ssa.Value) {
	if name == "" || utils.IsNil(val) || b.root == nil {
		return
	}
	prev := b.FunctionBuilder
	b.FunctionBuilder = b.root
	defer func() { b.FunctionBuilder = prev }()
	prog := b.GetProgram()
	if prog == nil {
		return
	}
	b.AssignVariable(b.CreateLocalVariable(name), val)
	prog.SetExportValue(name, val)
	b.AddGlobalVariable(name, func() ssa.Value {
		if latest := prog.GetExportValue(name); latest != nil {
			return latest
		}
		return val
	})
}

func (b *swiftBuilder) assignName(name string, val ssa.Value) {
	if name == "" || name == "_" || utils.IsNil(val) {
		return
	}
	if b.self != nil && b.currentOwner != nil && b.currentOwner.bp != nil && !b.localNames[name] {
		if b.currentOwner.bp.GetNormalMember(name) != nil {
			b.AssignVariable(b.CreateMemberCallVariable(b.self, b.EmitConstInst(name)), val)
			return
		}
	}
	b.localNames[name] = true
	b.AssignVariable(b.CreateLocalVariable(name), val)
	if b.Function != nil && b.Function.IsMain() && b.GetFunctionDepth() == 0 {
		b.GetProgram().SetExportValue(name, val)
	}
}

// GetFunctionDepth reports the nesting depth of function builders. The main
// function builder is at depth zero; nested function/closures are deeper.
func (b *swiftBuilder) GetFunctionDepth() int {
	return b.functionDepth
}

func (b *swiftBuilder) emitReturnIfNeeded(last ssa.Value) {
	if b.CurrentBlock == nil || b.IsBlockFinish() {
		return
	}
	if !utils.IsNil(last) {
		b.EmitReturn([]ssa.Value{last})
	}
}

func (b *swiftBuilder) withFunction(fn *ssa.Function, owner *declaration, static bool, body func() ssa.Value) {
	if fn == nil {
		return
	}
	prevFB := b.FunctionBuilder
	prevSelf := b.self
	prevOwner := b.currentOwner
	prevLocals := b.localNames
	prevDepth := b.functionDepth

	b.FunctionBuilder = prevFB.PushFunction(fn)
	b.functionDepth = prevDepth + 1
	b.currentOwner = owner
	b.self = nil
	b.localNames = make(map[string]bool)

	if owner != nil && !static && owner.bp != nil {
		self := b.NewParam("this")
		if self != nil {
			self.SetType(owner.bp)
			b.self = self
		}
	}
	b.LoadGlobalVariable()
	if body != nil {
		last := body()
		b.emitReturnIfNeeded(last)
	}
	b.Finish()
	b.FunctionBuilder = b.FunctionBuilder.PopFunction()
	if b.FunctionBuilder == nil {
		b.FunctionBuilder = prevFB
	}
	b.self = prevSelf
	b.currentOwner = prevOwner
	b.localNames = prevLocals
	b.functionDepth = prevDepth
}

func (b *swiftBuilder) withClosure(fn *ssa.Function, body func() ssa.Value) {
	if fn == nil {
		return
	}
	prevFB := b.FunctionBuilder
	prevSelf := b.self
	prevOwner := b.currentOwner
	prevLocals := b.localNames
	prevDepth := b.functionDepth

	b.FunctionBuilder = prevFB.PushFunction(fn)
	b.functionDepth = prevDepth + 1
	b.localNames = make(map[string]bool)
	b.SupportClosure = true
	b.SetForceCapture(true)
	b.LoadGlobalVariable()
	if body != nil {
		last := body()
		b.emitReturnIfNeeded(last)
	}
	b.Finish()
	b.SetForceCapture(false)
	b.FunctionBuilder = b.FunctionBuilder.PopFunction()
	if b.FunctionBuilder == nil {
		b.FunctionBuilder = prevFB
	}
	b.self = prevSelf
	b.currentOwner = prevOwner
	b.localNames = prevLocals
	b.functionDepth = prevDepth
}

// helper for checking a parser context has a non-empty range.
func hasSourceContext(ctx antlr.ParserRuleContext) bool {
	return ctx != nil && ctx.GetStart() != nil && ctx.GetStop() != nil
}

func editorOf(b *ssa.FunctionBuilder) *memedit.MemEditor {
	if b == nil {
		return nil
	}
	return b.GetEditor()
}
