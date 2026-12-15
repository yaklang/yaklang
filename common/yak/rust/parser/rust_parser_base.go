package rustparser

import (
	"github.com/yaklang/antlr/v4"
)

// RustParserBase is ported from grammars-v4 rust/Go/rust_parser_base.go.
// It only depends on the ANTLR Go target.
type RustParserBase struct {
	*antlr.BaseParser
}

func (p *RustParserBase) NextGT() bool {
	return p.GetInputStream().LA(1) == RustParserGT
}

func (p *RustParserBase) NextLT() bool {
	return p.GetInputStream().LA(1) == RustParserLT
}

// In a struct update the base is an expression. On the left of a
// destructuring assignment the final ".." skips the remaining fields.
func (p *RustParserBase) IsRestAssignment() bool {
	input := p.GetInputStream()
	return input.LA(1) == RustParserRCURLYBRACE && input.LA(2) == RustParserEQ
}
