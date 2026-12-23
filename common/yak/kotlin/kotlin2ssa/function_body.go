package kotlin2ssa

import (
	"sync"

	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
	kotlinparser "github.com/yaklang/yaklang/common/yak/kotlin/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// An early call needs the callee's effects before translating the next
// statement. Store offsets and the declaration's imports, without keeping
// its parse tree or its caller's local scope alive.
type sourceFile struct {
	editor  *memedit.MemEditor
	pkg     string
	aliases map[string]string
	stars   []string
	defs    map[int]*declaration
	once    sync.Once
	input   *antlr.InputStream
}
type functionBody struct {
	file                     *sourceFile
	start, end, line, column int
}

// A same-file forward call can use the current visit's tree. Build
// this index lazily and never publish AST nodes in the project cache.
type activeFile struct {
	file      *kotlinparser.KotlinFileContext
	defs      map[int]*declaration
	functions map[*declaration]*kotlinparser.FunctionDeclarationContext
}

func (a *activeFile) find(d *declaration, start int) *kotlinparser.FunctionDeclarationContext {
	if a == nil || a.defs[start] != d {
		return nil
	}
	if a.functions == nil {
		a.functions = make(map[*declaration]*kotlinparser.FunctionDeclarationContext)
		add := func(raw kotlinparser.IFunctionDeclarationContext) {
			if fn, ok := raw.(*kotlinparser.FunctionDeclarationContext); ok && fn != nil && fn.GetStart() != nil {
				if decl := a.defs[fn.GetStart().GetStart()]; decl != nil {
					a.functions[decl] = fn
				}
			}
		}
		for _, obj := range a.file.AllTopLevelObject() {
			decl := obj.Declaration()
			if decl == nil {
				continue
			}
			add(decl.FunctionDeclaration())
			class := decl.ClassDeclaration()
			if class == nil {
				continue
			}
			body := class.ClassBody()
			if body == nil || body.ClassMemberDeclarations() == nil {
				continue
			}
			for _, member := range body.ClassMemberDeclarations().AllClassMemberDeclaration() {
				if child := member.Declaration(); child != nil {
					add(child.FunctionDeclaration())
				}
			}
		}
	}
	return a.functions[d]
}

func (b *singleFileBuilder) ensureFunction(d *declaration) {
	body := d.body.Load()
	if body == nil || d.started.Load() {
		return
	}
	const maxEarlyCalls = 64
	if b.depth >= maxEarlyCalls {
		b.unsupported("Kotlin forward call depth exceeded")
		return
	}
	fn := b.active.find(d, body.start)
	if fn == nil {
		fn = body.parse(b.GetProgram())
	}
	if fn == nil || b.root == nil {
		b.unsupported("cannot restore Kotlin function before call")
		return
	}
	file := body.file
	callee := &singleFileBuilder{FunctionBuilder: b.root, root: b.root, active: b.active, depth: b.depth + 1,
		pkg: file.pkg, aliases: file.aliases, stars: file.stars, defs: file.defs, symbols: b.symbols}
	old := b.root.GetEditor()
	b.root.SetEditor(file.editor)
	defer b.root.SetEditor(old)
	defer callee.SetRange(fn)()
	callee.visitFunctionDeclaration(fn)
}

func (r *functionBody) parse(prog *ssa.Program) *kotlinparser.FunctionDeclarationContext {
	f := r.file
	f.once.Do(func() { f.input = antlr.NewInputStream(f.editor.GetSourceCode()) })
	if r.start < 0 || r.start >= r.end || r.end >= f.input.Size() {
		return nil
	}
	// Keep original rune offsets for diagnostics and member names. Copy
	// the cursor only, sharing the immutable index across forward calls.
	src := f.input.GetText(r.start, r.end)
	cache, release := prog.BorrowIncludeAntlrCacheForSource(&SSABuilder{}, len(src))
	defer release()
	fn, err := antlr4util.ParseASTWithSLLFirstAndLexerSetup(src,
		func(_ antlr.CharStream) *kotlinparser.KotlinLexer {
			cursor := *f.input
			cursor.Seek(r.start)
			return kotlinparser.NewKotlinLexer(&cursor)
		}, kotlinparser.NewKotlinParser, nil, func(lexer *kotlinparser.KotlinLexer) {
			ssa.LexerSetAntlrCache(lexer, cache)
			if sim, ok := lexer.GetInterpreter().(*antlr.LexerATNSimulator); ok {
				sim.Line = r.line
				sim.CharPositionInLine = r.column
			}
		}, func(parser *kotlinparser.KotlinParser) { cache.BindParser(parser) }, func(p *kotlinparser.KotlinParser) *kotlinparser.FunctionDeclarationContext {
			fn, _ := p.FunctionDeclaration().(*kotlinparser.FunctionDeclarationContext)
			return fn
		})
	if fn != nil {
		if p, ok := fn.GetParser().(*kotlinparser.KotlinParser); ok {
			p.ReleaseParseState()
		}
		if err == nil && r.matches(fn) {
			return ssa.DetachAST(fn)
		}
	}
	// A standalone declaration may stop before a labeled trailing
	// lambda. Retry with the file grammar, which requires EOF.
	tree, err := Frontend(f.editor.GetSourceCode(), cache)
	file, ok := tree.(*kotlinparser.KotlinFileContext)
	if err != nil || !ok || file == nil {
		return nil
	}
	if p, ok := file.GetParser().(*kotlinparser.KotlinParser); ok {
		p.ReleaseParseState()
	}
	active := activeFile{file: file, defs: f.defs}
	fn = active.find(f.defs[r.start], r.start)
	if fn == nil || !r.matches(fn) {
		return nil
	}
	return ssa.DetachAST(fn)
}

func (r *functionBody) matches(fn *kotlinparser.FunctionDeclarationContext) bool {
	start, end := fn.GetStart(), fn.GetStop()
	return start != nil && end != nil && start.GetStart() == r.start && end.GetStop() == r.end &&
		start.GetLine() == r.line && start.GetColumn() == r.column
}
