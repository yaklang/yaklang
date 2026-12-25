lexer grammar SwiftLexer;

// Comments and compiler directives are insignificant for parsing.
LineComment: '//' ~[\r\n]* -> channel(HIDDEN);
BlockComment: '/*' (BlockComment | . )*? '*/' -> channel(HIDDEN);
Whitespace: [ \t\r\n\u000B\u000C]+ -> channel(HIDDEN);
CompilerDirectiveLine
	: '#' [ \t]* ('if' | 'elseif' | 'else' | 'endif')
	  ~[\r\n]*
	  -> channel(HIDDEN)
	;

// Keywords.
IMPORT: 'import';
TYPEALIAS: 'typealias';
ASSOCIATEDTYPE: 'associatedtype';
STRUCT: 'struct';
CLASS: 'class';
ENUM: 'enum';
PROTOCOL: 'protocol';
EXTENSION: 'extension';
ACTOR: 'actor';
FUNC: 'func';
INIT: 'init';
DEINIT: 'deinit';
SUBSCRIPT: 'subscript';
VAR: 'var';
LET: 'let';
CASE: 'case';
SWITCH: 'switch';
DEFAULT: 'default';
IF: 'if';
ELSE: 'else';
GUARD: 'guard';
FOR: 'for';
IN: 'in';
WHILE: 'while';
REPEAT: 'repeat';
DO: 'do';
CATCH: 'catch';
DEFER: 'defer';
THROW: 'throw';
RETURN: 'return';
BREAK: 'break';
CONTINUE: 'continue';
FALLTHROUGH: 'fallthrough';
WHERE: 'where';
AS: 'as';
IS: 'is';
TRY: 'try';
TRUE: 'true';
FALSE: 'false';
NIL: 'nil';
SELF: 'self';
SUPER: 'super';
PRECEDENCEGROUP: 'precedencegroup';
OPERATOR: 'operator';
INOUT: 'inout';

// Literals.
FloatingLiteral
	: [0-9][0-9_]* '.' [0-9][0-9_]* ([eE][+-]?[0-9][0-9_]*)? [fF]?
	| [0-9][0-9_]* [eE][+-]?[0-9][0-9_]* [fF]?
	| '0x' [0-9a-fA-F][0-9a-fA-F_]* ('.' [0-9a-fA-F][0-9a-fA-F_]*)? [pP][+-]?[0-9][0-9_]* [fF]?
	;
IntegerLiteral
	: '0x' [0-9a-fA-F][0-9a-fA-F_]*
	| '0b' [01][01_]*
	| '0o' [0-7][0-7_]*
	| [0-9][0-9_]*
	;

fragment StringInterpolation: '\\(' ( ~[()] | '(' ~[()]* ')' )* ')';
fragment StringEscape: '\\' .;
RawStringLiteral
	: '#'+ '"' .*? '"' '#'+
	;
ExtendedRegexLiteral
	: '#'+ '/' .*? '/' '#'+
	;
StringLiteral
	: '"""' ( StringInterpolation | StringEscape | . )*? '"""'
	| '"' ( StringInterpolation | StringEscape | ~["\\\r\n] )* '"'
	;

UNDERSCORE: '_';
EscapedIdentifier: '`' (~'`' | '\\`')+ '`';
IDENTIFIER: [\p{L}_] [\p{L}\p{N}\p{M}_]*;
DollarIdentifier: '$' [A-Za-z0-9_]+;

// Punctuation and operators.
LPAREN: '(';
RPAREN: ')';
LBRACKET: '[';
RBRACKET: ']';
LBRACE: '{';
RBRACE: '}';
COMMA: ',';
COLON: ':';
DOUBLE_COLON: '::';
SEMI: ';';
DOT: '.';
DOTDOTDOT: '...';
DOTDOTLT: '..<';
DOTDOT: '..';
AT: '@';
HASH: '#';
BACKSLASH: '\\';
QUESTION: '?';
BANG: '!';
ARROW: '->';

ASSIGN: '=';
PLUS_ASSIGN: '+=';
MINUS_ASSIGN: '-=';
STAR_ASSIGN: '*=';
SLASH_ASSIGN: '/=';
PERCENT_ASSIGN: '%=';
AND_ASSIGN: '&=';
OR_ASSIGN: '|=';
XOR_ASSIGN: '^=';
NIL_COALESCE_ASSIGN: '??=';
AND_AND_ASSIGN: '&&=';
OR_OR_ASSIGN: '||=';
LSHIFT_ASSIGN: '<<=';
RSHIFT_ASSIGN: '>>=';
PLUS_PLUS: '++';
MINUS_MINUS: '--';

NIL_COALESCING: '??';
OR_OR: '||';
AND_AND: '&&';
EQ: '==';
NEQ: '!=';
EQ_EQ_EQ: '===';
NEQ_EQ_EQ: '!==';
LE: '<=';
GE: '>=';
LSHIFT: '<<';
RSHIFT: '>>';
PLUS: '+';
MINUS: '-';
STAR: '*';
SLASH: '/';
PERCENT: '%';
AMP: '&';
PIPE: '|';
CARET: '^';
TILDE: '~';
LT: '<';
GT: '>';

// Unknown operator combinations are still valid Swift custom operators.
Operator: [+\-*/%<>=!&|^~]+ | [\u00B1\u00D7\u00F7\u2190-\u21FF\u2200-\u22FF\u2A00-\u2AFF]+;

ERROR_CHAR: .;
