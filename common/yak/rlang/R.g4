grammar R;

program
    : (expression | anyToken)* EOF
    ;

anyToken
    : ~EOF
    ;

expression
    : lhs=expression operator=(':::' | '::' | '$' | '@') member=(ID | STRING) #extract_operator
    | object=expression LBRACK index=subscript_list? RBRACK #index_operator
    | object=expression LBRACK LBRACK index=subscript_list? RBRACK RBRACK #double_index_operator
    | function=expression arguments=argument_list #call
    | <assoc=right> lhs=expression operator='^' rhs=expression #binary_operator
    | <assoc=right> lhs=expression operator='**' rhs=expression #binary_operator
    | operator=('!' | '~' | '+' | '-') rhs=expression #unary_operator
    | lhs=expression operator=('*' | '/' | '%%') rhs=expression #binary_operator
    | lhs=expression operator=('+' | '-') rhs=expression #binary_operator
    | lhs=expression operator=('>=' | '<=' | '==' | '!=' | '>' | '<') rhs=expression #binary_operator
    | lhs=expression operator=('&&' | '&' | '||' | '|') rhs=expression #binary_operator
    | lhs=expression operator=':' rhs=expression #binary_operator
    | lhs=expression operator='~' rhs=expression #binary_operator
    | lhs=expression operator='|>' rhs=expression #binary_operator
    | lhs=expression operator=USER_OP rhs=expression #binary_operator
    | <assoc=right> lhs=expression operator=('<-' | '<<-' | '->' | '->>' | '=') rhs=expression #binary_operator
    | ld=function_keyword '(' parameters? ')' body=expression #function_definition
    | '(' expression ')' #parenthesized_expression
    | '{' (body+=expression | blockToken)* '}' #braced_expression
    | IF '(' condition=expression ')' consequence=expression (ELSE alternative=expression)? #if_statement
    | FOR '(' variable=ident IN sequence=expression ')' body=expression #for_statement
    | WHILE '(' condition=expression ')' body=expression #while_statement
    | REPEAT body=expression #repeat_statement
    | 'break' #break
    | 'next' #next
    | ident #identifier
    | INT #integer
    | FLOAT #float
    | STRING #string
    | 'TRUE' #true
    | 'FALSE' #false
    | 'NULL' #null
    ;

blockToken
    : ~('}' | EOF)
    ;

function_keyword
    : 'function'
    | '\\'
    ;

argument_list
    : '(' (argument (',' argument)*)? ')'
    ;

subscript_list
    : argument (',' argument)*
    ;

argument
    : (name=argument_name ASSIGN)? value=expression
    ;

argument_name
    : ID | STRING
    ;

parameters
    : parameter (',' parameter)*
    ;

parameter
    : name=ident (ASSIGN expression)?
    | ELLIPSIS
    ;

ident
    : ID
    ;

USER_OP: '%' ~[\r\n%]* '%';
LBRACK: '[';
RBRACK: ']';
ELLIPSIS: '...';
IF: 'if';
ELSE: 'else';
FOR: 'for';
WHILE: 'while';
REPEAT: 'repeat';
IN: 'in';
HEX: '0' ('x' | 'X') [0-9a-fA-F]+ [Ll]?;
FLOAT: [0-9]+ '.' [0-9]* ([eE] [+-]? [0-9]+)? [Ll]?
     | '.' [0-9]+ ([eE] [+-]? [0-9]+)? [Ll]?
     | [0-9]+ [eE] [+-]? [0-9]+ [Ll]?;
INT: [0-9]+ [Ll]?;
STRING: '"' ('\\' . | ~["\\])* '"'
      | '\'' ('\\' . | ~['\\])* '\''
      | '`' (~'`')* '`';
ID: [A-Za-z_.] [A-Za-z0-9_.]*;
COMMENT: '#' ~[\r\n]* -> skip;
NL: '\r'? '\n' -> skip;
SEMICOLON: ';' -> skip;
WS: [ \t\u000C]+ -> skip;
UNKNOWN: .;
