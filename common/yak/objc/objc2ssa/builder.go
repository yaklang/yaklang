package objc2ssa

import (
	"context"
	"io/fs"
	"path/filepath"
	"strings"
	"sync"

	"github.com/yaklang/yaklang/common/yak/cfamily"

	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/filesys"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
	"github.com/yaklang/yaklang/common/yak/antlr4util/seeddfa"
	"github.com/yaklang/yaklang/common/yak/cfamily/preprocess"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"

	objcparser "github.com/yaklang/yaklang/common/yak/objc/parser"
)

type SSABuilder struct {
	*ssa.PreHandlerBase
	mu          sync.Mutex
	functions   map[functionKey]*ssa.Function
	headerUnits bool
}

// compiledExtensions are Objective-C and Objective-C++ translation units.
// Objective-C++ files are parsed with the same frontend; C++ declarations are
// tolerated while Objective-C declarations and message sends still lower.
var compiledExtensions = map[string]bool{
	".m":  true,
	".mm": true,
}

var headerExtensions = map[string]bool{
	".h": true,
}

func IsHeaderExtension(path string) bool {
	return headerExtensions[strings.ToLower(filepath.Ext(path))]
}

var Builder ssa.Builder = &SSABuilder{}

func CreateBuilder() ssa.Builder {
	builder := &SSABuilder{
		PreHandlerBase: ssa.NewPreHandlerBase(initHandler),
	}
	builder.WithLanguageConfigOpts(
		ssa.WithLanguageConfigBind(true),
		ssa.WithLanguageConfigVirtualImport(true),
		// Objective-C instances keep the blueprint as their type so message
		// sends and property access can resolve declared methods and fields.
		ssa.WithLanguageConfigSupportClass(true),
		ssa.WithLanguageBuilder(builder),
	)
	return builder
}

func (s *SSABuilder) WrapWithPreprocessedFS(fs fi.FileSystem, _ bool) fi.FileSystem {
	return s.newObjCPreprocessFS(fs)
}

// ConfigureProjectFiles mirrors cpp2ssa: an explicit Objective-C project only
// claims .h files as standalone units when no .m translation unit survives the
// compile filters (a header-only project). Normal projects see headers through
// #import / #include inlining, so .h never competes with C or C++ ownership.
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
			header = header || IsHeaderExtension(path)
			return nil
		}))
	s.mu.Lock()
	s.headerUnits = err == nil && header && !unit
	s.mu.Unlock()
}

func initHandler(fb *ssa.FunctionBuilder) {
	if fb != nil {
		if fb.SupportClosure {
			fb.SupportClosure = false
		}
		fb.InitDefaultExterns(cBuildIn, cSideEffect, cSideEffectHandlers)
	}
	container := fb.EmitEmptyContainer()

	prog := fb.GetProgram()
	if prog.GlobalVariablesBlueprint != nil {
		prog.GlobalVariablesBlueprint.InitializeWithContainer(container)
	}
}

func (s *SSABuilder) FilterPreHandlerFile(path string) bool {
	return s.FilterFile(path)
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
	prog.Build(ast, editor, functionBuilder)
	prog.GetIncludeFiles()
	return nil
}

func (s *SSABuilder) BuildFromAST(raw ssa.FrontAST, builder *ssa.FunctionBuilder) error {
	ast, ok := raw.(*objcparser.CompilationUnitContext)
	if !ok {
		return utils.Errorf("invalid AST type")
	}

	if builder.SupportClosure {
		builder.SupportClosure = false
	}
	builder.EnsureDefaultExterns(cBuildIn, cSideEffect, cSideEffectHandlers)

	astBuilder := &astbuilder{
		project:         s,
		FunctionBuilder: builder,
		cmap:            []map[string]struct{}{},
		importMap:       map[string]*PackageInfo{},
		result:          map[string][]string{},
		tpHandler:       map[string]func(){},
		specialValues:   map[string]ssa.Value{},
		specialTypes:    cSpecialTypes,
		pkgNameCurrent:  "",
	}
	// log.Infof("ast: %s", ast.ToStringTree(ast.GetParser().GetRuleNames(), ast.GetParser()))
	astBuilder.build(ast)
	log.Debugf("Program: %v done", astBuilder.pkgNameCurrent)
	return nil
}

func (s *SSABuilder) FilterFile(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	if compiledExtensions[ext] {
		return true
	}
	s.mu.Lock()
	headerUnits := s.headerUnits
	s.mu.Unlock()
	return headerUnits && IsHeaderExtension(path)
}

func (*SSABuilder) GetLanguage() ssaconfig.Language {
	return ssaconfig.OBJC
}

func (*SSABuilder) GetRuleLanguages() []ssaconfig.Language {
	return nil
}

func (*SSABuilder) UsesDeferredFileBuild() bool {
	return true
}

func (s *SSABuilder) GetAntlrCache() *ssa.AntlrCache {
	return s.GetAntlrCacheForProject(0)
}

func (s *SSABuilder) GetAntlrCacheForProject(sourceBytes int64) *ssa.AntlrCache {
	return seeddfa.NewCache(objcparser.GetObjCLexerATN(), objcparser.GetObjCParserATN(), objcparser.GetObjCParserSerializedATN(), nil)
}

func (s *SSABuilder) FilterParseAST(path string) bool {
	return s.FilterFile(path)
}

func (s *SSABuilder) ParseAST(src string, cache *ssa.AntlrCache) (ssa.FrontAST, error) {
	tree, err := Frontend(src, cache)
	if tree != nil {
		tree.GetParser().(*objcparser.ObjCParser).ReleaseParseState()
	}
	return tree, err
}

type astbuilder struct {
	project       *SSABuilder
	fileFunctions map[string]*ssa.Function
	internal      map[string]bool
	literals      cfamily.StringLiterals
	*ssa.FunctionBuilder
	cmap           []map[string]struct{}
	importMap      map[string]*PackageInfo
	result         map[string][]string
	tpHandler      map[string]func()
	specialValues  map[string]ssa.Value
	specialTypes   map[string]ssa.Type
	memberKeys     map[string]ssa.Value // interned field-name consts for this file build
	loadAddress    map[int64]ssa.Value  // first load address by SSA site in this file build
	fileObjects    map[string]*fileObject
	localTypedefs  []map[string]ssa.Type
	typedefs       map[string]ssa.Type
	pkgNameCurrent string
	SetGlobal      bool
	// starAssignExtra registers the pointer-state convergence for *formal
	// stores: when left (the EmitConstPointer wrapper that drives
	// PointerSideEffect) is assigned, the same rhs must also be written to the
	// Parameter's @pointer (extra) so UAF sees the store as a member-use of the
	// formal. Registered per-lvalue in starPtrAccess, consumed once in
	// assignToVar — callers never carry extra around.
	unionKeys       map[*ssa.ObjectType]*unionSlots
	arrayStores     map[*ssa.Variable]ssa.Value
	arrayAddresses  map[ssa.Value]*ssa.Variable
	starAssignExtra map[*ssa.Variable]*ssa.Variable

	// Objective-C++ lowering context captured into lazy function bodies.
	cppNamespaces       []string
	cppClassStack       []*ssa.Blueprint
	cppTemplateTypes    map[string]ssa.Type
	cppRegisteredBodies map[*ssa.Function]bool
	cppLambdaSeq        int
}

// emitMemberKey returns a reused ConstInst for struct/union member names.
func (b *astbuilder) emitMemberKey(key string) ssa.Value {
	if b.memberKeys == nil {
		b.memberKeys = make(map[string]ssa.Value)
	}
	if v, ok := b.memberKeys[key]; ok {
		return v
	}
	v := b.EmitConstInst(key)
	b.memberKeys[key] = v
	return v
}

func Frontend(src string, caches ...*ssa.AntlrCache) (*objcparser.CompilationUnitContext, error) {
	var cache *ssa.AntlrCache
	if len(caches) > 0 {
		cache = caches[0]
	}
	// Project inputs have passed through the translation-unit
	// preprocessor. A direct Parse on a source string has no file hook.
	src, positions, err := preprocess.ExpandStandaloneWithMacros(src, map[string]string{"__STDC__": "1", "__OBJC__": "1"}, objcPredefinedMacros)
	if err != nil {
		return nil, err
	}
	tree, err := parseC(src, cache, positions.Decorate(nil))
	// These header macros can also be legal identifiers. Retry with the
	// standard spellings only if the unmodified translation unit failed.
	if err != nil && (strings.Contains(src, "alignas") || strings.Contains(src, "alignof") || strings.Contains(src, "complex")) {
		if fixed, retryErr := parseC(src, cache, positions.Decorate(func(s antlr.TokenSource) antlr.TokenSource {
			return standardMacroTokens{s}
		})); retryErr == nil {
			return fixed, nil
		}
	}
	return tree, err
}

// When <stdalign.h> or <complex.h> was unavailable, reclassify identifier
// tokens alone. Keep source spelling, offsets, comments and strings intact.
type standardMacroTokens struct{ antlr.TokenSource }

func (s standardMacroTokens) NextToken() antlr.Token {
	t := s.TokenSource.NextToken()
	if t.GetTokenType() != objcparser.ObjCLexerIdentifier || t.GetStop()-t.GetStart()+1 != len("alignas") {
		return t
	}
	var kind int
	switch t.GetText() {
	case "alignas":
		kind = objcparser.ObjCLexerAlignas
	case "alignof":
		kind = objcparser.ObjCLexerAlignof
	case "complex":
		kind = objcparser.ObjCLexerComplex
	default:
		return t
	}
	return s.GetTokenFactory().Create(t.GetSource(), kind, t.GetText(), t.GetChannel(), t.GetStart(), t.GetStop(), t.GetLine(), t.GetColumn())
}

// objcSplitRightShiftTokenSource turns the C `>>` token into two `>` tokens.
// Objective-C lightweight generics such as `NSArray<id<Proto>>` need the two
// closers separately; the grammar accepts the two-token sequence as a shift
// expression as well.
type objcSplitRightShiftTokenSource struct {
	antlr.TokenSource
	pending antlr.Token
}

func (s *objcSplitRightShiftTokenSource) NextToken() antlr.Token {
	if s.pending != nil {
		t := s.pending
		s.pending = nil
		return t
	}
	t := s.TokenSource.NextToken()
	if t == nil || t.GetTokenType() != objcparser.ObjCLexerRightShift {
		return t
	}
	tf := s.GetTokenFactory()
	if tf == nil {
		return t
	}
	start := t.GetStart()
	first := tf.Create(t.GetSource(), objcparser.ObjCLexerGreater, ">", t.GetChannel(), start, start, t.GetLine(), t.GetColumn())
	second := tf.Create(t.GetSource(), objcparser.ObjCLexerGreater, ">", t.GetChannel(), start+1, t.GetStop(), t.GetLine(), t.GetColumn()+1)
	s.pending = second
	return first
}

func parseC(src string, cache *ssa.AntlrCache, decorate func(antlr.TokenSource) antlr.TokenSource) (*objcparser.CompilationUnitContext, error) {
	decorateWithSplit := func(source antlr.TokenSource) antlr.TokenSource {
		if decorate != nil {
			source = decorate(source)
		}
		return &objcSplitRightShiftTokenSource{TokenSource: source}
	}
	return antlr4util.ParseASTWithSLLFirstAndLexerSetup(
		src,
		objcparser.NewObjCLexer,
		objcparser.NewObjCParser,
		decorateWithSplit,
		func(lexer *objcparser.ObjCLexer) { ssa.LexerSetAntlrCache(lexer, cache) },
		func(parser *objcparser.ObjCParser) { cache.BindParser(parser) },
		func(parser *objcparser.ObjCParser) *objcparser.CompilationUnitContext {
			return parser.CompilationUnit().(*objcparser.CompilationUnitContext)
		},
	)
}

type PackageInfo struct {
	Name string
	Path string
	Pos  ssa.CanStartStopToken
}

func (b *astbuilder) SwitchFunctionBuilder(s *ssa.StoredFunctionBuilder) func() {
	t := b.StoreFunctionBuilder()
	b.LoadBuilder(s)
	return func() {
		b.LoadBuilder(t)
	}
}

func (b *astbuilder) LoadBuilder(s *ssa.StoredFunctionBuilder) {
	b.FunctionBuilder = s.Current
	b.LoadFunctionBuilder(s)
}

func (b *astbuilder) GetStructAll() map[string]ssa.Type {
	objs := make(map[string]ssa.Type)
	b.GetProgram().ExportType.ForEach(func(s string, o ssa.Type) bool {
		objs[s] = o
		return true
	})
	return objs
}

func (b *astbuilder) GetAliasAll() map[string]*ssa.AliasType {
	objs := make(map[string]*ssa.AliasType)
	b.GetProgram().ExportType.ForEach(func(s string, o ssa.Type) bool {
		if alias, ok := o.(*ssa.AliasType); ok {
			objs[s] = alias
		}
		return true
	})
	return objs
}

func (b *astbuilder) GetGlobalVariables() map[string]ssa.Value {
	variables := make(map[string]ssa.Value)
	prog := b.GetProgram()

	if prog.GlobalVariablesBlueprint == nil {
		return variables
	}

	globalVarsContainer := prog.GlobalVariablesBlueprint.Container()
	if globalVarsContainer == nil {
		return variables
	}

	for _, pair := range ssa.GetLastWinsMemberPairs(globalVarsContainer) {
		variables[pair.KeyString()] = pair.Member
	}
	return variables
}

// Struct default construction expands fields recursively without dedup of
// shared field types: by-value diamond nesting is legal C (struct L1 holding
// two struct L0 fields, L2 two L1 ... -> 2^N nodes) and programmatic type
// graphs can be cyclic, and such types used to never finish compiling. The
// recursion is bounded inline: nesting past defaultValueDepthLimit, more than
// defaultValueNodeLimit struct nodes within one construction, or a type
// re-entering itself (path table) degrades that node to a typed Make
// placeholder, whose deep members are created lazily on member access.
const (
	defaultValueDepthLimit = 64
	defaultValueNodeLimit  = 1024
)

func (b *astbuilder) GetDefaultValue(ityp ssa.Type) ssa.Value {
	nodes := 0
	return b.getDefaultValue(ityp, 0, &nodes, nil)
}

func (b *astbuilder) getDefaultValue(ityp ssa.Type, depth int, nodes *int, path map[ssa.Type]struct{}) ssa.Value {
	if utils.IsNil(ityp) {
		return b.EmitConstInst(0)
	}
	if depth > defaultValueDepthLimit || *nodes > defaultValueNodeLimit {
		return b.EmitMakeBuildWithType(ityp, nil, nil)
	}
	switch ityp.GetTypeKind() {
	case ssa.NumberTypeKind:
		return b.EmitConstInst(0)
	case ssa.StringTypeKind:
		return b.EmitConstInst("")
	case ssa.BooleanTypeKind:
		return b.EmitConstInst(false)
	case ssa.FunctionTypeKind:
		return b.EmitUndefined("func")
	case ssa.AliasTypeKind:
		alias, _ := ssa.ToAliasType(ityp)
		return b.getDefaultValue(alias.GetType(), depth+1, nodes, path)
	case ssa.StructTypeKind:
		// Zero-init each declared field instead of an opaque Make, so
		// pointer members default to NULL and scalar members to 0.
		if typ := ssa.UnderlyingObjectType(ityp); typ != nil {
			if _, cyclic := path[ityp]; cyclic {
				return b.EmitMakeBuildWithType(ityp, nil, nil)
			}
			if path == nil {
				path = make(map[ssa.Type]struct{})
			}
			path[ityp] = struct{}{}
			defer delete(path, ityp)
			*nodes++
			obj := b.InterfaceAddFieldBuild(len(typ.Keys), func(i int) ssa.Value {
				return typ.Keys[i]
			}, func(i int) ssa.Value {
				return b.getDefaultValue(typ.FieldTypes[i], depth+1, nodes, path)
			})
			if !utils.IsNil(obj) {
				obj.SetType(ityp)
				// An inline array or struct is part of the enclosing object,
				// not a pointer field. Keep its typed storage initialization
				// in the IR so a later value-copy also copies the subobject.
				for i, key := range typ.Keys {
					field := ssa.UnderlyingObjectType(typ.FieldTypes[i])
					if field == nil || (field.Kind != ssa.SliceTypeKind && field.Kind != ssa.StructTypeKind) {
						continue
					}
					if child, ok := ssa.GetLatestMemberByKey(obj, key); ok {
						addr := b.fieldAddress(obj, key, field)
						// This sets up storage; it is not a source-level write.
						ssa.RecordMemoryWrite(child, addr, child, field, b.EmitConstInst(int64(0)))
					}
				}
				return obj
			}
		}
		return b.EmitMakeBuildWithType(ityp, nil, nil)
	case ssa.PointerKind:
		// An uninitialized C pointer is NULL, not the integer 0.
		return b.EmitConstInstNil()
	case ssa.SliceTypeKind:
		if t := ssa.UnderlyingObjectType(ityp); t != nil && t.Len > 0 {
			size := b.EmitConstInst(t.Len)
			return b.EmitMakeBuildWithType(ityp, size, size)
		}
		return b.EmitMakeBuildWithType(ityp, nil, nil)
	case ssa.ObjectTypeKind, ssa.InterfaceTypeKind, ssa.MapTypeKind:
		return b.EmitMakeBuildWithType(ityp, nil, nil)
	default:
		return b.EmitConstInst(0)
	}
}

func (b *astbuilder) addSpecialValue(n string, v ssa.Value) {
	if _, ok := b.specialValues[n]; !ok {
		b.specialValues[n] = v
	}
}

func (b *astbuilder) getSpecialValue(n string) (ssa.Value, bool) {
	if v, ok := b.specialValues[n]; ok {
		return v, true
	}
	return nil, false
}

var cSideEffect = map[string][]uint{
	// Standard I/O functions with side effects
	"printf":   {0, uint(ssa.SideEffectIn)},                             // format string is input
	"sprintf":  {uint(ssa.SideEffectOut), 0, uint(ssa.SideEffectIn)},    // str output, format input
	"snprintf": {uint(ssa.SideEffectOut), 0, 0, uint(ssa.SideEffectIn)}, // str output, format input
	"scanf":    {0, uint(ssa.SideEffectOut)},                            // format string is input, args are output
	"sscanf":   {0, 0, uint(ssa.SideEffectOut)},                         // str input, format input, args are output
	"fprintf":  {0, 0, uint(ssa.SideEffectIn)},                          // stream input, format input
	"fscanf":   {0, 0, uint(ssa.SideEffectOut)},                         // stream input, format input, args are output
	"puts":     {0},                                                     // str input
	"gets":     {uint(ssa.SideEffectOut)},                               // str output
	"fgets":    {uint(ssa.SideEffectOut), 0, 0},                         // str output, n input, stream input
	"fputs":    {0, 0},                                                  // str input, stream input
	"fread":    {uint(ssa.SideEffectOut), 0, 0, 0},                      // ptr output, size input, count input, stream input
	"fwrite":   {0, 0, 0, 0},                                            // ptr input, size input, count input, stream input
	"fgetpos":  {0, uint(ssa.SideEffectOut)},                            // stream input, pos output
	"fsetpos":  {0, 0},                                                  // stream input, pos input
	"perror":   {0},                                                     // str input
	"strerror": {0},                                                     // errnum input

	// String manipulation functions with side effects
	"strlen":      {0},                             // str input
	"strcpy":      {uint(ssa.SideEffectOut), 0},    // dest output, src input
	"strncpy":     {uint(ssa.SideEffectOut), 0, 0}, // dest output, src input, n input
	"strcat":      {uint(ssa.SideEffectOut), 0},    // dest output, src input
	"strncat":     {uint(ssa.SideEffectOut), 0, 0}, // dest output, src input, n input
	"strcmp":      {0, 0},                          // str1 input, str2 input
	"strncmp":     {0, 0, 0},                       // str1 input, str2 input, n input
	"strcoll":     {0, 0},                          // str1 input, str2 input
	"strchr":      {0, 0},                          // str input, c input
	"strrchr":     {0, 0},                          // str input, c input
	"strstr":      {0, 0},                          // haystack input, needle input
	"strpbrk":     {0, 0},                          // str1 input, str2 input
	"strspn":      {0, 0},                          // str1 input, str2 input
	"strcspn":     {0, 0},                          // str1 input, str2 input
	"strtok":      {0, 0},                          // str input, delim input
	"strtok_r":    {0, 0, 0},                       // str input, delim input, saveptr input/output
	"memcpy":      {uint(ssa.SideEffectOut), 0, 0}, // dest output, src input, n input
	"memmove":     {uint(ssa.SideEffectOut), 0, 0}, // dest output, src input, n input
	"memcmp":      {0, 0, 0},                       // ptr1 input, ptr2 input, n input
	"memchr":      {0, 0, 0},                       // ptr input, c input, n input
	"memset":      {uint(ssa.SideEffectOut), 0, 0}, // ptr output, c input, n input
	"strdup":      {0},                             // str input
	"strndup":     {0, 0},                          // str input, n input
	"strcasecmp":  {0, 0},                          // str1 input, str2 input
	"strncasecmp": {0, 0, 0},                       // str1 input, str2 input, n input

	// Memory management with side effects
	"malloc":   {uint(ssa.SideEffectOut)},    // size input, returns pointer
	"calloc":   {uint(ssa.SideEffectOut), 0}, // num input, size input, returns pointer
	"realloc":  {0, 0},                       // ptr input, size input, returns pointer (SideEffectOut for return value)
	"free":     {uint(ssa.SideEffectIn)},     // ptr input — lifetime kill (UAF)
	"memalign": {uint(ssa.SideEffectOut), 0}, // alignment input, size input, returns pointer
	"valloc":   {uint(ssa.SideEffectOut)},    // size input, returns pointer

	// Mathematical functions with side effects
	"abs":      {0},                             // x input
	"labs":     {0},                             // x input
	"llabs":    {0},                             // x input
	"div":      {0, 0},                          // numer input, denom input
	"ldiv":     {0, 0},                          // numer input, denom input
	"lldiv":    {0, 0},                          // numer input, denom input
	"rand":     {},                              // no parameters
	"srand":    {0},                             // seed input
	"atoi":     {0},                             // str input
	"atol":     {0},                             // str input
	"atoll":    {0},                             // str input
	"atof":     {0},                             // str input
	"strtol":   {0, uint(ssa.SideEffectOut), 0}, // str input, endptr output, base input
	"strtoll":  {0, uint(ssa.SideEffectOut), 0}, // str input, endptr output, base input
	"strtoul":  {0, uint(ssa.SideEffectOut), 0}, // str input, endptr output, base input
	"strtoull": {0, uint(ssa.SideEffectOut), 0}, // str input, endptr output, base input
	"strtod":   {0, uint(ssa.SideEffectOut)},    // str input, endptr output
	"strtof":   {0, uint(ssa.SideEffectOut)},    // str input, endptr output
	"strtold":  {0, uint(ssa.SideEffectOut)},    // str input, endptr output

	// System and process control with side effects
	"exit":          {0},                             // status input
	"abort":         {},                              // no parameters
	"atexit":        {0},                             // handler input
	"at_quick_exit": {0},                             // handler input
	"quick_exit":    {0},                             // status input
	"getenv":        {0},                             // name input
	"setenv":        {0, 0, 0},                       // name input, value input, overwrite input
	"unsetenv":      {0},                             // name input
	"putenv":        {0},                             // str input
	"system":        {0},                             // command input
	"execv":         {0, 0},                          // path input, argv input
	"execvp":        {0, 0},                          // file input, argv input
	"execve":        {0, 0, 0},                       // path input, argv input, envp input
	"fork":          {},                              // no parameters
	"wait":          {uint(ssa.SideEffectOut)},       // status output
	"waitpid":       {0, uint(ssa.SideEffectOut), 0}, // pid input, status output, options input

	// File and directory operations with side effects
	"open":      {0, 0, 0},                       // pathname input, flags input, mode input
	"close":     {0},                             // fd input
	"read":      {0, uint(ssa.SideEffectOut), 0}, // fd input, buf output, count input
	"write":     {0, 0, 0},                       // fd input, buf input, count input
	"lseek":     {0, 0, 0},                       // fd input, offset input, whence input
	"dup":       {0},                             // oldfd input
	"dup2":      {0, 0},                          // oldfd input, newfd input
	"pipe":      {uint(ssa.SideEffectOut)},       // pipefd output
	"chmod":     {0, 0},                          // pathname input, mode input
	"fchmod":    {0, 0},                          // fd input, mode input
	"chown":     {0, 0, 0},                       // pathname input, owner input, group input
	"fchown":    {0, 0, 0},                       // fd input, owner input, group input
	"lchown":    {0, 0, 0},                       // pathname input, owner input, group input
	"link":      {0, 0},                          // oldpath input, newpath input
	"unlink":    {0},                             // pathname input
	"symlink":   {0, 0},                          // target input, linkpath input
	"readlink":  {0, uint(ssa.SideEffectOut), 0}, // pathname input, buf output, bufsiz input
	"mkdir":     {0, 0},                          // pathname input, mode input
	"rmdir":     {0},                             // pathname input
	"opendir":   {0},                             // name input
	"readdir":   {0},                             // dirp input
	"closedir":  {0},                             // dirp input
	"rewinddir": {0},                             // dirp input
	"telldir":   {0},                             // dirp input
	"seekdir":   {0, 0},                          // dirp input, loc input
	"stat":      {0, uint(ssa.SideEffectOut)},    // pathname input, statbuf output
	"fstat":     {0, uint(ssa.SideEffectOut)},    // fd input, statbuf output
	"lstat":     {0, uint(ssa.SideEffectOut)},    // pathname input, statbuf output
	"access":    {0, 0},                          // pathname input, mode input
	"utime":     {0, 0},                          // filename input, times input
	"utimes":    {0, 0},                          // filename input, times input

	// Time functions with side effects
	"time":      {uint(ssa.SideEffectOut)},          // tloc output
	"ctime":     {0},                                // time input
	"asctime":   {0},                                // timeptr input
	"gmtime":    {0},                                // timer input
	"localtime": {0},                                // timer input
	"mktime":    {0},                                // timeptr input
	"strftime":  {uint(ssa.SideEffectOut), 0, 0, 0}, // s output, maxsize input, format input, timeptr input
	"clock":     {},                                 // no parameters
	"difftime":  {0, 0},                             // time1 input, time0 input

	// Signal handling with side effects
	"signal": {0, 0}, // signum input, handler input
	"raise":  {0},    // signum input
	"kill":   {0, 0}, // pid input, sig input
	"alarm":  {0},    // seconds input
	"pause":  {},     // no parameters
	"sleep":  {0},    // seconds input
	"usleep": {0},    // useconds input

	// Variadic functions with side effects
	"va_start": {0, 0}, // ap input, param input
	"va_arg":   {0, 0}, // ap input, typeSize input
	"va_end":   {0},    // ap input
	"va_copy":  {0, 0}, // dest input, src input
}

// cSideEffectHandlers is built once; WithExternSideEffect would rebuild this map per file.
var cSideEffectHandlers = func() map[string]func(b *ssa.FunctionBuilder, id string, v any) ssa.Value {
	m := make(map[string]func(b *ssa.FunctionBuilder, id string, v any) ssa.Value, len(cSideEffect))
	for n := range cSideEffect {
		m[n] = ssa.BuildFunctionWithSideEffect
	}
	return m
}()

var cSpecialTypes = map[string]ssa.Type{
	"void":    ssa.CreateAnyType(),
	"bool":    ssa.CreateBooleanType(),
	"complex": ssa.CreateAnyType(),
}

// cBuildIn defines common C standard library functions with proper pointer types
var cBuildIn = map[string]any{
	// Standard I/O functions
	"printf":   func(format *byte, args ...any) int { return 0 },
	"sprintf":  func(str *byte, format *byte, args ...any) int { return 0 },
	"snprintf": func(str *byte, size int, format *byte, args ...any) int { return 0 },
	"scanf":    func(format *byte, args ...any) int { return 0 },
	"sscanf":   func(str *byte, format *byte, args ...any) int { return 0 },
	"fprintf":  func(stream *any, format *byte, args ...any) int { return 0 },
	"fscanf":   func(stream *any, format *byte, args ...any) int { return 0 },
	"puts":     func(str *byte) int { return 0 },
	"putchar":  func(c int) int { return 0 },
	"getchar":  func() int { return 0 },
	"gets":     func(str *byte) *byte { return nil },
	"fgets":    func(str *byte, n int, stream *any) *byte { return nil },
	"fputs":    func(str *byte, stream *any) int { return 0 },
	"putc":     func(c int, stream *any) int { return 0 },
	"getc":     func(stream *any) int { return 0 },
	"fgetc":    func(stream *any) int { return 0 },
	"fputc":    func(c int, stream *any) int { return 0 },
	"ungetc":   func(c int, stream *any) int { return 0 },
	"fread":    func(ptr *any, size int, count int, stream *any) int { return 0 },
	"fwrite":   func(ptr *any, size int, count int, stream *any) int { return 0 },
	"fseek":    func(stream *any, offset int, origin int) int { return 0 },
	"ftell":    func(stream *any) int { return 0 },
	"rewind":   func(stream *any) {},
	"fgetpos":  func(stream *any, pos *any) int { return 0 },
	"fsetpos":  func(stream *any, pos *any) int { return 0 },
	"clearerr": func(stream *any) {},
	"feof":     func(stream *any) int { return 0 },
	"ferror":   func(stream *any) int { return 0 },
	"perror":   func(str *byte) {},
	"remove":   func(filename *byte) int { return 0 },
	"rename":   func(oldname *byte, newname *byte) int { return 0 },
	"tmpfile":  func() *any { return nil },
	"tmpnam":   func(str *byte) *byte { return nil },
	"fopen":    func(filename *byte, mode *byte) *any { return nil },
	"freopen":  func(filename *byte, mode *byte, stream *any) *any { return nil },
	"fclose":   func(stream *any) int { return 0 },
	"fflush":   func(stream *any) int { return 0 },

	// String manipulation functions
	"strlen":      func(str *byte) int { return 0 },
	"strcpy":      func(dest *byte, src *byte) *byte { return nil },
	"strncpy":     func(dest *byte, src *byte, n int) *byte { return nil },
	"strcat":      func(dest *byte, src *byte) *byte { return nil },
	"strncat":     func(dest *byte, src *byte, n int) *byte { return nil },
	"strcmp":      func(str1 *byte, str2 *byte) int { return 0 },
	"strncmp":     func(str1 *byte, str2 *byte, n int) int { return 0 },
	"strcoll":     func(str1 *byte, str2 *byte) int { return 0 },
	"strchr":      func(str *byte, c int) *byte { return nil },
	"strrchr":     func(str *byte, c int) *byte { return nil },
	"strstr":      func(haystack *byte, needle *byte) *byte { return nil },
	"strpbrk":     func(str1 *byte, str2 *byte) *byte { return nil },
	"strspn":      func(str1 *byte, str2 *byte) int { return 0 },
	"strcspn":     func(str1 *byte, str2 *byte) int { return 0 },
	"strtok":      func(str *byte, delim *byte) *byte { return nil },
	"strtok_r":    func(str *byte, delim *byte, saveptr **byte) *byte { return nil },
	"strerror":    func(errnum int) *byte { return nil },
	"memcpy":      func(dest *any, src *any, n int) *any { return nil },
	"memmove":     func(dest *any, src *any, n int) *any { return nil },
	"memcmp":      func(ptr1 *any, ptr2 *any, n int) int { return 0 },
	"memchr":      func(ptr *any, c int, n int) *any { return nil },
	"memset":      func(ptr *any, c int, n int) *any { return nil },
	"strdup":      func(str *byte) *byte { return nil },
	"strndup":     func(str *byte, n int) *byte { return nil },
	"strcasecmp":  func(str1 *byte, str2 *byte) int { return 0 },
	"strncasecmp": func(str1 *byte, str2 *byte, n int) int { return 0 },

	// Character classification and conversion
	"isalnum":  func(c int) int { return 0 },
	"isalpha":  func(c int) int { return 0 },
	"iscntrl":  func(c int) int { return 0 },
	"isdigit":  func(c int) int { return 0 },
	"isgraph":  func(c int) int { return 0 },
	"islower":  func(c int) int { return 0 },
	"isprint":  func(c int) int { return 0 },
	"ispunct":  func(c int) int { return 0 },
	"isspace":  func(c int) int { return 0 },
	"isupper":  func(c int) int { return 0 },
	"isxdigit": func(c int) int { return 0 },
	"tolower":  func(c int) int { return 0 },
	"toupper":  func(c int) int { return 0 },

	// Memory management
	"malloc":   func(size int) *any { return nil },
	"calloc":   func(num int, size int) *any { return nil },
	"realloc":  func(ptr *any, size int) *any { return nil },
	"free":     func(ptr *any) {},
	"memalign": func(alignment int, size int) *any { return nil },
	"valloc":   func(size int) *any { return nil },

	// Mathematical functions
	"abs":      func(x int) int { return 0 },
	"labs":     func(x int) int { return 0 },
	"llabs":    func(x int) int { return 0 },
	"div":      func(numer int, denom int) any { return nil },
	"ldiv":     func(numer int, denom int) any { return nil },
	"lldiv":    func(numer int, denom int) any { return nil },
	"rand":     func() int { return 0 },
	"srand":    func(seed int) {},
	"atoi":     func(str *byte) int { return 0 },
	"atol":     func(str *byte) int { return 0 },
	"atoll":    func(str *byte) int { return 0 },
	"atof":     func(str *byte) float64 { return 0 },
	"strtol":   func(str *byte, endptr **byte, base int) int { return 0 },
	"strtoll":  func(str *byte, endptr **byte, base int) int { return 0 },
	"strtoul":  func(str *byte, endptr **byte, base int) int { return 0 },
	"strtoull": func(str *byte, endptr **byte, base int) int { return 0 },
	"strtod":   func(str *byte, endptr **byte) float64 { return 0 },
	"strtof":   func(str *byte, endptr **byte) float32 { return 0 },
	"strtold":  func(str *byte, endptr **byte) float64 { return 0 },

	// System and process control
	"exit":          func(status int) {},
	"abort":         func() {},
	"atexit":        func(handler func()) int { return 0 },
	"at_quick_exit": func(handler func()) int { return 0 },
	"quick_exit":    func(status int) {},
	"getenv":        func(name *byte) *byte { return nil },
	"setenv":        func(name *byte, value *byte, overwrite int) int { return 0 },
	"unsetenv":      func(name *byte) int { return 0 },
	"putenv":        func(str *byte) int { return 0 },
	"system":        func(command *byte) int { return 0 },
	"execv":         func(path *byte, argv **byte) int { return 0 },
	"execvp":        func(file *byte, argv **byte) int { return 0 },
	"execve":        func(path *byte, argv **byte, envp **byte) int { return 0 },
	"fork":          func() int { return 0 },
	"wait":          func(status *int) int { return 0 },
	"waitpid":       func(pid int, status *int, options int) int { return 0 },

	// File and directory operations
	"open":      func(pathname *byte, flags int, mode int) int { return 0 },
	"close":     func(fd int) int { return 0 },
	"read":      func(fd int, buf *any, count int) int { return 0 },
	"write":     func(fd int, buf *any, count int) int { return 0 },
	"lseek":     func(fd int, offset int, whence int) int { return 0 },
	"dup":       func(oldfd int) int { return 0 },
	"dup2":      func(oldfd int, newfd int) int { return 0 },
	"pipe":      func(pipefd *int) int { return 0 },
	"chmod":     func(pathname *byte, mode int) int { return 0 },
	"fchmod":    func(fd int, mode int) int { return 0 },
	"chown":     func(pathname *byte, owner int, group int) int { return 0 },
	"fchown":    func(fd int, owner int, group int) int { return 0 },
	"lchown":    func(pathname *byte, owner int, group int) int { return 0 },
	"link":      func(oldpath *byte, newpath *byte) int { return 0 },
	"unlink":    func(pathname *byte) int { return 0 },
	"symlink":   func(target *byte, linkpath *byte) int { return 0 },
	"readlink":  func(pathname *byte, buf *byte, bufsiz int) int { return 0 },
	"mkdir":     func(pathname *byte, mode int) int { return 0 },
	"rmdir":     func(pathname *byte) int { return 0 },
	"opendir":   func(name *byte) *any { return nil },
	"readdir":   func(dirp *any) *any { return nil },
	"closedir":  func(dirp *any) int { return 0 },
	"rewinddir": func(dirp *any) {},
	"telldir":   func(dirp *any) int { return 0 },
	"seekdir":   func(dirp *any, loc int) {},
	"stat":      func(pathname *byte, statbuf *any) int { return 0 },
	"fstat":     func(fd int, statbuf *any) int { return 0 },
	"lstat":     func(pathname *byte, statbuf *any) int { return 0 },
	"access":    func(pathname *byte, mode int) int { return 0 },
	"utime":     func(filename *byte, times *any) int { return 0 },
	"utimes":    func(filename *byte, times *any) int { return 0 },

	// Time functions
	"time":      func(tloc *int) int { return 0 },
	"ctime":     func(time *int) *byte { return nil },
	"asctime":   func(timeptr *any) *byte { return nil },
	"gmtime":    func(timer *int) *any { return nil },
	"localtime": func(timer *int) *any { return nil },
	"mktime":    func(timeptr *any) int { return 0 },
	"strftime":  func(s *byte, maxsize int, format *byte, timeptr *any) int { return 0 },
	"clock":     func() int { return 0 },
	"difftime":  func(time1 int, time0 int) float64 { return 0 },

	// Signal handling
	"signal": func(signum int, handler func(int)) func(int) { return nil },
	"raise":  func(signum int) int { return 0 },
	"kill":   func(pid int, sig int) int { return 0 },
	"alarm":  func(seconds int) int { return 0 },
	"pause":  func() int { return 0 },
	"sleep":  func(seconds int) int { return 0 },
	"usleep": func(useconds int) int { return 0 },

	// Error handling
	"errno": 0,

	// Variadic functions
	"va_start": func(ap *any, param int) {},
	"va_arg":   func(ap *any, typeSize int) any { return nil },
	"va_end":   func(ap *any) {},
	"va_copy":  func(dest *any, src *any) {},

	// Common macros and constants
	"NULL":         nil,
	"EOF":          -1,
	"BUFSIZ":       8192,
	"FOPEN_MAX":    16,
	"FILENAME_MAX": 256,
	"L_tmpnam":     20,
	"SEEK_SET":     0,
	"SEEK_CUR":     1,
	"SEEK_END":     2,
	"TMP_MAX":      238328,

	// Custom functions for testing
	"println": func(args ...any) {},
	"print":   func(args ...any) {},
}
