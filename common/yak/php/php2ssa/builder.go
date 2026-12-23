package php2ssa

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/sca"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"go.uber.org/atomic"

	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
	phpparser "github.com/yaklang/yaklang/common/yak/php/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

type SSABuilder struct {
	*ssa.PreHandlerBase
}

var Builder ssa.Builder = &SSABuilder{}

func (*SSABuilder) FilterPreHandlerFile(path string) bool {
	extension := filepath.Ext(path)
	return extension == ".php" || extension == ".lock"
}

func CreateBuilder() ssa.Builder {
	builder := &SSABuilder{
		PreHandlerBase: ssa.NewPreHandlerBase(initHandler),
	}
	builder.WithLanguageConfigOpts(
		ssa.WithLanguageConfigSupportConstMethod(true),
		ssa.WithLanguageConfigBind(true),
		ssa.WithLanguageConfigTryBuildValue(true),
		ssa.WithLanguageConfigSupportClass(true),
		ssa.WithLanguageConfigIsSupportClassStaticModifier(true),
		ssa.WithLanguageConfigVirtualImport(true),
		ssa.WithLanguageConfigShouldBuild(func(filename string) bool {
			//php 默认应该include所有内容
			return true
		}),
		ssa.WithLanguageBuilder(builder),
	)
	return builder
}

func initHandler(fb *ssa.FunctionBuilder) {
	if fb != nil {
		fb.InitDefaultExterns(phpBuildIn, nil, nil)
	}
	fb.SetEmptyRange()
	container := fb.EmitEmptyContainer()
	fb.AssignVariable(fb.CreateVariable("global-container"), container)
	prog := fb.GetProgram()
	initHandler := func(name ...string) {
		for _, _name := range name {
			variable := fb.CreateMemberCallVariable(container, fb.EmitConstInstPlaceholder(_name))
			emptyContainer := fb.EmitEmptyContainer()
			fb.AssignVariable(variable, emptyContainer)
			// Global lookup uses the blueprint's static-member index. Merely
			// attaching a member to the backing container does not populate it.
			if prog.GlobalVariablesBlueprint != nil {
				prog.GlobalVariablesBlueprint.RegisterStaticMember(_name, emptyContainer, false)
			}
		}
	}
	initHandler("_SERVER")

	if prog.GlobalVariablesBlueprint != nil {
		prog.GlobalVariablesBlueprint.InitializeWithContainer(container)
	}
}

func (s *SSABuilder) PreHandlerProject(fileSystem fi.FileSystem, ast ssa.FrontAST, builder *ssa.FunctionBuilder, editor *memedit.MemEditor) error {
	prog := builder.GetProgram()
	if prog == nil {
		log.Errorf("program is nil")
		return nil
	}
	if prog.ExtraFile == nil {
		prog.ExtraFile = make(map[string]string)
	}
	path := editor.GetUrl()
	if !s.FilterPreHandlerFile(path) {
		return nil
	}
	filename := editor.GetFilename()
	if filepath.Ext(filename) == ".lock" && filename == "composer.lock" {
		builder.SetEditor(editor)
		vfs := filesys.NewVirtualFs()
		vfs.AddFile(filename, editor.GetSourceCode())
		pkgs, err := sca.ScanFilesystem(vfs)
		if err != nil {
			log.Warnf("scan pom.xml error: %v", err)
		}
		prog.SCAPackages = append(prog.SCAPackages, pkgs...)
		builder.GenerateDependence(pkgs, filename)
	} else {
		prog.Build(ast, editor, builder)
	}
	return nil
}

func (s *SSABuilder) PreHandlerFile(ast ssa.FrontAST, editor *memedit.MemEditor, builder *ssa.FunctionBuilder) {
	builder.GetProgram().GetApplication().Build(ast, editor, builder)
}

func (s *SSABuilder) GetAntlrCache() *ssa.AntlrCache {
	return ssa.NewAntlrCacheFromATN(phpparser.GetPHPLexerATN(), phpparser.GetPHPParserATN())
}

func (s *SSABuilder) FilterParseAST(path string) bool {
	extension := filepath.Ext(path)
	return extension == ".php" || extension == ".inc"
}

func (s *SSABuilder) ParseAST(src string, cache *ssa.AntlrCache) (ssa.FrontAST, error) {
	tree, err := Frontend(src, cache)
	if tree != nil {
		tree.GetParser().(*phpparser.PHPParser).ReleaseParseState()
	}
	return tree, err
}

// func (s *ssa.BasicBlock) BuildFromAst()

func (s *SSABuilder) BuildFromAST(raw ssa.FrontAST, b *ssa.FunctionBuilder) error {
	ast, ok := raw.(phpparser.IHtmlDocumentContext)
	if !ok {
		return utils.Errorf("invalid AST type: %T, expected phpparser.IHtmlDocumentContext", raw)
	}
	// log.Infof("parse AST FrontEnd success: %s", ast.ToStringTree(ast.GetParser().GetRuleNames(), ast.GetParser()))
	b.EnsureDefaultExterns(phpBuildIn, nil, nil)
	editor := b.GetEditor()
	startParse := func(functionBuilder *ssa.FunctionBuilder) {
		defer bindPHPFileEditor(functionBuilder, editor)()
		startParsePHPDocument(functionBuilder, b, ast)
	}
	mainApp := b.GetProgram().GetApplication()
	if mainApp.CurrentIncludingStack == nil || mainApp.CurrentIncludingStack.Len() <= 0 {
		childProgram := b.GetProgram().GetSubProgram(editor.GetPureSourceHash())
		functionBuilder := childProgram.GetAndCreateFunctionBuilder("", string(ssa.MainFunctionName))
		if b.PreHandler() {
			startParse(functionBuilder)
			registerPHPFileBuild(ast, b)
		} else {
			functionBuilder.AddLazyBuilder(func() {
				startParse(functionBuilder)
			}, true)
		}
	} else {
		//模拟preHandler和正式handler
		b.GetProgram().SetPreHandler(true)
		startParse(b)
		b.GetProgram().SetPreHandler(false)
		startParse(b)
	}
	return nil
}

// A file previously loaded by include can inherit the caller's editor.
// Bind the AST's own source for both declarations and deferred statements.
func bindPHPFileEditor(b *ssa.FunctionBuilder, editor *memedit.MemEditor) func() {
	previous := b.GetEditor()
	if previous == editor {
		return func() {}
	}
	b.SetEditor(editor)
	return func() { b.SetEditor(previous) }
}

func newPHPFileBuilder(functionBuilder *ssa.FunctionBuilder, callbackBuilder *ssa.FunctionBuilder) builder {
	var id = 0
	build := builder{
		constMap:        make(map[string]ssa.Value),
		FunctionBuilder: functionBuilder,
		fetchDollarId: func() int {
			defer func() {
				id++
			}()
			return id
		},
		currentInclude: make(map[string]struct{}),
	}
	if callbackBuilder == nil {
		callbackBuilder = functionBuilder
	}
	build.callback = func(str string, filename string) {
		if callbackBuilder == nil || callbackBuilder.GetProgram() == nil {
			return
		}
		app := callbackBuilder.GetProgram().GetApplication()
		if app == nil {
			app = callbackBuilder.GetProgram()
		}
		app.AppendLibraryFile(str, filename)
	}
	return build
}

func startParsePHPDocument(functionBuilder *ssa.FunctionBuilder, callbackBuilder *ssa.FunctionBuilder, ast phpparser.IHtmlDocumentContext) {
	build := newPHPFileBuilder(functionBuilder, callbackBuilder)
	build.VisitHtmlDocument(ast)
	build.Finish()
}

func startParsePHPDocumentChildren(functionBuilder *ssa.FunctionBuilder, callbackBuilder *ssa.FunctionBuilder, children []antlr.Tree) {
	build := newPHPFileBuilder(functionBuilder, callbackBuilder)
	build.VisitHtmlDocumentChildren(children)
	build.Finish()
}

func (s *SSABuilder) WrapWithPreprocessedFS(fs fi.FileSystem, _ bool) fi.FileSystem {
	return fs
}

// FilterFile 这里可能还会有问题 比如配置文件
func (*SSABuilder) FilterFile(path string) bool {
	ext := filepath.Ext(path)
	return ext == ".php"
}

func registerPHPFileBuild(ast phpparser.IHtmlDocumentContext, b *ssa.FunctionBuilder) {
	if ast == nil || b == nil {
		return
	}
	pass2Capture := collectPHPFilePass2Capture(ast)
	if pass2Capture == nil || pass2Capture.empty() {
		return
	}
	prog := b.GetProgram()
	if prog == nil {
		return
	}
	app := prog.GetApplication()
	if app == nil {
		app = prog
	}
	editor := b.GetEditor()
	if editor == nil {
		editor = app.GetCurrentEditor()
	}
	path := "php"
	if editor != nil && editor.GetUrl() != "" {
		path = editor.GetUrl()
	}
	sourceHash := ""
	if editor != nil {
		sourceHash = editor.GetPureSourceHash()
	}
	capturedBuilder := b
	childProgram := app.GetSubProgram(sourceHash)
	functionBuilder := childProgram.GetAndCreateFunctionBuilder("", string(ssa.MainFunctionName))
	var pass2Built atomic.Bool
	var pass2Building atomic.Bool
	buildCapturedChildren := func(callbackBuilder *ssa.FunctionBuilder) {
		if pass2Built.Load() {
			return
		}
		// Include cycles can re-enter the same file while pass2 is still running;
		// sync.Once deadlocks on same-goroutine re-entry.
		if pass2Building.Load() {
			return
		}
		if !pass2Building.CAS(false, true) {
			return
		}
		built := false
		defer func() {
			pass2Building.Store(false)
			if built {
				pass2Capture.release()
			}
		}()
		defer bindPHPFileEditor(functionBuilder, editor)()
		visitPHPFilePass2Capture(functionBuilder, callbackBuilder, pass2Capture)
		pass2Built.Store(true)
		built = true
	}
	functionBuilder.AddLazyBuilder(func() {
		buildCapturedChildren(capturedBuilder)
	}, true)
	// Register through the directory owner so the deferred task retains its
	// compile-unit key. The task map remains application-wide, but this lets
	// the batch runner build the file before that unit is flushed.
	prog.RegisterFileBuild(path, editor, capturedBuilder, func(fileFb *ssa.FunctionBuilder) {
		buildCapturedChildren(fileFb)
	})
}

func (*SSABuilder) GetLanguage() ssaconfig.Language {
	return ssaconfig.PHP
}

func (*SSABuilder) GetRuleLanguages() []ssaconfig.Language {
	return nil
}

func (*SSABuilder) UsesDeferredFileBuild() bool {
	return true
}

type builder struct {
	*ssa.FunctionBuilder
	constMap       map[string]ssa.Value
	isFunction     bool
	callback       func(str string, filename string)
	fetchDollarId  func() int
	currentInclude map[string]struct{}

	dynamicVariableSources map[string][]ssa.Value

	arrayRefs map[*ssa.Function]*arrayReferences

	stableNameSeq int
}

func (b *builder) recordDynamicVariableSource(name string, source ssa.Value) {
	if b == nil || name == "" || utils.IsNil(source) {
		return
	}
	if b.dynamicVariableSources == nil {
		b.dynamicVariableSources = make(map[string][]ssa.Value)
	}
	b.dynamicVariableSources[name] = append(b.dynamicVariableSources[name], source)
}

func (b *builder) consumeDynamicVariableSources(name string) []ssa.Value {
	if b == nil || b.dynamicVariableSources == nil || name == "" {
		return nil
	}
	sources := b.dynamicVariableSources[name]
	delete(b.dynamicVariableSources, name)
	return sources
}

func (y *builder) nextPHPStableName(prefix string) string {
	return ssa.NextStableName(prefix, &y.stableNameSeq, "tmp")
}

func Frontend(src string, caches ...*ssa.AntlrCache) (phpparser.IHtmlDocumentContext, error) {
	var cache *ssa.AntlrCache
	if len(caches) > 0 {
		cache = caches[0]
	}
	if rewritten, ok := rewriteSingleSemicolonNamespaceUseBlock(src); ok {
		src = rewritten
	}
	return antlr4util.ParseASTWithSLLFirstAndLexerSetup(
		src,
		phpparser.NewPHPLexer,
		phpparser.NewPHPParser,
		newHTMLCoalescingTokenSource,
		func(lexer *phpparser.PHPLexer) { ssa.LexerSetAntlrCache(lexer, cache) },
		func(parser *phpparser.PHPParser) {
			cache.BindParser(parser)
			parser.EnableRuleEntryContextReuse()
		},
		func(parser *phpparser.PHPParser) phpparser.IHtmlDocumentContext {
			return parser.HtmlDocument()
		},
	)
}

func (b *builder) AssignConst(name string, value ssa.Value) bool {
	if ConstValue, ok := b.constMap[name]; ok {
		log.Warnf("const %v has been defined value is %v", name, ConstValue.String())
		return false
	}

	b.constMap[name] = value
	return true
}

func (b *builder) ReadConst(name string) (ssa.Value, bool) {
	v, ok := b.constMap[name]
	return v, ok
}

func (b *builder) AssignClassConst(className, key string, value ssa.Value) {
	name := fmt.Sprintf("%s_%s", className, key)
	b.AssignConst(name, value)
}
func (b *builder) ReadClassConst(className, key string) (ssa.Value, bool) {
	name := fmt.Sprintf("%s_%s", className, key)
	return b.ReadConst(name)
}

var phpBuildIn = map[string]any{
	"ucfirst":     func(s string) string { return "" },
	"ucwords":     func(s string, separators ...string) string { return "" },
	"mb_strpos":   func(haystack, needle string, options ...any) any { return nil },
	"mb_stripos":  func(haystack, needle string, options ...any) any { return nil },
	"ldap_list":   func(connection, base, filter any, options ...any) any { return nil },
	"ldap_search": func(connection, base, filter any, options ...any) any { return nil },
	"unlink":      func(file any) {},
	"include":     func(file any) {},
	"$_COOKIE":    map[interface{}]interface{}{},
	"$_SESSION":   map[interface{}]interface{}{},
	"$_SERVER":    map[interface{}]interface{}{},
	"$_POST":      map[interface{}]interface{}{},
	"$_GET":       map[interface{}]interface{}{},
	"$_REQUEST":   map[interface{}]interface{}{},
	"PHP_EOL":     "",
	"echo":        func(...any) {},
	"println":     func(...any) {},
	"phpinfo": func() any {
		return nil
	},
	"strrev": func(value string) string {
		return ""
	},
	"array": func(...any) []any { return nil },
	"system": func(command string, resultCode ...int) (string, bool) {
		return "", false
	},
	"exec": func(command string) (string, bool) {
		return "", false
	},
	"shell_exec":             func() {},
	"abs":                    func(number float64) float64 { return 0 },
	"array_change_key_case":  func(array any, caseConv int) any { return nil },
	"array_chunk":            func(array any, size int, preserveKeys bool) any { return nil },
	"array_column":           func(array any, columnKey string, indexKey string) any { return nil },
	"array_combine":          func(keys, values any) any { return nil },
	"array_count_values":     func(array any) any { return nil },
	"array_diff":             func(arrays ...any) any { return nil },
	"array_diff_assoc":       func(arrays ...any) any { return nil },
	"array_diff_key":         func(arrays ...any) any { return nil },
	"array_diff_uassoc":      func(arrays ...any) any { return nil },
	"array_diff_ukey":        func(arrays ...any) any { return nil },
	"array_fill":             func(startIndex int, num int, value any) any { return nil },
	"array_fill_keys":        func(keys any, value any) any { return nil },
	"array_filter":           func(array any, callback func(value any) bool) any { return nil },
	"array_flip":             func(array any) any { return nil },
	"array_intersect":        func(arrays ...any) any { return nil },
	"array_intersect_assoc":  func(arrays ...any) any { return nil },
	"array_intersect_key":    func(arrays ...any) any { return nil },
	"array_intersect_uassoc": func(arrays ...any) any { return nil },
	"array_intersect_ukey":   func(arrays ...any) any { return nil },
	"array_key_exists":       func(key any, search any) bool { return false },
	"array_keys":             func(input any, searchValue any, strict bool) any { return nil },
	"array_map":              func(callback func(value any) any, arrays ...any) any { return nil },
	"array_merge":            func(arrays ...any) any { return nil },
	"array_merge_recursive":  func(arrays ...any) any { return nil },
	"array_multisort":        func(array any) {},
	"array_pad":              func(array any, size int, value any) any { return nil },
	"array_pop":              func(array any) any { return nil },
	"array_product":          func(array any) float64 { return 0 },
	"array_push":             func(array any, values ...any) int { return 0 },
	"array_rand":             func(array any, num int) any { return nil },
	"array_reduce": func(array any, callback func(accumulator, value any) any) any {
		return nil
	},
	"array_replace":              func(arrays ...any) any { return nil },
	"array_replace_recursive":    func(arrays ...any) any { return nil },
	"array_reverse":              func(array any, preserveKeys bool) any { return nil },
	"array_search":               func(needle any, haystack any, strict bool) any { return nil },
	"array_shift":                func(array any) any { return nil },
	"array_slice":                func(array any, offset int, length int, preserveKeys bool) any { return nil },
	"array_splice":               func(array any, offset int, length int, replacement any) any { return nil },
	"array_sum":                  func(array any) float64 { return 0 },
	"array_udiff":                func(arrays ...any) any { return nil },
	"array_udiff_assoc":          func(arrays ...any) any { return nil },
	"array_udiff_uassoc":         func(arrays ...any) any { return nil },
	"array_uintersect":           func(arrays ...any) any { return nil },
	"array_uintersect_assoc":     func(arrays ...any) any { return nil },
	"array_uintersect_uassoc":    func(arrays ...any) any { return nil },
	"array_unique":               func(array any) any { return nil },
	"array_unshift":              func(array any, values ...any) int { return 0 },
	"array_values":               func(array any) any { return nil },
	"array_walk":                 func(array any, callback func(value any, key any) bool) {},
	"arsort":                     func(array any) {},
	"asort":                      func(array any) {},
	"compact":                    func(vars ...string) any { return nil },
	"count":                      func(variable any, mode int) int { return 0 },
	"current":                    func(array any) any { return nil },
	"each":                       func(array any) any { return nil },
	"end":                        func(array any) any { return nil },
	"extract":                    func(array any, extractFlags int, prefix string) int { return 0 },
	"in_array":                   func(needle any, haystack any, strict bool) bool { return false },
	"key":                        func(array any) any { return nil },
	"krsort":                     func(array any) {},
	"ksort":                      func(array any) {},
	"list":                       func(vars ...any) {},
	"natcasesort":                func(array any) {},
	"natsort":                    func(array any) {},
	"next":                       func(array any) any { return nil },
	"pos":                        func(array any) any { return nil },
	"prev":                       func(array any) any { return nil },
	"range":                      func(start float64, end float64, step float64) any { return nil },
	"reset":                      func(array any) any { return nil },
	"rsort":                      func(array any) {},
	"shuffle":                    func(array any) bool { return false },
	"sizeof":                     func(variable any, mode int) int { return 0 },
	"sort":                       func(array any) {},
	"uasort":                     func(array any, callback func(value1, value2 any) int) {},
	"uksort":                     func(array any, callback func(key1, key2 any) int) {},
	"usort":                      func(array any, callback func(value1, value2 any) int) {},
	"bin2hex":                    func(str string) string { return "" },
	"chop":                       func(str string, charlist string) string { return "" },
	"chr":                        func(code int) string { return "" },
	"chunk_split":                func(body string, chunklen int, end string) string { return "" },
	"convert_cyr_string":         func(str string, from string, to string) string { return "" },
	"convert_uudecode":           func(str string) string { return "" },
	"convert_uuencode":           func(str string) string { return "" },
	"count_chars":                func(str string, mode int) any { return nil },
	"crc32":                      func(str string) int { return 0 },
	"explode":                    func(delimiter string, str string, limit int) []string { return nil },
	"fprintf":                    func(resource any, format string, args ...any) int { return 0 },
	"get_html_translation_table": func(table int, quote_style int) any { return nil },
	"hebrev":                     func(str string) string { return "" },
	"hebrevc":                    func(str string) string { return "" },
	"hex2bin":                    func(hexString string) string { return "" },
	"html_entity_decode":         func(html string, quoteStyle int, charset string) string { return "" },
	"htmlentities":               func(str string, quoteStyle int, charset string, doubleEncode bool) string { return "" },
	"htmlspecialchars_decode":    func(str string, quoteStyle int) string { return "" },
	"htmlspecialchars":           func(str string, quoteStyle int, charset string, doubleEncode bool) string { return "" },
	"implode":                    func(glue string, pieces any) string { return "" },
	"join":                       func(glue string, pieces any) string { return "" },
	"levenshtein":                func(str1 string, str2 string, cost int) int { return 0 },
	"localeconv":                 func() any { return nil },
	"ltrim":                      func(str string, charlist string) string { return "" },
	"md5_file":                   func(filename string, rawOutput bool) string { return "" },
	"md5":                        func(str string, rawOutput bool) string { return "" },
	"metaphone":                  func(str string, maxPhonemes int) string { return "" },
	"money_format":               func(format string, number float64) string { return "" },
	"nl_langinfo":                func(item int) string { return "" },
	"number_format":              func(number float64, decimals int, decimalPoint string, thousandsSeparator string) string { return "" },
	"ord":                        func(str string) int { return 0 },
	"parse_str":                  func(str string, result any) {},
	"print":                      func(args ...any) {},
	"printf":                     func(format string, args ...any) int { return 0 },
	"quotemeta":                  func(str string) string { return "" },
	"rtrim":                      func(str string, charlist string) string { return "" },
	"setlocale":                  func(category int, locale string) string { return "" },
	"sha1_file":                  func(filename string, rawOutput bool) string { return "" },
	"sha1":                       func(str string, rawOutput bool) string { return "" },
	"similar_text":               func(str1 string, str2 string, percent *float64) int { return 0 },
	"soundex":                    func(str string) string { return "" },
	"sprintf":                    func(format string, args ...any) string { return "" },
	"sscanf":                     func(str string, format string, vars ...any) int { return 0 },
	"str_getcsv":                 func(str string, delimiter string, enclosure string, escape string) [][]string { return nil },
	"str_ireplace":               func(search string, replace string, subject string, count *int) string { return "" },
	"str_pad":                    func(input string, padLength int, padString string, padType int) string { return "" },
	"str_repeat":                 func(input string, multiplier int) string { return "" },
	"str_replace":                func(search string, replace string, subject string, count *int) string { return "" },
	"str_rot13":                  func(str string) string { return "" },
	"str_shuffle":                func(str string) string { return "" },
	"str_split":                  func(str string, splitLength int) []string { return nil },
	"str_word_count":             func(str string, format int, charlist string) any { return nil },
	"strcasecmp":                 func(str1 string, str2 string) int { return 0 },
	"strchr":                     func(haystack string, needle string) string { return "" },
	"strcmp":                     func(str1 string, str2 string) int { return 0 },
	"strcoll":                    func(str1 string, str2 string) int { return 0 },
	"strcspn":                    func(str1 string, str2 string, start int, length int) int { return 0 },
	"strip_tags":                 func(str string, allowed string) string { return "" },
	"stripcslashes":              func(str string) string { return "" },
	"stripos":                    func(haystack string, needle string, offset int) int { return 0 },
	"stristr":                    func(haystack string, needle string, beforeNeedle bool) string { return "" },
	"strlen":                     func(str string) int { return 0 },
	"strnatcasecmp":              func(str1 string, str2 string) int { return 0 },
	"strnatcmp":                  func(str1 string, str2 string) int { return 0 },
	"strpbrk":                    func(str1 string, str2 string) string { return "" },
	"strpos":                     func(haystack string, needle string, offset int) int { return 0 },
	"strrchr":                    func(haystack string, needle string) string { return "" },
	"strripos":                   func(haystack string, needle string, offset int) int { return 0 },
	"strrpos":                    func(haystack string, needle string, offset int) int { return 0 },
	"strspn":                     func(str1 string, str2 string, start int, length int) int { return 0 },
	"strstr":                     func(haystack string, needle string, beforeNeedle bool) string { return "" },
	"strtok":                     func(str string, token string) string { return "" },
	"strtolower":                 func(str string) string { return "" },
	"strtoupper":                 func(str string) string { return "" },
	"strtr":                      func(str string, from string, to string) string { return "" },
	"substr_compare":             func(mainStr string, str string, offset int, length int, caseInsensitivity bool) int { return 0 },
	"basename":                   func(path string, suffix string) string { return "" },
	"chgrp":                      func(file string, group string) error { return nil },
	"chmod":                      func(file string, mode int) error { return nil },
	"chown":                      func(file string, user string) error { return nil },
	"copy":                       func(from string, to string) error { return nil },
	"dir":                        func(path string) ([]os.FileInfo, error) { return nil, nil },
	"dirname":                    func(path string) string { return "" },
	"fclose":                     func(file *os.File) error { return nil },
	"fgetc":                      func(file *os.File) (int, error) { return 0, nil },
	"fgets":                      func(file *os.File, n int) (string, error) { return "", nil },
	"file":                       func(filename string) ([]byte, error) { return nil, nil },
	"file_exists":                func(filename string) bool { return false },
	"file_get_contents":          func(filename string) (string, error) { return "", nil },
	"file_put_contents":          func(filename string, data []byte) error { return nil },
	"filesize":                   func(filename string) (int64, error) { return 0, nil },
	"filetype":                   func(filename string) (string, error) { return "", nil },
	"glob":                       func(pattern string) ([]string, error) { return []string{}, nil },
	"is_dir":                     func(filename string) bool { return false },
	"is_executable":              func(filename string) bool { return false },
	"is_file":                    func(filename string) bool { return false },
	"is_readable":                func(filename string) bool { return false },
	"is_uploaded_file":           func(filename string) bool { return false },
	"is_writable":                func(filename string) bool { return false },
	"move":                       func(from string, to string) error { return nil },
	"parse_ini_file": func(filename string, processSections bool) (map[string]map[string]interface{}, error) {
		return nil, nil
	},
	"pathinfo":  func(path string) (map[string]string, error) { return nil, nil },
	"realpath":  func(path string) (string, error) { return "", nil },
	"rename":    func(oldName string, newName string) error { return nil },
	"rmdir":     func(path string) error { return nil },
	"scandir":   func(path string) ([]os.FileInfo, error) { return nil, nil },
	"serialize": func(value ssa.Value) string { return "" },
	"unserialize": func(raw string) ssa.Value {
		return ssa.NewNil()
	},
	"eval":          func(code interface{}) {},
	"assert":        func(code interface{}) {},
	"base64_decode": func(code interface{}) string { return "" },
	"intval": func(vars interface{}) any {
		return any("")
	},
	"empty":      func(vars any) any { return any("") },
	"instanceOf": func(val1, val2 any) {},
}

func (b *builder) SwitchFunctionBuilder(s *ssa.StoredFunctionBuilder) func() {
	// Resolving another file's class can re-enter a shared namespace
	// initializer. Keep its editor and class local to this lazy build.
	previous := b.FunctionBuilder
	execution, leave := s.EnterExecutionBuilder()
	b.FunctionBuilder = execution
	return func() {
		leave()
		b.FunctionBuilder = previous
	}
}
