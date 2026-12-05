/*
 [The "BSD licence"] Copyright (c) 2017 Sasa Coh, Michał Błotniak
 Copyright (c) 2019 Ivan
 Kochurkin, kvanttt@gmail.com, Positive Technologies 
 Copyright (c) 2019 Dmitry Rassadin,
 flipparassa@gmail.com,Positive Technologies All rights reserved. 
 Copyright (c) 2021 Martin
 Mirchev, mirchevmartin2203@gmail.com
 Copyright (c) 2023 Dmitry Litovchenko, i@dlitovchenko.ru
 
 Redistribution and use in source and binary forms, with or without modification, are permitted
 provided that the following conditions are met: 1. Redistributions of source code must retain the
 above copyright notice, this list of conditions and the following disclaimer. 2. Redistributions
 in
 binary form must reproduce the above copyright notice, this list of conditions and the
 following
 disclaimer in the documentation and/or other materials provided with the distribution.
 3. The name
 of the author may not be used to endorse or promote products derived from this
 software without
 specific prior written permission.
 
 THIS SOFTWARE IS PROVIDED BY THE AUTHOR
 ``AS IS'' AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING,
 BUT NOT LIMITED TO, THE IMPLIED
 WARRANTIES OF MERCHANTABILITY AND FITNESS FOR A PARTICULAR PURPOSE
 ARE DISCLAIMED. IN NO EVENT
 SHALL THE AUTHOR BE LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL,
 SPECIAL, EXEMPLARY, OR
 CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT LIMITED TO, PROCUREMENT OF
 SUBSTITUTE GOODS OR
 SERVICES;
 LOSS OF USE, DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER
 CAUSED AND ON ANY
 THEORY OF
 LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY, OR TORT (INCLUDING
 NEGLIGENCE OR
 OTHERWISE)
 ARISING IN ANY WAY OUT OF THE USE OF THIS SOFTWARE, EVEN IF ADVISED OF THE
 POSSIBILITY
 OF SUCH
 DAMAGE.
 */

/*
 * A Go grammar for ANTLR 4 derived from the Go Language Specification https://golang.org/ref/spec
 */

// $antlr-format alignTrailingComments true, columnLimit 150, minEmptyLines 1, maxEmptyLinesToKeep 1, reflowComments false, useTab false
// $antlr-format allowShortRulesOnASingleLine false, allowShortBlocksOnASingleLine true, alignSemicolons hanging, alignColons hanging

parser grammar GoParser;

// Insert here @header for C++ parser.

options {
    tokenVocab = GoLexer;
    superClass = GoParserBase;
}

@parser::adaptivePredict {}
@parser::structmembers { disableFastPrediction bool }

sourceFile
    : ws* packageClause (ws* importDecl ws*)* (( methodDecl | functionDecl | declaration) ws*)* EOF
    ;

packageClause
    : PACKAGE packageName ws*
    ;

packageName
    : IDENTIFIER
    ;

importDecl
    : IMPORT (importSpec | L_PAREN ws* (importSpec ws*)* R_PAREN)
    ;

importSpec
    : alias = (DOT | IDENTIFIER)? importPath
    ;

importPath
    : string_
    ;

declaration
    : constDecl
    | typeDecl
    | varDecl
    ;

constDecl
    : CONST ws* (constSpec ws* | L_PAREN ws* (constSpec ws*)* R_PAREN)
    ;

constSpec
    : identifierList ws* ASSIGN ws* expressionList
    | identifierList ws* type_ ws* ASSIGN ws* expressionList
    | identifierList
    ;

identifier
    : IDENTIFIER
    | NIL_LIT
    ;

identifierList
    : identifier (COMMA ws* identifier)*
    ;

expressionList
    : expression (COMMA ws* expression)*
    ;

typeDecl
    : TYPE (typeSpec | L_PAREN ws* (typeSpec ws*)* R_PAREN)
    ;

typeSpec
    : aliasDecl
    | typeDef
    ;

aliasDecl
    : IDENTIFIER typeParameters? ws* ASSIGN ws* type_
    ;

typeDef
    : IDENTIFIER typeParameters? type_
    ;

typeParameters
    : L_BRACKET ws* typeParameterDecl (COMMA ws* typeParameterDecl)* COMMA? ws* R_BRACKET
    ;

typeParameterDecl
    : identifierList ws* typeElement
    ;

typeElement
    : typeTerm (ws* OR ws* typeTerm)*
    ;

typeTerm
    : UNDERLYING? type_
    ;

// Function declarations

functionDecl
    : FUNC IDENTIFIER typeParameters? signature ws* block?
    ;

methodDecl
    : FUNC receiver IDENTIFIER typeParameters? signature ws* block?
    ;

receiver
    : parameters
    ;

varDecl
    : VAR ws* (varSpec | L_PAREN ws* (varSpec ws*)* R_PAREN)
    ;

varSpec
    : identifierList (type_ ws* (ASSIGN ws* expressionList)? | ASSIGN ws* expressionList)
    ;

block
    : L_CURLY ws* statementList? ws* R_CURLY
    ;

statementList
    : (statement ws*)+
    ;

statement
    : declaration
    | labeledStmt
    | simpleStmt
    | goStmt
    | returnStmt
    | breakStmt
    | continueStmt
    | gotoStmt
    | fallthroughStmt
    | block
    | ifStmt
    | switchStmt
    | selectStmt
    | forStmt
    | deferStmt
    ;

simpleStmt
    : sendStmt
    | shortVarDecl
    | exprSimpleStmt
    ;

/*
exprSimpleStmt 消歧 (SLL):
assignment / expressionStmt / incDecStmt 共享 expressionList 前缀，
判别点后移到 expressionList 之后的 assign_op / ++ / -- / eos。
*/
exprSimpleStmt
    : expressionList (
        assign_op ws* expressionList
        | (PLUS_PLUS | MINUS_MINUS)
      )?
    ;

assign_op
    : (PLUS | MINUS | OR | CARET | STAR | DIV | MOD | LSHIFT | RSHIFT | AMPERSAND | BIT_CLEAR)? ASSIGN
    ;

sendStmt
    : channel = expression RECEIVE data = expression
    ;

shortVarDecl
    : identifierList DECLARE_ASSIGN ws* expressionList
    ;

labeledStmt
    : IDENTIFIER COLON ws* forStmt?
    ;

returnStmt
    : RETURN expressionList?
    ;

breakStmt
    : BREAK IDENTIFIER?
    ;

continueStmt
    : CONTINUE IDENTIFIER?
    ;

gotoStmt
    : GOTO IDENTIFIER
    ;

fallthroughStmt
    : FALLTHROUGH
    ;

deferStmt
    : DEFER expression
    ;

ifStmt
    : IF ws* (expression | simpleStmt (SEMI | EOS) ws? expression) ws* block (ELSE ws* (ifStmt | block))?
    ;

switchStmt
    : exprSwitchStmt
    | typeSwitchStmt
    ;

exprSwitchStmt
    : SWITCH ws* (expression? | simpleStmt? (SEMI | EOS) ws? expression?) L_CURLY ws* exprCaseClause* ws* R_CURLY
    ;

exprCaseClause
    : exprSwitchCase COLON ws* statementList?
    ;

exprSwitchCase
    : CASE ws* expressionList
    | DEFAULT
    ;

typeSwitchStmt
    : SWITCH ws* (typeSwitchGuard | simpleStmt (SEMI | EOS) ws? typeSwitchGuard) L_CURLY ws* typeCaseClause* ws* R_CURLY
    ;

typeSwitchGuard
    : (IDENTIFIER DECLARE_ASSIGN)? primaryExpr DOT L_PAREN TYPE R_PAREN
    ;

typeCaseClause
    : typeSwitchCase COLON ws* statementList?
    ;

typeSwitchCase
    : CASE ws* typeList
    | DEFAULT
    ;

typeList
    : (type_ | NIL_LIT) (COMMA ws* (type_ | NIL_LIT))*
    ;

selectStmt
    : SELECT L_CURLY ws* commClause* ws* R_CURLY
    ;

commClause
    : commCase COLON ws* statementList?
    ;

commCase
    : CASE (sendStmt | recvStmt)
    | DEFAULT
    ;

recvStmt
    : (expressionList ASSIGN | identifierList DECLARE_ASSIGN)? recvExpr = expression
    ;

forStmt
    : FOR ws* (expression? | forClause | rangeClause?) ws* block
    ;

forClause
    : initStmt = simpleStmt? ws* expression? ws* postStmt = simpleStmt?
    ;

rangeClause
    : (expressionList ASSIGN | identifierList DECLARE_ASSIGN)? RANGE expression
    ;

goStmt
    : GO expression
    ;

type_
    : typeName typeArgs?
    | typeLit
    | L_PAREN type_ R_PAREN
    ;

typeArgs
    : L_BRACKET typeList COMMA? R_BRACKET
    ;

typeName
    : qualifiedIdent
    | IDENTIFIER
    ;

typeLit
    : arrayType
    | structType
    | pointerType
    | functionType
    | interfaceType
    | sliceType
    | mapType
    | channelType
    ;

arrayType
    : L_BRACKET arrayLength R_BRACKET elementType
    ;

arrayLength
    : expression
    ;

elementType
    : type_
    ;

pointerType
    : STAR type_
    ;

interfaceType
    : INTERFACE L_CURLY ws* ((methodSpec | typeElement) ws*)* R_CURLY
    ;

sliceType
    : L_BRACKET R_BRACKET elementType
    ;

// It's possible to replace `type` with more restricted typeLit list and also pay attention to nil maps
mapType
    : MAP L_BRACKET type_ R_BRACKET elementType
    ;

channelType
    : (CHAN | CHAN RECEIVE | RECEIVE CHAN) elementType
    ;

methodSpec
    : IDENTIFIER parameters result
    | IDENTIFIER parameters
    ;

functionType
    : FUNC signature
    ;

signature
    : parameters result?
    ;

result
    : parameters
    | type_
    ;

parameters
    : L_PAREN ws* (parameterDecl ws* (COMMA ws* parameterDecl ws*)* COMMA?)? ws* R_PAREN
    ;

parameterDecl
    : identifierList? ELLIPSIS? type_
    ;

expression
    : unary_op = (PLUS | MINUS | EXCLAMATION | CARET | STAR | AMPERSAND | RECEIVE) expression
    | expression mul_op = (STAR | DIV | MOD | LSHIFT | RSHIFT | AMPERSAND | BIT_CLEAR) ws* expression
    | expression add_op = (PLUS | MINUS | OR | CARET) ws* expression
    | expression rel_op = (
        EQUALS
        | NOT_EQUALS
        | LESS
        | LESS_OR_EQUALS
        | GREATER
        | GREATER_OR_EQUALS
    ) ws* expression
    | expression LOGICAL_AND ws* expression
    | expression LOGICAL_OR ws* expression
    | primaryExpr
    ;

primaryExpr
    : operand
    | conversion
    | methodExpr
    | primaryExpr (DOT ws* IDENTIFIER typeArgs? | index | slice_ | typeAssertion | arguments)
    ;

conversion
    : type_ L_PAREN ws* expression ws* (COMMA ws*)? R_PAREN
    ;

operand
    : literal
    | operandName typeArgs?
    | L_PAREN expression R_PAREN
    ;

literal
    : basicLit
    | compositeLit
    | functionLit
    ;

basicLit
    : NIL_LIT
    | integer
    | string_
    | char_
    | FLOAT_LIT
    ;

integer
    : DECIMAL_LIT
    | BINARY_LIT
    | OCTAL_LIT
    | HEX_LIT
    | IMAGINARY_LIT
    ;

operandName
    : IDENTIFIER
    ;

qualifiedIdent
    : IDENTIFIER ws* DOT ws* IDENTIFIER
    ;

compositeLit
    : literalType literalValue
    ;

literalType
    : structType
    | arrayType
    | L_BRACKET ELLIPSIS R_BRACKET elementType
    | sliceType
    | mapType
    | typeName typeArgs?
    ;

literalValue
    : L_CURLY ws* (elementList ws* COMMA?)? ws* R_CURLY
    ;

elementList
    : keyedElement (COMMA ws* keyedElement)*
    ;

keyedElement
    : ws* (key ws* COLON ws*)? element ws*
    ;

key
    : expression
    | literalValue
    ;

element
    : expression
    | literalValue
    ;

structType
    : STRUCT L_CURLY ws* (fieldDecl ws*)* R_CURLY
    ;

fieldDecl
    : (identifierList type_ | embeddedField) tag = string_?
    ;

string_
    : RAW_STRING_LIT
    | INTERPRETED_STRING_LIT
    ;

char_
    : RAW_CHAR_LIT
    ;

embeddedField
    : STAR? typeName typeArgs?
    ;

functionLit
    : FUNC signature block
    ; // function

index
    : L_BRACKET expression R_BRACKET
    ;

slice_
    : L_BRACKET (
        low = expression? COLON high = expression?
        | low = expression? COLON high = expression COLON max = expression
    ) R_BRACKET
    ;

typeAssertion
    : DOT L_PAREN type_ R_PAREN
    ;

arguments
    : L_PAREN ws* ((expressionList | type_ (COMMA ws* expressionList)?) ELLIPSIS? COMMA?)? ws* R_PAREN
    ;

methodExpr
    : type_ DOT IDENTIFIER
    ;

// ws: 匹配连续的空白和注释（用于避免 eos* 的状态爆炸）
// 注释会被 lexer 放在 HIDDEN 通道，可以通过特殊方式访问
// 简化规则，移除重叠分支，参考 YaklangParser 的设计
ws
    : EOS+
    | COMMENT
    | LINE_COMMENT
    ;

// eos: 单个语句结束符
eos
    : SEMI
    | EOS
    ;
