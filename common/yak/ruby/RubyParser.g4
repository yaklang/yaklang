parser grammar RubyParser;

options { tokenVocab = RubyLexer; }

program
    : (NL | statement NL)* EOF
    ;

// Keep unmodeled DSL statements local to their logical line. In particular
// a require or an extension before a method must not hide the method body.
body_statement
    : NL* (statement (NL+ statement)*)? NL*
    ;

statement
    : rightward_assignment
    | expression
    | multiple_assignment
    | ALIAS alias_name alias_name ((IF | UNLESS) expression)?
    | UNDEF alias_name (COMMA alias_name)* ((IF | UNLESS) expression)?
    ;

rightward_assignment
    : left=expression ARROW NL* right=expression
    ;

alias_name
    : definition_name ASSIGN?
    | SYMBOL
    ;

multiple_assignment
    : target_list NL* ASSIGN NL* expression_list ((IF | UNLESS) NL* condition=expression)?
    ;

target_list
    : target (NL* COMMA NL* target)* NL* COMMA?
    ;

target
    : target DOT NL* receiver_method_name #target_attr
    | target LBRACK NL* index_list? NL* RBRACK #target_index
    | ident #target_ident
    | CONST #target_const
    | IVAR #target_ivar
    | GVAR #target_gvar
    | CVAR #target_cvar
    | STAR target? #target_splat
    | LPAREN NL* target_list? NL* RPAREN #target_tuple
    ;

expression_list
    : (STAR expression? | expression) (NL* COMMA NL* (STAR expression? | expression))* NL* COMMA?
    ;

expression
    : object=expression LBRACK NL* indexes=index_list? NL* RBRACK #element_reference
    | object=expression COLONCOLON name=scoped_name argument_list? call_block? #scoped_constant
    | receiver=expression NL* DOT NL* method=receiver_method_name call_arguments? call_block? #call_receiver
    | method=method_name argument_list call_block? #call
    | method=method_name call_block #call
    | command=command_name (call_arguments | bare_arguments)? call_block? #call
    | left=expression operator=(DOTDOT | DOTDOTDOT) NL* right=expression #range
    | left=expression operator=DOTDOT #endless_range
    | operator=(DOTDOT | DOTDOTDOT) right=expression #beginless_range
    | LAMBDA parameters=method_parameters? call_block #lambda
    | <assoc=right> left=expression operator=POW NL* right=expression #binary
    | operator=(BANG | TILDE | NOT) operand=expression? #unary
    | left=expression operator=(STAR | SLASH | PERCENT) NL* right=expression #binary
    | left=expression operator=(PLUS | MINUS) NL* right=expression #binary
    | left=expression operator=(LSHIFT | RSHIFT) NL* right=expression #binary
    | left=expression operator=(LT | LE | GT | GE | CMP) NL* right=expression #binary
    | left=expression operator=(EQ | NEQ | EQQ | MATCH | NMATCH) NL* right=expression #binary
    | left=expression operator=AMP NL* right=expression #binary
    | left=expression operator=(CARET | PIPE) NL* right=expression #binary
    | left=expression operator=ANDAND NL* right=expression #binary
    | left=expression operator=OROR NL* right=expression #binary
    | condition=expression QUESTION NL* consequent=expression COLON NL* alternative=expression #ternary
    | <assoc=right> left=expression operator=ASSIGN NL* right=expression #assignment
    | left=expression operator=OP_ASSIGN NL* right=expression #operator_assignment
    | receiver=expression NL* DOT NL* method=receiver_method_name command_arguments call_block? #command_call_receiver
    | left=expression operator=(AND | OR | IN) NL* right=expression #binary
    | body=expression RESCUE NL* fallback=expression #rescue_modifier
    | body=expression modifier=(IF | UNLESS | WHILE | UNTIL) NL* condition=expression #modifier
    | BEGIN body=body_statement (rescue_clause)* (else_branch)? (ensure_clause)? END #begin
    | LPAREN NL* expression (NL* COMMA NL* expression)+ NL* RPAREN #tuple_expression
    | LPAREN NL* expression NL* RPAREN #paren_expression
    | LPAREN NL* expression (NL+ expression)+ NL* RPAREN #paren_multi_expression
    | LPAREN NL* multiple_assignment NL* RPAREN #paren_multiple_assignment
    | ident #identifier
    | method=method_name command_arguments call_block? #command_call
    | COLONCOLON? CONST argument_list? call_block? #constant
    | IVAR #instance_variable
    | GVAR #global_variable
    | CVAR #class_variable
    | INT #integer
    | FLOAT #float
    | SYMBOL #simple_symbol
    | CHAR_LITERAL #char_literal
    | REGEX #regex
    | string #string_expr
    | array #array_expr
    | hash #hash_expr
    | TRUE #true
    | FALSE #false
    | NIL #nil
    | CASE condition=expression? NL* (when_branch | in_branch)+ (else_branch)? NL* END #case
    | IF NL* condition=expression NL* THEN? consequence=body_statement (elsif_branch)* (else_branch)? END #if
    | UNLESS NL* condition=expression NL* THEN? consequence=body_statement (else_branch)? END #unless
    | WHILE NL* condition=expression NL* DO? body=body_statement END #while
    | UNTIL NL* condition=expression NL* DO? body=body_statement END #until
    | FOR pattern=for_pattern IN value=for_value body=body_statement END #for
    | DEF ((IDENT | CONST | CVAR | IVAR | GVAR) DOT)? name=definition_name ASSIGN? parameters=method_parameters? body=body_statement (rescue_clause)* (ensure_clause)? END #method
    | DEF ((IDENT | CONST | CVAR | IVAR | GVAR) DOT)? name=definition_name parameters=method_parameters? ASSIGN expression #endless_method
    | CLASS name=constant_name (LT superclass=expression)? body=body_statement END #class
    | CLASS LSHIFT expression body=body_statement END #singleton_class
    | MODULE name=constant_name body=body_statement END #module
    | modifier=(RETURN | BREAK | NEXT) (IF | UNLESS) NL* condition=expression #jump_modifier
    | RETURN expression_list? #return
    | BREAK expression? #break
    | NEXT expression? #next
    | REDO #redo
    | RETRY #retry
    | LBRACE body=body_statement RBRACE #block_expr
    ;

elsif_branch
    : ELSIF NL* condition=expression NL* THEN? consequence=body_statement (elsif_branch)* (else_branch)?
    ;

else_branch
    : ELSE body=body_statement
    ;

rescue_clause
    : RESCUE NL* exception_classes? (ARROW ident)? body=body_statement
    ;

exception_classes
    : exception_class (NL* COMMA NL* exception_class)*
    ;

exception_class
    : COLONCOLON? constant_name
    | STAR expression
    ;

ensure_clause
    : ENSURE body=body_statement
    ;

for_pattern
    : ident
    ;

for_value
    : expression
    ;

method_parameters
    : LPAREN NL* (parameter (NL* COMMA NL* parameter)* NL* COMMA?)? NL* RPAREN
    | parameter (COMMA parameter)*
    ;

parameter
    : (ident | keyword) (ASSIGN expression | COLON NL* expression?)?
    | STAR ident?
    | POW ident?
    | AMP ident?
    | DOTDOTDOT
    | LPAREN NL* (parameter (NL* COMMA NL* parameter)* NL* COMMA?)? NL* RPAREN
    ;

when_branch
    : WHEN NL* (STAR expression? | expression) (NL* COMMA NL* (STAR expression? | expression))* NL* THEN? body=body_statement
    ;

in_branch
    : IN NL* expression body=body_statement
    ;

call_arguments
    : argument_list
    | bare_arguments
    ;

argument_list
    : LPAREN NL* (argument (NL* COMMA NL* argument)* NL* COMMA?)? NL* RPAREN
    ;

bare_arguments
    : command_argument (NL* COMMA NL* command_tail_argument)* COMMA?
    ;

command_arguments
    : command_argument (NL* COMMA NL* command_tail_argument)*
    ;

command_tail_argument
    : STAR expression?
    | POW expression?
    | AMP expression?
    | DOTDOTDOT
    | command_argument
    ;

argument
    : hash_key_symbol COLON NL* expression?
    | string COLON NL* expression
    | expression
    | pair
    | MINUS expression
    | PLUS expression
    | STAR expression?
    | POW expression?
    | AMP expression?
    | DOTDOTDOT
    ;

index_list
    : argument (NL* COMMA NL* argument)* NL* COMMA?
    ;

command_argument
    : hash_key_symbol COLON NL* expression? #command_kw_arg
    | string COLON NL* expression #command_string_arg
    | left=expression COLON NL* right=expression #command_expr_colon_arg
    | left=expression ARROW NL* right=expression #command_arrow_arg
    | expression #command_expr_arg
    ;

call_block
    : NL* LBRACE block_parameters? body=body_statement (rescue_clause)* (ensure_clause)? RBRACE #do_block
    | NL* DO block_parameters? body=body_statement (rescue_clause)* (ensure_clause)? END #do_block
    ;

block_parameters
    : PIPE NL* (parameter (NL* COMMA NL* parameter)* NL* COMMA?)? PIPE
    ;

array
    : LBRACK NL* (argument (NL* COMMA NL* argument)* NL* COMMA?)? NL* RBRACK
    ;

hash
    : LBRACE NL* (pair (NL* COMMA NL* pair)* NL* COMMA?)? NL* RBRACE
    ;

pair
    : hash_key_symbol COLON NL* expression?
    | string COLON NL* expression
    | expression COLON NL* expression
    | expression ARROW NL* expression
    | POW expression
    ;

hash_key_symbol
    : ident
    | CONST
    | keyword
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
    | UNICODE_IDENT
    ;

method_name
    : ident
    ;

scoped_name
    : CONST
    | ident
    ;

receiver_method_name
    : ident
    | CONST
    | keyword
    | LBRACK RBRACK ASSIGN?
    | PLUS
    | MINUS
    | STAR
    | SLASH
    | PERCENT
    | POW
    | EQ
    | EQQ
    | NEQ
    | LT
    | LE
    | GT
    | GE
    | CMP
    | LSHIFT
    | RSHIFT
    | AMP
    | PIPE
    | CARET
    | TILDE
    | BANG
    | MATCH
    | NMATCH
    ;

callable_keyword
    : PUTS | PRINT | DEF | END | CLASS | MODULE | IN | DO | THEN | RETURN
    | BREAK | NEXT | REDO | RETRY | BEGIN | RESCUE | ENSURE | REQUIRE | REQUIRE_RELATIVE
    | ATTR_READER | ATTR_WRITER | ATTR_ACCESSOR | INCLUDE | EXTEND | RAISE | YIELD
    | ALIAS | UNDEF | TRUE | FALSE | NIL
    ;

keyword
    : callable_keyword | AND | OR | NOT | IF | ELSIF | ELSE | UNLESS | WHILE | UNTIL | FOR | CASE | WHEN | BEGIN
    ;

loop_kw_placeholder : ;

definition_name
    : ident
    | CONST
    | keyword
    | LBRACK RBRACK ASSIGN?
    | PLUS
    | MINUS
    | STAR
    | SLASH
    | PERCENT
    | POW
    | EQ
    | EQQ
    | NEQ
    | LT
    | LE
    | GT
    | GE
    | CMP
    | LSHIFT
    | RSHIFT
    | AMP
    | PIPE
    | CARET
    | TILDE
    | BANG
    | MATCH
    | NMATCH
    ;

command_name
    : PUTS
    | PRINT
    | REQUIRE
    | REQUIRE_RELATIVE
    | ATTR_READER
    | ATTR_WRITER
    | ATTR_ACCESSOR
    | INCLUDE
    | EXTEND
    | RAISE
    | YIELD
    ;

constant_name
    : COLONCOLON? CONST (COLONCOLON CONST)*
    | ident
    ;
