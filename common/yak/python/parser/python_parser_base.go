package pythonparser

import (
	"github.com/yaklang/antlr/v4"
)

// PythonParserBase provides base functionality for the Python parser,
// handling Python version detection and checking.
// This matches the Java implementation: PythonParserBase.java
type PythonParserBase struct {
	*antlr.BaseParser

	// Version specifies the Python version to use for parsing.
	// Default is PythonVersionAutodetect.
	// This is public (uppercase) to match Java's public field.
	Version PythonVersion
}

// NewPythonParserBase creates a new PythonParserBase instance.
// This matches the Java constructor: protected PythonParserBase(TokenStream input)
func NewPythonParserBase(input antlr.TokenStream) *PythonParserBase {
	base := &PythonParserBase{
		BaseParser: antlr.NewBaseParser(input),
		Version:    PythonVersionAutodetect,
	}
	return base
}

// CheckVersion checks if the given version matches the configured version.
// Returns true if Version is Autodetect or if the version matches.
// This matches the Java method: protected boolean CheckVersion(int version)
func (p *PythonParserBase) CheckVersion(version int) bool {
	return p.Version == PythonVersionAutodetect || version == p.Version.GetValue()
}

// SetVersion sets the Python version based on the required version number.
// This matches the Java method: protected void SetVersion(int requiredVersion)
func (p *PythonParserBase) SetVersion(requiredVersion int) {
	if requiredVersion == 2 {
		p.Version = PythonVersion2
	} else if requiredVersion == 3 {
		p.Version = PythonVersion3
	}
}

// IsSoftKeyword checks whether the current lookahead token is a NAME with the
// requested text. This is used for Python soft keywords such as match/case.
func (p *PythonParserBase) IsSoftKeyword(keyword string) bool {
	if p == nil || p.GetTokenStream() == nil {
		return false
	}
	token := p.GetTokenStream().LT(1)
	if token == nil {
		return false
	}
	return token.GetText() == keyword
}

// Only the variadic positional parameter can have an unpacked annotation.
func (p *PythonParserBase) InVarArgs() bool {
	param, ok := p.GetParserRuleContext().(*Named_parameterContext)
	if !ok {
		return false
	}
	_, ok = param.GetParent().(*ArgsContext)
	return ok
}

// A try statement cannot mix ordinary handlers with exception-group handlers.
// Check the first directly enclosing handler, not a nested try statement.
func (p *PythonParserBase) CheckExceptGroup() {
	handler, ok := p.GetParserRuleContext().(*Except_clauseContext)
	if !ok {
		return
	}
	stmt, ok := handler.GetParent().(*Try_stmtContext)
	if !ok {
		return
	}
	first := stmt.Except_clause(0)
	if first != nil && (first.STAR() != nil) != (handler.STAR() != nil) {
		p.NotifyErrorListeners("cannot mix except and except* handlers", handler.GetStart(), nil)
	}
}
