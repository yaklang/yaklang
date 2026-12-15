package phpparser

import (
	"math"
	"reflect"
	"strconv"
	"strings"
	"unicode/utf8"
	"unsafe"

	"github.com/yaklang/antlr/v4"
)

type PHPLexerBase struct {
	*antlr.BaseLexer

	Interpreter     *antlr.LexerATNSimulator
	RuleNames       []string
	LiteralNames    []string
	SymbolicNames   []string
	GrammarFileName string

	// inline
	_scriptTag     bool
	_styleTag      bool
	_phpScript     bool
	interpolation  []int
	_htmlNameText  string
	_prevTokenType int

	documents      []docLabel
	_astTags       bool
	_isVariable    bool
	_lastTokenType int
	_lastTokenText string
}

func reflectGetInt(i any, field string) (finalRet int) {
	defer func() {
		if err := recover(); err != nil {
			finalRet = -1
		}
	}()
	v := reflect.ValueOf(i)
	if ret := v.Type().Kind(); ret != reflect.Ptr && ret != reflect.Struct {
		return
	} else {
		if ret == reflect.Ptr {
			v = v.Elem()
		}
	}

	fieldR := v.FieldByName(field)
	if fieldR.IsValid() {
		finalRet = int(fieldR.Int())
	}
	return finalRet
}

func reflectSetInt(i any, field string, target int) {
	v := reflect.ValueOf(i)
	if ret := v.Type().Kind(); ret != reflect.Ptr && ret != reflect.Struct {
		return
	} else {
		if ret == reflect.Ptr {
			v = v.Elem()
		}
	}

	fieldR := v.FieldByName(field)
	if fieldR.IsValid() {
		ptr := unsafe.Pointer(fieldR.UnsafeAddr())
		ptrInt := (*int)(ptr)
		*ptrInt = target
	}
}

func (p *PHPLexerBase) NextToken() antlr.Token {
	if p.BaseLexer.Interpreter == nil {
		p.BaseLexer.Interpreter = p.Interpreter
	}
	token := p.BaseLexer.NextToken()
	if n := len(p.documents); n > 0 {
		switch token.GetTokenType() {
		case PHPLexerHereDocText, PHPLexerHereDocVariable, PHPLexerCurlyOpen:
			text := token.GetText()
			if p._lastTokenType == PHPLexerHereDocIdentifierBreak ||
				p._lastTokenType == PHPLexerHereDocText && (p._lastTokenText == "\n" || p._lastTokenText == "\r" || p._lastTokenText == "\r\n") {
				p.documents[n-1].observeLine(text, p.GetInputStream().LA(1))
			}
			if p.DocInterpolates() && strings.HasPrefix(text, `\u{`) {
				if _, ok := DocumentCodepoint(text); !ok {
					p.GetErrorListenerDispatch().SyntaxError(p, token, token.GetLine(), token.GetColumn(), "invalid codepoint in document string", nil)
				}
			}
		}
	}

	switch token.GetTokenType() {
	case PHPLexerPHPEnd, PHPLexerPHPEndSingleLineComment:
		if reflectGetInt(p.BaseLexer, "mode") == PHPLexerSingleLineCommentMode {
			// SingleLineCommentMode for such allowed syntax:
			// // <?php echo "Hello world"; // comment ?>
			p.PopMode()
		}
		p.PopMode()

		if token.GetText() == "</script>" {
			p._phpScript = false
			reflectSetInt(token, "tokenType", PHPLexerHtmlScriptClose)
		} else {
			switch p._prevTokenType {
			case PHPLexerSemiColon, PHPLexerColon, PHPLexerOpenCurlyBracket, PHPLexerCloseCurlyBracket:
				token = p.BaseLexer.NextToken()
				break
			default:
				reflectSetInt(token, "tokenType", PHPLexerSemiColon)
				token.SetText(";")
			}
		}
	case PHPLexerHtmlName:
		p._htmlNameText = token.GetText()
	case PHPLexerHtmlDoubleQuoteString:
		if token.GetText() == "php" && p._htmlNameText == "language" {
			p._phpScript = true
		}
	case PHPLexerHereDocIdentiferName:
		// A document expression can itself contain another document, even
		// with an identical label. Pop the matching label at its own end.
		name := token.GetText()
		p.documents = append(p.documents, docLabel{spaces: math.MaxInt, tabs: math.MaxInt, name: strings.Trim(name, "'\""), literal: strings.HasPrefix(name, "'")})
	case PHPLexerEndDoc:
		if n := len(p.documents); n > 0 {
			doc := p.documents[n-1]
			indent := strings.TrimSuffix(token.GetText(), doc.name)
			if indent != "" {
				width := doc.spaces
				if indent[0] == '\t' {
					width = doc.tabs
				}
				if len(indent) > width || strings.Trim(indent, indent[:1]) != "" {
					p.GetErrorListenerDispatch().SyntaxError(p, token, token.GetLine(), token.GetColumn(), "invalid indentation in document string", nil)
				}
			}
			p.documents = p.documents[:n-1]
		}
	case PHPLexerOpenCurlyBracket:
		if n := len(p.interpolation); n > 0 {
			p.interpolation[n-1]++
		}
	default:
		mode := reflectGetInt(p.BaseLexer, "mode")
		if mode == PHPLexerPHP {
			if reflectGetInt(p.BaseLexer, "channel") == antlr.TokenHiddenChannel {
				p._prevTokenType = token.GetTokenType()
			}
		}
	}
	p._lastTokenType = token.GetTokenType()
	p._lastTokenText = token.GetText()
	return token
}

type docLabel struct {
	name         string
	literal      bool
	spaces, tabs int
}

// The closing label determines the required indentation. Track the longest
// possible prefix for each kind of indentation without retaining each line.
// Blank lines may be shorter but must still use the same whitespace.
func (d *docLabel) observeLine(text string, next int) {
	if text == "" || text[0] == '\r' || text[0] == '\n' {
		return
	}
	spaces := len(text) - len(strings.TrimLeft(text, " "))
	tabs := len(text) - len(strings.TrimLeft(text, "\t"))
	blank := next == '\r' || next == '\n'
	if !blank || spaces < len(text) {
		d.spaces = min(d.spaces, spaces)
	}
	if !blank || tabs < len(text) {
		d.tabs = min(d.tabs, tabs)
	}
}

// DocumentCodepoint validates one PHP Unicode escape before lowering.
func DocumentCodepoint(raw string) (rune, bool) {
	if len(raw) < 5 || !strings.HasPrefix(raw, `\u{`) || raw[len(raw)-1] != '}' {
		return 0, false
	}
	n, err := strconv.ParseUint(raw[3:len(raw)-1], 16, 32)
	return rune(n), err == nil && n <= utf8.MaxRune
}

func (p *PHPLexerBase) DocInterpolates() bool {
	n := len(p.documents)
	return n > 0 && !p.documents[n-1].literal
}

// isNameStringRune reports whether r is a valid rune inside a PHP NameString
// (see PHPLexer.g4: [a-zA-Z_\u0080-\ufffe][a-zA-Z0-9_\u0080-\ufffe]*).
func isNameStringRune(r rune) bool {
	switch {
	case r >= 'a' && r <= 'z',
		r >= 'A' && r <= 'Z',
		r >= '0' && r <= '9',
		r == '_',
		r >= 0x0080 && r <= 0xfffe:
		return true
	}
	return false
}

// DocIsEnd is evaluated before consuming a text token. Only the
// beginning of a line can introduce a (possibly indented) closing label.
func (p *PHPLexerBase) DocIsEnd() bool {
	n := len(p.documents)
	if n == 0 || !p.IsNewLineOrStart(0) {
		return false
	}
	input := p.GetInputStream()
	pos := 1
	for input.LA(pos) == ' ' || input.LA(pos) == '\t' {
		pos++
	}
	for _, r := range p.documents[n-1].name {
		if input.LA(pos) != int(r) {
			return false
		}
		pos++
	}
	return !isNameStringRune(rune(input.LA(pos)))
}

func (p *PHPLexerBase) GetHeredocEnd(i string) string {
	return strings.TrimRight(strings.TrimSpace(i), ";,)]}")
}

func (p *PHPLexerBase) PushModeOnHtmlClose() {
	p.PopMode()
	if p._scriptTag {
		if !p._phpScript {
			p.PushMode(PHPLexerSCRIPT)
		} else {
			p.PushMode(PHPLexerPHP)
		}
		p._scriptTag = false
	} else if p._styleTag {
		p.PushMode(PHPLexerSTYLE)
		p._styleTag = false
	}
}

func (p *PHPLexerBase) PopModeOnCurlyBracketClose() {
	n := len(p.interpolation)
	if n == 0 {
		return
	}
	if p.interpolation[n-1] > 0 {
		p.interpolation[n-1]--
		return
	}
	p.interpolation = p.interpolation[:n-1]
	p.PopMode()
}
func (p *PHPLexerBase) SetInsideString() {
	p.interpolation = append(p.interpolation, 0)
}

func (p *PHPLexerBase) IsNewLineOrStart(i int) bool {
	laLeft1 := p.GetInputStream().LA(-1)
	return laLeft1 == '\n' || laLeft1 == '\r' || laLeft1 <= 0
}

func (p *PHPLexerBase) HasAspTags() bool {
	return p._astTags
}

func (p *PHPLexerBase) HasPhpScriptTag() bool {
	return p._phpScript
}

func (p *PHPLexerBase) ShouldPushHereDocMode(i int) bool {
	t := p.GetInputStream().LA(i)
	return t == '\r' || t == '\n'
}

func (p *PHPLexerBase) PushVariables() {
	p._isVariable = true
}

func (p *PHPLexerBase) IsVariables() bool {
	return p._isVariable
}
func (p *PHPLexerBase) PopVariables() {
	p._isVariable = false
}
func (p *PHPLexerBase) IsCurlyDollar(i int) bool {
	return p.GetInputStream().LA(i) == '$'
}

func (p *PHPLexerBase) IsCurlyDollarInterpolationOpen(i int) bool {
	return p.IsCurlyDollar(i) && !p.IsAfterEscapedDollarToken() && !p.IsPreviousDollarEscaped()
}

func (p *PHPLexerBase) IsComplexInterpolationCurlyOpen() bool {
	if p.GetInputStream().LA(-1) != '$' {
		return false
	}
	if p.IsAfterEscapedDollarToken() || p.IsPreviousDollarEscaped() {
		return false
	}

	la := p.GetInputStream().LA(1)
	switch la {
	case ' ', '\t', '\r', '\n', '{', '}', '$', '"', '\'', 0:
		return false
	default:
		return true
	}
}

func (p *PHPLexerBase) IsPreviousDollarEscaped() bool {
	backslashes := 0
	for offset := 2; p.GetInputStream().LA(-offset) == '\\'; offset++ {
		backslashes++
	}
	return backslashes%2 == 1
}

func (p *PHPLexerBase) IsAfterEscapedDollarToken() bool {
	return p._lastTokenType == PHPLexerStringPart && p._lastTokenText == `\$`
}
