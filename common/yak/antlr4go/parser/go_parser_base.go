package gol

import (
	"github.com/yaklang/antlr/v4"
)

// GoParserBase implementation.
type GoParserBase struct {
	*antlr.BaseParser
	// Replayable is set by the frontend only for a complete, error-free parse.
	Replayable bool
}

// Returns true if the current Token is a closing bracket (")" or "}")
func (p *GoParserBase) closingBracket() bool {
	stream := p.GetTokenStream()
	prevTokenType := stream.LA(1)
	return prevTokenType == GoParserR_PAREN || prevTokenType == GoParserR_CURLY
}
