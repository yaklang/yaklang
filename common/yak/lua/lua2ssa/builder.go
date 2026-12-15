package lua2ssa

import (
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/yaklang/yaklang/common/utils"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	luaparser "github.com/yaklang/yaklang/common/yak/antlr4Lua/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// SSABuilder builds SSA for Lua source files.
type SSABuilder struct {
	*ssa.PreHandlerBase
	modules *luaModules
}

var _ ssa.Builder = (*SSABuilder)(nil)

func CreateBuilder() ssa.Builder {
	builder := &SSABuilder{
		PreHandlerBase: ssa.NewPreHandlerBase(),
	}
	builder.WithLanguageConfigOpts(
		ssa.WithLanguageConfigBind(true),
		ssa.WithLanguageConfigVirtualImport(true),
		ssa.WithLanguageBuilder(builder),
	)
	return builder
}

func (s *SSABuilder) FilterFile(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".lua")
}

func (s *SSABuilder) FilterParseAST(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".lua")
}

func (s *SSABuilder) FilterPreHandlerFile(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".lua")
}

func (s *SSABuilder) GetLanguage() ssaconfig.Language {
	return ssaconfig.LUA
}

// Literal imports can order chunks, but computed module names and the
// runtime search path can reach other files. Keep all units in the plan.
func (*SSABuilder) CompileUnitDependencyGraphComplete() bool { return false }

func (*SSABuilder) GetRuleLanguages() []ssaconfig.Language {
	return nil
}

func (s *SSABuilder) WrapWithPreprocessedFS(fs fi.FileSystem, _ bool) fi.FileSystem {
	return fs
}

func (s *SSABuilder) GetAntlrCache() *ssa.AntlrCache {
	return ssa.NewAntlrCacheFromATN(luaparser.GetLuaLexerATN(), luaparser.GetLuaParserATN())
}

func (s *SSABuilder) ParseAST(src string, cache *ssa.AntlrCache) (ssa.FrontAST, error) {
	// Lua's file loader skips the first line if it starts with '#'.
	// Leave the expression lexer and string chunks alone. Keep rune offsets
	// in the ANTLR input aligned with the original file, including the LF.
	if strings.HasPrefix(src, "#") && !strings.HasPrefix(src, "#!") {
		end := strings.IndexByte(src, '\n')
		if end < 0 {
			end = len(src)
		}
		src = strings.Repeat(" ", utf8.RuneCountInString(src[:end])) + src[end:]
	}
	tree, err := Frontend(src, cache)
	if tree != nil {
		tree.GetParser().(*luaparser.LuaParser).ReleaseParseState()
	}
	return tree, err
}

func (s *SSABuilder) BuildFromAST(raw ssa.FrontAST, builder *ssa.FunctionBuilder) error {
	ast, ok := raw.(luaparser.IChunkContext)
	if !ok || ast == nil {
		return utils.Errorf("invalid Lua AST type: %T", raw)
	}
	// Each file is a separate Lua chunk. A top-level return terminates
	// only its own chunk, even when several files share one entry builder.
	if builder.IsBlockFinish() {
		block := builder.NewBasicBlock("chunk")
		block.SetScope(ssa.NewScope(builder.Function, builder.GetProgram().GetProgramName()))
		builder.CurrentBlock = block
		builder.IsReturn = false
	}
	b := &singleFileBuilder{FunctionBuilder: builder, modules: s.modules}
	b.VisitChunk(ast)
	return nil
}

type singleFileBuilder struct {
	*ssa.FunctionBuilder
	functionDepth     int
	assignedArity     map[string]int
	modules           *luaModules
	chunkReturn       luaparser.ILaststatContext
	conditionalExport bool
	chunkFunctions    map[string]struct{}
	metatables        map[int64]ssa.Value
}
