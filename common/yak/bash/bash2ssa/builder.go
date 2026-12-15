package bash2ssa

import (
	"bytes"
	"context"
	"io"
	"path/filepath"
	"strings"
	"sync"

	"github.com/yaklang/yaklang/common/utils"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"

	"mvdan.cc/sh/v3/syntax"
)

// SSABuilder compiles bash into SSA. Unlike the other SSA frontends it does not
// use an ANTLR grammar: bash quoting, heredocs and expansions are represented
// directly by mvdan/sh's typed AST, so there is no generated parser or ANTLR
// cache to manage.
type SSABuilder struct {
	*ssa.PreHandlerBase
	sourceFS fi.FileSystem
	scripts  *sync.Map
}

var _ ssa.Builder = (*SSABuilder)(nil)

func CreateBuilder() ssa.Builder {
	builder := &SSABuilder{
		PreHandlerBase: ssa.NewPreHandlerBase(func(fb *ssa.FunctionBuilder) {
			if fb != nil && !fb.SupportClosure {
				fb.SupportClosure = true
			}
		}),
	}
	builder.WithLanguageConfigOpts(
		ssa.WithLanguageBuilder(builder),
	)
	return builder
}

func (*SSABuilder) GetLanguage() ssaconfig.Language {
	return ssaconfig.BASH
}

// CompileUnitDependencyGraphComplete reports false: `source`/`.` operands are
// shell-expanded strings, so a static graph would miss every computed path.
//
// TODO(entry-reachability): resolve literal `source path` operands against the
// file path index and emit UnitRefKindDynamicAll for expansions, then return
// true. Until then the engine compiles every shell unit even when entry files
// are set.
func (*SSABuilder) CompileUnitDependencyGraphComplete() bool { return false }

func (*SSABuilder) GetRuleLanguages() []ssaconfig.Language {
	return nil
}

func (s *SSABuilder) FilterFile(path string) bool {
	return s.isProjectScript(path)
}

func (s *SSABuilder) FilterPreHandlerFile(path string) bool {
	return s.isProjectScript(path)
}

func (s *SSABuilder) FilterParseAST(path string) bool {
	return s.isProjectScript(path)
}

func (s *SSABuilder) ConfigureProjectFiles(_ context.Context, tree fi.FileSystem, _ string, _ func(string) bool) {
	s.sourceFS = tree
	s.scripts = &sync.Map{}
}

func (s *SSABuilder) Clearup() {
	s.sourceFS = nil
	s.scripts = nil
	s.PreHandlerBase.Clearup()
}

func (s *SSABuilder) isProjectScript(path string) bool {
	if isBashSourceFile(path) {
		return true
	}
	if s.sourceFS == nil || filepath.Ext(path) != "" {
		return false
	}
	if hit, ok := s.scripts.Load(path); ok {
		return hit.(bool)
	}
	hit := hasBashInterpreter(s.sourceFS, path)
	s.scripts.Store(path, hit)
	return hit
}

// Inspect at most the interpreter line. Extensionless documents and
// scripts for unrelated interpreters do not belong to a Bash project.
func hasBashInterpreter(tree fi.FileSystem, path string) bool {
	st, err := tree.Stat(path)
	if err != nil || st == nil || !st.Mode().IsRegular() {
		return false
	}
	f, err := tree.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var buf [256]byte
	n, err := io.ReadFull(f, buf[:])
	if err != nil && err != io.ErrUnexpectedEOF {
		return false
	}
	line := buf[:n]
	if !bytes.HasPrefix(line, []byte("#!")) {
		return false
	}
	if end := bytes.IndexByte(line, '\n'); end >= 0 {
		line = line[:end]
	} else if n == len(buf) {
		return false
	}
	args := strings.Fields(string(line[2:]))
	if len(args) == 0 {
		return false
	}
	if filepath.Base(args[0]) == "env" {
		args = args[1:]
		if len(args) > 0 && args[0] == "-S" {
			args = args[1:]
		}
	}
	return len(args) > 0 && filepath.Base(args[0]) == "bash"
}

func isBashSourceFile(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".sh", ".bash":
		return true
	default:
		return false
	}
}

// GetAntlrCache is nil by design: the AST comes from mvdan/sh, not ANTLR.
func (*SSABuilder) GetAntlrCache() *ssa.AntlrCache {
	return nil
}

func (*SSABuilder) ParseAST(src string, _ *ssa.AntlrCache) (ssa.FrontAST, error) {
	parser := syntax.NewParser(syntax.Variant(syntax.LangBash))
	file, err := parser.Parse(strings.NewReader(src), "")
	if err != nil {
		if dynamic := parseDynamicArithmetic(src, err); dynamic != nil {
			return dynamic, nil
		}
		return nil, utils.Wrap(err, "bash parse failed")
	}
	return file, nil
}

func (*SSABuilder) BuildFromAST(raw ssa.FrontAST, builder *ssa.FunctionBuilder) error {
	ab := newASTBuilder(builder)
	switch file := raw.(type) {
	case *syntax.File:
		ab.buildFile(file)
	case *dynamicArithmeticFile:
		ab.dynamicOps = file.operators
		ab.dynamicOperands = file.operands
		ab.arrayAppends = file.appends
		ab.buildFile(file.File)
	default:
		return utils.Errorf("invalid bash AST type: %T", raw)
	}
	return nil
}

func (*SSABuilder) WrapWithPreprocessedFS(fs fi.FileSystem, _ bool) fi.FileSystem {
	return fs
}
