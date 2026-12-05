package preprocess

import "strings"

// PrepareCParserSource joins adjacent literals and normalizes C token spellings
// after directive processing and macro expansion.
func PrepareCParserSource(src string) string {
	tokens := tokenizeMacroSource(src)
	normalizeCParserTokens(tokens)
	return tokensToString(concatAdjacentStringLiterals(tokens))
}

// normalizeCParserTokens converts equivalent C spellings after preprocessing,
// when macro stringification and token pasting can no longer observe them.
func normalizeCParserTokens(tokens []macroToken) {
	for i := 0; i < len(tokens); i++ {
		t := &tokens[i]
		// The standalone API leaves includes and conditionals for its caller.
		if t.kind == macroTokPunct && t.text == "#" {
			for i < len(tokens) && tokens[i].kind != macroTokNewline {
				i++
			}
			continue
		}
		if t.kind == macroTokComment {
			// The C lexer can scan past a decorative **/ into the next declaration.
			// Keep the opening and closing delimiters and all byte positions.
			if len(t.text) > 4 && strings.HasPrefix(t.text, "/*") && strings.HasSuffix(t.text, "**/") {
				t.text = t.text[:len(t.text)-3] + " */"
			}
			continue
		}
		if t.isIdent("__extension__") {
			// GNU's diagnostic marker has no effect on the operand.
			t.text = strings.Repeat(" ", len(t.text))
			continue
		}
		if !t.isIdent("long") && !t.isIdent("short") {
			continue
		}
		j := skipWhitespaceTokens(tokens, i+1)
		if j >= len(tokens) {
			continue
		}
		// C permits "long unsigned int". The grammar expects the sign first.
		if tokens[j].isIdent("unsigned") || tokens[j].isIdent("signed") {
			*t, tokens[j] = tokens[j], *t
			continue
		}
		if !t.isIdent("long") || !tokens[j].isIdent("long") {
			continue
		}
		// CLexer recognizes "long long" as one token with exactly one space.
		// The trailing "int" is redundant and CParser cannot consume it.
		space := tokens[i+1].text
		tokens[i+1].text = " "
		tokens[j].text += space[1:]
		k := j + 1
		for k < len(tokens) && (isMacroWhitespaceToken(tokens[k]) || tokens[k].kind == macroTokComment) {
			k++
		}
		if k < len(tokens) && tokens[k].isIdent("int") {
			tokens[k].text = "   "
		}
	}
}
