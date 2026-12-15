/*
 [The "BSD licence"] Copyright (c) 2013 Sam Harwell All rights reserved.
 
 Redistribution and use
 in source and binary forms, with or without modification, are permitted
 provided that the
 following conditions are met: 1. Redistributions of source code must retain the
 above copyright
 notice, this list of conditions and the following disclaimer. 2. Redistributions in
 binary form
 must reproduce the above copyright notice, this list of conditions and the following
 disclaimer
 in
 the documentation and/or other materials provided with the distribution. 3. The name
 of the
 author
 may not be used to endorse or promote products derived from this software without
 specific
 prior
 written permission.
 
 THIS SOFTWARE IS PROVIDED BY THE AUTHOR ``AS IS'' AND ANY
 EXPRESS OR
 IMPLIED
 WARRANTIES, INCLUDING,
 BUT NOT LIMITED TO, THE IMPLIED WARRANTIES OF
 MERCHANTABILITY AND
 FITNESS
 FOR A PARTICULAR PURPOSE
 ARE DISCLAIMED. IN NO EVENT SHALL THE
 AUTHOR BE LIABLE FOR ANY
 DIRECT,
 INDIRECT, INCIDENTAL,
 SPECIAL, EXEMPLARY, OR CONSEQUENTIAL
 DAMAGES (INCLUDING, BUT NOT
 LIMITED TO,
 PROCUREMENT OF
 SUBSTITUTE GOODS OR SERVICES; LOSS OF
 USE, DATA, OR PROFITS; OR
 BUSINESS
 INTERRUPTION) HOWEVER
 CAUSED AND ON ANY THEORY OF LIABILITY,
 WHETHER IN CONTRACT,
 STRICT
 LIABILITY, OR TORT (INCLUDING
 NEGLIGENCE OR OTHERWISE) ARISING IN
 ANY WAY OUT OF THE USE
 OF THIS
 SOFTWARE, EVEN IF ADVISED OF THE
 POSSIBILITY OF SUCH DAMAGE.
 */

/** C 2011 grammar built from the C11 Spec */

// $antlr-format alignTrailingComments true, columnLimit 150, minEmptyLines 1, maxEmptyLinesToKeep 1, reflowComments false, useTab false
// $antlr-format allowShortRulesOnASingleLine false, allowShortBlocksOnASingleLine true, alignSemicolons hanging, alignColons hanging

parser grammar CParser;

// ANTLR-friendly C parser grammar

options {
    tokenVocab = CLexer;
}

@parser::adaptivePredict {}
@parser::structmembers { disableFastPrediction bool }

// --- Primary Expressions ---
primaryExpression
    : Identifier
    | Constant
    | stringLiteralExpression
    | '(' eos* expression eos* ')'
    | genericSelection
    | '__extension__'? '(' eos* compoundStatement eos* ')'
    | '__builtin_va_arg' '(' eos* unaryExpression eos* ',' eos* typeName eos* ')'
    | '__builtin_offsetof' '(' eos* typeName eos* ',' eos* unaryExpression eos* ')'
    | availabilityExpression
    | macroCallExpression  // Support macro calls in expressions (e.g., INTERLEAVE_OUTPUT(16))
    ;

// Adjacent literals can include unexpanded string macros, such as
// TEST_DIR_PATH "%s", "%" PRId64, and "limit: " STRINGIFY(LIMIT) " bytes".
stringLiteralExpression
    : Identifier? StringLiteral (StringLiteral | Identifier ('(' (Identifier | Constant) ')')? StringLiteral)* Identifier?
    ;

genericSelection
    : '_Generic' '(' eos* coreExpression eos* ',' eos* genericAssocList eos* ')'
    ;

genericAssocList
    : genericAssociation (',' eos* genericAssociation)*
    ;

genericAssociation
    : (typeName | 'default') ':' coreExpression
    ;

// --- Postfix/Unary/Cast Expressions ---
// Optimized: Use postfixSuffix to support chained operations and reduce recursion depth
/*
postfixExpression 消歧 (SLL):
后缀 ++/-- 并入 postfixSuffix，与 primary+postfixSuffix* 走同一条 ATN 路径。
*/
postfixExpression
    : ('__extension__'? primaryExpression | '__extension__'? '(' typeName ')' '{' initializerList ','? '}') postfixSuffix*
    ;

// Postfix suffix operations: supports chained operations like func()[0].field
// This reduces recursion depth and improves parsing performance for complex expressions
// Note: Using * quantifier instead of recursion to avoid left recursion issues
postfixSuffix
    : '[' eos* expression eos* ']'
    | '(' eos* argumentExpressionList? eos* ')'
    | ('.' | '->') Identifier
    | PlusPlus
    | MinusMinus
    ;

// Postfix expression that can be used as lvalue (excluding function calls)
postfixExpressionLvalue
    : (primaryExpression | '__extension__'? '(' typeName ')' '{' initializerList ','? '}') postfixSuffixLvalue*
    | postfixSuffixLvalue
    ;

// Postfix suffix for lvalue expressions (no function calls)
// Note: Using * quantifier instead of recursion to avoid left recursion issues
postfixSuffixLvalue
    : '[' eos* expression eos* ']'
    | postfixSuffixLvalue ('.' | '->') Identifier
    | ('.' | '->') Identifier
    ;

argumentExpressionList
    : macroArgument (',' eos* macroArgument)*
    ;

// Macro argument: can be an expression, a type name, a single operator, or any token sequence
// This handles cases like:
// - FUN(fmin, double, <) where < is passed as a macro parameter
// - ARRAY_RENAME(3d_array) where 3d_array starts with a digit
// - DECLARE_ALIGNED(SBC_ALIGN, int32_t, name) where int32_t is a type name
macroArgument
    : expression
    | typeName  // Support type names as macro arguments (e.g., int32_t in DECLARE_ALIGNED)
    | DigitSequence Identifier?  // Support identifiers starting with digits (e.g., 3d_array)
    | (Less | Greater | LessEqual | GreaterEqual | Equal | NotEqual | Plus | Minus | Star | Div | Mod | LeftShift | RightShift | And | Or | Caret | AndAnd | OrOr | Tilde | Not | PlusPlus | MinusMinus)
    ;

unaryExpression
    : ('++' | '--') eos* leftExpression
    | '*' eos* unaryExpression
    | '&' eos* leftExpression
    | ('sizeof' | '_Alignof') eos* unaryExpression
    | ('sizeof' | '_Alignof') '(' eos* ('*'* eos* typeName | unaryExpression) eos* ')'
    | '&&' eos* unaryExpression
    | postfixExpression
    ;

castExpression
    : '__extension__'? '(' eos* typeName eos* ')' eos* castOperand
    | unaryExpression
    | DigitSequence
    ;

// Operand of an explicit cast. C permits a unary operator here, and code such
// as `(zval*)-1`, `(zend_uchar)~*p` or `(int)!x` relies on it. Builtin-type
// casts also reach `expression`, but a typedef or struct/union tag cannot.
castOperand
    : (Plus | Minus | Tilde | Not | Caret) eos* castOperand
    | castExpression
    ;

// Keyword-only casts. Used by coreExpression so `(void) x;` / `(int) y`
// are not predicted as `'(' expression ')'` (type keywords are not in
// expression FIRST, which would otherwise fail SLL on unused-var casts).
builtinCastType
    : typeQualifier* builtinScalarType+ typeQualifier* pointer?
    ;

builtinScalarType
    : 'void'
    | 'char'
    | 'short'
    | 'int'
    | 'long'
    | 'long long'
    | 'float'
    | 'double'
    | 'long double'
    | '_Bool'
    | '_Complex'
    | bitIntSpecifier
    | 'signed'
    | 'unsigned'
    | '__m128'
    | '__m128d'
    | '__m128i'
    ;

// --- Binary Expressions ---
/*
coreExpression 消歧 (SLL):
assignPrefix 统一 cast 与 *cast 左值前缀，判别点后移到 assignmentOperator。
*/
coreExpression
    : '(' eos* builtinCastType eos* ')' eos* expression (assignmentOperator eos* expression)?
    | assignPrefix (assignmentOperator eos* expression)?
    | complexCoreExpression
    ;

assignPrefix
    : '*' eos* castExpression
    | castExpression
    ;

complexCoreExpression
    : expression
    ;

assignmentExpression
    : leftExpression eos* assignmentOperator eos* expression
    ;

assignmentExpressions
    : assignmentExpression (',' eos* assignmentExpression)*
    ;

assignmentOperator
    : '='
    | '*='
    | '/='
    | '%='
    | '+='
    | '-='
    | '<<='
    | '>>='
    | '&='
    | '^='
    | '|='
    ;

expressionList
    : expression (',' eos* expression)*
    ;

statementsExpression
    : '(' '{' statement* expression? Semi? '}' ')'
    ;

// --- Left Value Expressions ---
leftExpression
    : '*' eos* unaryExpression
    | '*' eos* castExpression
    | postfixExpressionLvalue
    | '(' eos* leftExpression eos* ')'
    ;

expression
    : unary_op = (Tilde | Plus | Minus | Not | Caret | Star | And) eos* expression
    | expression mul_op = (Star | Div | Mod | LeftShift | RightShift | And) eos* expression
    | expression add_op = (Plus | Minus | Or | Caret) eos* expression
    | expression rel_op = (Equal | NotEqual | Less | LessEqual | Greater | GreaterEqual) eos* expression
    | expression AndAnd eos* expression
    | expression OrOr eos* expression
    | '(' eos* builtinCastType eos* ')' eos* expression
    | '(' eos* expression eos* ')'
    | '(' eos* coreExpressions eos* ')'
    | expression ('?' eos* expression ':' eos* expression)
    | castExpression
    | assignmentExpression
    | statementsExpression
    // NOTE: do NOT allow declarationSpecifier here. Type keywords (int/void/…)
    // in expression FIRST make AdaptivePredict prefer statement for
    // `int *p = 0;`, which is not an lvalue/`a*b` form and breaks SSA.
    ;

// --- Declarations ---
declaration
    : declarationSpecifier eos* initDeclaratorList? gccAttributeSpecifier* eos* Semi
    // Macro-as-declaration only when there is an initializer (e.g. DECLARE_ALIGNED(...)[8] = {...}).
    // Without requiring '=', call-like forms such as free(p); would be misparsed as declarations
    // if blockItem preferred declaration over statement.
    | macroCallExpression declaratorSuffix* eos* '=' eos* initializer eos* Semi
    | staticAssertDeclaration
    ;

declarationSpecifiers
    : declarationSpecifier (',' eos* declarationSpecifier)?
    ;

declarationSpecifiers2
    : declarationSpecifier (',' eos* declarationSpecifier)?
    ;

declarationSpecifier
    // Unexpanded declspec macros before a real type: `WEPOLL_EXPORT int foo()`
    // and `WEPOLL_EXPORT HANDLE foo()`. One Identifier, not Identifier+:
    // greedy Identifier+ would eat HANDLE and leave no typeSpecifier.
    // Do not prefix typeSpecifier with optional structOrUnion: that steals
    // `struct tag {` from structOrUnionSpecifier after SLL sees many `struct tag;`.
    // An alignment specifier can accompany a storage class and type. It
    // cannot stand in for the type or qualify an individual pointer.
    : Identifier (storageClassSpecifier | typeQualifier | functionSpecifier | alignmentSpecifier)* typeSpecifier (typeQualifier | alignmentSpecifier)*
    | (storageClassSpecifier | typeQualifier | functionSpecifier | alignmentSpecifier)* (
        typeSpecifier
        | macroCallExpression
        | Identifier
    ) (typeQualifier | alignmentSpecifier)*
    ;

initDeclaratorList
    : initDeclarator (',' eos* initDeclarator)*
    ;

initDeclarator
    // More specific alts first so SLL sees LA(2)='*' for
    // `IMAGE_SYMBOL_EX, UNALIGNED *PIMAGE_SYMBOL_EX`.
    : typeQualifier+ pointer directDeclarator ('=' initializer)?
    | Identifier pointer directDeclarator ('=' initializer)?
    | declarator ('=' initializer)?
    ;

storageClassSpecifier
    : 'typedef'
    | 'extern'
    | 'static'
    | '_Thread_local'
    | 'auto'
    | 'register'
    ;

typeSpecifier
    : 'unsigned' ('long' 'long' | 'long long') 'int'?
    | 'unsigned' 'long' 'int'?
    | 'unsigned' 'short' 'int'?
    | 'signed' ('long' 'long' | 'long long') 'int'?
    | 'signed' 'long' 'int'?
    | 'long' 'int'
    | 'short' 'int'
    | 'void'
    | 'char'
    | 'short'
    | 'int'
    | 'long'
    | 'long long' ('signed' | 'unsigned')? 'int'?
    | 'long' ('signed' | 'unsigned') 'int'?
    | ('float' | 'double' | 'long double') '_Complex'?
    | '_Bool'
    | '_Complex' ('float' | 'double' | 'long double')?
    | bitIntSpecifier
    | '__m128'
    | '__m128d'
    | '__m128i'
    | '__extension__' '(' ('__m128' | '__m128d' | '__m128i') ')'
    | 'signed'
    | 'unsigned'
    | atomicTypeSpecifier
    | structOrUnionSpecifier
    | enumSpecifier
    | typedefName
    | '__typeof__' '(' expression ')'
    ;

structOrUnionSpecifier
    // Trailing names after `}` belong to initDeclaratorList (`typedef struct { } A, *B`).
    // Left-factor `{` onto the named form so SLL uses LA(1) after the tag
    // instead of uniquely predicting the no-brace alt after many `struct tag;`.
    : structOrUnion eos* structAttr* eos* Identifier ( '{' eos* structDeclarationList eos* '}' )?
    | structOrUnion eos* structAttr* eos* '{' eos* structDeclarationList eos* '}'
    ;

structAttr
    : gccAttributeSpecifier
    | macroCallExpression
    | '__declspec' '(' eos* Identifier (eos* '(' eos* argumentExpressionList? eos* ')')? eos* ')'
    ;

structOrUnion
    : 'struct'
    | 'union'
    ;

structDeclarationList
    : (structDeclaration ws*)*
    ;

structDeclaration
    // COM vtable members must beat macroCallExpression: after many
    // LIST_ENTRY(foo) fields, SLL uniquely predicts HRESULT(...) as a macro.
    : Identifier '(' eos* vcSpecificModifer eos* pointer directDeclarator eos* ')' gccDeclaratorExtension* declaratorSuffix* eos* Semi
    | Identifier '(' eos* Identifier eos* pointer directDeclarator eos* ')' gccDeclaratorExtension* declaratorSuffix* eos* Semi
    | specifierQualifierList eos* structDeclaratorList eos* Semi
    | specifierQualifierList eos* Semi
    | staticAssertDeclaration
    | macroCallExpression eos* structDeclaratorList eos* Semi
    // Unexpanded OLE/COM vtable wrappers around stdcall function-pointer members.
    | 'BEGIN_INTERFACE'
    | 'END_INTERFACE'
    ;

specifierQualifierList
    : (typeSpecifier | typeQualifier | alignmentSpecifier | gccAttributeSpecifier) specifierQualifierList?
    ;

structDeclaratorList
    : structDeclarator (',' eos* structDeclarator)*
    ;

structDeclarator
    : declarator
    | declarator? ':' eos* expression
    ;

enumSpecifier
    : 'enum' eos* gccAttributeSpecifier* eos* Identifier ( '{' eos* enumeratorList eos* ','? eos* '}' )?
    | 'enum' eos* gccAttributeSpecifier* eos* '{' eos* enumeratorList eos* ','? eos* '}'
    ;

enumeratorList
    : enumerator (',' eos* enumerator)*
    ;

enumerator
    : Identifier eos* gccAttributeSpecifier ('=' eos* expression)?
    | Identifier ('=' eos* expression)?
    | '(' eos* expression eos* ')' ('=' eos* expression)?
    ;

atomicTypeSpecifier
    : Atomic '(' eos* typeName eos* ')'
    ;

typeQualifier
    : 'const'
    | 'restrict'
    | 'volatile'
    | Atomic
    | 'signed'
    | 'unsigned'
    | 'UNALIGNED'
    | '__unaligned'
    ;

functionSpecifier
    : 'inline'
    | '_Noreturn'
    | '__inline__'
    | '__stdcall'
    | gccAttributeSpecifier
    | '__declspec' '(' Identifier ')'
    ;

alignmentSpecifier
    : '_Alignas' '(' eos* (typeName | expression) eos* ')'
    ;

declarator
    : gccAttributeSpecifier* pointer? directDeclarator gccDeclaratorExtension*
    ;

// Optimized: Use arraySuffix and functionSuffix to reduce recursion depth
// This significantly improves performance for multi-dimensional arrays like int arr[2][32][32][2]
directDeclarator
    : Identifier ('.' Identifier)* declaratorSuffix*
    | macroCallExpression declaratorSuffix*  // Support macro calls as function names, e.g., ARRAY_RENAME(3d_array)(...)
    // MSVC calling-convention pointers must precede '(' declarator ')'.
    // Otherwise SLL treats `(__cdecl *_fn)` as '(' + vcSpecificModifer + Identifier
    // and fails on '*'.
    | '(' eos* vcSpecificModifer eos* declarator eos* ')' declaratorSuffix*
    // Unexpanded WINAPI/NTAPI/CALLBACK: require '*' so `(foo)` stays a grouped name.
    | '(' eos* Identifier eos* (Identifier eos*)? pointer directDeclarator eos* ')' declaratorSuffix*
    | '(' eos* declarator eos* ')' declaratorSuffix*
    | Identifier ':' eos* DigitSequence
    | vcSpecificModifer eos* Identifier declaratorSuffix*
    ;

// Declarator suffix: array dimensions or function parameters
// This allows matching multiple array dimensions in one pass, reducing recursion depth
declaratorSuffix
    : arraySuffix
    | functionSuffix
    ;

// Array suffix: matches one or more array dimensions
// Optimized to handle multi-dimensional arrays efficiently
arraySuffix
    : '[' eos* typeQualifierList? eos* expression? eos* ']'
    | '[' eos* 'static' eos* typeQualifierList? eos* expression eos* ']'
    | '[' eos* typeQualifierList eos* 'static' eos* expression eos* ']'
    | '[' eos* typeQualifierList? eos* '*' eos* ']'
    ;

// Function suffix: matches function parameters
functionSuffix
    : '(' eos* parameterTypeList eos* ')'
    | '(' eos* identifierList? eos* ')'
    ;

vcSpecificModifer
    // Legacy headers may apply the same convention through two aliases.
    // Do not accept a mixture of incompatible conventions.
    : Cdecl+
    | '__clrcall'+
    | '__stdcall'+
    | '__fastcall'+
    | '__thiscall'+
    | '__vectorcall'+
    ;

gccDeclaratorExtension
    : Asm
    | gccAttributeSpecifier
    | Identifier ('(' gccAttributeList ')')?
    ;

gccAttributeSpecifier
    : Attribute__ '(' eos* '(' eos* gccAttributeList? eos* ')' eos* ')'
    ;

gccAttributeList
    : gccAttribute (',' eos* gccAttribute)*
    ;

gccAttribute
    : ~(',' | '(' | ')') ('(' argumentExpressionList? ')')?
    | Identifier ('(' argumentExpressionList? ')')?
    ;

pointer
    : pointerPart+
    ;

pointerPart
    : ('*' | '^') typeQualifierList?
    ;

typeQualifierList
    : typeQualifier+
    ;

parameterTypeList
    : parameterList (',' eos* '...'? eos*)?
    ;

parameterList
    : parameterDeclaration (',' eos* parameterDeclaration)*
    ;

parameterDeclaration
    : declarationSpecifier declarator
    | declarationSpecifier abstractDeclarator?
    ;

identifierList
    : Identifier (',' eos* Identifier)*
    ;

typeName
    : specifierQualifierList abstractDeclarator?
    | typeName ('.' | '->') Identifier
    ;

abstractDeclarator
    : vcSpecificModifer pointer
    | pointer
    | pointer? directAbstractDeclarator gccDeclaratorExtension*
    ;

// Optimized: Use abstractDeclaratorSuffix to reduce recursion depth
directAbstractDeclarator
    // MSVC/WINAPI function-pointer casts: `(NTSTATUS(__stdcall*) (HANDLE, ...))`
    // and unexpanded `(NTSTATUS(NTAPI*) (HANDLE, ...))`.
    : '(' eos* vcSpecificModifer eos* abstractDeclarator eos* ')' gccDeclaratorExtension* abstractDeclaratorSuffix*
    | '(' eos* Identifier eos* pointer eos* ')' gccDeclaratorExtension* abstractDeclaratorSuffix*
    | '(' eos* abstractDeclarator eos* ')' gccDeclaratorExtension* abstractDeclaratorSuffix*
    | abstractDeclaratorSuffix+
    ;

// Abstract declarator suffix: array dimensions or function parameters
abstractDeclaratorSuffix
    : abstractArraySuffix
    | abstractFunctionSuffix
    ;

// Abstract array suffix: matches array dimensions in abstract declarators
abstractArraySuffix
    : '[' eos* typeQualifierList? eos* coreExpression? eos* ']'
    | '[' eos* 'static' eos* typeQualifierList? eos* coreExpression eos* ']'
    | '[' eos* typeQualifierList eos* 'static' eos* coreExpression eos* ']'
    | '[' eos* '*' eos* ']'
    ;

// Abstract function suffix: matches function parameters in abstract declarators
abstractFunctionSuffix
    : '(' eos* parameterTypeList? eos* ')' gccDeclaratorExtension*
    ;

typedefName
    // Identifier only. `struct tag` is structOrUnionSpecifier; an optional
    // structOrUnion here uniquely predicts SLL on large TUs and then rejects `{`.
    : Identifier
    ;

initializer
    : expression
    | '{' eos* initializerList? eos* ','? eos* '}'
    ;

initializerList
    : designation? initializer (',' eos* designation? initializer)*
    ;

designation
    : designatorList eos* '='
    ;

designatorList
    : designator+
    ;

designator
    : '[' eos* expression eos* ']'
    | '.' eos* Identifier
    ;

staticAssertDeclaration
    : '_Static_assert' eos* '(' eos* expression eos* ',' eos* StringLiteral+ eos* ')' eos* Semi
    ;

// --- Statements ---
statement
    : Identifier ':' eos* statement?  // Labeled statement
    | compoundStatement
    // Only `(void)`, not builtinCastType: `(const struct T*)` would otherwise
    // train the `(` decision and later reject `(void) x;`.
    | '(' 'void' pointer? ')' expression eos* Semi
    | expressionStatement
    | statementsExpression
    | selectionStatement
    | iterationStatement
    | jumpStatement
    | asmStatement
    | macroIterationStatement
    | macroCallStatement  // Support macro calls as statements (e.g., FF_DISABLE_DEPRECATION_WARNINGS)
    | Semi
    ;

// BSD queue/hash foreach macros (LIST_FOREACH, TAILQ_FOREACH, ...) expand to
// `for (...) stmt`. Unexpanded they look like a call followed by a body.
// Do not use `eos*` after `)`: `eos` includes Semi, which would let
// `malloc(x); *p = 1;` parse as a foreach whose body is the next statement.
// Newlines/comments (EOS) between `)` and the body are still allowed.
macroIterationStatement
    : Identifier '(' eos* macroArgumentList? eos* ')' EOS* (
        compoundStatement
        | selectionStatement
        | iterationStatement
        | jumpStatement
        | expressionStatement
        | macroIterationStatement
    )
    ;

// Macro call as a statement (identifier without parentheses, possibly followed by semicolon)
// This handles cases like FF_DISABLE_DEPRECATION_WARNINGS which are macros that expand to nothing or pragmas
// Note: These macros typically don't have semicolons and are followed by other statements
macroCallStatement
    : Identifier eos*
    | {p.macroStatementBeforeBoundary()}? Identifier '(' eos* macroArgumentList? eos* ')'
    ;

asmStatement
    : Asm eos* ('volatile' | '__volatile__')? eos* '(' eos* asmExprList? eos* (
        ':' eos* asmExprList? eos* (':' eos* asmExprList? eos* (':' eos* asmExprList? eos*)?)? eos*
    )? ')' eos* Semi
    ;

asmExprList
    : expression (',' eos* expression)*
    ;

labeledStatement
    // Keep statements as direct children of the label. This also avoids the
    // duplicate (void) expression alternative in blockItem.
    : 'case' expression ':' eos* (statement | declaration)*
    | 'default' ':' eos* (statement | declaration)*
    | macroCallExpression eos* Semi?
    ;

compoundStatement
    : '{' blockItemList? '}'
    ;

blockItemList
    : (blockItem ws*)+
    ;

blockItem
    // `(void) x;` first so SLL uses LA(2)=void even after `(const struct*)` casts.
    : '(' 'void' pointer? ')' expression eos* Semi
    | statement
    | declaration
    ;

expressionStatement
    // Adjacent `(void)` so SLL can use LA(2)=void vs `'(' expression ')'`.
    : '(' 'void' pointer? ')' expression eos* Semi
    | coreExpressions eos* Semi
    ;

selectionStatement
    : 'if' '(' eos* expression eos* ')' eos* statement ('else' eos* statement)?
    | 'switch' '(' eos* expression eos* ')' '{' eos* labeledStatement* eos* '}'
    ;

iterationStatement
    : 'while' '(' eos* expression (',' eos* expressionList)? eos* ')' Semi? eos* statement
    | 'do' eos* statement 'while' '(' eos* expression (',' eos* expressionList)? eos* ')' Semi?
    | 'for' '(' eos* forCondition eos* ')' eos* statement
    ;

/*
forCondition 消歧 (SLL):
for init 合并为 forInitClause，声明与赋值表达式共享 castExpression 前缀路径。
*/
forCondition
    : forInitClause? Semi forExpression? Semi forExpression?
    ;

forInitClause
    : forInitItem (',' eos* forInitItem)*
    ;

forInitItem
    : forDeclaration
    | castExpression (assignmentOperator eos* expression)?
    ;

coreExpressions
    : coreExpression (',' eos* coreExpression)*
    ;

forDeclarations
    : forDeclaration (',' eos* forDeclaration)*
    ;

forDeclaration
    : declarationSpecifier initDeclaratorList?
    ;

forExpression
    : expression (',' eos* expression)*
    ;

jumpStatement
    : ('goto' '*'* Identifier | 'continue' | 'break' | 'return' eos* expression?) eos* Semi
    ;

compilationUnit
    : ws* translationUnit? EOF
    ;

translationUnit
    : (externalDeclaration ws*)+
    ;

// declaration / functionDefinition must precede a bare declarationSpecifier.
// Otherwise `extern int foo(int);` is split into specifier `extern int` plus
// leftover `foo(int)` (macroCallExpression) and never creates Function-foo.
externalDeclaration
    : functionOrDeclaration
    | '(' 'void' pointer? ')' expression eos* Semi
    | macroCallExpression  // Allow macro calls like FUN(fmin, double, <) at top level
    | macroCallStatement  // Allow macro calls without parentheses at top level (e.g., FF_DISABLE_DEPRECATION_WARNINGS)
    | Semi
    | declarationSpecifier
    // Headers and dual-language sources may wrap C declarations in a linkage block.
    | 'extern' StringLiteral '{' ws* translationUnit? '}'
    | staticAssertDeclaration
    ;

// Split AFTER the declarator so `{` vs `;` is an LA(1) decision.
// Competing functionDefinition/declaration alts share a long prefix and
// SLL/LL would skip function bodies or demand `{` on prototypes.
functionOrDeclaration
    : declarationSpecifier? declarator functionOrDeclarationRest
    | declarationSpecifier gccAttributeSpecifier* eos* Semi
    ;

functionOrDeclarationRest
    : declarationList? compoundStatement
    | ('=' initializer)? (',' eos* initDeclarator)* eos* Semi
    ;

functionDefinition
    : declarationSpecifier? declarator declarationList? compoundStatement
    ;

// Macro call expression: function call that may contain operators as arguments
// This handles cases like FUN(fmin, double, <) where operators are passed as macro parameters
// Optimized: Support macro calls followed by array subscripts, e.g., DECLARE_ALIGNED(32, float, spec1)[256]
macroCallExpression
    : Identifier '(' eos* macroArgumentList? eos* ')' postfixSuffix*
    ;

macroArgumentList
    : macroArgument (',' eos* macroArgument)*
    ;

declarationList
    : (declaration ws*)+
    ;

ws
    : EOS+
    | BlockComment
    | LineComment
    ;

// eos: 单个语句结束符
eos
    : Semi
    | EOS
    ;

// Clang's availability test has a list of platform/version pairs and
// a mandatory wildcard. Keep the special syntax out of ordinary calls.
availabilityExpression
    : Identifier {p.GetTokenStream().LT(-1).GetText() == "__builtin_available"}?
      '(' eos* (platformVersion eos* ',' eos*)+ '*' eos* ')'
    ;

platformVersion
    : Identifier Constant Constant?
    ;

bitIntSpecifier
    : BitInt '(' eos* expression eos* ')'
    ;
