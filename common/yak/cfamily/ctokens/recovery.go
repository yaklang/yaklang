// Package ctokens adapts C-family lexer token sources for header macros that a
// translation unit still references.
package ctokens

import "github.com/yaklang/antlr/v4"

// Adapter returns a fresh token-source decorator for a retry parse, or nil
// when the failed translation unit has no supported header macro spellings.
func Adapter(src string) func(antlr.TokenSource) antlr.TokenSource {
	standard, zend := hasStandardMacros(src), hasZendMacros(src)
	if !standard && !zend {
		return nil
	}
	return func(s antlr.TokenSource) antlr.TokenSource {
		if standard {
			s = standardMacroTokens{s}
		}
		if zend {
			s = &zendMacroTokens{TokenSource: s}
		}
		return s
	}
}
