package go2ssa

import (
	"fmt"
	"runtime/debug"
	"sync"

	"github.com/yaklang/antlr/v4"
	gol "github.com/yaklang/yaklang/common/yak/antlr4go/parser"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Large Go packages collect declarations before scheduling their bodies.
// Under a constrained write budget, retain a lightweight declaration
// outline. For large files, replay just the requested block to avoid
// keeping every sibling parse tree alive. Spans are inclusive rune offsets.
type blockSpan struct{ start, stop int }
type goSourceBodies struct {
	mu         sync.Mutex
	text, path string
	program    *ssa.Program
	blocks     map[blockSpan]*gol.BlockContext
	input      *antlr.InputStream
	remaining  int
}
type bodyRef struct {
	block        *gol.BlockContext
	file         *goSourceBodies
	span         blockSpan
	line, column int
}

func deferLargeBodies(builder *ssa.FunctionBuilder) *goSourceBodies {
	if !builder.PreHandler() || debug.SetMemoryLimit(-1) > 4<<30 {
		return nil
	}
	p := builder.GetProgram()
	editor := builder.GetEditor()
	if p == nil || editor == nil || editor.GetLength() < 16<<10 {
		return nil
	}
	if app := p.GetApplication(); app != nil {
		p = app
	}
	if p.DatabaseKind != ssa.ProgramCacheDBWrite || p.Cache == nil || p.Cache.IsInstructionSpillDisabled() {
		return nil
	}
	return &goSourceBodies{text: editor.GetSourceCode(), path: editor.GetUrl(), program: p}
}

func (b *astbuilder) captureBody(v gol.IBlockContext) bodyRef {
	block, _ := v.(*gol.BlockContext)
	if b.largeSource == nil || block == nil || block.GetStart() == nil || block.GetStop() == nil {
		return bodyRef{block: block}
	}
	start := block.GetStart()
	return bodyRef{file: b.largeSource, line: start.GetLine(), column: start.GetColumn(),
		span: blockSpan{start.GetStart(), block.GetStop().GetStop()}}
}

// Replaying a body or an outline has the same cache lifetime as
// parsing an include. Lease a bounded project-local cache for this
// one parse. A later lazy build can run on a different worker.
func (f *goSourceBodies) reparse(src string) (ssa.FrontAST, error) {
	b := &SSABuilder{}
	cache, release := f.program.BorrowIncludeAntlrCacheForSource(b, len(src))
	defer release()
	return b.ParseAST(src, cache)
}

func (r bodyRef) load() *gol.BlockContext {
	f := r.file
	if f == nil {
		return r.block
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.blocks == nil && len(f.text) >= 128<<10 {
		if b := r.replayBlock(); b != nil {
			if f.remaining > 0 {
				f.remaining--
				if f.remaining == 0 {
					f.input = nil
					f.text = ""
				}
			}
			return b
		}
		// A partial block must not bypass the validated file parser.
		f.input = nil
	}
	if f.blocks == nil {
		f.blocks = make(map[blockSpan]*gol.BlockContext)
		ast, err := f.reparse(f.text)
		f.text = ""
		root, ok := ast.(*gol.SourceFileContext)
		if err != nil || !ok || root == nil {
			f.program.RecordCompileDiagnostic("internal", f.path, fmt.Sprintf("cannot restore function bodies: %v", err))
			return nil
		}
		add := func(v gol.IBlockContext) {
			if b, ok := v.(*gol.BlockContext); ok && b != nil && b.GetStart() != nil && b.GetStop() != nil {
				f.blocks[blockSpan{b.GetStart().GetStart(), b.GetStop().GetStop()}] = ssa.DetachAST(b)
			}
		}
		for _, fn := range root.AllFunctionDecl() {
			add(fn.Block())
		}
		for _, fn := range root.AllMethodDecl() {
			add(fn.Block())
		}
	}
	block := f.blocks[r.span]
	if block == nil {
		f.program.RecordCompileDiagnostic("internal", f.path, fmt.Sprintf("missing function body %v", r.span))
	}
	delete(f.blocks, r.span)
	return block
}

func collectSpans(ast *gol.SourceFileContext) []blockSpan {
	var spans []blockSpan
	put := func(b gol.IBlockContext) {
		if b != nil && b.GetStart() != nil && b.GetStop() != nil {
			spans = append(spans, blockSpan{b.GetStart().GetStart(), b.GetStop().GetStop()})
		}
	}
	for _, d := range ast.AllFunctionDecl() {
		put(d.Block())
	}
	for _, d := range ast.AllMethodDecl() {
		put(d.Block())
	}
	return spans
}

// Only use the outline if every declaration still has both endpoints
// in the original positions. Keep the full tree on any mismatch.
func (f *goSourceBodies) outline(root *gol.SourceFileContext) *gol.SourceFileContext {
	spans := collectSpans(root)
	chars := []rune(f.text)
	saved := 0
	for _, s := range spans {
		if s.start < 0 || s.stop <= s.start || s.stop >= len(chars) || chars[s.start] != '{' || chars[s.stop] != '}' {
			return nil
		}
		for i := s.start + 1; i < s.stop; i++ {
			if chars[i] != '\n' && chars[i] != '\r' {
				chars[i] = ' '
			}
		}
		saved += s.stop - s.start - 1
	}
	if saved < len(chars)/2 {
		return nil
	}
	ast, err := f.reparse(string(chars))
	if err != nil {
		return nil
	}
	header, ok := ast.(*gol.SourceFileContext)
	if !ok || header == nil {
		return nil
	}
	fresh := collectSpans(header)
	if len(fresh) != len(spans) {
		return nil
	}
	for i, s := range fresh {
		if s != spans[i] {
			return nil
		}
	}
	f.remaining = len(spans)
	return header
}

// Very large files can have thousands of sibling bodies sharing the same
// token arena. Replay one block at a time. The caller owns the file lock.
func (r bodyRef) replayBlock() *gol.BlockContext {
	f := r.file
	if f.input == nil {
		f.input = antlr.NewInputStream(f.text)
	}
	if r.span.start < 0 || r.span.start >= r.span.stop || r.span.stop >= f.input.Size() {
		return nil
	}
	// Keep the source's absolute rune positions. The cursor may advance
	// independently without scanning or copying the prefix of every body.
	src := f.input.GetText(r.span.start, r.span.stop)
	cache, release := f.program.BorrowIncludeAntlrCacheForSource(&SSABuilder{}, len(src))
	defer release()
	block, err := antlr4util.ParseASTWithSLLFirstAndLexerSetup(src,
		func(_ antlr.CharStream) *gol.GoLexer {
			cursor := *f.input
			cursor.Seek(r.span.start)
			return gol.NewGoLexer(&cursor)
		}, gol.NewGoParser, nil, func(lexer *gol.GoLexer) {
			ssa.LexerSetAntlrCache(lexer, cache)
			if sim, ok := lexer.GetInterpreter().(*antlr.LexerATNSimulator); ok {
				sim.Line = r.line
				sim.CharPositionInLine = r.column
			}
		}, func(parser *gol.GoParser) { cache.BindParser(parser) }, func(p *gol.GoParser) *gol.BlockContext {
			return p.Block().(*gol.BlockContext)
		})
	if block == nil {
		return nil
	}
	if p, ok := block.GetParser().(*gol.GoParser); ok {
		p.ReleaseParseState()
	}
	start, end := block.GetStart(), block.GetStop()
	if err != nil || start == nil || end == nil || start.GetStart() != r.span.start || end.GetStop() != r.span.stop || start.GetLine() != r.line || start.GetColumn() != r.column {
		return nil
	}
	return ssa.DetachAST(block)
}
