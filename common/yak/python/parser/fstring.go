package pythonparser

import (
	"unicode"

	"github.com/yaklang/antlr/v4"
)

// fStringToken keeps the frontend's STRING token representation while making
// the closing quote depend on the replacement-field nesting (PEP 701).
func (p *PythonLexerBase) fStringToken() antlr.Token {
	input := p.GetInputStream()
	scan := fStringScanner{input.LA}
	quote, raw := scan.prefix(1)
	if quote == 0 {
		return nil
	}
	end := scan.literal(quote, true, raw, 0)
	if end == 0 {
		return nil // Let the ordinary lexer handle malformed or legacy tokens.
	}

	start, line, column := input.Index(), p.GetLine(), p.GetCharPositionInLine()
	for i := 1; i < end; i++ {
		p.Interpreter.Consume(input)
	}
	token := p.GetTokenFactory().Create(p.GetTokenSourceCharStreamPair(), PythonLexerSTRING,
		"", antlr.TokenDefaultChannel, start, input.Index()-1, line, column)
	p.lastToken = token
	return token
}

// All indices are rune offsets relative to the current lexer position, with
// the same one-based convention as CharStream.LA. Zero reports no match.
type fStringScanner struct {
	at func(int) int
}

func (s fStringScanner) prefix(i int) (quote int, raw bool) {
	switch s.at(i) {
	case 'f', 'F':
		i++
		if s.at(i) == 'r' || s.at(i) == 'R' {
			i++
			raw = true
		}
	case 'r', 'R':
		if s.at(i+1) != 'f' && s.at(i+1) != 'F' {
			return 0, false
		}
		i += 2
		raw = true
	default:
		return 0, false
	}
	if s.at(i) != '\'' && s.at(i) != '"' {
		return 0, false
	}
	return i, raw
}

func (s fStringScanner) literal(i int, formatted, raw bool, depth int) int {
	if depth >= 128 {
		return 0
	}
	quote := s.at(i)
	width := 1
	if s.at(i+1) == quote && s.at(i+2) == quote {
		width = 3
	}
	for i += width; ; i++ {
		switch c := s.at(i); c {
		case antlr.TokenEOF:
			return 0
		case '\r', '\n':
			if width == 1 {
				return 0
			}
		case quote:
			if width == 1 || (s.at(i+1) == quote && s.at(i+2) == quote) {
				return i + width
			}
		case '\\':
			switch next := s.at(i + 1); {
			case next == antlr.TokenEOF:
				return 0
			case formatted && (next == '{' || next == '}'):
				// A backslash before a brace leaves the brace structural.
			case formatted && !raw && next == 'N' && s.at(i+2) == '{':
				i += 3
				for s.at(i) != '}' {
					if s.at(i) == antlr.TokenEOF || s.at(i) == '\n' {
						return 0
					}
					i++
				}
			default:
				i++
				if next == '\r' && s.at(i+1) == '\n' {
					i++
				}
			}
		case '{', '}':
			if !formatted {
				continue
			}
			if s.at(i+1) == c {
				i++
			} else if c == '{' {
				end := s.field(i+1, quote, width, depth+1)
				if end == 0 {
					return 0
				}
				i = end - 1
			} else {
				return 0
			}
		}
	}
}

func (s fStringScanner) field(i, quote, width, depth int) int {
	if depth >= 128 {
		return 0
	}
	var brackets []int
	inName := false
	for ; ; i++ {
		c := s.at(i)
		if !inName {
			if nested, raw := s.prefix(i); nested != 0 {
				end := s.literal(nested, true, raw, depth+1)
				if end == 0 {
					return 0
				}
				i = end - 1
				continue
			}
		}
		inName = c == '_' || unicode.IsLetter(rune(c)) || unicode.IsNumber(rune(c)) || unicode.IsMark(rune(c))
		switch c {
		case antlr.TokenEOF:
			return 0
		case '#':
			for s.at(i+1) != antlr.TokenEOF && s.at(i+1) != '\n' && s.at(i+1) != '\r' {
				i++
			}
		case '\'', '"':
			end := s.literal(i, false, false, depth)
			if end == 0 {
				return 0
			}
			i = end - 1
		case '(', '[', '{':
			brackets = append(brackets, c)
		case ')', ']', '}':
			if len(brackets) == 0 {
				if c == '}' {
					return i + 1
				}
				return 0
			}
			if open := brackets[len(brackets)-1]; (c == ')' && open != '(') ||
				(c == ']' && open != '[') || (c == '}' && open != '{') {
				return 0
			}
			brackets = brackets[:len(brackets)-1]
		case ':':
			if len(brackets) == 0 {
				return s.formatSpec(i+1, quote, width, depth)
			}
		}
	}
}

func (s fStringScanner) formatSpec(i, quote, width, depth int) int {
	for ; ; i++ {
		switch s.at(i) {
		case antlr.TokenEOF:
			return 0
		case quote:
			if width == 1 || (s.at(i+1) == quote && s.at(i+2) == quote) {
				return 0
			}
		case '\\':
			if next := s.at(i + 1); next == quote || next == '\\' {
				i++
			}
		case '{':
			end := s.field(i+1, quote, width, depth+1)
			if end == 0 {
				return 0
			}
			i = end - 1
		case '}':
			return i + 1
		}
	}
}
