package ts2ssa

import (
	"fmt"
	"strings"

	"github.com/yaklang/yaklang/common/utils"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/typescript/frontend/ast"
	"github.com/yaklang/yaklang/common/yak/typescript/frontend/core"
	"github.com/yaklang/yaklang/common/yak/typescript/frontend/parser"
	"github.com/yaklang/yaklang/common/yak/typescript/frontend/scanner"
	"github.com/yaklang/yaklang/common/yak/typescript/frontend/tspath"
)

var Builder ssa.Builder = &SSABuilder{}

func CreateBuilder() ssa.Builder {
	builder := &SSABuilder{
		PreHandlerBase: ssa.NewPreHandlerBase(initHandler),
	}
	builder.WithLanguageConfigOpts(
		ssa.WithLanguageConfigBind(true), // 设置处理语言闭包的副作用的策略
		ssa.WithLanguageConfigSupportClass(true),
		ssa.WithLanguageConfigIsSupportClassStaticModifier(true),
		ssa.WithLanguageBuilder(builder),
		ssa.WithLanguageConfigTryBuildValue(true),
	)
	return builder
}

func initHandler(fb *ssa.FunctionBuilder) {
	if fb != nil {
		fb.SupportClosure = true
	}
	container := fb.EmitEmptyContainer()

	prog := fb.GetProgram()
	if prog.GlobalVariablesBlueprint != nil {
		prog.GlobalVariablesBlueprint.InitializeWithContainer(container)
	}
}

type builder struct {
	*ssa.FunctionBuilder
	sourceFile         *ast.SourceFile
	shortCircuited     *ast.Node
	moduleDependencies []string
	jsMaps             map[int64]*ssa.KnownMap
	jsPrototype        map[int64]ssa.Value

	useStrict         bool
	contextLabelStack []string

	currentImportModule               string
	unresolvedCurrentImportModulePath string
	exportNameMap                     map[string]string // exportedName -> realName (exportedName may not be the same as realName in case of export alias)
	namedValueExports                 map[string]ssa.Value
	namedTypeExports                  map[string]ssa.Type

	hasExportEquals     bool
	hasWildCardReExport bool

	reExports map[string]map[string]string // re-exported name -> (path -> exportName)
	importTbl map[string]map[string]string // libName -> (importItemName -> aliasName)

	forInKeySources map[string]string

	stableNameCounter int
	proxies           map[int64]proxyBinding
}

func (b *builder) nextTSStableName(prefix string) string {
	return ssa.NextStableName(prefix, &b.stableNameCounter, "tmp")
}

func (b *builder) stableTSNameByRange(prefix string, loc *core.TextRange) string {
	if prefix == "" {
		prefix = "tmp"
	}
	safePrefix := ssa.SanitizeStableNamePart(prefix)
	if loc == nil {
		return b.nextTSStableName(safePrefix)
	}
	seed := fmt.Sprintf("%s|%d|%d", safePrefix, loc.Pos(), loc.End())
	hash := utils.CalcSha1(seed)
	if len(hash) > 12 {
		hash = hash[:12]
	}
	return fmt.Sprintf("%s_%s", safePrefix, hash)
}

func Frontend(src string) (*ast.SourceFile, error) {
	return FrontendWithPath("", src)
}

func FrontendWithPath(path, src string) (*ast.SourceFile, error) {
	tsast := parser.ParseSourceFile(path, tspath.Path(tspath.NormalizeSlashes(path)), src, core.ScriptTargetESNext, scanner.JSDocParsingModeParseNone)
	// The SSA ParseAST interface takes source text only. Prefer TS (which
	// permits angle-bracket assertions) and retry ambiguous input as TSX.
	if path == "" && len(tsast.Diagnostics()) > 0 && strings.Contains(src, "<") {
		jsx := parser.ParseSourceFileWithScriptKind("", "", src, core.ScriptTargetESNext, scanner.JSDocParsingModeParseNone, core.ScriptKindTSX)
		if len(jsx.Diagnostics()) == 0 {
			return jsx, nil
		}
	}
	var err error
	if len(tsast.Diagnostics()) != 0 {
		err = utils.Errorf("parse AST FrontEnd error: %v", tsast.Diagnostics()[0].Message())
	}
	return tsast, err
}

type SSABuilder struct {
	*ssa.PreHandlerBase
}

func (s *SSABuilder) WrapWithPreprocessedFS(fs fi.FileSystem, _ bool) fi.FileSystem {
	return fs
}

func (*SSABuilder) FilterFile(path string) bool {
	switch core.GetScriptKindFromFileName(path) {
	case core.ScriptKindTS, core.ScriptKindTSX, core.ScriptKindJS, core.ScriptKindJSX:
		return true
	}
	return false
}

func (s *SSABuilder) FilterParseAST(path string) bool {
	return s.FilterFile(path)
}

func (*SSABuilder) GetLanguage() ssaconfig.Language {
	return ssaconfig.TS
}

func (*SSABuilder) GetRuleLanguages() []ssaconfig.Language {
	return nil
}

func (*SSABuilder) UsesDeferredFileBuild() bool {
	return true
}

func (s *SSABuilder) GetAntlrCache() *ssa.AntlrCache {
	return nil
}

func (*SSABuilder) ParseAST(src string, cache *ssa.AntlrCache) (ssa.FrontAST, error) {
	return Frontend(src)
}

// ParseFileAST selects the JS/JSX/TS/TSX grammar per input without
// changing shared builder state. Anonymous buffers retain TS/TSX fallback.
func (s *SSABuilder) ParseFileAST(path, src string, cache *ssa.AntlrCache) (ssa.FrontAST, error) {
	if !s.FilterParseAST(path) {
		return s.ParseAST(src, cache)
	}
	return FrontendWithPath(path, src)
}

func (s *SSABuilder) BuildFromAST(raw ssa.FrontAST, b *ssa.FunctionBuilder) error {
	jsAST, ok := raw.(*ast.SourceFile)
	if !ok {
		return utils.Errorf("invalid AST type: expected *ast.SourceFile, got %T", raw)
	}
	if !b.SupportClosure {
		b.SupportClosure = true
	}
	build := &builder{
		FunctionBuilder:   b,
		sourceFile:        jsAST,
		useStrict:         false,
		contextLabelStack: make([]string, 0),
		namedValueExports: make(map[string]ssa.Value),
		namedTypeExports:  make(map[string]ssa.Type),
		reExports:         make(map[string]map[string]string),
		importTbl:         make(map[string]map[string]string),
		forInKeySources:   make(map[string]string),
	}
	build.VisitSourceFile(jsAST)
	return nil
}
