package generate

import (
	"regexp/syntax"

	"github.com/pkg/errors"
	"github.com/yaklang/shark/suricata/pcre"
	"github.com/yaklang/yaklang/common/utils/regen"
)

// PCREGenerator adapts a parsed Suricata PCRE expression to regen's generator
// while keeping the regexp generation dependency in yaklang.
type PCREGenerator struct {
	*pcre.PCRE
	reSyntax  *syntax.Regexp
	generator regen.Generator
}

// NewPCREGenerator builds a generator for the expression carried by p.
func NewPCREGenerator(p *pcre.PCRE) (*PCREGenerator, error) {
	expr := p.Expr()
	re, err := syntax.Parse(expr, syntax.Perl)
	if err != nil {
		return nil, err
	}
	generator, err := regen.NewGeneratorOne(expr, &regen.GeneratorArgs{
		Flags: syntax.Perl,
	})
	if err != nil {
		return nil, errors.Wrap(err, "invalid pcre pattern")
	}
	return &PCREGenerator{
		PCRE:      p,
		reSyntax:  re,
		generator: generator,
	}, nil
}

// Generate returns one string matching the PCRE expression as raw bytes.
func (p *PCREGenerator) Generate() []byte {
	if p == nil || p.generator == nil {
		return nil
	}
	strs := p.generator.Generate()
	if len(strs) == 0 {
		return nil
	}
	return []byte(strs[0])
}
