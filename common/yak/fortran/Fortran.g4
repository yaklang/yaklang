grammar Fortran;

options { caseInsensitive = true; }

translation_unit
    : (NL | program NL | module NL | subroutine NL | function NL | statement NL | unmatched_end NL)* EOF
    ;

// Each alternative consumes exactly one terminating newline. Keep directives,
// extensions and fragments local rather than discarding an entire source file.
unmatched_end
    : (END | ENDPROGRAM | ENDMODULE | ENDSUBROUTINE | ENDFUNCTION) ~NL*
    ;

program
    : program_statement NL (NL | subroutine NL | function NL | statement NL)* end_program_statement
    ;

module
    : module_statement NL (NL | subroutine NL | function NL | statement NL)* end_module_statement
    ;

subroutine
    : subroutine_statement NL (NL | statement NL)* end_subroutine_statement
    ;

function
    : function_statement NL (NL | statement NL)* end_function_statement
    ;

program_statement
    : PROGRAM ident?
    ;

module_statement
    : MODULE ident
    ;

subroutine_statement
    : (RECURSIVE | PURE | ELEMENTAL)* SUBROUTINE name=ident parameters?
    ;

function_statement
    : (RECURSIVE | PURE | ELEMENTAL | INTEGER | REAL | LOGICAL | CHARACTER | DOUBLE)*
      FUNCTION name=ident parameters? function_result?
    ;

parameters
    : '(' ((keyword_argument | ident) (',' (keyword_argument | ident))*)? ')'
    ;

keyword_argument
    : name=ident '=' expression
    ;

function_result
    : RESULT '(' ident ')'
    ;

end_program_statement
    : END (PROGRAM ident?)? | ENDPROGRAM ident?
    ;

end_module_statement
    : END (MODULE ident?)? | ENDMODULE ident?
    ;

end_subroutine_statement
    : END (SUBROUTINE ident?)? | ENDSUBROUTINE ident?
    ;

end_function_statement
    : END (FUNCTION ident?)? | ENDFUNCTION ident?
    ;

statement
    : left=ident '=' right=expression #assignment_statement
    | target=component_ref '=' right=expression #component_assignment
    | TYPE '(' ident ')' '::'? names+=ident (',' names+=ident)* #derived_declaration
    | left=ident '=>' right=expression #pointer_assignment_statement
    | PRINT format_identifier? (','? output_item_list)? #print_statement
    | WRITE '(' control_list ')' output_item_list? #write_statement
    | READ '(' control_list ')' output_item_list? #read_statement
    | CALL sub_name=ident arguments=argument_list? #call_statement
    | RETURN #return_statement
    | CONTAINS #contains_statement
    | USE (~NL)* #use_statement
    | IMPLICIT (~NL)* #implicit_statement
    | (INTEGER | REAL | LOGICAL | CHARACTER | DOUBLE) '::'? init_decl_item (',' init_decl_item)* #initialized_declaration_statement
    | (INTEGER | REAL | LOGICAL | CHARACTER | DOUBLE | TYPE | CLASS | PROCEDURE) (~NL)* #variable_declaration
    // Prefer a clause or block terminator over the other_statement fallback.
    | IF '(' condition=expression ')' THEN NL
      (NL | statement NL)*?
      elseif_clause*
      else_clause?
      end_if_statement #if_statement
    | IF '(' condition=expression ')' statement #if_statement
    | do_statement NL (NL | statement NL)*? end_do_loop_statement #do_loop
    | SELECT CASE '(' selector=expression ')' NL NL* case_clause+ (END SELECT | ENDSELECT) #select_case_statement
    | END (TYPE | ID | SELECT) ~NL* #other_statement
    | ~(END | ENDPROGRAM | ENDMODULE | ENDSUBROUTINE | ENDFUNCTION | NL) ~NL* #other_statement
    ;

component_ref
    : base=ident ('%' members+=ident)+
    ;

case_clause
    : CASE (DEFAULT | '(' labels+=expression (',' labels+=expression)* ')') NL (NL | statement NL)*?
    ;

init_decl_item
    : name=ident ('=' value=expression)?
    ;

do_statement
    : DO loop_control_expression
    | DO while_statement
    | DO
    ;

while_statement
    : WHILE '(' condition=expression ')'
    ;

loop_control_expression
    : ident '=' expression (',' expression)*
    ;

end_do_loop_statement
    : END DO ident? | ENDDO ident?
    ;

elseif_clause
    : (ELSEIF | ELSE IF) '(' condition=expression ')' THEN NL
      (NL | statement NL)*?
    ;

else_clause
    : ELSE NL
      (NL | statement NL)*?
    ;

end_if_statement
    : END IF | ENDIF
    ;

format_identifier
    : '*'
    | '(' expression ')'
    ;

control_list
    : ~(')' | NL | EOF)*
    ;

output_item_list
    : expression (',' expression)*
    ;

expression
    : <assoc=right> left=expression operator='**' right=expression #math_expression
    | operator=('+' | '-' | DOT_NOT) argument=expression #unary_expression
    | left=expression operator=('*' | '/') right=expression #math_expression
    | left=expression operator=('+' | '-') right=expression #math_expression
    | left=expression operator=REL_OP right=expression #relational_expression
    | left=expression operator=LOGICAL_OP right=expression #logical_expression
    | INT_LITERAL #number_literal
    | REAL_LITERAL #number_literal
    | STRING_LITERAL #string_literal
    | DOT_TRUE #boolean_literal
    | DOT_FALSE #boolean_literal
    | func_name=ident arguments=argument_list #function_call
    | component_ref #component_expression
    | ident #identifier
    | parenthesized_expression #paren_expression
    ;

parenthesized_expression
    : '(' expression ')'
    ;

argument_list
    : '(' ((ident '=')? expression (',' (ident '=')? expression)*)? ')'
    ;

ident
    : ID | SELECT | CASE | DEFAULT | ENDSELECT
    ;

REL_OP: '==' | '/=' | '<=' | '>=' | '<' | '>' | DOT_EQ | DOT_NE | DOT_LT | DOT_LE | DOT_GT | DOT_GE;
LOGICAL_OP: DOT_AND | DOT_OR | DOT_EQV | DOT_NEQV;
DOT_TRUE: '.true.';
DOT_FALSE: '.false.';
DOT_AND: '.and.';
DOT_OR: '.or.';
DOT_NOT: '.not.';
DOT_EQV: '.eqv.';
DOT_NEQV: '.neqv.';
DOT_EQ: '.eq.';
DOT_NE: '.ne.';
DOT_LT: '.lt.';
DOT_LE: '.le.';
DOT_GT: '.gt.';
DOT_GE: '.ge.';
PROGRAM: 'program';
MODULE: 'module';
SUBROUTINE: 'subroutine';
FUNCTION: 'function';
CONTAINS: 'contains';
END: 'end';
ENDPROGRAM: 'endprogram';
ENDMODULE: 'endmodule';
ENDSUBROUTINE: 'endsubroutine';
ENDFUNCTION: 'endfunction';
ENDIF: 'endif';
ENDDO: 'enddo';
IF: 'if';
THEN: 'then';
ELSEIF: 'elseif';
ELSE: 'else';
DO: 'do';
WHILE: 'while';
PRINT: 'print';
WRITE: 'write';
READ: 'read';
CALL: 'call';
RETURN: 'return';
USE: 'use';
IMPLICIT: 'implicit';
INTEGER: 'integer';
REAL: 'real';
LOGICAL: 'logical';
CHARACTER: 'character';
DOUBLE: 'double';
TYPE: 'type';
CLASS: 'class';
PROCEDURE: 'procedure';
RESULT: 'result';
RECURSIVE: 'recursive';
PURE: 'pure';
ELEMENTAL: 'elemental';
SELECT: 'select';
CASE: 'case';
DEFAULT: 'default';
ENDSELECT: 'endselect';
REAL_LITERAL: ([0-9]+ '.' [0-9]* | '.' [0-9]+) ([ed] [+-]? [0-9]+)? ('_' [a-z0-9]+)?
            | [0-9]+ [ed] [+-]? [0-9]+ ('_' [a-z0-9]+)?;
INT_LITERAL: [0-9]+ ('_' [a-z0-9]+)?;
fragment STRING_CONT: '&' [ \t]* '\r'? '\n' [ \t]* '&';
STRING_LITERAL: '\'' ('\'\'' | STRING_CONT | ~['\r\n])* '\''
              | '"' ('""' | STRING_CONT | ~["\r\n])* '"';
ID: [a-z_] [a-z0-9_]*;
COMMENT: '!' ~[\r\n]* -> skip;
WS: [ \t\u000C]+ -> skip;
NL: '\r'? '\n';
SEMI: ';' -> type(NL);
LINE_CONT: '&' [ \t]* ('!' ~[\r\n]*)? '\r'? '\n' -> skip;
LEAD_CONT: '&' [ \t]* -> skip;
OTHER: .;
