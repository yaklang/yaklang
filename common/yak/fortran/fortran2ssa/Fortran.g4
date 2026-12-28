grammar Fortran;

options { caseInsensitive = true; }

translation_unit
    : NL* (program NL* | module NL* | subroutine NL* | function NL* | statement NL*)* EOF
    ;

fallback_file
    : NL* (~EOF)* EOF
    ;

anyLine
    : ~(NL | EOF)+ NL?
    ;

unknownLine
    : ~(END | ENDPROGRAM | ENDMODULE | ENDSUBROUTINE | ENDFUNCTION | ENDIF | ENDDO | NL | EOF)
      (~(NL | EOF))*
      (NL | EOF)?
    ;

program
    : program_statement NL*
      ( statement NL*
      | subroutine NL*
      | function NL*
      | module NL*
      | contains_statement NL*
      )*
      end_program_statement? NL*
    ;

module
    : module_statement NL*
      ( statement NL*
      | subroutine NL*
      | function NL*
      | contains_statement NL*
      )*
      end_module_statement? NL*
    ;

subroutine
    : subroutine_statement NL*
      ( statement NL* )*
      end_subroutine_statement? NL*
    ;

function
    : function_statement NL*
      ( statement NL* )*
      end_function_statement? NL*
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
    : END PROGRAM ident? | ENDPROGRAM ident?
    ;

end_module_statement
    : END MODULE ident? | ENDMODULE ident?
    ;

end_subroutine_statement
    : END SUBROUTINE ident? | ENDSUBROUTINE ident?
    ;

end_function_statement
    : END FUNCTION ident? | ENDFUNCTION ident?
    ;

contains_statement
    : CONTAINS
    ;

statement
    : left=ident '=' right=expression #assignment_statement
    | left=ident '=>' right=expression #pointer_assignment_statement
    | PRINT format_identifier? (','? output_item_list)? #print_statement
    | WRITE '(' control_list ')' output_item_list? #write_statement
    | READ '(' control_list ')' output_item_list? #read_statement
    | CALL sub_name=ident arguments=argument_list? #call_statement
    | RETURN #return_statement
    | USE (~NL)* #use_statement
    | IMPLICIT (~NL)* #implicit_statement
    | (INTEGER | REAL | LOGICAL | CHARACTER | DOUBLE | TYPE | CLASS | PROCEDURE) (~NL)* #variable_declaration
    | IF '(' condition=expression ')' THEN NL*
      (statement NL*)*
      elseif_clause*
      else_clause?
      end_if_statement #if_statement
    | IF '(' condition=expression ')' statement #if_statement
    | do_statement NL* (statement NL*)* end_do_loop_statement #do_loop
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
    : ELSEIF '(' condition=expression ')' THEN NL*
      (statement NL*)*
    ;

else_clause
    : ELSE NL*
      (statement NL*)*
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
    | left=expression operator=('*' | '/' | '%') right=expression #math_expression
    | left=expression operator=('+' | '-') right=expression #math_expression
    | left=expression operator=REL_OP right=expression #relational_expression
    | left=expression operator=LOGICAL_OP right=expression #logical_expression
    | INT_LITERAL #number_literal
    | REAL_LITERAL #number_literal
    | STRING_LITERAL #string_literal
    | DOT_TRUE #boolean_literal
    | DOT_FALSE #boolean_literal
    | func_name=ident arguments=argument_list #function_call
    | ID #identifier
    | parenthesized_expression #paren_expression
    ;

parenthesized_expression
    : '(' expression ')'
    ;

argument_list
    : '(' (expression (',' expression)*)? ')'
    ;

ident
    : ID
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
REAL_LITERAL: ([0-9]+ '.' [0-9]* | '.' [0-9]+) ([eEdD] [+-]? [0-9]+)? ('_' [A-Za-z0-9]+)?
            | [0-9]+ [eEdD] [+-]? [0-9]+ ('_' [A-Za-z0-9]+)?;
INT_LITERAL: [0-9]+ ('_' [A-Za-z0-9]+)?;
STRING_LITERAL: '\'' ('\'\'' | ~'\'')* '\''
              | '"' ('""' | ~'"')* '"';
ID: [A-Za-z_] [A-Za-z0-9_]*;
COMMENT: '!' ~[\r\n]* -> skip;
WS: [ \t\u000C]+ -> skip;
NL: '\r'? '\n';
SEMI: ';' -> type(NL);
LINE_CONT: '&' [ \t]* ([eE]? '!' ~[\r\n]*)? '\r'? '\n' -> skip;
LEAD_CONT: '&' [ \t]* -> skip;
OTHER: . -> skip;
