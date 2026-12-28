grammar Perl;

options { caseInsensitive = false; }

source_file
    : statement* EOF
    ;

fallback_file
    : (~EOF)* EOF
    ;

statement
    : expression_statement
    | subroutine_declaration_statement
    | conditional_statement
    | loop_statement
    | cstyle_for_statement
    | for_statement
    | block_stmt
    | SEMI
    ;

expression_statement
    : expression SEMI
    ;

subroutine_declaration_statement
    : SUB name=bareword_ref body=block_stmt
    ;

block_stmt
    : LBRACE statement* RBRACE
    ;

conditional_statement
    : IF LPAREN condition=expression RPAREN block=block_stmt elsif_clause* else_clause?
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
    : (FOR | FOREACH) MY? variable=decl_var LPAREN list=expression RPAREN block=block_stmt
    ;

decl_var
    : SCALAR
    | ARRAY_VAR
    | HASH_VAR
    | LPAREN (decl_var (COMMA decl_var)*)? RPAREN
    ;

bareword_ref
    : BARE
    ;

list_expression
    : expression (COMMA expression)*
    ;

expression
    : function=bareword_ref LPAREN arguments=list_expression? RPAREN block_stmt? #function_call_expression
    | function=bareword_ref arguments=expression #ambiguous_function_call_expression
    | array=expression LBRACK index=expression RBRACK #array_element_expression
    | hash=expression LBRACE key=expression RBRACE #hash_element_expression
    | invocant=expression ARROW method=bareword_ref LPAREN arguments=list_expression? RPAREN #method_call_expression
    | <assoc=right> left=expression operator=POW right=expression #binary_expression
    | operator=(BANG | MINUS | PLUS | TILDE) operand=expression #unary_expression
    | left=expression operator=(STAR | SLASH | PERCENT) right=expression #binary_expression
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
    | LPAREN expression RPAREN #parenthesized_expression
    | MY variables+=decl_var (COMMA variables+=decl_var)* #variable_declaration
    | OUR variables+=decl_var (COMMA variables+=decl_var)* #variable_declaration
    | LOCAL variables+=decl_var (COMMA variables+=decl_var)* #variable_declaration
    | STATE variables+=decl_var (COMMA variables+=decl_var)* #variable_declaration
    | RETURN expression? #return_expression
    | loopex=(LAST | NEXT | REDO) #loopex_expression
    | SCALAR #scalar
    | ARRAY_VAR #array
    | HASH_VAR #hash
    | NUMBER #number
    | (SQ_STRING | DQ_STRING) #string_literal
    | BARE #bareword
    ;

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
    : '$' ([A-Za-z_] [A-Za-z0-9_]* | [0-9]+ | '!' | '@' | '?' | '/' | '\\' | '_')
    ;

ARRAY_VAR
    : '@' [A-Za-z_] [A-Za-z0-9_]*
    ;

HASH_VAR
    : '%' [A-Za-z_] [A-Za-z0-9_]*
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
ANY: . -> skip;
