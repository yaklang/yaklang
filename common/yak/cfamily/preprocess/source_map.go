package preprocess

import "github.com/yaklang/antlr/v4"

// SourceMap stores just the changed spans, rather than a position per
// expanded character. All points and half-open offsets count runes.
type SourceMap []sourceSpan
type sourceSpan struct{ start, end, from, to sourcePoint }

// Decorate restores source coordinates after lexical extensions. Keep the
// lexer offsets and token text in the expanded stream so parser lookahead,
// adjacency checks and generated names still distinguish replacement tokens.
func (m SourceMap) Decorate(inner func(antlr.TokenSource) antlr.TokenSource) func(antlr.TokenSource) antlr.TokenSource {
	if len(m) == 0 {
		return inner
	}
	return func(src antlr.TokenSource) antlr.TokenSource {
		if inner != nil {
			src = inner(src)
		}
		return &mappedSource{TokenSource: src, remaining: m}
	}
}

type mappedSource struct {
	antlr.TokenSource
	remaining SourceMap
	previous  sourceSpan
}

func (s *mappedSource) NextToken() antlr.Token {
	t := s.TokenSource.NextToken()
	pos := t.GetStart()
	for len(s.remaining) > 0 && pos >= s.remaining[0].to.offset {
		s.previous = s.remaining[0]
		s.remaining = s.remaining[1:]
	}
	if len(s.remaining) > 0 && pos >= s.remaining[0].from.offset {
		m := s.remaining[0]
		return &expansionToken{&positionToken{t, m.start.line, m.start.col}, m.end.line, m.end.col}
	}
	prev := s.previous
	start := sourcePoint{pos, t.GetLine(), t.GetColumn()}
	origin := start.shifted(prev.to, prev.end)
	line, col := origin.line, origin.col
	// A single token (for example an identifier) can cross several
	// spliced lines. Its end must then be translated independently.
	for len(s.remaining) > 0 && t.GetStop() >= s.remaining[0].from.offset && s.remaining[0].from == s.remaining[0].to {
		s.previous = s.remaining[0]
		s.remaining = s.remaining[1:]
	}
	if prev != s.previous {
		end := start
		end.advance(t.GetText())
		end = end.shifted(s.previous.to, s.previous.end)
		return &expansionToken{&positionToken{t, line, col}, end.line, end.col}
	}
	if line == t.GetLine() && col == t.GetColumn() {
		return t
	}
	return &positionToken{t, line, col}
}

type positionToken struct {
	antlr.Token
	line, col int
}

func (t *positionToken) GetLine() int   { return t.line }
func (t *positionToken) GetColumn() int { return t.col }
func (t *positionToken) Slim() {
	if slim, ok := t.Token.(interface{ Slim() }); ok {
		slim.Slim()
	}
}

type expansionToken struct {
	*positionToken
	endLine, endCol int
}

func (t *expansionToken) SourceEndPosition() (int, int) { return t.endLine, t.endCol }
