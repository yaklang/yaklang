package perl2ssa

import (
	"context"
	"io"
	"path/filepath"
	"strings"

	"github.com/yaklang/yaklang/common/utils"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	perlparser "github.com/yaklang/yaklang/common/yak/perl/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

type SSABuilder struct {
	*ssa.PreHandlerBase
	sourceFS fi.FileSystem
}

var _ ssa.Builder = (*SSABuilder)(nil)

func CreateBuilder() ssa.Builder {
	builder := &SSABuilder{PreHandlerBase: ssa.NewPreHandlerBase()}
	builder.WithLanguageConfigOpts(
		ssa.WithLanguageConfigBind(true),
		ssa.WithDynamicMemberReads(true),
		ssa.WithLanguageConfigSupportClass(true),
		ssa.WithLanguageConfigIsSupportClassStaticModifier(true),
		ssa.WithLanguageConfigAllowStaticMemberAccessByInstance(true),
		ssa.WithLanguageConfigVirtualImport(true),
		ssa.WithLanguageBuilder(builder),
	)
	return builder
}

var perlExts = map[string]bool{".pl": true, ".pm": true, ".t": true, ".cgi": true}

func (s *SSABuilder) ConfigureProjectFiles(_ context.Context, tree fi.FileSystem, _ string, _ func(string) bool) {
	s.sourceFS = tree
}

func (s *SSABuilder) Clearup() {
	s.sourceFS = nil
	s.PreHandlerBase.Clearup()
}

func (s *SSABuilder) FilterFile(path string) bool {
	if ext := filepath.Ext(path); ext != "" || s.sourceFS == nil {
		return perlExts[strings.ToLower(ext)]
	}
	// Installed Perl executables often have no suffix. Inspect only the
	// interpreter line, never the whole file or an arbitrary device.
	info, err := s.sourceFS.Stat(path)
	if err != nil || info == nil || !info.Mode().IsRegular() {
		return false
	}
	file, err := s.sourceFS.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	var buf [256]byte
	n, err := io.ReadFull(file, buf[:])
	if err != nil && err != io.ErrUnexpectedEOF {
		return false
	}
	line, _, newline := strings.Cut(string(buf[:n]), "\n")
	if !strings.HasPrefix(line, "#!") || (!newline && n == len(buf)) {
		return false
	}
	args := strings.Fields(line[2:])
	if len(args) > 0 && filepath.Base(args[0]) == "env" {
		args = args[1:]
		if len(args) > 0 && args[0] == "-S" {
			args = args[1:]
		}
	}
	return len(args) > 0 && filepath.Base(args[0]) == "perl"
}
func (s *SSABuilder) FilterParseAST(path string) bool                               { return s.FilterFile(path) }
func (s *SSABuilder) FilterPreHandlerFile(path string) bool                         { return s.FilterFile(path) }
func (s *SSABuilder) GetLanguage() ssaconfig.Language                               { return ssaconfig.PERL }
func (*SSABuilder) CompileUnitDependencyGraphComplete() bool                        { return false }
func (*SSABuilder) GetRuleLanguages() []ssaconfig.Language                          { return nil }
func (s *SSABuilder) WrapWithPreprocessedFS(fs fi.FileSystem, _ bool) fi.FileSystem { return fs }
func (s *SSABuilder) GetAntlrCache() *ssa.AntlrCache {
	return s.GetAntlrCacheForProject(0)
}

func (s *SSABuilder) GetAntlrCacheForProject(_ int64) *ssa.AntlrCache {
	return ssa.NewAntlrCacheFromATN(perlparser.GetPerlLexerATN(), perlparser.GetPerlParserATN())
}
func (s *SSABuilder) ParseAST(src string, cache *ssa.AntlrCache) (ssa.FrontAST, error) {
	tree, err := Frontend(src, cache)
	if tree != nil {
		if parser, ok := tree.GetParser().(*perlparser.PerlParser); ok && parser != nil {
			parser.ReleaseParseState()
		}
	}
	return tree, err
}

func (s *SSABuilder) BuildFromAST(raw ssa.FrontAST, builder *ssa.FunctionBuilder) error {
	ast, ok := raw.(perlparser.ISource_fileContext)
	if !ok || ast == nil {
		return utils.Errorf("invalid Perl AST type: %T", raw)
	}
	v := &perlVisitor{FunctionBuilder: builder, root: builder.Function, ast: ast}
	v.visitRoot()
	return nil
}
