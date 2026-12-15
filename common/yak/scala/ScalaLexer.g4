/*
 * Scala 3 Lexer Grammar
 * Based on https://docs.scala-lang.org/scala3/reference/syntax.html
 *
 * Supports both brace-delimited and indentation-sensitive Scala 3.
 * INDENT/DEDENT tokens are injected by ScalaLexerBase; NEWLINE tokens
 * are emitted by the grammar (not skipped) so the base class can count
 * leading whitespace.  WS is sent to the hidden channel for the same reason.
 */

lexer grammar ScalaLexer;

options { superClass=ScalaLexerBase; }

// Synthetic tokens injected by ScalaLexerBase (no lexer rule matches them).
tokens { INDENT, DEDENT }

// -----------------------------------------------------------------------
// Keywords — must come before identifier rules
// -----------------------------------------------------------------------

ABSTRACT    : 'abstract';
AS          : 'as';
CASE        : 'case';
CATCH       : 'catch';
CLASS       : 'class';
DEF         : 'def';
DERIVES     : 'derives';
DO          : 'do';
ELSE        : 'else';
END         : 'end';
ENUM        : 'enum';
EXPORT      : 'export';
EXTENDS     : 'extends';
EXTENSION   : 'extension';
FINAL       : 'final';
FINALLY     : 'finally';
FOR         : 'for';
GIVEN       : 'given';
IF          : 'if';
IMPLICIT    : 'implicit';
IMPORT      : 'import';
INFIX       : 'infix';
INLINE      : 'inline';
LAZY        : 'lazy';
MATCH       : 'match';
NEW         : 'new';
OBJECT      : 'object';
OPEN        : 'open';
OPAQUE      : 'opaque';
OVERRIDE    : 'override';
PACKAGE     : 'package';
PRIVATE     : 'private';
PROTECTED   : 'protected';
RETURN      : 'return';
SEALED      : 'sealed';
SUPER       : 'super';
THEN        : 'then';
THIS        : 'this';
THROW       : 'throw';
TRAIT       : 'trait';
TRANSPARENT : 'transparent';
TRY         : 'try';
TYPE        : 'type';
USING       : 'using';
VAL         : 'val';
VAR         : 'var';
WHILE       : 'while';
WITH        : 'with';
YIELD       : 'yield';

// -----------------------------------------------------------------------
// Boolean / null literals — before Id so they win
// -----------------------------------------------------------------------

BooleanLiteral : 'true' | 'false';
NullLiteral    : 'null';

// -----------------------------------------------------------------------
// Integer literals
// -----------------------------------------------------------------------

IntegerLiteral
    : (DecimalNumeral | HexNumeral | BinaryNumeral) [Ll]?
    ;

// -----------------------------------------------------------------------
// Floating-point literals
// -----------------------------------------------------------------------

FloatingPointLiteral
    : DecimalNumeral '.' [0-9] ([0-9_]* [0-9])? ExponentPart? FloatType?
    | '.' [0-9] ([0-9_]* [0-9])? ExponentPart? FloatType?
    | DecimalNumeral ExponentPart FloatType?
    | DecimalNumeral FloatType
    ;

// -----------------------------------------------------------------------
// Character literal
// -----------------------------------------------------------------------

CharacterLiteral
    : '\'' (PrintableChar | CharEscapeSeq | UnicodeEscape) '\''
    ;

// -----------------------------------------------------------------------
// String literals
// -----------------------------------------------------------------------

StringLiteral
    : '"' StringElement* '"'
    | '"""' MultiLineChars '"""' '"'*
    ;

// -----------------------------------------------------------------------
// Interpolated string literals
// -----------------------------------------------------------------------

InterpolatedStringLiteral
    : AlphaId '"'  InterpStringPart* '"'
    | AlphaId '"""' InterpMultiPart* '"""' '"'*
    ;

// -----------------------------------------------------------------------
// Symbol literal (deprecated in Scala 3 but still parseable)
// NOTE: must come AFTER CharacterLiteral to avoid stealing single-char '\''Id
// -----------------------------------------------------------------------

SymbolLiteral
    : '\'' PlainId
    ;

// -----------------------------------------------------------------------
// Quote id for quoted expressions — '\'' followed by an alphanumeric id
// -----------------------------------------------------------------------

QuoteId
    : '\'' AlphaId
    ;

// -----------------------------------------------------------------------
// Standalone single-quote — for '{ block } and '[ type ] quoted expressions.
// Defined AFTER CharacterLiteral/SymbolLiteral/QuoteId so longest match wins:
//   'a'   -> CharacterLiteral (3 chars)
//   'foo  -> SymbolLiteral or QuoteId (>1 char)
//   '{    -> QUOTE (1 char, since CharacterLiteral/Symbol/QuoteId all fail)
// -----------------------------------------------------------------------

QUOTE
    : '\''
    ;

// -----------------------------------------------------------------------
// Backtick-quoted identifier
// -----------------------------------------------------------------------

BacktickId
    : '`' (~[`\r\n] | CharEscapeSeq | UnicodeEscape)+ '`'
    ;

// -----------------------------------------------------------------------
// Grouped delimiters
// -----------------------------------------------------------------------

LPAREN   : '(';
RPAREN   : ')';
LBRACKET : '[';
RBRACKET : ']';
LBRACE   : '{';
RBRACE   : '}';
COMMA    : ',';
SEMI     : ';';
DOT      : '.';
AT       : '@';
HASH     : '#';
USCORE   : '_';

// -----------------------------------------------------------------------
// Operator tokens — LONGEST match first within the same prefix cluster.
//
// The Scala 3 type-lambda arrow is the three characters: = > >
// Written as an ANTLR string literal: '->>'  — NO.
// The character '=' is U+003D, '>' is U+003E.
// Written as an ANTLR string literal with those three chars: '=>>'
// (single-quote, equals-sign, greater-than, greater-than, single-quote)
//
// Context function arrow: ?=>  (chars: ? = >)
// -----------------------------------------------------------------------

// Multi-char operator tokens — longest first within same prefix cluster.
//
//   ?=>   context function arrow   (chars: ?, =, >)
//   =>>   type lambda arrow        (chars: =, >, >)   written as '=>>'
//   =>    function arrow           (chars: =, >)
//   <-    generator arrow          (chars: <, -)
//   <:    upper type bound         (chars: <, :)
//   >:    lower type bound         (chars: >, :)
//
CTXARROW  : '?=>';
TLARROW   : '=>>';       // =  >  >   (equals, greater, greater)
ARROW     : '=>' | '⇒';
LARROW    : '<-' | '←';
SUBTYPE   : '<:';
SUPERTYPE : '>:';

// Single-char tokens that are also opchars but need names in the parser
ASSIGN    : '=';
QUESTION  : '?';
COLON     : ':';

// -----------------------------------------------------------------------
// General operator — catches all remaining opchar sequences
// -----------------------------------------------------------------------

BlockComment
    : '/*' (BlockComment | .)*? '*/' -> skip
    ;

LineComment
    : '//' ~[\r\n]* -> skip
    ;

Op
    : Opchar+
    ;

// -----------------------------------------------------------------------
// Identifiers (after all keywords so keywords win)
// -----------------------------------------------------------------------

Id
    : Upper Idrest
    ;

Varid
    : Lower Idrest
    ;

// -----------------------------------------------------------------------
// Whitespace and comments (skip)
// -----------------------------------------------------------------------

// Emitted as a real token so ScalaLexerBase can inject INDENT/DEDENT/SEMI.
// The base class hides every NEWLINE from the parser and replaces it with
// the appropriate synthetic token(s).
NEWLINE
    : '\r'? '\n'
    ;

// Sent to the hidden channel so ScalaLexerBase can read leading whitespace
// (needed for indentation measurement) while the parser ignores all WS.
WS
    : [ \t\u000C]+ -> channel(HIDDEN)
    ;

// -----------------------------------------------------------------------
// Fragments
// -----------------------------------------------------------------------

fragment AlphaId
    : Upper Idrest
    | Lower Idrest
    ;

fragment PlainId
    : AlphaId
    | Op
    ;

// idrest = {letter | digit} ['_' op]
fragment Idrest
    : (Letter | [\p{Mn}\p{Mc}\p{Nd}\p{Pc}])* ('_' Opchar+)?
    ;

// Scala distinguishes lowercase pattern variables from other identifiers.
// Keep the full Unicode letter classes, including non-BMP code points.
fragment Upper
    : [$_\p{Lu}\p{Lt}\p{Lm}\p{Lo}\p{Nl}]
    ;

fragment Lower
    : [\p{Ll}]
    ;

fragment Letter
    : Upper
    | Lower
    ;

// All characters that can appear in an operator
fragment Opchar
    : [\p{Sm}\p{So}!#%&*\-/?@\\^:]
    ;

fragment DecimalNumeral
    : '0'
    | [1-9] ([0-9_]* [0-9])?
    ;

fragment HexNumeral
    : '0' [xX] [0-9A-Fa-f] ([0-9A-Fa-f_]* [0-9A-Fa-f])?
    ;

fragment BinaryNumeral
    : '0' [bB] [01] ([01_]* [01])?
    ;

fragment ExponentPart
    : [Ee] [+\-]? [0-9] ([0-9_]* [0-9])?
    ;

fragment FloatType
    : [FfDd]
    ;

fragment PrintableChar
    : [\u0020-\u007E]
    ;

fragment CharEscapeSeq
    : '\\' [btnfr"'\\]
    ;

fragment UnicodeEscape
    : '\\' 'u'+ [0-9A-Fa-f] [0-9A-Fa-f] [0-9A-Fa-f] [0-9A-Fa-f]
    ;

fragment StringElement
    : ~["\\\r\n]
    | CharEscapeSeq
    | UnicodeEscape
    ;

// Triple-quoted string body: any content that doesn't end with """
fragment MultiLineChars
    : (~["] | '"' ~["] | '""' ~["])*
    ;

fragment InterpStringPart
    : ~["$\\\r\n]+
    | '\\' .
    | '$' Letter (Letter | [\p{Mn}\p{Mc}\p{Nd}\p{Pc}])*
    | '$' '{' InterpExprContent* '}'
    | '$$'
    ;

fragment InterpMultiPart
    : ~["$\\]+
    | '\\' .
    | '"' ~["]
    | '""' ~["]
    | '$' Letter (Letter | [\p{Mn}\p{Mc}\p{Nd}\p{Pc}])*
    | '$' '{' InterpMultiExprContent* '}'
    | '$$'
    ;

// Content of a ${ } block in an interpolated string.
// Handles one level of nested { }, double-quoted string literals, and escape
// sequences — enough to cover cases like ${map(m => s"${m.x}").mkString("\n")}.
fragment InterpExprContent
    : ~[{}"\\]+
    | '\\' .
    | '"' (~["\\\r\n] | '\\' .)* '"'
    | '{' InterpExprContent0* '}'
    ;

// One additional level of { } nesting inside InterpExprContent.
fragment InterpExprContent0
    : ~[{}"\\]+
    | '\\' .
    | '"' (~["\\\r\n] | '\\' .)* '"'
    | '{' ~[{}]* '}'
    ;

// Like InterpExprContent but allows multiline nested strings — for use inside """..."""
// where the ${ } expression may span multiple source lines.
fragment InterpMultiExprContent
    : ~[{}"\\]+
    | '\\' .
    | '"' (~["\\] | '\\' .)* '"'
    | '{' InterpMultiExprContent0* '}'
    ;

fragment InterpMultiExprContent0
    : ~[{}"\\]+
    | '\\' .
    | '"' (~["\\] | '\\' .)* '"'
    | '{' ~[{}]* '}'
    ;
