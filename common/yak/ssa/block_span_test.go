package ssa

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/utils/memedit"
)

func TestBlockSpanOwnsSourcePositions(t *testing.T) {
	for _, sample := range []string{"first; last", "a\nb\nc", "一行\n二行\n三行"} {
		t.Run(sample, func(t *testing.T) {
			e := memedit.NewMemEditor("begin " + sample + " end")
			full := e.GetFullRange()
			size := len([]rune(sample))
			first := e.GetRangeOffset(6, 7)
			last := e.GetRangeOffset(6+size-1, 6+size)
			f := &Function{}
			f.SetRange(full)
			block := &BasicBlock{}
			block.SetRange(full)
			sibling := &BasicBlock{}
			sibling.SetRange(full)
			builder := &FunctionBuilder{Function: f, CurrentBlock: block, CurrentRange: first}
			builder.AppendBlockRange()
			require.Equal(t, full.GetEndOffset(), e.GetOffsetByPosition(full.GetEnd()))
			require.Equal(t, "begin "+sample+" end", sibling.GetRange().GetText())
			require.Equal(t, first.GetText(), block.GetRange().GetText())
			builder.CurrentRange = last
			builder.AppendBlockRange()
			got := block.GetRange()
			require.Equal(t, sample, got.GetText())
			require.Equal(t, 6, got.GetStartOffset())
			require.Equal(t, 6+size, got.GetEndOffset())
			require.Equal(t, got.GetEndOffset(), e.GetOffsetByPosition(got.GetEnd()))
			require.Equal(t, 7, e.GetOffsetByPosition(first.GetEnd()))
			builder.CurrentRange = first
			builder.AppendBlockRange()
			require.Equal(t, sample, block.GetRange().GetText())
			builder.CurrentRange = memedit.NewMemEditor("other input").GetFullRange()
			builder.AppendBlockRange()
			require.Equal(t, sample, block.GetRange().GetText())
		})
	}
}

type spanToken struct {
	antlr.Token
	line, col int
	text      string
}

func (t spanToken) GetLine() int    { return t.line }
func (t spanToken) GetColumn() int  { return t.col }
func (t spanToken) GetText() string { return t.text }

func TestPositionFastPath(t *testing.T) {
	for _, text := range []string{"", "a", "A\n", "aa\nb", "a\nb\nc", "世", "a\n🍵", "abc\r\ndef"} {
		tok := spanToken{nil, 2, 1, text}
		line, col := GetEndPosition(tok)
		parts := strings.Split(text, "\n")
		want := len([]rune(parts[len(parts)-1]))
		if len(parts) == 1 {
			want += tok.col
		}
		require.Equal(t, 2+len(parts)-1, line)
		require.Equal(t, want, col)
	}
	for _, e := range []*memedit.MemEditor{nil, memedit.NewMemEditor("aa\nbcd\n你好"), memedit.NewMemEditor("x\r\ny\n")} {
		for _, p := range [][4]int{{0, 0, 0, 1}, {2, 3, 0, 0}, {0, 0, 1, 2}, {1, 99, 100, 78}, {-1, 0, 0, 0}, {2, 1, 2, 2}} {
			a, b := memedit.NewPosition(p[0]+1, p[1]+1), memedit.NewPosition(p[2]+1, p[3]+1)
			ref := e.GetRangeByPosition(a, b)
			got := GetRangeWithCommonTokenLoc(e, NewCommonTokenLoc("", p[0], p[1], p[2], p[3]))
			require.Equal(t, ref, got)
		}
	}
}

func BenchmarkAppendBlockSpan(b *testing.B) {
	for _, size := range []int{64, 512, 2048} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			e := memedit.NewMemEditor(strings.Repeat("value = calculate(value);\n", size))
			stmts := make([]*memedit.Range, size)
			for i := range stmts {
				stmts[i] = e.GetRangeOffset(i*26, i*26+25)
			}
			builder := &FunctionBuilder{Function: &Function{}, CurrentBlock: &BasicBlock{}}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				full := e.GetFullRange()
				builder.Function.SetRange(full)
				builder.CurrentBlock.SetRange(full)
				for _, s := range stmts {
					builder.CurrentRange = s
					builder.AppendBlockRange()
				}
			}
		})
	}
}
