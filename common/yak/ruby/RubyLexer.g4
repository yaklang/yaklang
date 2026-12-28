lexer grammar RubyLexer;

@lexer::structmembers {
    previousTokenType int
}

@lexer::members {
func (l *RubyLexer) NextToken() antlr.Token {
	tok := l.BaseLexer.NextToken()
	if tok != nil && tok.GetTokenType() != antlr.TokenEOF {
		l.previousTokenType = tok.GetTokenType()
	}
	return tok
}

func (l *RubyLexer) regexAllowed() bool {
	switch l.previousTokenType {
	case 0,
		RubyLexerPUTS, RubyLexerPRINT,
		RubyLexerIF, RubyLexerELSIF, RubyLexerUNLESS, RubyLexerWHILE, RubyLexerUNTIL,
		RubyLexerWHEN, RubyLexerCASE, RubyLexerRETURN, RubyLexerRAISE, RubyLexerYIELD,
		RubyLexerREQUIRE, RubyLexerREQUIRE_RELATIVE, RubyLexerINCLUDE, RubyLexerEXTEND,
		RubyLexerASSIGN, RubyLexerOP_ASSIGN, RubyLexerEQ, RubyLexerEQQ, RubyLexerNEQ,
		RubyLexerLT, RubyLexerLE, RubyLexerGT, RubyLexerGE, RubyLexerCMP,
		RubyLexerMATCH, RubyLexerNMATCH, RubyLexerANDAND, RubyLexerOROR,
		RubyLexerAMP, RubyLexerPIPE, RubyLexerCARET, RubyLexerLSHIFT, RubyLexerRSHIFT,
		RubyLexerPLUS, RubyLexerMINUS, RubyLexerSTAR, RubyLexerSLASH, RubyLexerPERCENT,
		RubyLexerPOW, RubyLexerBANG, RubyLexerTILDE, RubyLexerARROW, RubyLexerCOLON,
		RubyLexerCOMMA, RubyLexerDOTDOT, RubyLexerDOTDOTDOT, RubyLexerDOT,
		RubyLexerLPAREN, RubyLexerLBRACK, RubyLexerLBRACE, RubyLexerNL, RubyLexerSEMI,
		RubyLexerIN:
		return true
	}
	return false
}

func (l *RubyLexer) charLiteralAllowed() bool {
	switch l.previousTokenType {
	case 0, RubyLexerCOMMA, RubyLexerLPAREN, RubyLexerLBRACK, RubyLexerLBRACE, RubyLexerASSIGN, RubyLexerARROW, RubyLexerCOLON, RubyLexerWHEN, RubyLexerRETURN, RubyLexerIF, RubyLexerELSIF, RubyLexerUNLESS, RubyLexerWHILE, RubyLexerUNTIL, RubyLexerAND, RubyLexerOR, RubyLexerNOT, RubyLexerNL, RubyLexerSEMI, RubyLexerQUESTION, RubyLexerPOW, RubyLexerAMP, RubyLexerPIPE, RubyLexerSTAR, RubyLexerMATCH, RubyLexerNMATCH:
		return true
	}
	return false
}
}

tokens { EXTENSION }

PUTS: 'puts';
PRINT: 'print';
DEF: 'def';
END: 'end';
CLASS: 'class';
MODULE: 'module';
CASE: 'case';
WHEN: 'when';
IF: 'if';
ELSIF: 'elsif';
ELSE: 'else';
UNLESS: 'unless';
WHILE: 'while';
UNTIL: 'until';
FOR: 'for';
IN: 'in';
DO: 'do';
THEN: 'then';
RETURN: 'return';
BREAK: 'break';
NEXT: 'next';
REDO: 'redo';
RETRY: 'retry';
BEGIN: 'begin';
RESCUE: 'rescue';
ENSURE: 'ensure';
REQUIRE: 'require';
REQUIRE_RELATIVE: 'require_relative';
ATTR_READER: 'attr_reader';
ATTR_WRITER: 'attr_writer';
ATTR_ACCESSOR: 'attr_accessor';
INCLUDE: 'include';
EXTEND: 'extend';
RAISE: 'raise';
YIELD: 'yield';
ALIAS: 'alias';
UNDEF: 'undef';
AND: 'and';
OR: 'or';
NOT: 'not';
TRUE: 'true';
FALSE: 'false';
NIL: 'nil';
UNICODE_IDENT: [\u0080-\uFFFF] [a-zA-Z0-9_\u0080-\uFFFF]*;
IDENT: [a-z_] [a-zA-Z0-9_]* [!?]?;
CONST: [A-Z] [A-Za-z0-9_]*;
IVAR: '@' [a-zA-Z_] [a-zA-Z0-9_]*;
CVAR: '@@' [a-zA-Z_] [a-zA-Z0-9_]*;
GVAR: '$' ([a-zA-Z_] [a-zA-Z0-9_]* | [0-9]+ | '-' [a-zA-Z0-9_]+ | ~[ \t\r\n]);
LAMBDA: '->';
SYMBOL_QUOTED: ':' ( '"' ('\\' . | ~["\\])* '"' | '\'' ('\\' . | ~['\\])* '\'' ) -> type(SYMBOL);
SYMBOL: ':' '[]' '='?
      | ':' ('<=>' | '===' | '==' | '!=' | '=~' | '!~' | '<=' | '>=' | '<<' | '>>' | '**' | '+@' | '-@' | '&&' | '||' | '+' | '-' | '*' | '/' | '%' | '&' | '|' | '^' | '~' | '!' | '<' | '>' | '`')
      | ':' ('@@' | '@') [a-zA-Z_] [a-zA-Z0-9_]*
      | ':' '$' ([a-zA-Z_] [a-zA-Z0-9_]* | [0-9]+ | ~[ \t\r\n])
      | ':' [a-zA-Z_] [a-zA-Z0-9_]* [?!]?;
FLOAT: [0-9] ( [0-9_]* [0-9] )? '.' [0-9] ([0-9_]*)? ([eE] [+-]? [0-9]+)? | [0-9] [0-9_]* [eE] [+-]? [0-9]+;
INT: '0x' [0-9a-fA-F_]+ | '0b' [01_]+ | '0o' [0-7_]+ | '0' [0-7_]+ | [0-9] [0-9_]*;
SQ_STRING: '\'' ('\\' . | ~['\\])* '\'';
COMMAND_STRING: '`' ('\\' . | ~[`\\\r\n])* '`';
STRING_OPEN: '"' -> pushMode(DQ);
PLUS: '+';
MINUS: '-';
STAR: '*';
REGEX: '@@__ruby_regex__';
SLASH: '/';
PERCENT: '%';
POW: '**';
ASSIGN: '=';
OP_ASSIGN: ('+' | '-' | '*' | '/' | '%' | '||' | '&&' | '|' | '&' | '^' | '<<' | '>>' | '**') '=';
EQ: '==';
EQQ: '===';
NEQ: '!=';
LT: '<';
LE: '<=';
GT: '>';
GE: '>=';
CMP: '<=>';
MATCH: '=~';
NMATCH: '!~';
ANDAND: '&&';
OROR: '||';
SAFE_NAV: '&.' -> type(DOT);
AMP: '&';
PIPE: '|';
CARET: '^';
LSHIFT: '<<';
RSHIFT: '>>';
BANG: '!';
TILDE: '~';
CHAR_LITERAL: '?' ( '\\' . | ~[ \t\r\n] );
QUESTION: '?';
ARROW: '=>';
COLONCOLON: '::';
COLON: ':';
COMMA: ',';
DOTDOTDOT: '...';
DOTDOT: '..';
DOT: '.';
LPAREN: '(';
RPAREN: ')';
LBRACK: '[';
RBRACK: ']';
LBRACE: '{';
RBRACE: '}';
NL: ('\r'? '\n')+;
SEMI: ';' -> type(NL);
LINE_CONT: '\\' '\r'? '\n' -> skip;
COMMENT: '#' ~[\r\n]* -> skip;
WS: [ \t\r\u000C]+ -> skip;
ANY: . -> type(EXTENSION);

mode DQ;
STRING_CLOSE: '"' -> popMode;
DQ_TEXT: (~["\\#])+;
DQ_HASH: '#';
ESCAPE_SEQ: '\\' ('\r'? '\n' | .);
INTERP_OPEN: '#{' -> pushMode(INTERP);
DQ_ANY: . -> skip;

mode INTERP;
INTERP_CLOSE: '}' -> popMode;
I_IDENT: [a-zA-Z_] [a-zA-Z0-9_]* -> type(IDENT);
I_CONST: [A-Z] [A-Za-z0-9_]* -> type(CONST);
I_IVAR: '@' [a-zA-Z_] [a-zA-Z0-9_]* -> type(IVAR);
I_INT: [0-9] [0-9_]* -> type(INT);
I_POW: '**' -> type(POW);
I_PLUS: '+' -> type(PLUS);
I_MINUS: '-' -> type(MINUS);
I_STAR: '*' -> type(STAR);
I_SLASH: '/' -> type(SLASH);
I_PERCENT: '%' -> type(PERCENT);
I_EQ: '==' -> type(EQ);
I_NEQ: '!=' -> type(NEQ);
I_LT: '<' -> type(LT);
I_LE: '<=' -> type(LE);
I_GT: '>' -> type(GT);
I_GE: '>=' -> type(GE);
I_ANDAND: '&&' -> type(ANDAND);
I_OROR: '||' -> type(OROR);
I_LPAREN: '(' -> type(LPAREN);
I_RPAREN: ')' -> type(RPAREN);
I_WS: [ \t\r\n]+ -> skip;
I_ANY: . -> skip;
