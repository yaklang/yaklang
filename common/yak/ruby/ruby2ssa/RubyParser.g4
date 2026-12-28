parser grammar RubyParser;

options { tokenVocab = RubyLexer; }

program
    : (NL | statement NL | other_line (NL | EOF))* EOF
    ;

// Keep unmodeled DSL statements local to their logical line. In particular
// a require or an extension before a method must not hide the method body.
other_line
    : ~NL+
    ;

body_statement
    : NL* (statement NL+ | body_extension NL+)* statement?
    ;

body_extension
    : ~(NL | END | ELSIF | ELSE | RBRACE) ~NL*
    ;

statement
    : expression
    ;

expression
    : object=expression LBRACK index=expression RBRACK #element_reference
    | receiver=expression DOT method=method_name call_arguments? call_block? #call
    | method=method_name argument_list call_block? #call
    | command=command_name bare_arguments call_block? #call
    | <assoc=right> left=expression operator=POW right=expression #binary
    | operator=(BANG | MINUS | PLUS | TILDE) operand=expression #unary
    | left=expression operator=(STAR | SLASH | PERCENT) right=expression #binary
    | left=expression operator=(PLUS | MINUS) right=expression #binary
    | left=expression operator=(LSHIFT | RSHIFT) right=expression #binary
    | left=expression operator=(LT | LE | GT | GE | CMP) right=expression #binary
    | left=expression operator=(EQ | NEQ | EQQ | MATCH | NMATCH) right=expression #binary
    | left=expression operator=AMP right=expression #binary
    | left=expression operator=(CARET | PIPE) right=expression #binary
    | left=expression operator=ANDAND right=expression #binary
    | left=expression operator=OROR right=expression #binary
    | <assoc=right> left=expression operator=ASSIGN right=expression #assignment
    | left=expression operator=OP_ASSIGN right=expression #operator_assignment
    | LPAREN expression RPAREN #paren_expression
    | IDENT #identifier
    | CONST #constant
    | IVAR #instance_variable
    | GVAR #global_variable
    | CVAR #class_variable
    | INT #integer
    | FLOAT #float
    | SYMBOL #simple_symbol
    | string #string_expr
    | array #array_expr
    | hash #hash_expr
    | TRUE #true
    | FALSE #false
    | NIL #nil
    | IF condition=expression THEN? consequence=body_statement (elsif_branch)* (else_branch)? END #if
    | UNLESS condition=expression THEN? consequence=body_statement (else_branch)? END #unless
    | WHILE condition=expression DO? body=body_statement END #while
    | UNTIL condition=expression DO? body=body_statement END #until
    | FOR pattern=for_pattern IN value=for_value body=body_statement END #for
    | DEF (IDENT DOT)? name=ident parameters=method_parameters? body=body_statement END #method
    | CLASS name=constant_name (LT constant_name)? body=body_statement END #class
    | MODULE name=constant_name body=body_statement END #module
    | RETURN expression? #return
    | BREAK #break
    | NEXT #next
    | REDO #redo
    | RETRY #retry
    | LBRACE body=body_statement RBRACE #block_expr
    ;

elsif_branch
    : ELSIF condition=expression THEN? consequence=body_statement (elsif_branch)* (else_branch)?
    ;

else_branch
    : ELSE body=body_statement
    ;

for_pattern
    : ident
    ;

for_value
    : expression
    ;

method_parameters
    : LPAREN (ident (COMMA ident)*)? RPAREN
    ;

call_arguments
    : argument_list
    | bare_arguments
    ;

argument_list
    : LPAREN (expression (COMMA expression)*)? RPAREN
    ;

bare_arguments
    : expression (COMMA expression)*
    ;

call_block
    : LBRACE block_parameters? body=body_statement RBRACE #do_block
    | DO block_parameters? body=body_statement END #do_block
    ;

block_parameters
    : PIPE ident (COMMA ident)* PIPE
    ;

array
    : LBRACK (expression (COMMA expression)*)? RBRACK
    ;

hash
    : LBRACE (pair (COMMA pair)*)? RBRACE
    ;

pair
    : hash_key_symbol COLON expression
    | SYMBOL ARROW expression
    | string ARROW expression
    ;

hash_key_symbol
    : ident
    ;

string
    : STRING_OPEN (string_content | escape_sequence | interpolation)* STRING_CLOSE
    | SQ_STRING
    | COMMAND_STRING
    ;

string_content
    : DQ_TEXT
    | DQ_HASH
    ;

escape_sequence
    : ESCAPE_SEQ
    ;

interpolation
    : INTERP_OPEN expression INTERP_CLOSE
    ;

ident
    : IDENT
    ;

method_name
    : ident
    ;

command_name
    : PUTS
    | PRINT
    | P
    ;

constant_name
    : CONST (COLON COLON CONST)*
    | ident
    ;
