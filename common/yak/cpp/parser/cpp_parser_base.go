package cppparser

import "github.com/yaklang/antlr/v4"

type CPPParserBase struct{ *antlr.BaseParser }

// IsPureSpecifierAllowed distinguishes a pure virtual function's "= 0"
// from a data member initializer. During adaptive prediction some of the
// declarator may not be available yet (for example, on a bit-field).
func (p *CPPParserBase) IsPureSpecifierAllowed() bool {
	member, ok := p.GetParserRuleContext().(IMemberDeclaratorContext)
	if !ok {
		return false
	}
	decl := member.Declarator()
	if decl == nil {
		return false
	}
	if decl.ParametersAndQualifiers() != nil {
		return true
	} // trailing return type
	ptr := decl.PointerDeclarator()
	if ptr == nil {
		return false
	}
	direct := ptr.NoPointerDeclarator()
	return direct != nil && direct.ParametersAndQualifiers() != nil
}

// IsGNUTypeof is checked after the opening parenthesis. Unlike decltype,
// the GNU spellings of typeof also accept a type-id.
func (p *CPPParserBase) IsGNUTypeof() bool {
	t := p.GetTokenStream().LT(-2)
	return t != nil && (t.GetText() == "__typeof" || t.GetText() == "__typeof__")
}

func (p *CPPParserBase) IsContextual(name string) bool {
	token := p.GetTokenStream().LT(1)
	return token != nil && token.GetText() == name
}
