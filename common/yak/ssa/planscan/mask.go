package planscan

import (
	"bytes"
	"strings"
)

// CommentFamily selects the comment and string syntax understood by the
// shared masking pass.
type CommentFamily uint8

const (
	// CommentFamilyC covers C-style line/block comments and quoted strings.
	// It is used by Go, Java, Kotlin, Scala, Rust, C#, C/C++, TS/JS, PHP and Yak.
	CommentFamilyC CommentFamily = iota
	// CommentFamilyHash covers # line comments and Python/Bash strings.
	CommentFamilyHash
	// CommentFamilyLua covers Lua -- comments and long-bracket strings.
	CommentFamilyLua
)

// MaskConfig adjusts the syntax details of one language family.
type MaskConfig struct {
	// NestedBlockComments enables nested /* ... */ comments (Rust/Scala/Kotlin).
	NestedBlockComments bool
	// KeepBackticks treats backtick-delimited text as identifier code instead
	// of a string literal (Kotlin/Scala). It is false for Go/JS/PHP/Yak where
	// backticks delimit strings.
	KeepBackticks bool
	// HashComments treats # to end of line as a comment inside CommentFamilyC
	// (PHP).
	HashComments bool
	// HashBoundaryOnly only treats # as a comment at a line/command boundary
	// (Bash); Python uses false.
	HashBoundaryOnly bool
	// BashHeredoc enables simplified heredoc body skipping for Bash.
	BashHeredoc bool
	// RustLifetimes prevents Rust lifetime tokens ('a, 'static) from being
	// mistaken for single-quoted strings.
	RustLifetimes bool
	// SwiftRawStrings treats Swift #"..."# and #"""..."""# literals as string
	// literals.
	SwiftRawStrings bool
	// SingleLineHashStopsAtBoundary is an alias kept internal-free; see
	// HashBoundaryOnly.
}

// MaskComments replaces comment bytes with spaces while preserving byte
// offsets and newlines. String literals stay untouched. If no comment exists,
// src itself is returned without allocating.
func MaskComments(src []byte, family CommentFamily, cfg ...MaskConfig) []byte {
	return maskInto(src, family, firstConfig(cfg), false, nil, false)
}

// MaskCommentsAndStrings replaces both comments and string literal bytes with
// spaces, preserving offsets and newlines. It is the standard code-mask used
// to reject matches that begin inside a comment or string.
func MaskCommentsAndStrings(src []byte, family CommentFamily, cfg ...MaskConfig) []byte {
	return maskInto(src, family, firstConfig(cfg), true, nil, false)
}

// MaskCode is an alias for MaskCommentsAndStrings.
func MaskCode(src []byte, family CommentFamily, cfg ...MaskConfig) []byte {
	return MaskCommentsAndStrings(src, family, cfg...)
}

func firstConfig(cfg []MaskConfig) MaskConfig {
	if len(cfg) > 0 {
		return cfg[0]
	}
	return MaskConfig{}
}

type maskedBuffer struct {
	out     []byte
	orig    []byte
	changed bool
}

func (b *maskedBuffer) blank(start, end int) {
	if start >= end || start >= len(b.orig) {
		return
	}
	if end > len(b.orig) {
		end = len(b.orig)
	}
	if b.out == nil {
		b.out = make([]byte, len(b.orig))
		copy(b.out, b.orig)
	}
	b.changed = true
	for i := start; i < end; i++ {
		switch b.out[i] {
		case '\n', '\r':
		default:
			b.out[i] = ' '
		}
	}
}

func (b *maskedBuffer) result() []byte {
	if b.changed {
		return b.out
	}
	return b.orig
}

// maskInto implements the single-pass masking scanner. When maskStrings is
// false, string ranges are still recognized and skipped so comment markers
// inside strings cannot start comments; only strings are left intact in the
// output. The destination slice can be passed to reuse capacity but callers
// must not rely on the return aliasing it when no change was needed.
func maskInto(src []byte, family CommentFamily, cfg MaskConfig, maskStrings bool, reuse []byte, reuseOwned bool) []byte {
	if len(src) == 0 {
		return src
	}
	if !reuseOwned {
		reuse = nil
	}
	buf := &maskedBuffer{orig: src}
	if cap(reuse) >= len(src) && !(len(reuse) > 0 && &reuse[0] == &src[0]) {
		buf.out = reuse[:len(src)]
		copy(buf.out, src)
	}
	reuse = reuse[:0]
	switch family {
	case CommentFamilyC:
		maskC(src, cfg, maskStrings, buf)
	case CommentFamilyHash:
		maskHash(src, cfg, maskStrings, buf)
	case CommentFamilyLua:
		maskLua(src, cfg, maskStrings, buf)
	}
	return buf.result()
}

func isIdentByte(c byte) bool {
	return c == '_' || c == '$' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c >= 0x80
}

func lineEnd(src []byte, i int) int {
	for i < len(src) && src[i] != '\n' {
		i++
	}
	return i
}

func blockCommentEnd(src []byte, start int, nested bool) int {
	depth := 1
	i := start + 2
	for i < len(src) {
		if i+1 < len(src) && src[i] == '/' && src[i+1] == '*' {
			if nested {
				depth++
			}
			i += 2
			continue
		}
		if i+1 < len(src) && src[i] == '*' && src[i+1] == '/' {
			depth--
			i += 2
			if depth <= 0 {
				return i
			}
			continue
		}
		i++
	}
	return len(src)
}

// scanQuoted returns the byte after the closing quote. It honors backslash
// escapes and optionally stops at a newline for unterminated single-line
// literals. end is len(src) when unterminated.
func scanQuoted(src []byte, i int, quote byte, allowNewline bool) int {
	if i >= len(src) || src[i] != quote {
		return i
	}
	i++
	for i < len(src) {
		c := src[i]
		if c == '\\' {
			i += 2
			continue
		}
		if c == quote {
			return i + 1
		}
		if c == '\n' && !allowNewline {
			return i
		}
		i++
	}
	return len(src)
}

func scanTripleQuoted(src []byte, i int, quote byte) int {
	// i points at the first of three quote bytes.
	i += 3
	for i+2 < len(src) {
		if src[i] == quote && src[i+1] == quote && src[i+2] == quote {
			return i + 3
		}
		i++
	}
	return len(src)
}

// scanSingleQuotedC handles char/string literals in C-family languages while
// avoiding Rust-style lifetimes. It returns 0 when the quote does not begin a
// string literal.
func scanSingleQuotedC(src []byte, i int, rustLifetimes bool) int {
	if i >= len(src) || src[i] != '\'' {
		return 0
	}
	if i+1 >= len(src) {
		return i + 1
	}
	if rustLifetimes {
		if src[i+1] == '\\' {
			return scanQuoted(src, i, '\'', false)
		}
		j := i + 1
		for j < len(src) && isIdentByte(src[j]) && src[j] < 0x80 {
			j++
		}
		if j > i+1 {
			if j < len(src) && src[j] == '\'' {
				return j + 1
			}
			// A lifetime such as 'a or 'static.
			return 0
		}
	}
	return scanQuoted(src, i, '\'', false)
}

// rustRawStringEnd recognizes r"...", r#"..."#, b"..." and br#"..."# raw byte
// strings starting at i. It returns the byte after the terminator and true.
func rustRawStringEnd(src []byte, i int) (int, bool) {
	if i >= len(src) || (src[i] != 'r' && src[i] != 'b') {
		return i, false
	}
	if i > 0 && isIdentByte(src[i-1]) {
		return i, false
	}
	j := i
	if src[j] == 'b' {
		j++
		if j >= len(src) || src[j] != 'r' {
			return i, false
		}
	}
	if src[j] != 'r' {
		return i, false
	}
	j++
	hashes := 0
	for j < len(src) && src[j] == '#' {
		hashes++
		j++
	}
	if j >= len(src) || src[j] != '"' {
		return i, false
	}
	j++
	for j < len(src) {
		if src[j] == '"' {
			k := j + 1
			for n := 0; n < hashes && k < len(src) && src[k] == '#'; n++ {
				k++
			}
			if k == j+1+hashes {
				return k, true
			}
		}
		j++
	}
	return len(src), true
}

// cppRawStringEnd recognizes C++ raw string literals R"delim(...)delim".
func cppRawStringEnd(src []byte, i int) (int, bool) {
	if i+1 >= len(src) || src[i] != 'R' || src[i+1] != '"' {
		return i, false
	}
	j := i + 2
	delimStart := j
	for j < len(src) && src[j] != '(' && src[j] != '\n' && src[j] != ')' && j-delimStart < 16 {
		j++
	}
	if j >= len(src) || src[j] != '(' {
		return i, false
	}
	delim := src[delimStart:j]
	close := make([]byte, 0, len(delim)+2)
	close = append(close, ')')
	close = append(close, delim...)
	close = append(close, '"')
	body := j + 1
	if rel := bytes.Index(src[body:], close); rel >= 0 {
		return body + rel + len(close), true
	}
	return len(src), true
}

// csharpVerbatimEnd recognizes @"..." / @$"..." / $@"..." strings where ""
// escapes a quote.
func csharpVerbatimEnd(src []byte, i int) (int, bool) {
	j := i
	hasAt := false
	for j < len(src) && (src[j] == '@' || src[j] == '$') {
		if src[j] == '@' {
			hasAt = true
		}
		j++
	}
	if !hasAt || j >= len(src) || src[j] != '"' {
		return i, false
	}
	j++
	for j < len(src) {
		if src[j] == '"' {
			if j+1 < len(src) && src[j+1] == '"' {
				j += 2
				continue
			}
			return j + 1, true
		}
		j++
	}
	return len(src), true
}

func luaLongBracketOpen(src []byte, i int) (eq int, ok bool) {
	if i >= len(src) || src[i] != '[' {
		return 0, false
	}
	j := i + 1
	for j < len(src) && src[j] == '=' {
		j++
	}
	if j < len(src) && src[j] == '[' {
		return j - i - 1, true
	}
	return 0, false
}

func luaLongBracketEnd(src []byte, i int) (int, bool) {
	eq, ok := luaLongBracketOpen(src, i)
	if !ok {
		return i, false
	}
	start := i + eq + 2
	close := []byte("]" + strings.Repeat("=", eq) + "]")
	if rel := bytes.Index(src[start:], close); rel >= 0 {
		return start + rel + len(close), true
	}
	return len(src), true
}

func hashAtBoundary(src []byte, i int) bool {
	if i == 0 {
		return true
	}
	switch src[i-1] {
	case ' ', '\t', '\r', '\n', ';', '&', '|':
		return true
	}
	return false
}

// bashHeredocEnd detects a heredoc starting at the << operator at i and returns
// the byte after the terminator line. The returned ok is false when the input
// does not contain a recognizable heredoc.
func bashHeredocEnd(src []byte, i int) (int, bool) {
	if i+1 >= len(src) || src[i] != '<' || src[i+1] != '<' {
		return i, false
	}
	if (i > 0 && src[i-1] == '<') || (i+2 < len(src) && src[i+2] == '<') {
		return i, false // here-string <<< or shift token, not a heredoc
	}
	j := i + 2
	if j < len(src) && src[j] == '-' {
		j++
	}
	for j < len(src) && (src[j] == ' ' || src[j] == '\t') {
		j++
	}
	if j >= len(src) || src[j] == '\n' {
		return i, false
	}
	// Read the delimiter word up to whitespace/newline; strip shell quotes.
	start := j
	for j < len(src) && src[j] != '\n' && src[j] != ' ' && src[j] != '\t' && src[j] != ';' && src[j] != '&' && src[j] != '|' {
		j++
	}
	delim := strings.Trim(string(src[start:j]), "'\"")
	if delim == "" {
		return i, false
	}
	bodyStart := lineEnd(src, j)
	if bodyStart < len(src) {
		bodyStart++
	}
	line := bodyStart
	for line < len(src) {
		end := lineEnd(src, line)
		if strings.TrimSpace(string(src[line:end])) == delim {
			if end < len(src) {
				return end + 1, true
			}
			return end, true
		}
		if end >= len(src) {
			return len(src), true
		}
		line = end + 1
	}
	return len(src), true
}

// swiftRawStringEnd recognizes Swift #"..."# and #"""..."""# raw strings.
func swiftRawStringEnd(src []byte, i int) (int, bool) {
	if i >= len(src) || src[i] != '#' {
		return i, false
	}
	j := i
	hashes := 0
	for j < len(src) && src[j] == '#' {
		hashes++
		j++
	}
	if j >= len(src) || src[j] != '"' {
		return i, false
	}
	if j+2 < len(src) && src[j+1] == '"' && src[j+2] == '"' {
		j += 3
		for j < len(src) {
			if src[j] == '"' && j+2 < len(src) && src[j+1] == '"' && src[j+2] == '"' {
				k := j + 3
				n := 0
				for k < len(src) && src[k] == '#' && n < hashes {
					k++
					n++
				}
				if n == hashes {
					return k, true
				}
			}
			j++
		}
		return len(src), true
	}
	j++
	for j < len(src) {
		if src[j] == '"' {
			k := j + 1
			n := 0
			for k < len(src) && src[k] == '#' && n < hashes {
				k++
				n++
			}
			if n == hashes {
				return k, true
			}
		}
		j++
	}
	return len(src), true
}

func maskC(src []byte, cfg MaskConfig, maskStrings bool, buf *maskedBuffer) {
	for i := 0; i < len(src); {
		c := src[i]
		if c == '/' && i+1 < len(src) {
			if src[i+1] == '/' {
				end := lineEnd(src, i+2)
				buf.blank(i, end)
				i = end
				continue
			}
			if src[i+1] == '*' {
				end := blockCommentEnd(src, i, cfg.NestedBlockComments)
				buf.blank(i, end)
				i = end
				continue
			}
		}
		if cfg.SwiftRawStrings && c == '#' {
			if end, ok := swiftRawStringEnd(src, i); ok {
				if maskStrings {
					buf.blank(i, end)
				}
				i = end
				continue
			}
		}
		if cfg.HashComments && c == '#' {
			end := lineEnd(src, i+1)
			buf.blank(i, end)
			i = end
			continue
		}
		if c == '"' {
			var end int
			if i+2 < len(src) && src[i+1] == '"' && src[i+2] == '"' {
				end = scanTripleQuoted(src, i, '"')
			} else {
				end = scanQuoted(src, i, '"', false)
			}
			if maskStrings {
				buf.blank(i, end)
			}
			i = end
			continue
		}
		if c == '\'' {
			end := scanSingleQuotedC(src, i, cfg.RustLifetimes)
			if end > i {
				if maskStrings {
					buf.blank(i, end)
				}
				i = end
				continue
			}
			i++
			continue
		}
		if c == '`' {
			if cfg.KeepBackticks {
				end := scanQuoted(src, i, '`', true)
				if end <= i {
					end = i + 1
				}
				i = end
				continue
			}
			end := scanQuoted(src, i, '`', true)
			if maskStrings {
				buf.blank(i, end)
			}
			i = end
			continue
		}
		if c == '@' || c == '$' {
			if end, ok := csharpVerbatimEnd(src, i); ok {
				if maskStrings {
					buf.blank(i, end)
				}
				i = end
				continue
			}
		}
		if c == 'r' || c == 'b' {
			if end, ok := rustRawStringEnd(src, i); ok {
				if maskStrings {
					buf.blank(i, end)
				}
				i = end
				continue
			}
		}
		if c == 'R' && i+1 < len(src) && src[i+1] == '"' {
			if end, ok := cppRawStringEnd(src, i); ok {
				if maskStrings {
					buf.blank(i, end)
				}
				i = end
				continue
			}
		}
		i++
	}
}

func bashDoubleParenEnd(src []byte, i int) (int, bool) {
	if i+1 >= len(src) || src[i] != '(' || src[i+1] != '(' {
		return i, false
	}
	depth := 2
	j := i + 2
	for j < len(src) && depth > 0 {
		switch src[j] {
		case '(':
			depth++
		case ')':
			depth--
		}
		j++
	}
	if depth != 0 {
		return i, false
	}
	return j, true
}

func maskHash(src []byte, cfg MaskConfig, maskStrings bool, buf *maskedBuffer) {
	for i := 0; i < len(src); {
		c := src[i]
		if cfg.BashHeredoc {
			// Arithmetic expansions/commands may contain << operators; skip
			// them so they are not mistaken for heredoc introductions.
			if c == '$' && i+2 < len(src) && src[i+1] == '(' && src[i+2] == '(' {
				if end, ok := bashDoubleParenEnd(src, i+1); ok {
					i = end
					continue
				}
			}
			if c == '(' && i+1 < len(src) && src[i+1] == '(' {
				if end, ok := bashDoubleParenEnd(src, i); ok {
					i = end
					continue
				}
			}
		}
		if c == '#' && (!cfg.HashBoundaryOnly || hashAtBoundary(src, i)) {
			end := lineEnd(src, i+1)
			buf.blank(i, end)
			i = end
			continue
		}
		if cfg.BashHeredoc && c == '<' && i+1 < len(src) && src[i+1] == '<' {
			if end, ok := bashHeredocEnd(src, i); ok {
				// Blank the heredoc body for comment scanning too, so a body
				// containing "# source ..." cannot be read as a shell command.
				buf.blank(i, end)
				i = end
				continue
			}
		}
		if c == '"' || c == '\'' {
			var end int
			if c == '"' && i+2 < len(src) && src[i+1] == '"' && src[i+2] == '"' {
				end = scanTripleQuoted(src, i, '"')
			} else if c == '\'' && i+2 < len(src) && src[i+1] == '\'' && src[i+2] == '\'' {
				end = scanTripleQuoted(src, i, '\'')
			} else {
				end = scanQuoted(src, i, c, false)
			}
			if maskStrings {
				buf.blank(i, end)
			}
			i = end
			continue
		}
		i++
	}
}

func maskLua(src []byte, cfg MaskConfig, maskStrings bool, buf *maskedBuffer) {
	for i := 0; i < len(src); {
		c := src[i]
		if c == '-' && i+1 < len(src) && src[i+1] == '-' {
			if _, ok := luaLongBracketOpen(src, i+2); ok {
				end, _ := luaLongBracketEnd(src, i+2)
				buf.blank(i, end)
				i = end
				continue
			}
			end := lineEnd(src, i+2)
			buf.blank(i, end)
			i = end
			continue
		}
		if c == '[' {
			if end, ok := luaLongBracketEnd(src, i); ok {
				if maskStrings {
					buf.blank(i, end)
				}
				i = end
				continue
			}
		}
		if c == '"' || c == '\'' {
			end := scanQuoted(src, i, c, false)
			if maskStrings {
				buf.blank(i, end)
			}
			i = end
			continue
		}
		i++
	}
}
