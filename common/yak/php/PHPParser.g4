/*
 PHP grammar. The MIT License (MIT). Copyright (c) 2015-2020, Ivan Kochurkin (kvanttt@gmail.com),
 Positive Technologies. Copyright (c) 2019-2020, Student Main for php7, php8 support.
 
 Permission is hereby granted, free of charge, to any person obtaining a copy of this software and
 associated documentation files (the "Software"), to deal in the Software without restriction,
 including without limitation the rights to use, copy, modify, merge, publish, distribute,
 sublicense, and/or sell copies of the Software, and to permit persons to whom the Software is
 furnished to do so, subject to the following conditions:
 
 The above copyright notice and this permission notice shall be included in all copies or
 substantial portions of the Software.
 
 THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR IMPLIED, INCLUDING BUT
 NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY, FITNESS FOR A PARTICULAR PURPOSE AND
 NONINFRINGEMENT. IN NO EVENT SHALL THE AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM,
 DAMAGES OR OTHER LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM, OUT
 OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE SOFTWARE.
 */

// $antlr-format alignTrailingComments true, columnLimit 150, minEmptyLines 1, maxEmptyLinesToKeep 1, reflowComments false, useTab false
// $antlr-format allowShortRulesOnASingleLine false, allowShortBlocksOnASingleLine true, alignSemicolons hanging, alignColons hanging

parser grammar PHPParser;

options {
    tokenVocab = PHPLexer;
}

// Keep ANTLR's AST construction and precedence handling. Only unambiguous
// prediction decisions use the PHP-specific prefix classifier.
@parser::adaptivePredict {}
@parser::structmembers { disableFastPrediction bool }

// HTML
// Also see here: https://github.com/antlr/grammars-v4/tree/master/html

htmlDocument
    : Shebang? htmlDocumentElement? (phpBlock htmlDocumentElement?)* EOF
    ;

htmlDocumentElement
    : (htmlElement | ScriptText)+
    ;

inlineHtml
    : htmlElement+
    | scriptText
    ;

// TODO: split into html, css and xml elements
htmlElement
    : HtmlDtd
    | HtmlClose
    | HtmlStyleOpen
    | HtmlOpen
    | HtmlName
    | HtmlSlashClose
    | HtmlSlash
    | HtmlText
    | HtmlEquals
    | HtmlStartQuoteString
    | HtmlEndQuoteString
    | HtmlStartDoubleQuoteString
    | HtmlEndDoubleQuoteString
    | HtmlHex
    | HtmlDecimal
    | HtmlQuoteString
    | HtmlDoubleQuoteString
    | StyleBody
    | HtmlScriptOpen
    | HtmlScriptClose
    | XmlStart XmlText* XmlClose
    | NumberSign
    ;

// Script
// Parse JavaScript with https://github.com/antlr/grammars-v4/tree/master/javascript if necessary.

scriptText
    : ScriptText+
    ;

// PHP

phpBlock
    : importStatement* (
        useDeclaration
        | namespaceDeclaration
        | functionDeclaration
        | classDeclaration
        | globalConstantDeclaration
        | enumDeclaration
        | statement
    )+ (PHPEnd | PHPEndSingleLineComment)?
    ;

importStatement
    : Import Namespace namespaceUseDeclaration SemiColon
    ;

topStatement
    : useDeclaration
    | namespaceDeclaration
    | functionDeclaration
    | classDeclaration
    | globalConstantDeclaration
    | enumDeclaration
    | statement
    ;

useDeclaration
    : Use opmode = (Function_ | Const)? useDeclarationContentList SemiColon
    ;

useDeclarationContentList
    : namespaceUseDeclaration (',' namespaceUseDeclaration)*
    ;

// A separator belongs to the next segment (or to a grouped import tail).
// Greedily accepting a trailing separator makes adjacent segments ambiguous.
namespacePath
    : '\\'? identifier ('\\' identifier)*
    ;

namespaceDeclaration
    : {p.IsNamespaceDeclarationAhead()}? Namespace (
        namespacePath? OpenCurlyBracket namespaceStatement* CloseCurlyBracket
        | namespacePath SemiColon namespaceStatement*
    )
    ;

namespaceDeclarationSemi
    : Namespace namespacePath SemiColon namespaceStatement*
    ;

namespaceStatement
    : useDeclaration
    | functionDeclaration
    | classDeclaration
    | globalConstantDeclaration
    | enumDeclaration
    | statement
    ;

namespaceDeclarationBody
    : namespaceStatement*
    ;

namespaceUseDeclarations
    : useDeclaration+
    ;

functionDeclaration
    : attributes? Function_ '&'? callableIdentifier /*typeParameterListInBrackets?*/ '(' formalParameterList ')' (
        ':' QuestionMark? typeHint
    )? blockStatement
    ;

classDeclaration
    : attributes? Private? classModifier* Partial? (
        classEntryType identifier /*typeParameterListInBrackets?*/ (Extends qualifiedStaticTypeRef)? (
            Implements interfaceList
        )?
        | Interface identifier /*typeParameterListInBrackets?*/ (Extends interfaceList)?
    ) OpenCurlyBracket classStatement* CloseCurlyBracket
    ;

classEntryType
    : Class
    | Trait
    ;

interfaceList
    : qualifiedStaticTypeRef (',' qualifiedStaticTypeRef)*
    ;

//typeParameterListInBrackets
//    : '<:' typeParameterList ':>'
//    : '<:' typeParameterWithDefaultsList ':>'
//    : '<:' typeParameterList ',' typeParameterWithDefaultsList ':>'
//    ;

typeParameterList
    : typeParameterDecl (',' typeParameterDecl)*
    ;

typeParameterWithDefaultsList
    : typeParameterWithDefaultDecl (',' typeParameterWithDefaultDecl)*
    ;

typeParameterDecl
    : attributes? identifier
    ;

typeParameterWithDefaultDecl
    : attributes? identifier Eq (qualifiedStaticTypeRef | primitiveType)
    ;

callableIdentifier
    : identifier
    | Require
    | RequireOnce
    | Throw
    | Set_Include_Path
    ;

//genericDynamicArgs
//    : '<:' typeRef (',' typeRef)* ':>'
//    ;

attributes
    : attributeGroup+
    ;

attributeGroup
    : AttributeStart (identifier ':')? attribute (',' attribute)* ','? ']'
    ;

attribute
    : qualifiedNamespaceName arguments?
    ;

// Prefer the enclosing body delimiter when it also looks like a keyword
// identifier (e.g. endif/endforeach). Greedy prediction otherwise consumes
// the delimiter as an expression and retries the entire mixed HTML body in LL.
innerStatementList
    : innerStatement*?
    ;

innerStatement
    : statement
    | functionDeclaration
    | classDeclaration
    | enumDeclaration
    ;

// Statements
labelStatement
    : Label ':'
    ;

statement
    : labelStatement
    | blockStatement
    | ifStatement
    | whileStatement
    | doWhileStatement
    | forStatement
    | switchStatement
    | breakStatement
    | continueStatement
    | returnStatement
    | yieldExpression SemiColon
    | globalStatement
    | staticVariableStatement
    | echoStatement
    | expressionStatement
    | unsetStatement
    | foreachStatement
    | tryCatchFinally
    | throwStatement
    | gotoStatement
    | declareStatement
    | emptyStatement_
    | inlineHtmlStatement
    ;

emptyStatement_
    : SemiColon
    ;

blockStatement
    : OpenCurlyBracket innerStatementList CloseCurlyBracket
    ;

ifStatement
    : If parentheses statement elseIfStatement* elseStatement?
    | If parentheses ':' innerStatementList elseIfColonStatement* elseColonStatement? EndIf SemiColon
    ;

elseIfStatement
    : ElseIf parentheses statement
    ;

elseIfColonStatement
    : ElseIf parentheses ':' innerStatementList
    ;

elseStatement
    : Else statement
    ;

elseColonStatement
    : Else ':' innerStatementList
    ;

whileStatement
    : While parentheses (statement | ':' innerStatementList EndWhile SemiColon)
    ;

doWhileStatement
    : Do statement While parentheses SemiColon
    ;

forStatement
    : For '(' forInit? SemiColon expressionList? SemiColon forUpdate? ')' (
        statement
        | ':' innerStatementList EndFor SemiColon
    )
    ;

forInit
    : expressionList
    ;

forUpdate
    : expressionList
    ;

switchStatement
    : Switch parentheses (
        OpenCurlyBracket SemiColon? (switchCaseBlock | switchDefaultBlock)* CloseCurlyBracket
        | ':' SemiColon? (switchCaseBlock | switchDefaultBlock)* EndSwitch SemiColon
    )
    ;

switchCaseBlock
    : Case expression (':' | SemiColon) SemiColon* innerStatementList
    ;

switchDefaultBlock
    : Default (':' | SemiColon) SemiColon* innerStatementList
    ;

switchBlock
    : (((Case expression) | Default) (':' | SemiColon) SemiColon*)+ innerStatementList
    ;

breakStatement
    : Break expression? SemiColon
    ;

continueStatement
    : Continue expression? SemiColon
    ;

returnStatement
    : Return expression? SemiColon
    ;

expressionStatement
    : expression SemiColon
    ;

unsetStatement
    : Unset '(' chainList ')' SemiColon
    ;

foreachStatement
    : Foreach (
        '(' expression As arrayDestructuring ')'
        | '(' chain As '&'? assignable foreachValue? ')'
        | '(' expression As '&'? assignable foreachValue? ')'
        | '(' expression As List '(' assignmentList ')' ')'
        | '(' expression As '&'? assignable '=>' List '(' assignmentList ')' ')'
        | '(' chain As List '(' assignmentList ')' ')'
    ) (statement | ':' innerStatementList EndForeach SemiColon)
    ;

// foreachValue is the optional "=> $v" / "=> [$a, $b]" tail of a keyed foreach;
// the value position accepts a plain chain or array destructuring (PHP 7+).
foreachValue
    : '=>' '&'? (chain | arrayDestructuring)
    ;

tryCatchFinally
    : Try blockStatement (catchClause+ finallyStatement? | catchClause* finallyStatement)
    ;

catchClause
    : Catch '(' qualifiedStaticTypeRef ('|' qualifiedStaticTypeRef)* VarName? ')' blockStatement
    ;

finallyStatement
    : Finally blockStatement
    ;

throwStatement
    : Throw expression SemiColon
    ;

gotoStatement
    : Goto identifier SemiColon
    ;

declareStatement
    : Declare '(' declareList ')' (statement | ':' innerStatementList EndDeclare SemiColon)
    ;

inlineHtmlStatement
    : (htmlElement | ScriptText)+
    ;

declareList
    : directive (',' directive)*
    ;

directive
    : Ticks Eq (numericConstant | Real)
    | Encoding Eq SingleQuoteString
    | StrictTypes Eq numericConstant
    ;

formalParameterList
    : formalParameter? (',' formalParameter)* ','?
    ;

formalParameter
    : attributes? memberModifier* QuestionMark? typeHint? '&'? '...'? variableInitializer
    ;

typeHint
    : typeHintAtom
    | typeHintIntersection
    | typeHintUnion
    ;

typeHintAtom
    : Callable
    | primitiveType
    | qualifiedStaticTypeRef
    ;

typeHintIntersection
    : typeHintAtom ('&' typeHintAtom)+
    ;

typeHintUnion
    : (typeHintAtom | '(' typeHintIntersection ')') ('|' (typeHintAtom | '(' typeHintIntersection ')'))+
    ;

globalStatement
    : Global chain (',' chain)* SemiColon
    ;

echoStatement
    : Echo expressionList SemiColon
    ;

staticVariableStatement
    : Static variableInitializer (',' variableInitializer)* SemiColon
    ;

classStatement
    : Use qualifiedNamespaceNameList traitAdaptations # TraitUse
    | attributes? propertyModifiers QuestionMark? typeHint? variableInitializer (
        ',' variableInitializer
    )* SemiColon # propertyModifiersVariable
    | attributes? memberModifiers? Const typeHint? identifierInitializer (
        ',' identifierInitializer
    )* SemiColon # Const
    | attributes? memberModifiers? Function_ '&'? (callableIdentifier | methodKeyword) /*typeParameterListInBrackets?*/ '(' formalParameterList ')' (
        baseCtorCall
        | returnTypeDecl
    )? methodBody # Function
    ;

traitAdaptations
    : SemiColon
    | OpenCurlyBracket traitAdaptationStatement* CloseCurlyBracket
    ;

traitAdaptationStatement
    : traitPrecedence
    | traitAlias
    ;

traitPrecedence
    : qualifiedNamespaceName '::' identifier InsteadOf qualifiedNamespaceNameList SemiColon
    ;

traitAlias
    : traitMethodReference As (memberModifier | memberModifier? identifier) SemiColon
    ;

traitMethodReference
    : (qualifiedNamespaceName '::')? identifier
    ;

baseCtorCall
    : ':' identifier arguments?
    ;

returnTypeDecl
    : ':' QuestionMark? typeHint
    ;

methodBody
    : SemiColon
    | blockStatement
    ;

propertyModifiers
    : memberModifiers
    | Var
    ;

memberModifiers
    : memberModifier+
    ;

variableInitializer
    : VarName (Eq constantInitializer)?
    ;

identifierInitializer
    : (identifier | {p.IsMemberInitializer()}? memberKeyword) Eq constantInitializer
    ;

globalConstantDeclaration
    : attributes? Const identifierInitializer (',' identifierInitializer)* SemiColon
    ;

enumDeclaration
    : attributes? Enum_ identifier (Colon (IntType | StringType))? (Implements interfaceList)? OpenCurlyBracket enumItem* CloseCurlyBracket
    ;

enumItem
    : attributes? Case identifier (Eq expression)? SemiColon
    | attributes? memberModifiers? Const typeHint? identifierInitializer (
        ',' identifierInitializer
    )* SemiColon
    | memberModifiers? functionDeclaration
    | Use qualifiedNamespaceNameList traitAdaptations
    ;

expressionList
    : expression (',' expression)*
    ;

parentheses
    : '(' expression ')'
    ;

fullyQualifiedNamespaceExpr
    : '\\'? identifier '\\' (identifier '\\')* identifier
    ;

staticClassExpr
    : staticClassExprFunctionMember
    | staticClassExprVariableMember
    ;

staticClassExprFunctionMember
    : staticClass '::' memberCallKey
    ;

staticClassExprVariableMember
    : staticClass '::' variable
    ;

staticClass
    : fullyQualifiedNamespaceExpr
    | identifier
    | string
    | flexiVariable
    ;

memberCallKey
    : identifier
    | memberKeyword
    | string
    | variable
    | OpenCurlyBracket expression CloseCurlyBracket
    ;

indexMemberCallKey
    : memberCallKey
    | numericConstant
    | expression
    ;

dynamicStaticClassExpr
    : dynamicStaticReceiver '::' memberCallKey
    | dynamicStaticReceiver '::' variable
    ;

dynamicStaticReceiver
    : staticClassExpr
    | dynamicStaticReceiverBase dynamicStaticReceiverAccess*
    ;

dynamicStaticReceiverBase
    : functionCall
    | parentheses
    | flexiVariable
    ;

dynamicStaticReceiverAccess
    : ObjectOperator memberCallKey arguments?
    | NullsafeObjectOperator memberCallKey arguments?
    | squareCurlyExpression
    ;

// Expressions
// Keyword lambdas and match must precede the general call/name alternatives.
// For bounded call-result assignments and static-variable receivers, use LL
// locally and restore SLL even on cancellation. Putting predicates on common
// recursive alternatives instead
// propagates semantic contexts through their ATN configurations and is slower.
// Keep operator alternatives in order: they define operand binding precedence.
// Grouped by priorities: http://php.net/manual/en/language.operators.precedence.php
expression
@init {
    if interpreter := p.GetInterpreter(); interpreter.GetPredictionMode() == antlr.PredictionModeSLL && (p.IsCallResultAssignmentAhead() || p.IsDynamicStaticVariableAhead()) {
        interpreter.SetPredictionMode(antlr.PredictionModeLL)
        defer interpreter.SetPredictionMode(antlr.PredictionModeSLL)
    }
}
    : Clone expression                                                                  # CloneExpression
    | newExpr                                                                           # KeywordNewExpression
    | lambdaFunctionExpr                                                                # LambdaFunctionExpression
    | matchExpr                                                                         # MatchExpression
    | functionCall                                                                      # DirectFunctionCallExpression
    | fullyQualifiedNamespaceExpr                                                       # FullyQualifiedNamespaceExpression
    | Parent_ DoubleColon memberCallKey                                                 # ParentExpression
    | dynamicStaticClassExpr                                                            # DynamicStaticClassAccessExpression
    | expression ObjectOperator memberCallKey                                           # MemberCallExpression
    | expression NullsafeObjectOperator memberCallKey                                   # MemberCallExpression
    | expression '[' indexMemberCallKey ']'                                             # IndexCallExpression
    | expression ObjectOperator? OpenCurlyBracket indexMemberCallKey? CloseCurlyBracket # IndexLegacyCallExpression
    | '\\'? staticClassExpr                                                             # StaticClassAccessExpression
    | identifier                                                                        # ShortQualifiedNameExpression
    | '\\' identifier                                                                   # ShortQualifiedNameExpression
    | '&'? flexiVariable                                                                # VariableExpression
    | arrayCreation                                                                     # ArrayCreationExpression
    | constant                                                                          # ScalarExpression
    | string                                                                            # ScalarExpression
    | defineExpr                                                                        # DefinedOrScanDefinedExpression
    | Print expression                                                                  # PrintExpression
    | Label                                                                             # ScalarExpression
    | BackQuoteString                                                                   # BackQuoteStringExpression
    | '(' expression ')'                                                                # ParenthesisExpression
    | include                                                                           # IncludeExpression
    | Set_Include_Path expression                                                       # IncludeExpression
    | yieldExpression                                                                   # SpecialWordExpression
    | List '(' assignmentList ')' Eq expression                                         # SpecialWordExpression
    | Throw expression                                                                  # SpecialWordExpression
    | '(' castOperation ')' expression                                                  # CastExpression
    | expression arguments                                                              # FunctionCallExpression
    | ('~' | '@') expression                                                            # UnaryOperatorExpression
    | ('!' | '+' | '-') expression                                                      # UnaryOperatorExpression
    | ('++' | '--') ({p.CanUpdateChain()}? assignableChain | functionCallAssignable)                                                     # PrefixIncDecExpression
    | (assignableChain | functionCallAssignable) ('++' | '--')                                                     # PostfixIncDecExpression
    | <assoc = right> expression op = '**' expression                                   # ArithmeticExpression
    | expression InstanceOf expression                                                  # InstanceOfExpression
    | expression op = ('*' | Divide | '%') expression                                   # ArithmeticExpression
    | expression op = ('+' | '-' | '.') expression                                      # ArithmeticExpression
    | expression op = ('<<' | '>>') expression                                          # ComparisonExpression
    | expression op = (Less | '<=' | Greater | '>=') expression                         # ComparisonExpression
    | expression op = ('===' | '!==' | '==' | IsNotEq) expression                       # ComparisonExpression
    | expression op = '&' expression                                                    # BitwiseExpression
    | expression op = '^' expression                                                    # BitwiseExpression
    | expression op = '|' expression                                                    # BitwiseExpression
    | expression op = '&&' expression                                                   # BitwiseExpression
    | expression op = '||' expression                                                   # BitwiseExpression
    | expression op = QuestionMark expression? ':' expression                           # ConditionalExpression
    | expression op = '??' expression                                                   # NullCoalescingExpression
    | expression op = '<=>' expression                                                  # SpaceshipExpression
    | leftArrayCreation Eq expression                                                   # ArrayCreationUnpackExpression
    | functionCallAssignable Eq '&' expression                                          # FunctionCallAssignableReferenceAssignmentExpression
    | functionCallAssignable assignmentOperator expression                              # FunctionCallAssignableAssignmentExpression
    | assignableChain Eq '&' expression                                                 # ReferenceAssignmentExpression
    | assignableChain assignmentOperator expression                                     # OrdinaryAssignmentExpression
    | expression op = LogicalAnd expression                                             # LogicalExpression
    | expression op = LogicalXor expression                                             # LogicalExpression
    | expression op = LogicalOr expression                                              # LogicalExpression
    | DoubleQuote OpenCurlyBracket expression CloseCurlyBracket DoubleQuote             # TemplateExpression
    ;

//即能当左值又能当右值
flexiVariable
    : variable                                                             # CustomVariable
    | flexiVariable '[' indexMemberCallKey? ']'                            # IndexVariable
    | flexiVariable OpenCurlyBracket indexMemberCallKey? CloseCurlyBracket # IndexLegacyCallVariable
    | flexiVariable ObjectOperator memberCallKey arguments?                # FlexiMemberAccess
    ;

defineExpr
    : Define '(' constantString ',' expression ')'
    | Defined '(' expression ')'
    ;

variable
    : VarName squareCurlyExpression*                                               # NormalVariable     // $a=3
    | Dollar+ VarName squareCurlyExpression*                                       # DynamicVariable    // $$a= 1; or $$$a=1;
    | Dollar+ OpenCurlyBracket expression CloseCurlyBracket squareCurlyExpression* # MemberCallVariable // ${ expr }=3
    ;

include
    : (Include | IncludeOnce | Require | RequireOnce) expression
    ;

leftArrayCreation // PHP7.1+
    : identifier '(' arrayItemList? ')'
    | arrayDestructuring
    ;

assignable
    : chain
    | arrayCreation
    ;

arrayCreation
    : Array '(' arrayItemList? ')'
    | List '(' arrayItemList? ')'
    | '[' ('...')? arrayItemList? ']'
    ;

arrayDestructuring
    : '[' ','* indexedDestructItem (','+ indexedDestructItem)* ','* ']'
    | '[' keyedDestructItem (','+ keyedDestructItem)* ','? ']'
    ;

indexedDestructItem
    : '&'? chain
    | arrayDestructuring
    ;

keyedDestructItem
    : (expression '=>')? ('&'? chain | arrayDestructuring)
    ;

lambdaFunctionExpr
    : attributes? Static? Function_ '&'? '(' formalParameterList ')' lambdaFunctionUseVars? (':' QuestionMark? typeHint)? blockStatement
    | attributes? Static? LambdaFn '&'? '(' formalParameterList ')' (':' QuestionMark? typeHint)? '=>' expression
    ;

matchExpr
    : Match_ '(' expression ')' OpenCurlyBracket (matchItem (',' matchItem)* ','?)? CloseCurlyBracket
    ;

matchItem
    : expression (',' expression)* ','? '=>' expression
    ;

newExpr
    : New anonymousClass
    | New typeRef arguments?
    ;

assignmentOperator
    : Eq
    | '+='
    | '-='
    | '*='
    | '**='
    | '/='
    | '.='
    | '%='
    | '&='
    | '|='
    | '^='
    | '<<='
    | '>>='
    | '??=' //高版本引入 7.4
    ;

yieldExpression
    : Yield (From expression | expression ('=>' expression)?)?
    ;

arrayItemList
    : arrayItem (',' arrayItem)* ','?
    ;

arrayItem
    : '...' expression
    | expression ('=>' expression)?
    | (expression '=>')? '&' chain
    ;

lambdaFunctionUseVars
    : Use '(' lambdaFunctionUseVar (',' lambdaFunctionUseVar)* ')'
    ;

lambdaFunctionUseVar
    : '&'? VarName
    ;

qualifiedStaticTypeRef
    : qualifiedNamespaceName // genericDynamicArgs?
    | Static
    ;

typeRef
@init {
    if interpreter := p.GetInterpreter(); interpreter.GetPredictionMode() == antlr.PredictionModeSLL && p.IsDynamicTypeRefAhead() {
        interpreter.SetPredictionMode(antlr.PredictionModeLL)
        defer interpreter.SetPredictionMode(antlr.PredictionModeSLL)
    }
}
    : indirectTypeRef // genericDynamicArgs?
    | qualifiedNamespaceName
    | primitiveType
    | Static
    | flexiVariable
    | staticClassExprVariableMember
    | anonymousClass
    ;

anonymousClass
    : attributes? Private? classModifier* Partial? (
        classEntryType arguments? /*typeParameterListInBrackets?*/ (Extends qualifiedStaticTypeRef)? (
            Implements interfaceList
        )?
        | Interface identifier /*typeParameterListInBrackets?*/ (Extends interfaceList)?
    ) OpenCurlyBracket classStatement* CloseCurlyBracket
    ;

indirectTypeRef
    : expression ObjectOperator memberCallKey
    ;

qualifiedNamespaceName
    : Namespace? namespacePath
    ;

namespaceUseDeclaration
    : namespacePath (As identifier)?
    | namespacePath '\\' namespaceUseTail
    ;

namespaceUseTail
    : OpenCurlyBracket namespaceUseClause (',' namespaceUseClause)* ','? CloseCurlyBracket
    ;

namespaceUseClause
    : ({p.CanSpecifyImportKind()}? (Function_ | Const))? namespacePath (As identifier)?
    | namespacePath '\\' namespaceUseTail
    ;

qualifiedNamespaceNameList
    : qualifiedNamespaceName (',' qualifiedNamespaceName)*
    ;

arguments
    : '(' Ellipsis ')'
    | '(' actualArgument? (',' actualArgument)* ','? ')'
    ;

actualArgument
    : argumentName? '...'? expression
    | OpenCurlyBracket flexiVariable CloseCurlyBracket
    | '&' chain
    ;

argumentName
    : identifier ':'
    ;

constantInitializer
    : constantString ('.' constantString)* # ConstantStringitializer
    | Array '(' (arrayItemList ','?)? ')'  # ArrayInitializer
    | '[' (arrayItemList ','?)? ']'        # ArrayInitializer
    | ('+' | '-') constantInitializer      # Unitializer
    | expression                           # Expressionitializer
    ;

constantString
    : string
    | constant
    ;

constant
    : Null
    | literalConstant
    | magicConstant
    ;

literalConstant
    : Real
    | BooleanConstant
    | numericConstant
    | stringConstant
    ;

numericConstant
    : Octal
    | Decimal
    | Hex
    | Binary
    ;

classConstant
    : (Class | Parent_) '::' (identifier | memberKeyword | Constructor | Get | Set)
    | (qualifiedStaticTypeRef | keyedVariable | string) '::' (
        identifier
        | memberKeyword
        | keyedVariable
    ) // 'foo'::$bar works in php7
    ;

stringConstant
    : Label
    ;

string
    : StartNowDoc HereDocIdentiferName HereDocIdentifierBreak hereDocContent? EndDoc
    | SingleQuoteString
    | DoubleQuote interpolatedStringPart* DoubleQuote
    ;

hereDocContent
    : (HereDocText | HereDocVariable | CurlyOpen expression CloseCurlyBracket)+
    ;

interpolatedStringPart
    : CurlyOpen expression CloseCurlyBracket
    | OpenCurlyBracket expression CloseCurlyBracket
    | StringPart
    | UnicodeEscape
    | chain
    ;

chainList
    : chain (',' chain)*
    ;

chain
    : flexiVariable
    | staticClassExprVariableMember
    ;

assignableChain
    : flexiVariable
    | staticClassExprVariableMember
    | assignableChainOrigin assignableChainAccess+
    ;

functionCallAssignable
    : functionCall functionCallAssignableAccess+
    ;

functionCallAssignableAccess
    : memberAccess
    | squareCurlyExpression
    ;

assignableChainOrigin
    : staticMethodCall
    | staticClassExprVariableMember
    | parentheses
    ;

assignableChainAccess
    : memberAccess
    | squareCurlyExpression
    ;

staticMethodCall
    : classConstant actualArguments
    ;

chainOrigin
    : chainBase
    | functionCall
    | '(' newExpr ')'
    ;

memberAccess
    : ObjectOperator keyedFieldName actualArguments?
    ;

functionCall
    : functionCallName actualArguments
    ;

functionCallName
    : qualifiedNamespaceName
    | classConstant
    | chainBase
    | parentheses
    | Label
    ;

actualArguments
    //    : genericDynamicArgs? arguments+ squareCurlyExpression*
    : arguments+ squareCurlyExpression*
    ;

chainBase
    : keyedVariable ('::' keyedVariable)?
    | qualifiedStaticTypeRef '::' keyedVariable
    ;

keyedFieldName
    : keyedSimpleFieldName
    | keyedVariable
    ;

keyedSimpleFieldName
    : (identifier | memberKeyword | OpenCurlyBracket expression CloseCurlyBracket) squareCurlyExpression*
    ;

keyedVariable
    : Dollar* (VarName | Dollar OpenCurlyBracket expression CloseCurlyBracket) squareCurlyExpression*
    ;

squareCurlyExpression
    : '[' expression? ']'
    | OpenCurlyBracket expression CloseCurlyBracket
    ;

assignmentList
    : assignmentListElement? (',' assignmentListElement?)*
    ;

assignmentListElement
    : chain
    | List '(' assignmentList ')'
    | arrayItem
    ;

// classModifier allows PHP 8.2 readonly classes in any modifier order, e.g.
// "final readonly class", "readonly class", "abstract readonly class".
classModifier
    : Abstract
    | Final
    | Readonly
    ;

identifier
    : Label
    | key
    ;

key
    : Abstract
    | Array
    | Assert
    | As
    | BinaryCast
    | BoolType
    | BooleanConstant
    | Break
    | Callable
    | Case
    | Catch
    | Class
    | Clone
    | Const
    | Continue
    | Define
    | Defined
    | Declare
    | Default
    | Do
    | DoubleCast
    | DoubleType
    | Echo
    | Else
    | ElseIf
    | Empty
    | EndDeclare
    | EndFor
    | EndForeach
    | EndIf
    | EndSwitch
    | EndWhile
    | Eval
    | Exit
    | Die
    | Extends
    | Final
    | Finally
    | FloatCast
    | For
    | Foreach
    //    | Function_
    | Global
    | Goto
    | If
    | Implements
    | Import
    //    | Include
    //    | IncludeOnce
    | InstanceOf
    | InsteadOf
    | Int16Cast
    | Int64Type
    | Int8Cast
    | Interface
    | IntType
    | IsSet
    | LambdaFn
    | List
    | LogicalAnd
    | LogicalOr
    | LogicalXor
    | Namespace
    | New
    | Null
    | ObjectType
    | Parent_
    | Partial
    | Print
    | Private
    | Protected
    | Public
    | Readonly
    | Resource
    | Return
    | Static
    | StringType
    | Switch
    | Throw
    | Trait
    | Try
    | Typeof
    | UintCast
    | UnicodeCast
    | Unset
    | Use
    | Var
    | While
    | Yield
    | From
    | Enum_
    | Match_
    | Ticks
    | Encoding
    | StrictTypes
    | Get
    | Set
    | Call
    | CallStatic
    | Constructor
    | Destruct
    | Wakeup
    | Sleep
    | Autoload
    | IsSet__
    | Unset__
    | ToString__
    | Invoke
    | SetState
    | Clone__
    | DebugInfo
    | Namespace__
    | Class__
    | Traic__
    | Function__
    | Method__
    | Line__
    | File__
    | Dir__
    ;

memberModifier
    : Public
    | Protected
    | Private
    | Static
    | Abstract
    | Final
    | Readonly
    | (Public | Protected | Private) '(' Label ')' // PHP 8.4 asymmetric visibility, e.g. private(set)
    ;

magicConstant
    : Namespace__
    | Class__
    | Traic__
    | Function__
    | Method__
    | Line__
    | File__
    | Dir__
    ;

magicMethod
    : Get
    | Set
    | Call
    | CallStatic
    | Constructor
    | Destruct
    | Wakeup
    | Sleep
    | Autoload
    | IsSet__
    | Unset__
    | ToString__
    | Invoke
    | SetState
    | Clone__
    | DebugInfo
    ;

primitiveType
    : BoolType
    | IntType
    | Int64Type
    | DoubleType
    | StringType
    | Resource
    | ObjectType
    | Array
    ;

castOperation
    : BoolType
    | Int8Cast
    | Int16Cast
    | IntType
    | Int64Type
    | UintCast
    | DoubleCast
    | DoubleType
    | FloatCast
    | StringType
    | BinaryCast
    | UnicodeCast
    | Array
    | ObjectType
    | Resource
    | Unset
    ;

// The member namespace admits reserved words without opening up
// unqualified function declarations or names in ordinary expressions.
methodKeyword
    : Function_
    | Include
    | IncludeOnce
    ;

memberKeyword
    : methodKeyword
    | Require
    | RequireOnce
    | Set_Include_Path
    ;
