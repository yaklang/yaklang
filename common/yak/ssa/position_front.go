package ssa

import (
	"strings"
	"unicode/utf8"

	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
)

// A new block initially shares the function's range. Do not mutate it or
// the first statement's range when later statements extend the block.
// Construct only the offsets and positions. Copying the source after each
// statement costs quadratic space over the lifetime of a long function.
func (b *FunctionBuilder) AppendBlockRange() {
	stmt := b.CurrentRange
	if stmt == nil || b.CurrentBlock == nil {
		return
	}
	span := b.CurrentBlock.GetRange()
	if span == nil || b.Function != nil && span == b.Function.GetRange() {
		b.CurrentBlock.SetRange(stmt)
		return
	}
	editor := span.GetEditor()
	if editor == nil || editor != stmt.GetEditor() {
		return
	}
	start := min(span.GetStartOffset(), stmt.GetStartOffset())
	end := max(span.GetEndOffset(), stmt.GetEndOffset())
	if start != span.GetStartOffset() || end != span.GetEndOffset() {
		b.CurrentBlock.SetRange(memedit.NewRangeFromOffsets(editor, start, end))
	}
}

func (b *FunctionBuilder) SetRangeFromTerminalNode(node antlr.TerminalNode) func() {
	return b.SetRange(NewToken(node))
}
func (b *FunctionBuilder) SetRange(token CanStartStopToken) func() {
	r := GetRange(b.GetEditor(), token)
	slimRangeToken(token)
	if r == nil {
		return func() {}
	}
	return b.SetRangePure(r)
}
func (b *FunctionBuilder) SetRangePure(r *memedit.Range) func() {
	backup := b.CurrentRange
	b.CurrentRange = r

	return func() {
		b.CurrentRange = backup
	}
}

func (b *FunctionBuilder) SetRangeWithCommonTokenLoc(loc CommonTokenLoc) func() {
	r := GetRangeWithCommonTokenLoc(b.GetEditor(), loc)
	if r == nil {
		return func() {}
	}
	backup := b.CurrentRange
	b.CurrentRange = r

	return func() {
		b.CurrentRange = backup
	}
}

func (b *FunctionBuilder) GetRangesByText(searchText string) []*memedit.Range {
	return GetRangesByText(b.GetEditor(), searchText)
}

func (b *FunctionBuilder) SetRangeByRangeIf(rng *memedit.Range) {
	if b == nil {
		return
	}
	b.CurrentRange = rng
}

func (b *FunctionBuilder) SetEmptyRange() {
	editor := b.GetEditor()
	if editor == nil {
		editor = memedit.NewMemEditor("")
		// if b.GetProgram() != nil {
		// 	editor.SetProgramName(b.GetProgram().GetProgramName())
		// }
	}
	r := editor.GetFullRange()
	b.CurrentRange = r
}

// func (b *FunctionBuilder) SetRangeInit(p *memedit.MemEditor) {
// 	if b.CurrentRange != nil {
// 		log.Warnf("init for set-range for function builder: %v, but the current range is not nil", b.name)
// 		return
// 	}

// 	fullRange := p.GetFullRange()
// 	if fullRange == nil {
// 		log.Warnf("init for set-range for function builder: %v, but the full range is nil", b.name)
// 		return
// 	}
// 	b.CurrentRange = NewRange(p, fullRange.GetStart(), fullRange.GetEnd())
// }

func (b *FunctionBuilder) GetCurrentRange(fallback CanStartStopToken) *memedit.Range {
	if b.CurrentRange != nil {
		return b.CurrentRange
	}
	if fallback != nil {
		// CurrentRange is nil (e.g. during Go import/init handling before the
		// function builder sets it), but the fallback token provides a valid
		// range via the editor. This is correct — demoted from Warn to Debug
		// to avoid thousands of warnings on Go projects (hugo 5818, fastschema
		// 2289, etc.) that obscure real issues.
		log.Debug("use fallback for GetCurrentRange, unhealthy operation")
		return GetRange(b.GetEditor(), fallback)
	}
	log.Error("fallback for GetCurrentRange is nil..., use (1:1, 1000,1) fallback, bad operation")
	return b.GetEditor().GetRangeOffset(1, 1000)
	// return NewRange(b.GetEditor(), NewPosition(1, 1), NewPosition(1000, 1))
}

func (b *FunctionBuilder) GetRangeByToken(r CanStartStopToken) *memedit.Range {
	rng := GetRange(b.GetEditor(), r)
	slimRangeToken(r)
	return rng
}

func slimRangeToken(token CanStartStopToken) {
	SlimRangeToken(token)
}

func SlimRangeToken(token CanStartStopToken) {
	if utils.IsNil(token) {
		return
	}
	if tree, ok := token.(antlr.Tree); ok {
		antlr4util.SlimParserNode(tree)
		return
	}
	antlr4util.SlimToken(token.GetStart())
	antlr4util.SlimToken(token.GetStop())
}

// / ============================== Token ==============================
type CanStartStopToken interface {
	GetStop() antlr.Token
	GetStart() antlr.Token
	GetText() string
}

type CommonTokenLoc struct {
	text      string
	startLine int
	startCol  int
	endLine   int
	endCol    int
}

func NewCommonTokenLoc(text string, startLine int, startCol int, endLine int, endCol int) CommonTokenLoc {
	return CommonTokenLoc{
		text:      text,
		startLine: startLine,
		startCol:  startCol,
		endLine:   endLine,
		endCol:    endCol,
	}
}

func GetEndPosition(t antlr.Token) (int, int) {
	// A macro expansion may cover a different number of runes or source
	// lines than the invocation to which its tokens refer.
	if mapped, ok := t.(interface{ SourceEndPosition() (int, int) }); ok {
		return mapped.SourceEndPosition()
	}
	// ANTLR token columns and editor offsets both count runes.
	text := t.GetText()
	if end := strings.LastIndexByte(text, '\n'); end >= 0 {
		return t.GetLine() + strings.Count(text, "\n"), utf8.RuneCountInString(text[end+1:])
	}
	return t.GetLine(), t.GetColumn() + utf8.RuneCountInString(text)
}

// GetRangeByPosition normalizes stale coordinates through offsets. Go
// straight to those offsets to avoid allocating two temporary positions
// per token, while preserving the editor's clamping and nil behavior.
func sourceSpan(editor *memedit.MemEditor, line, col, endLine, endCol int) *memedit.Range {
	if editor == nil {
		return memedit.NewRange(memedit.NewPosition(line, col), memedit.NewPosition(endLine, endCol))
	}
	return memedit.NewRangeFromOffsets(editor, editor.GetOffsetByPositionRaw(line, col), editor.GetOffsetByPositionRaw(endLine, endCol))
}

func GetRange(editor *memedit.MemEditor, token CanStartStopToken) *memedit.Range {
	if utils.IsNil(token) {
		return nil
	}
	startToken := token.GetStart()
	endToken := token.GetStop()
	if startToken == nil || endToken == nil {
		return nil
	}

	endLine, endColumn := GetEndPosition(endToken)
	return sourceSpan(editor, startToken.GetLine(), startToken.GetColumn()+1, endLine, endColumn+1)
}

func GetRangeWithCommonTokenLoc(editor *memedit.MemEditor, loc CommonTokenLoc) *memedit.Range {
	return sourceSpan(editor, loc.startLine+1, loc.startCol+1, loc.endLine+1, loc.endCol+1)
}

func GetRangesByText(editor *memedit.MemEditor, searchText string) []*memedit.Range {
	if editor == nil || searchText == "" {
		return nil
	}
	var ranges []*memedit.Range
	editor.FindStringRange(searchText, func(rangeIf *memedit.Range) error {
		ranges = append(ranges, rangeIf)
		return nil
	})
	return ranges
}

func GetFirstRangeByText(editor *memedit.MemEditor, searchText string) *memedit.Range {
	if editor == nil {
		return nil
	}
	indices := strings.Index(editor.GetSourceCode(), searchText)
	return editor.GetRangeByPosition(editor.GetPositionByOffset(indices), editor.GetPositionByOffset(indices+len(searchText)))
}

type Token struct {
	start antlr.Token
	end   antlr.Token
	text  string
}

func NewToken(node antlr.TerminalNode) *Token {
	return &Token{
		start: node.GetSymbol(),
		end:   node.GetSymbol(),
		text:  node.GetText(),
	}
}

func (t *Token) GetStart() antlr.Token {
	return t.start
}
func (t *Token) GetStop() antlr.Token {
	return t.end
}
func (t *Token) GetText() string {
	return t.text
}

var _ CanStartStopToken = (*Token)(nil)

type TextRangeToken struct {
	start antlr.Token
	end   antlr.Token
	text  string
}

func NewTextRangeToken(token CanStartStopToken) *TextRangeToken {
	if utils.IsNil(token) {
		return nil
	}
	text := token.GetText()
	return &TextRangeToken{
		start: antlr4util.SlimToken(token.GetStart()),
		end:   antlr4util.SlimToken(token.GetStop()),
		text:  text,
	}
}

func (t *TextRangeToken) GetStart() antlr.Token {
	if t == nil {
		return nil
	}
	return t.start
}

func (t *TextRangeToken) GetStop() antlr.Token {
	if t == nil {
		return nil
	}
	return t.end
}

func (t *TextRangeToken) GetText() string {
	if t == nil {
		return ""
	}
	return t.text
}

var _ CanStartStopToken = (*TextRangeToken)(nil)
