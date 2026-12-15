package csharpparser

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yaklang/antlr/v4"
)

const rawNewlines = "\r\n\u0085\u2028\u2029"

// ConsumeRawString starts just after the first three quotes. Delimiter
// length is unbounded. Consume through the simulator to preserve source
// offsets and line numbers for subsequent tokens.
func (l *CSharpLexerBase) ConsumeRawString() {
	input := l.GetInputStream()
	take := func() { l.Interpreter.Consume(input) }
	fail := func(msg string) {
		l.GetErrorListenerDispatch().SyntaxError(l, nil, l.TokenStartLine, l.TokenStartColumn, msg, nil)
	}
	width := 3
	for input.LA(1) == '"' {
		take()
		width++
	}
	multiline, onlySpace := false, true
	for {
		ch := input.LA(1)
		if ch == antlr.TokenEOF {
			fail("unterminated raw string literal")
			return
		}
		if ch == '"' {
			n := 0
			for input.LA(1) == '"' {
				take()
				n++
			}
			if n >= width {
				if n != width {
					fail("excess quotes in raw string delimiter")
					return
				}
				if multiline {
					if _, ok := RawStringValue(l.GetText()); !ok {
						fail("invalid multiline raw string indentation or delimiter")
						return
					}
				}
				if (input.LA(1) == 'u' || input.LA(1) == 'U') && input.LA(2) == '8' {
					take()
					take()
				}
				return
			}
			onlySpace = false
			continue
		}
		if !multiline {
			if strings.ContainsRune(rawNewlines, rune(ch)) {
				if !onlySpace {
					fail("newline in single-line raw string literal")
					return
				}
				multiline = true
			} else if !unicode.IsSpace(rune(ch)) {
				onlySpace = false
			}
		}
		take()
	}
}

func rawLine(text string) (line, ending, rest string) {
	i := strings.IndexAny(text, rawNewlines)
	if i < 0 {
		return text, "", ""
	}
	_, width := utf8.DecodeRuneInString(text[i:])
	j := i + width
	if text[i] == '\r' && j < len(text) && text[j] == '\n' {
		j++
	}
	return text[:i], text[i:j], text[j:]
}

// RawStringValue removes delimiter lines and the closing delimiter's
// exact whitespace prefix. Blank lines may end inside that prefix.
func RawStringValue(text string) (string, bool) {
	width := len(text) - len(strings.TrimLeft(text, "\""))
	if width < 3 || len(text) < 2*width || !strings.HasSuffix(text, text[:width]) {
		return "", false
	}
	body := text[width : len(text)-width]
	first, nl, content := rawLine(body)
	if nl == "" {
		return body, true
	}
	if strings.TrimSpace(first) != "" {
		return "", false
	}
	marginStart := strings.LastIndexAny(content, rawNewlines)
	if marginStart < 0 {
		return "", false
	}
	_, _, margin := rawLine(content[marginStart:])
	if strings.TrimSpace(margin) != "" {
		return "", false
	}
	var value strings.Builder
	for {
		line, ending, rest := rawLine(content)
		if strings.HasPrefix(line, margin) {
			value.WriteString(line[len(margin):])
		} else if !strings.HasPrefix(margin, line) {
			return "", false
		}
		if rest == margin {
			return value.String(), true
		}
		value.WriteString(ending)
		content = rest
	}
}
