package memedit

import (
	"fmt"

	"github.com/yaklang/yaklang/common/log"
)

type Position struct {
	line   int
	column int
}

func NewPosition(line, column int) *Position {
	return &Position{line: line, column: column}
}

func (p *Position) GetLine() int {
	if p == nil {
		return 0
	}
	return p.line
}

func (p *Position) GetColumn() int {
	if p == nil {
		return 0
	}
	return p.column
}

func (p *Position) String() string {
	if p == nil {
		return "0:0"
	}
	return fmt.Sprintf("%d:%d", p.line, p.column)
}

func (p *Position) SetLine(line int) {
	if p == nil {
		return
	}
	p.line = line
}

func (p *Position) SetColumn(column int) {
	if p == nil {
		return
	}
	p.column = column
}

type Range struct {
	start       *Position
	startOffset int
	end         *Position
	endOffset   int
	editor      *MemEditor
	text        string
}

// Clone owns its positions and cached text, allowing the original range to
// be edited after the clone is published to a shared source-position index.
func (r *Range) Clone() *Range {
	clone := r.CloneOffsets()
	if clone != nil && clone.text == "" && clone.editor != nil {
		clone.text = clone.editor.rangeText(clone)
	}
	return clone
}

// CloneOffsets copies the positions without reading the editor's text. The
// clone keeps the editor pointer. Use it only while the source is immutable:
// a range published to every IR of a file must not copy the file's text, or
// each copy pins the whole source and the copies take O(N^2) memory.
func (r *Range) CloneOffsets() *Range {
	if r == nil {
		return nil
	}
	clone := *r
	var endpoints [2]Position
	if r.start != nil {
		endpoints[0] = *r.start
		clone.start = &endpoints[0]
	}
	if r.end != nil {
		endpoints[1] = *r.end
		clone.end = &endpoints[1]
	}
	return &clone
}

func NewRange(p1, p2 *Position) *Range {
	if p1 == nil || p2 == nil {
		log.Warn("NewRange called with nil position(s)")
		return nil
	}
	p1line := p1.GetLine()
	p2line := p2.GetLine()
	p1col := p1.GetColumn()
	p2col := p2.GetColumn()
	if p1line < p2line || (p1line == p2line && p1col < p2col) {
		return &Range{start: p1, end: p2}
	}
	return &Range{start: p2, end: p1}
}

func (r *Range) SetEditor(editor *MemEditor) {
	if r == nil {
		return
	}
	r.editor = editor
	if editor != nil && r.start != nil && r.end != nil {
		startOff, startErr := editor.GetOffsetByPositionWithError(r.start.GetLine(), r.start.GetColumn())
		endOff, endErr := editor.GetOffsetByPositionWithError(r.end.GetLine(), r.end.GetColumn())
		if startErr == nil && endErr == nil {
			r.startOffset, r.endOffset = ClampOffsetPair(editor, startOff, endOff)
		}
	}
}

// ClampOffsetPair clamps byte offsets to the editor content bounds.
func ClampOffsetPair(editor *MemEditor, startOffset, endOffset int) (int, int) {
	if editor == nil {
		return startOffset, endOffset
	}
	maxOff := editor.CodeLength()
	if startOffset < 0 {
		startOffset = 0
	}
	if endOffset < 0 {
		endOffset = 0
	}
	if startOffset > maxOff {
		startOffset = maxOff
	}
	if endOffset > maxOff {
		endOffset = maxOff
	}
	if startOffset > endOffset {
		endOffset = startOffset
	}
	return startOffset, endOffset
}

// NewRangeFromOffsets builds a range from byte offsets without recomputing offsets from positions.
func NewRangeFromOffsets(editor *MemEditor, startOffset, endOffset int) *Range {
	if editor == nil {
		return nil
	}
	startOffset, endOffset = ClampOffsetPair(editor, startOffset, endOffset)
	// Endpoints are independently mutable, but share one allocation. Keep them
	// separate from Range so a retained Position cannot pin the editor.
	var endpoints [2]Position
	endpoints[0], _ = editor.positionByOffset(startOffset)
	endpoints[1], _ = editor.positionByOffset(endOffset)
	r := NewRange(&endpoints[0], &endpoints[1])
	if r == nil {
		return nil
	}
	r.editor = editor
	r.startOffset = startOffset
	r.endOffset = endOffset
	return r
}

func (r *Range) GetEditor() *MemEditor {
	if r == nil {
		return nil
	}
	return r.editor
}

func (r *Range) GetStart() *Position {
	if r == nil {
		return nil
	}
	return r.start
}

func (r *Range) GetStartOffset() int {
	if r == nil {
		return 0
	}
	return r.startOffset
}

func (r *Range) GetEnd() *Position {
	if r == nil {
		return nil
	}
	return r.end
}

func (r *Range) GetEndOffset() int {
	if r == nil {
		return 0
	}
	return r.endOffset
}

func (p *Range) GetTextContext(n int) string {
	if p == nil || p.editor == nil {
		log.Warn("range or range.editor is nil")
		return ""
	}
	result, err := p.editor.GetContextAroundRange(p.GetStart(), p.GetEnd(), n)
	if err != nil {
		log.Warnf("editor.GetContextAroundRange(start, end, %v) failed: %v", n, err)
		return ""
	}
	return result
}

func (p *Range) GetText() string {
	if p == nil {
		return ""
	}
	if p.text != "" {
		return p.text
	}
	if p.editor == nil {
		log.Warn("range.editor is nil")
		return ""
	}
	text := p.editor.rangeText(p)
	if text != "" {
		p.text = text
	}
	return text
}

func (r *Range) Len() int {
	if r == nil {
		return 0
	}
	return r.endOffset - r.startOffset + 1
}

func (r *Range) Add(end *Range) {
	if r == nil || end == nil {
		log.Warn("range or end range is nil")
		return
	}
	if r.editor == nil {
		log.Warn("range.editor is nil")
		return
	}
	r.end = end.GetEnd()
	r.text = r.editor.GetTextFromOffset(r.startOffset, r.endOffset)
}

func (p *Range) String() string {
	if p == nil || p.start == nil || p.end == nil {
		return "nil range"
	}
	return fmt.Sprintf(
		"%s - %s: %s",
		p.start, p.end, p.GetText(),
	)
}

func (p *Range) GetTextContextWithPrompt(n int, msg ...string) string {
	if p == nil || p.editor == nil {
		log.Warn("range or range.editor is nil")
		return ""
	}
	return p.editor.GetTextContextWithPrompt(p, n, msg...)
}

func (p *Range) GetWordText() string {
	if p == nil || p.editor == nil {
		log.Warn("range or range.editor is nil")
		return ""
	}
	return p.editor.GetWordTextFromRange(p)
}
