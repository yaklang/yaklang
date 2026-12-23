/*
 * Scala 3 Parser Grammar
 * Based on https://docs.scala-lang.org/scala3/reference/syntax.html
 *
 * Design notes:
 *   - Handles both brace-delimited and indentation-sensitive Scala 3.
 *   - INDENT/DEDENT are injected by ScalaLexerBase; NEWLINE tokens are kept
 *     on the default channel at statement boundaries (mirroring Dotty's virtual
 *     NEWLINE token) rather than suppressed to the hidden channel.
 *   - end_of_stat : NEWLINE+ | SEMI ; handles both surfaced newlines and ';'.
 *   - Contextual keywords (as, open, infix, transparent, inline, opaque,
 *     derives, end, extension, using) are lexer keywords here for simplicity.
 *   - Left-recursive rules (simpleType, simpleExpr, infixType, infixExpr,
 *     simplePattern1, singleton) use ANTLR4's built-in left-recursion rewrite.
 */

parser grammar ScalaParser;

@parser::adaptivePredict {}
@parser::structmembers { disableFastPrediction bool }

options { tokenVocab = ScalaLexer; superClass = ScalaParserBase; }

// =====================================================================
// Top-level
// =====================================================================

colonTripleOpen: COLON? (INDENT | '{' INDENT?);
tripleOpen: INDENT | '{' | '{' INDENT;
tripleClose: DEDENT | DEDENT '}' | '}';
indent: INDENT;
outdent: DEDENT;
// Statement separator: NEWLINE kept on default channel or real ';'.
end_of_stat : NEWLINE+ | SEMI ;

compilationUnit
@init {p.features = nil}
    : (PACKAGE qualId end_of_stat?)* topStats EOF
    ;

topStats
    : topStat (end_of_stat topStat)* end_of_stat?
    ;

topStat
    : importDecl
    | exportDecl
    | annotation* modifier* def_
    | extension_
    | packaging
    | packageObject
    | endMarker
    ;

packaging
    : PACKAGE qualId (COLON | ) colonTripleOpen topStats? tripleClose
    ;

packageObject
    : PACKAGE OBJECT objectDef
    ;

// =====================================================================
// End markers
// =====================================================================

endMarker
    : END endMarkerTag
    ;

endMarkerTag
    : id
    | IF | WHILE | FOR | MATCH | TRY | NEW | THIS | GIVEN | EXTENSION | VAL
    ;

// =====================================================================
// Imports and exports
// =====================================================================

importDecl
@after {p.importFeatures(localctx)}
    : IMPORT importExpr (COMMA importExpr)*
    ;

exportDecl
    : EXPORT importExpr (COMMA importExpr)*
    ;

importExpr
    : simpleRef (DOT id)* DOT importSpec
    | simpleRef AS id
    ;

importSpec
    : namedSelector
    | wildCardSelector
    | LBRACE importSelectors RBRACE
    ;

namedSelector
    : id ((AS | {p.migration30()}? ARROW) (id | USCORE))?
    ;

// wildcard: '*', '_' (--3.0-migration), or 'given [Type]'
wildCardSelector
    : Op                               // the '*' operator
    | {p.migration30()}? USCORE          // '_' Scala 2-style wildcard (--3.0-migration)
    | GIVEN infixType?
    ;

importSelectors
    : importSelector (COMMA importSelector)* COMMA?
    ;

importSelector
    : namedSelector
    | wildCardSelector
    ;

// =====================================================================
// References and qualified names
// =====================================================================

simpleRef
    : id
    | (id DOT)? THIS
    | (id DOT)? SUPER classQualifier? DOT id
    ;

qualId
    : id (DOT id)*
    ;

ids
    : id (COMMA id)*
    ;

classQualifier
    : LBRACKET id RBRACKET
    ;

// =====================================================================
// Literals
// =====================================================================

simpleLiteral
    : negation? IntegerLiteral
    | negation? FloatingPointLiteral
    | BooleanLiteral
    | CharacterLiteral
    | StringLiteral
    ;

// '-' prefix for negative literals; Op matches '-'
negation
    : Op   // must be '-'
    ;

literal
    : simpleLiteral
    | InterpolatedStringLiteral
    | SymbolLiteral
    | NullLiteral
    ;

// =====================================================================
// Types
// =====================================================================

type_
    : funType
    | INDENT type_ DEDENT
    | typTypeParamClause TLARROW type_       // [T] =>> F[T]
    | matchType_
    | infixType
    ;

funType
    : funTypeArgs (ARROW | CTXARROW) type_
    | typTypeParamClause ARROW type_
    ;

funTypeArgs
    : infixType
    | LPAREN funArgTypes? RPAREN
    | funParamClause
    ;

funParamClause
    : LPAREN typedFunParam (COMMA typedFunParam)* RPAREN
    ;

typedFunParam
    : erasedModifier? id COLON type_
    ;

matchType_
    : infixType MATCH tripleOpen typeCaseClauses tripleClose
    ;

infixType
    : refinedType
    | infixType (id | {p.migration30()}? WITH) refinedType
    ;

refinedType
    : annotType captureSet? refinement*
    ;

captureSet
    : {p.GetTokenStream().LT(1).GetText() == "^" && p.experimental("captureChecking")}? Op (LBRACE (simpleRef (COMMA simpleRef)*)? RBRACE)?
    ;

annotType
    : simpleType_ annotation*
    ;

simpleType_
    : simpleLiteral                                              // literal type
    | QUESTION typeBounds                                        // wildcard type  ?
    | {p.migration30()}? USCORE typeBounds?                        // wildcard type  _ (--3.0-migration)
    | singleton DOT TYPE                                         // singleton type
    | singleton DOT id                                           // type selection on singleton
    | (id DOT)? SUPER classQualifier? DOT id                     // inherited type
    | id                                                         // type name
    | LPAREN RPAREN                                              // unit type ()
    | LPAREN types RPAREN                                        // tuple type
    | LPAREN nameAndType (COMMA nameAndType)* RPAREN             // named tuple type
    | refinement                                                 // structural type
    | simpleType_ typeArgs                                       // applied type
    | simpleType_ HASH id                                        // type projection
    ;

singleton
    : simpleRef
    | simpleLiteral
    | singleton DOT id
    ;

nameAndType
    : id COLON type_
    ;

funArgType
    : type_
    | ARROW type_
    ;

funArgTypes
    : funArgType (COMMA funArgType)*
    ;

paramType
    : ARROW? paramValueType
    ;

paramValueType
    : type_ Op?    // Op for vararg '*'
    ;

typeArgs
    : LBRACKET types RBRACKET
    ;

// Named arguments are part of a term application, not a type expression.
namedTypeArgs
    : LBRACKET namedTypeArg (COMMA namedTypeArg)* RBRACKET
    ;

namedTypeArg
    : id ASSIGN type_
    ;

refinement
    : colonTripleOpen end_of_stat? (refineDcl (end_of_stat refineDcl)* end_of_stat?)? tripleClose
    ;

typeBounds
    : (SUPERTYPE type_)? (SUBTYPE type_)?
    ;

typeAndCtxBounds
    : typeBounds (COLON contextBounds)?
    ;

contextBounds
    : contextBound (COLON contextBound)*
    | LBRACE contextBound (COMMA contextBound)* RBRACE
    ;

contextBound
    : type_ (AS id)?
    ;

types
    : type_ (COMMA type_)*
    ;

typeCaseClauses
    : typeCaseClause+
    ;

typeCaseClause
    : CASE (infixType | USCORE) ARROW type_ end_of_stat?
    ;

// =====================================================================
// Expressions
// =====================================================================

expr
    : funParams (ARROW | CTXARROW) expr
    | typTypeParamClause ARROW expr
    | expr1
    ;

// Original @ 757667725:
//   blockResult
//       : funParams (ARROW | CTXARROW) block
//       | typTypeParamClause ARROW block
//       | expr1
//       ;
// Removed '| expr1': it duplicates blockStat's expr1 alternative, causing
// genuine grammar ambiguity (every plain expression at end-of-block matches
// both blockStat and blockResult) and O(n) ALL(*) lookahead.
blockResult
    : funParams (ARROW | CTXARROW) block
    | {p.migration30()}? IMPLICIT? id COLON infixType ARROW block          // Scala 2 single typed block parameter
    | typTypeParamClause ARROW block
    ;

funParams
    : bindings
    | id
    | USCORE
    | {p.migration30()}? IMPLICIT (id | USCORE)
    ;

// Original @ 757667725:
//   expr1
//       : INLINE? IF LPAREN expr RPAREN expr (SEMI? ELSE expr)?
//       | INLINE? IF expr THEN expr (SEMI? ELSE expr)?
//       | WHILE LPAREN expr RPAREN expr
//       | WHILE expr DO expr
//       | TRY expr catches (FINALLY expr)?
//       | TRY expr (FINALLY expr)?
//       | THROW expr
//       | RETURN expr?
//       | forExpr
//       | simpleExpr DOT id ASSIGN expr
//       | prefixOperator simpleExpr ASSIGN expr
//       | infixExpr id ASSIGN expr
//       | simpleExpr argumentExprs ASSIGN expr
//       | id ASSIGN expr
//       | postfixExpr ascription?
//       | INLINE infixExpr matchClause
//       ;
// Collapsed the five assignment alternatives and 'postfixExpr ascription?' into
// 'postfixExpr (ASSIGN expr | ascription)?': every assignment LHS is a
// sub-case of postfixExpr (since postfixExpr = infixExpr id?), so the old
// alternatives all shared the same prefix, forcing ALL(*) to scan hundreds of
// tokens before ruling out assignment alternatives.
expr1
    : INLINE? IF LPAREN expr RPAREN NEWLINE* expr (SEMI? ELSE expr)?   // if (cond) t [else f]
    | INLINE? IF expr THEN NEWLINE* expr (SEMI? ELSE expr)?             // if cond then t [else f]
    | WHILE LPAREN expr RPAREN NEWLINE* expr                            // while (cond) body
    | WHILE expr DO NEWLINE* expr                                       // while cond do body
    | TRY expr catches (FINALLY expr)?
    | TRY expr (FINALLY expr)?
    | THROW expr
    | RETURN expr?
    | forExpr
    | INLINE infixExpr matchClause
    | postfixExpr (ASSIGN expr | ascription)?
    ;

ascription
    : COLON infixType
    | COLON annotation+
    ;

catches
    : CATCH (expr | exprCaseClause)
    ;

postfixExpr
    : infixExpr id?
    ;

infixExpr
    : prefixExpr
    | infixExpr id NEWLINE? infixExpr
    | infixExpr id colonArgument
    | infixExpr matchClause
    ;

matchClause
    : MATCH tripleOpen caseClauses end_of_stat? tripleClose
    | MATCH NEWLINE caseClauses
    ;

prefixExpr
    : prefixOperator? simpleExpr
    ;

// '-' '+' '~' '!'  — Op token covers all of these
prefixOperator
    : Op
    ;

simpleExpr
    : simpleExprPrimary simpleExprSuffix* USCORE?
    ;

simpleExprPrimary
    : simpleRef
    | literal
    | USCORE
    | blockExpr
    | quoted
    | QuoteId
    | NEW constrApp (WITH constrApp)* templateBody?
    | NEW templateBody
    | LPAREN RPAREN
    | LPAREN exprsInParens RPAREN
    | LPAREN namedExprInParens (COMMA namedExprInParens)* RPAREN
    ;

simpleExprSuffix
    : DOT id
    | DOT matchClause
    | typeArgs
    | namedTypeArgs
    | argumentExprs
    | colonArgument
    ;

colonArgument
    : COLON lambdaStart? indent (caseClauses | block) outdent
    | COLON lambdaStart? LBRACE (caseClauses | block) RBRACE
    ;

lambdaStart: funParams (ARROW | '?=>')
    | typTypeParamClause ARROW
    ;

quoted
    : QUOTE LBRACE block RBRACE
    | QUOTE LBRACKET type_ RBRACKET
    ;

exprsInParens
    : exprInParens (COMMA exprInParens)*
    ;

exprInParens
    : postfixExpr COLON USCORE {p.GetTokenStream().LT(1).GetText() == "*"}? Op
    | postfixExpr COLON type_
    | expr
    ;

namedExprInParens
    : id ASSIGN exprInParens
    ;

parArgumentExprs
    : LPAREN RPAREN
    | LPAREN exprsInParens RPAREN
    | LPAREN USING exprsInParens RPAREN
    | LPAREN (exprsInParens COMMA)? postfixExpr Op RPAREN      // varargs: xs*
    ;

argumentExprs
    : parArgumentExprs
    | blockExpr
    ;

blockExpr
    : INDENT (caseClauses | block) DEDENT
    | LBRACE (caseClauses | block) RBRACE
    ;

// Original @ 757667725:
//   block
//       : INDENT (blockStat end_of_stat*)* blockResult? DEDENT
//       | USCORE (ARROW | CTXARROW) block
//       | id (ARROW | CTXARROW) block
//       | (blockStat end_of_stat*)* blockResult?
//       ;
// Removed '| USCORE ...' and '| id ...': both are fully subsumed by
// blockResult (funParams covers USCORE and id), so they introduced genuine
// ambiguity with alt 2 and caused deep ALL(*) lookahead.
// Give a block parameter priority over the colon-argument parse of
// x: T => { ... }. Keep the empty alternative disjoint from statements.
block
    : INDENT (blockResult | (blockStat end_of_stat*)+ blockResult?)? DEDENT
    | blockResult
    | (blockStat end_of_stat*)+ blockResult?
    |
    ;

blockStat
    : importDecl
    | annotation* localModifier* def_
    | extension_
    | expr1
    | endMarker
    ;

forExpr
    : FOR LPAREN enumerators0 RPAREN NEWLINE* INDENT? (DO | YIELD)? NEWLINE* expr DEDENT?
    | FOR LBRACE enumerators0 RBRACE (DO | YIELD)? NEWLINE* expr
    | FOR LBRACE INDENT enumerators0 DEDENT RBRACE (DO | YIELD)? expr
    | FOR INDENT enumerators0 DEDENT (DO | YIELD) indent (blockStat end_of_stat*)* blockResult? outdent
    | FOR INDENT enumerators0 DEDENT (DO | YIELD)? expr
    | FOR enumerators0 (DO | YIELD) expr
    ;

enumerators0
    : enumerators SEMI?
    ;

enumerators
    : generator (end_of_stat? enumerator)*
    ;

enumerator
    : generator
    | guard_+
    | pattern1 ASSIGN expr
    ;

generator
    : CASE? pattern1 LARROW expr
    ;

guard_
    : IF postfixExpr
    ;

// =====================================================================
// Case clauses
// =====================================================================

caseClauses
    : caseClause (end_of_stat? caseClause)*
    ;

caseClause
    : CASE pattern (NEWLINE? guard_)? ARROW block
    ;

exprCaseClause
    : CASE pattern (NEWLINE? guard_)? ARROW expr
    ;

// =====================================================================
// Patterns
// =====================================================================

pattern
    : pattern1 (Op pattern1)*     // Op for '|'
    ;

pattern1
    : (patVar | BacktickId) COLON USCORE {p.GetTokenStream().LT(1).GetText() == "*"}? Op
    | LPAREN patterns RPAREN COLON refinedType
    | patVar COLON refinedType ({p.migration30()}? WITH refinedType)*
    | simpleLiteral COLON refinedType
    | pattern2
    ;

pattern2
    : (id | USCORE) AT infixPattern
    | infixPattern
    ;

infixPattern
    : simplePattern (id simplePattern)*
    ;

simplePattern
    : patVar
    | literal
    | LPAREN RPAREN
    | LPAREN patterns RPAREN
    | quoted
    | simplePattern1 typeArgs? argumentPatterns?
    | GIVEN refinedType
    ;

simplePattern1
    : simpleRef
    | simplePattern1 DOT id
    ;

patVar
    : Varid
    | USCORE
    ;

namedPattern
    : id ASSIGN pattern
    ;

patterns
    : pattern (COMMA pattern)*
    | namedPattern (COMMA namedPattern)*
    ;

argumentPatterns
    : LPAREN patterns? RPAREN
    | LPAREN (patterns COMMA)? (patVar | Varid AT USCORE) {p.GetTokenStream().LT(1).GetText() == "*"}? Op RPAREN
    ;

// =====================================================================
// Type and value parameters
// =====================================================================

clsTypeParamClause
    : LBRACKET clsTypeParam (COMMA clsTypeParam)* RBRACKET
    ;

clsTypeParam
    : annotation* variance? id hkTypeParamClause? typeAndCtxBounds
    ;

defTypeParamClause
    : LBRACKET defTypeParam (COMMA defTypeParam)* RBRACKET
    ;

defTypeParam
    : annotation* id hkTypeParamClause? typeAndCtxBounds
    ;

typTypeParamClause
    : LBRACKET typTypeParam (COMMA typTypeParam)* RBRACKET
    ;

typTypeParam
    : annotation* (id | USCORE) hkTypeParamClause? typeBounds
    ;

hkTypeParamClause
    : LBRACKET hkTypeParam (COMMA hkTypeParam)* RBRACKET
    ;

hkTypeParam
    : annotation* variance? (id | USCORE) hkTypeParamClause? typeBounds
    ;

// '+' or '-' variance annotation; Op matches these
variance
    : Op
    ;

clsParamClauses
    : clsParamClause* (LPAREN IMPLICIT clsParams RPAREN)?
    ;

clsParamClause
    : LPAREN clsParams? RPAREN
    | LPAREN USING (clsParams | funArgTypes) RPAREN
    ;

clsParams
    : clsParam (COMMA clsParam)*
    ;

clsParam
    : annotation* modifier* (VAL | VAR)? param
    ;

defParamClauses
    : defParamClause (NEWLINE* defParamClause)*
    ;

defParamClause
    : defTypeParamClause
    | defTermParamClause
    | usingParamClause
    ;

constrParamClauses
    : constrParamClause+
    ;

constrParamClause
    : defTermParamClause
    | usingParamClause
    ;

defTermParamClause
    : LPAREN defTermParams? RPAREN
    ;

usingParamClause
    : LPAREN USING (defTermParams | funArgTypes) RPAREN
    ;

defImplicitClause
    : LPAREN IMPLICIT defTermParams RPAREN
    ;

defTermParams
    : defTermParam (COMMA defTermParam)*
    ;

defTermParam
    : annotation* INLINE? erasedModifier? param
    ;

param
    : id COLON paramType (ASSIGN expr)?
    ;

// =====================================================================
// Bindings
// =====================================================================

bindings
    : LPAREN (binding (COMMA binding)*)? RPAREN
    ;

binding
    : erasedModifier? (id | USCORE) (COLON type_)?
    ;

// =====================================================================
// Modifiers
// =====================================================================

modifier
    : localModifier
    | accessModifier
    | OVERRIDE
    | OPAQUE
    ;

localModifier
    : ABSTRACT
    | FINAL
    | SEALED
    | OPEN
    | IMPLICIT
    | LAZY
    | INLINE
    | TRANSPARENT
    | INFIX
    | erasedModifier
    ;

erasedModifier
    : {p.GetTokenStream().LT(1).GetText() == "erased" && p.experimental("erasedDefinitions")}? Varid
    ;

accessModifier
    : (PRIVATE | PROTECTED) accessQualifier?
    ;

accessQualifier
    : LBRACKET (id | THIS) RBRACKET
    ;

// =====================================================================
// Annotations
// =====================================================================

annotation
    : AT simpleType_ parArgumentExprs* end_of_stat?
    ;

// =====================================================================
// Declarations and definitions
// =====================================================================

refineDcl
    : VAL valDcl
    | DEF defDcl
    | VAR valDcl
    | TYPE id hkTypeParamClause? typeBounds (ASSIGN type_)?
    ;

valDcl
    : ids COLON type_
    ;

defDcl
    : defSig COLON type_
    ;

def_
    : VAL patDef
    | VAR patDef
    | DEF defDef
    | TYPE id hkTypeParamClause? defParamClauses* typeBounds (ASSIGN type_)?
    | tmplDef
    ;

// A declaration without an initializer requires a type. Otherwise the
// parser can split an extractor binding into a declaration and an update.
patDef
    : ids (COLON type_ (ASSIGN expr)? | ASSIGN expr)
    | pattern2 (COLON type_)? ASSIGN expr
    ;

defDef
    : defSig COLON INDENT type_ ASSIGN (expr DEDENT | DEDENT NEWLINE* expr)
    | defSig (COLON type_)? ASSIGN (macroImpl | expr)
    | defSig (COLON type_)? LBRACE block RBRACE
    | defSig (COLON type_)? LBRACE INDENT block DEDENT RBRACE
    | THIS constrParamClauses defImplicitClause? ASSIGN constrExpr
    | defSig (COLON type_)?                        // abstract declaration (no body)
    ;

// Scala 2 macro implementations are references, never evaluated by the frontend.
macroImpl
    : {p.GetTokenStream().LT(1).GetText() == "macro"}? Varid simpleRef (DOT id)+ typeArgs?
    ;

defSig
    : id defParamClauses? (NEWLINE* defImplicitClause)?
    ;

// =====================================================================
// Template definitions
// =====================================================================

tmplDef
    : CASE? CLASS classDef
    | CASE? OBJECT objectDef
    | TRAIT classDef
    | ENUM enumDef
    | GIVEN (givenDef | oldGivenDef)
    ;

classDef
    : id classConstr template?
    ;

classConstr
    : clsTypeParamClause? constrMods? clsParamClauses
    ;

constrMods
    : annotation* accessModifier?
    ;

objectDef
    : id template?
    ;

enumDef
    : id classConstr inheritClauses enumBody
    ;

// -----------------------------------------------------------------------
// Given definitions (Scala 3)
// -----------------------------------------------------------------------

givenDef
    : id? COLON givenSig
    ;

givenSig
    : givenImpl
    | LPAREN RPAREN ARROW givenImpl
    | givenConditional ARROW givenSig
    ;

givenImpl
    : givenType (ASSIGN expr | templateBody)?
    | constrApps templateBody
    ;

givenConditional
    : defTypeParamClause
    | defTermParamClause
    | LPAREN funArgTypes RPAREN
    | givenType
    ;

givenType
    : annotType (id annotType)*
    ;

// Old given syntax (Scala 3.0 compat)
oldGivenDef
    : oldGivenSig? (annotType (ASSIGN expr)? | structuralInstance)
    ;

oldGivenSig
    : id? defTypeParamClause? usingParamClause* COLON
    ;

structuralInstance
    : constrApp (WITH constrApp)* (WITH withTemplateBody)?
    ;

// =====================================================================
// Extension methods
// =====================================================================

extension_
    : EXTENSION defTypeParamClause? usingParamClause*
      LPAREN defTermParam RPAREN usingParamClause*
      NEWLINE* extMethods
    ;

extMethods
    : extMethod | colonTripleOpen (extMethod (end_of_stat extMethod)*)? tripleClose
    ;

extMethod
    : annotation* modifier* DEF defDef
    | exportDecl
    ;

// =====================================================================
// Templates
// =====================================================================

// template must be non-nullable so that template? in classDef/objectDef
// does not silently consume nothing and leave '{' stranded.
template
    : EXTENDS constrApps (DERIVES qualId (COMMA qualId)*)? templateBody?
    | DERIVES qualId (COMMA qualId)* templateBody?
    | templateBody
    ;

inheritClauses
    : (EXTENDS constrApps)? (DERIVES qualId (COMMA qualId)*)?
    ;

constrApps
    : constrApp (COMMA constrApp | WITH constrApp)*
    ;

constrApp
    : simpleType_ annotation* parArgumentExprs*
    ;

constrExpr
    : selfInvocation
    | tripleOpen selfInvocation (end_of_stat blockStat)* tripleClose
    ;

selfInvocation
    : THIS argumentExprs+
    ;

withTemplateBody
    : tripleOpen end_of_stat? selfType? end_of_stat? (templateStat (end_of_stat templateStat)* end_of_stat?)? tripleClose
    ;

templateBody
    : NEWLINE* colonTripleOpen end_of_stat?
      ( selfType end_of_stat? INDENT (templateStat (end_of_stat templateStat)* end_of_stat?)? DEDENT
      | selfType? end_of_stat? (templateStat (end_of_stat templateStat)* end_of_stat?)?
      ) tripleClose
    ;

templateStat
    : importDecl
    | exportDecl
    | annotation* modifier* def_
    | extension_
    | expr1
    | endMarker
    ;

selfType
    : id (COLON infixType)? ARROW
    | THIS COLON infixType ARROW
    ;

// =====================================================================
// Enum body
// =====================================================================

enumBody
    : NEWLINE* colonTripleOpen end_of_stat? selfType? end_of_stat? (enumStat (end_of_stat enumStat)*)? tripleClose
    ;

enumStat
    : templateStat
    | annotation* modifier* enumCase
    ;

enumCase
    : CASE (id classConstr (EXTENDS constrApps)? | ids)
    ;

// =====================================================================
// Identifier — accepts keywords that are also contextual identifiers
// =====================================================================

id
    : Id
    | Varid
    | BacktickId
    // contextual keywords usable as plain identifiers:
    | AS | OPEN | INFIX | TRANSPARENT | INLINE | OPAQUE | DERIVES
    | USING | EXTENSION | END | QUESTION
    // operator used as identifier (e.g. in backtick positions or import renames)
    | Op
    ;
