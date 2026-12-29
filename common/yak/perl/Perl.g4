grammar Perl;

options { caseInsensitive = false; }

source_file
    : (statement | RBRACE)* EOF
    ;

statement
    : expression_statement
    | subroutine_declaration_statement
    | conditional_statement
    | given_statement
    | loop_statement
    | cstyle_for_statement
    | for_statement
    | block_stmt
    | import_statement
    | postfix_conditional_statement
    | SEMI
    | other_statement
    ;

// A Perl extension, regex or unsupported operator may span lines. Stop at
// the next statement boundary, not at EOF, so later subs remain visible.
// Keep the recovery alternative from swallowing a given statement. SLL
// prediction otherwise commits to the catch-all and never reaches LL.
other_statement
    : ~(SEMI | LBRACE | RBRACE | GIVEN)+
    ;

import_statement
    : (USE | PACKAGE | REQUIRE | NO) ~SEMI* SEMI
    ;

postfix_conditional_statement
    : expression operator=(IF | UNLESS) condition=expression SEMI
    ;

expression_statement
    : expression SEMI
    ;

subroutine_declaration_statement
    : SUB name=bareword_ref (LPAREN ~RPAREN* RPAREN)? body=block_stmt
    ;

block_stmt
    : LBRACE statement* (RBRACE | EOF)
    ;

conditional_statement
    : operator=(IF | UNLESS) LPAREN condition=expression RPAREN block=block_stmt elsif_clause* else_clause?
    ;

// Literal when arms have simple equality semantics. Do not treat arbitrary
// smartmatch expressions as equality tests.
given_statement
    : GIVEN LPAREN expression RPAREN LBRACE when_clause+ (DEFAULT block_stmt)? SEMI* RBRACE
    ;

when_clause
    : WHEN LPAREN label=(NUMBER | SQ_STRING | DQ_STRING) RPAREN block_stmt
    ;

elsif_clause
    : ELSIF LPAREN condition=expression RPAREN block=block_stmt #elsif
    ;

else_clause
    : ELSE block=block_stmt #else
    ;

loop_statement
    : WHILE LPAREN condition=expression RPAREN block=block_stmt
    | UNTIL LPAREN condition=expression RPAREN block=block_stmt
    ;

cstyle_for_statement
    : FOR LPAREN initialiser=expression? SEMI condition=expression? SEMI iterator=expression? RPAREN block=block_stmt
    ;

for_statement
    : (FOR | FOREACH) MY? variable=decl_var? LPAREN list=list_expression RPAREN block=block_stmt
    ;

decl_var
    : SCALAR
    | ARRAY_VAR
    | HASH_VAR
    | LPAREN (decl_var (COMMA decl_var)*)? RPAREN
    ;

builtin_name
    : SHIFT_KW | POP_KW | PUSH_KW | UNSHIFT_KW | KEYS_KW | VALUES_KW | EACH_KW
    | DEFINED_KW | EXISTS_KW | DELETE_KW | SCALAR_KW | REF_KW | LENGTH_KW
    | CHMP_KW | CHOP_KW | DIE_KW | WARN_KW | JOIN_KW | SPLIT_KW | SPRINTF_KW
    | INT_KW | ABS_KW | SQRT_KW | UC_KW | LC_KW | SPLICE_KW | BLESS_KW
    ;

bareword_ref
    : (BARE | GIVEN | WHEN | DEFAULT) (COLON COLON BARE)*
    | builtin_name (COLON COLON BARE)*
    | output_command
    ;

output_command
    : OUTPUT
    ;

list_expression
    : expression ((COMMA | FAT_ARROW) expression)* COMMA?
    ;

expression
    : function=bareword_ref LPAREN arguments=list_expression? RPAREN #function_call_expression
    | function=builtin_name (LPAREN arguments=list_expression? RPAREN | arguments=list_expression)? #builtin_call_expression
    | function=output_command arguments=list_expression #ambiguous_function_call_expression
    | operand=expression INC #postinc_expression
    | operand=expression DEC #postdec_expression
    | INC operand=expression #preinc_expression
    | DEC operand=expression #predec_expression
    | array=expression LBRACK index=expression RBRACK #array_element_expression
    | hash=expression LBRACE key=expression RBRACE #hash_element_expression
    | invocant=expression ARROW method=bareword_ref (LPAREN arguments=list_expression? RPAREN)? #method_call_expression
    | invocant=expression ARROW LBRACE key=expression RBRACE #hash_deref_expression
    | invocant=expression ARROW LBRACK index=expression RBRACK #array_deref_expression
    | <assoc=right> left=expression operator=POW right=expression #binary_expression
    | operator=(BANG | MINUS | PLUS | TILDE) operand=expression #unary_expression
    | left=expression operator=(STAR | SLASH | PERCENT | OPWORD_X) right=expression #binary_expression
    | left=expression operator=(PLUS | MINUS | CONCAT) right=expression #binary_expression
    | left=expression operator=(LSHIFT | RSHIFT) right=expression #binary_expression
    | left=expression operator=(LT | LE | GT | GE) right=expression #binary_expression
    | left=expression operator=(LT_STR | LE_STR | GT_STR | GE_STR) right=expression #binary_expression
    | left=expression operator=(EQ | NEQ | EQ_STR | NE_STR | CMP | MATCH | NMATCH) right=expression #binary_expression
    | left=expression operator=(AMP | CARET | PIPE) right=expression #binary_expression
    | left=expression operator=(ANDAND | AND) right=expression #binary_expression
    | left=expression operator=(OROR | OR) right=expression #binary_expression
    | left=expression operator=RANGE right=expression #binary_expression
    | condition=expression QUESTION consequent=expression COLON alternative=expression #conditional_expression
    | <assoc=right> left=expression operator=ASSIGN right=expression #assignment_expression
    | left=expression operator=COMPOUND_ASSIGN right=expression #assignment_expression
    | LBRACE list_expression? RBRACE #anonymous_hash_expression
    | LBRACK list_expression? RBRACK #anonymous_array_expression
    | LPAREN list_expression? RPAREN #parenthesized_expression
    | MY variables+=decl_var (COMMA variables+=decl_var)* #variable_declaration
    | OUR variables+=decl_var (COMMA variables+=decl_var)* #variable_declaration
    | LOCAL variables+=decl_var (COMMA variables+=decl_var)* #variable_declaration
    | STATE variables+=decl_var (COMMA variables+=decl_var)* #variable_declaration
    | RETURN expression? #return_expression
    | SUB body=block_stmt #anonymous_sub_expression
    | loopex=(LAST | NEXT | REDO) #loopex_expression
    | SCALAR #scalar
    | ARRAY_VAR #array
    | HASH_VAR #hash
    | NUMBER #number
    | (SQ_STRING | DQ_STRING) #string_literal
    | BARE COLON COLON BARE (COLON COLON BARE)* #qualified_bareword
    | (BARE | GIVEN | WHEN | DEFAULT) #bareword
    | OPWORD_X #bareword
    ;

OUTPUT: 'print' | 'say' | 'println';
USE: 'use';
PACKAGE: 'package';
REQUIRE: 'require';
NO: 'no';
INC: '++';
DEC: '--';
FAT_ARROW: '=>';

RETURN
    : 'return'
    ;

SUB
    : 'sub'
    ;

MY
    : 'my'
    ;

OUR
    : 'our'
    ;

LOCAL
    : 'local'
    ;

STATE
    : 'state'
    ;

IF
    : 'if'
    ;

ELSIF
    : 'elsif'
    ;

ELSE
    : 'else'
    ;

UNLESS
    : 'unless'
    ;

WHILE
    : 'while'
    ;

UNTIL
    : 'until'
    ;

FOR
    : 'for'
    ;

FOREACH
    : 'foreach'
    ;

LAST
    : 'last'
    ;

NEXT
    : 'next'
    ;

REDO
    : 'redo'
    ;

AND
    : 'and'
    ;

OR
    : 'or'
    ;

NOT
    : 'not'
    ;

EQ_STR
    : 'eq'
    ;

NE_STR
    : 'ne'
    ;

LT_STR
    : 'lt'
    ;

LE_STR
    : 'le'
    ;

GT_STR
    : 'gt'
    ;

GE_STR
    : 'ge'
    ;

OPWORD_X
    : 'x'
    ;

SCALAR
    : '$' ([A-Za-z_] [A-Za-z0-9_]* ('::' [A-Za-z_] [A-Za-z0-9_]*)* | [0-9]+ | '!' | '@' | '?' | '/' | '\\' | '_')
    ;

ARRAY_VAR
    : '@' [A-Za-z_] [A-Za-z0-9_]* ('::' [A-Za-z_] [A-Za-z0-9_]*)*
    ;

HASH_VAR
    : '%' [A-Za-z_] [A-Za-z0-9_]* ('::' [A-Za-z_] [A-Za-z0-9_]*)*
    ;

DQ_STRING
    : '"' ('\\' . | ~["\\])* '"'
    ;

SQ_STRING
    : '\'' ('\\' . | ~['\\])* '\''
    ;

NUMBER
    : '0x' [0-9a-fA-F_]+
    | '0b' [01_]+
    | [0-9]+ ('_' [0-9]+)* ('.' [0-9]+)? ([eE] [+-]? [0-9]+)?
    ;

SHIFT_KW: 'shift';
POP_KW: 'pop';
PUSH_KW: 'push';
UNSHIFT_KW: 'unshift';
KEYS_KW: 'keys';
VALUES_KW: 'values';
EACH_KW: 'each';
DEFINED_KW: 'defined';
EXISTS_KW: 'exists';
DELETE_KW: 'delete';
SCALAR_KW: 'scalar';
REF_KW: 'ref';
LENGTH_KW: 'length';
CHMP_KW: 'chomp';
CHOP_KW: 'chop';
DIE_KW: 'die';
WARN_KW: 'warn';
JOIN_KW: 'join';
SPLIT_KW: 'split';
SPRINTF_KW: 'sprintf';
INT_KW: 'int';
SPLICE_KW: 'splice';
BLESS_KW: 'bless';
ABS_KW: 'abs';
SQRT_KW: 'sqrt';
UC_KW: 'uc';
LC_KW: 'lc';
GIVEN: 'given';
WHEN: 'when';
DEFAULT: 'default';

BARE
    : [A-Za-z_] [A-Za-z0-9_]*
    ;

COMPOUND_ASSIGN
    : ('+' | '-' | '*' | '/' | '%' | '.' | '//' | '&&' | '||' | 'x') '='
    ;

POW: '**';
ASSIGN: '=';
EQ: '==';
NEQ: '!=';
LE: '<=';
GE: '>=';
CMP: '<=>';
MATCH: '=~';
NMATCH: '!~';
ANDAND: '&&';
OROR: '||';
LSHIFT: '<<';
RSHIFT: '>>';
ARROW: '->';
RANGE: '..';
CONCAT: '.';
LT: '<';
GT: '>';
PLUS: '+';
MINUS: '-';
STAR: '*';
SLASH: '/';
PERCENT: '%';
BANG: '!';
TILDE: '~';
AMP: '&';
PIPE: '|';
CARET: '^';
QUESTION: '?';
COLON: ':';
SEMI: ';';
COMMA: ',';
LPAREN: '(';
RPAREN: ')';
LBRACK: '[';
RBRACK: ']';
LBRACE: '{';
RBRACE: '}';
COMMENT: '#' ~[\r\n]* -> skip;
WS: [ \t\r\n\u000C]+ -> skip;
ANY: .;
