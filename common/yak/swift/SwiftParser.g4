parser grammar SwiftParser;

options {
	tokenVocab = SwiftLexer;
}

swiftFile: blockItem* EOF;

blockItem
	: importDeclaration
	| declaration
	| statement
	| SEMI
	;

// ---------------------------------------------------------------------------
// Declarations
// ---------------------------------------------------------------------------

declaration
	: attributes? declarationModifiers? declarationCore
	;

declarationCore
	: classDeclaration
	| structDeclaration
	| enumDeclaration
	| protocolDeclaration
	| extensionDeclaration
	| actorDeclaration
	| functionDeclaration
	| classFunctionDeclaration
	| variableDeclaration
	| classVariableDeclaration
	| initializerDeclaration
	| deinitializerDeclaration
	| subscriptDeclaration
	| typealiasDeclaration
	| associatedtypeDeclaration
	| precedenceGroupDeclaration
	| operatorDeclaration
	| macroDeclaration
	;

declarationModifiers: declarationModifier+;

declarationModifier
	: {p.isDeclarationModifierAhead()}? IDENTIFIER (LPAREN identifier RPAREN)?
	;

accessorModifier
	: {p.isAccessorModifierWord()}? IDENTIFIER
	;

captureModifier
	: {p.isCaptureModifierWord()}? IDENTIFIER
	;

fixityWord
	: {p.isFixityWord()}? IDENTIFIER
	;

attributes: attribute+;

attribute
	: AT attributeName attributeArguments?
	;

attributeName: identifier (DOT identifier)*;

attributeArguments
	: LPAREN (attributeArguments | ~(LPAREN | RPAREN | EOF))* RPAREN
	;

importDeclaration
	: attributes? declarationModifiers? IMPORT importKind? importPath
	;

importKind
	: TYPEALIAS | STRUCT | CLASS | ENUM | PROTOCOL | LET | VAR | FUNC | ACTOR
	;

importPath: identifier (DOT identifier)*;

classDeclaration
	: CLASS identifier genericParameterClause? inheritanceClause? whereClause? memberBlock
	;

structDeclaration
	: STRUCT identifier genericParameterClause? inheritanceClause? whereClause? memberBlock
	;

enumDeclaration
	: ENUM identifier genericParameterClause? inheritanceClause? whereClause? enumBody
	;

protocolDeclaration
	: PROTOCOL identifier genericParameterClause? inheritanceClause? whereClause? memberBlock
	;

extensionDeclaration
	: EXTENSION type inheritanceClause? whereClause? memberBlock
	;

actorDeclaration
	: ACTOR identifier genericParameterClause? inheritanceClause? whereClause? memberBlock
	;

enumBody
	: LBRACE enumEntry* RBRACE
	;

enumEntry
	: enumCaseDeclaration
	| memberDeclaration
	| SEMI
	;

enumCaseDeclaration
	: attributes? declarationModifiers? CASE enumCaseElement (COMMA enumCaseElement)* SEMI?
	;

enumCaseElement
	: identifier genericParameterClause? associatedValueClause? (ASSIGN expression)?
	;

associatedValueClause
	: LPAREN associatedValueList? RPAREN
	;

associatedValueList
	: associatedValue (COMMA associatedValue)*
	;

associatedValue
	: attributes? ((parameterName parameterName? COLON)? type) (DOTDOTDOT)? (ASSIGN expression)?
	;

memberBlock
	: LBRACE memberDeclaration* RBRACE
	;

memberDeclaration
	: SEMI
	| importDeclaration
	| declaration
	| macroExpansionDeclaration
	;

macroExpansionDeclaration
	: hashExpression trailingClosures?
	;

functionDeclaration
	: FUNC functionName genericParameterClause? parameterClause? functionEffects? (ARROW type)? whereClause? functionBody?
	;

classFunctionDeclaration
	: CLASS FUNC functionName genericParameterClause? parameterClause? functionEffects? (ARROW type)? whereClause? functionBody?
	;

functionName
	: identifier
	| operatorSymbol
	;

functionEffects
	: functionEffect+
	;

functionEffect
	: asyncEffect
	| throwsEffect
	| rethrowsEffect
	;

asyncEffect
	: {p.isAsyncWordAhead()}? IDENTIFIER
	;

throwsEffect
	: {p.isThrowsWordAhead()}? IDENTIFIER type?
	;

rethrowsEffect
	: {p.isRethrowsWordAhead()}? IDENTIFIER
	;

functionBody: codeBlock;

parameterClause
	: LPAREN parameterList? RPAREN
	;

parameterList
	: parameter (COMMA parameter)* COMMA?
	;

parameter
	: attributes? INOUT? (parameterName parameterName?)? COLON type (DOTDOTDOT)? (ASSIGN expression)?
	;

parameterName
	: identifier
	| keyword
	| UNDERSCORE
	;

classVariableDeclaration
	: CLASS variableDeclaration
	;

variableDeclaration
	: asyncBindingPrefix? (LET | VAR) variablePattern (COMMA variablePattern)* propertyBody?
	;

variablePattern
	: pattern typeAnnotation? (ASSIGN expression)?
	;

typeAnnotation: COLON type;

propertyBody
	: LBRACE propertyBodyItem* RBRACE
	;

propertyBodyItem
	: accessorDeclaration
	| blockItem
	;

accessorDeclaration
	: attributes? accessorModifier* accessorKind accessorParameter? functionEffects? (ARROW type)? codeBlock?
	;

accessorKind
	: {p.isAccessorKindWord()}? IDENTIFIER
	;

accessorParameter
	: LPAREN identifier RPAREN
	;

initializerDeclaration
	: INIT (QUESTION | BANG)? genericParameterClause? parameterClause functionEffects? whereClause? codeBlock?
	;

deinitializerDeclaration
	: DEINIT codeBlock?
	;

subscriptDeclaration
	: SUBSCRIPT genericParameterClause? parameterClause functionEffects? (ARROW type)? whereClause? propertyBody?
	;

typealiasDeclaration
	: TYPEALIAS identifier genericParameterClause? (ASSIGN type)?
	;

associatedtypeDeclaration
	: ASSOCIATEDTYPE identifier (COLON type)? (ASSIGN type)? whereClause?
	;

precedenceGroupDeclaration
	: PRECEDENCEGROUP identifier memberBlock?
	;

operatorDeclaration
	: fixityWord OPERATOR operatorSymbol (COLON identifier)? (COMMA operatorSymbol (COLON identifier)?)*
	;

macroDeclaration
	: macroKeyword identifier genericParameterClause? parameterClause? functionEffects? (ARROW type)? (ASSIGN expression)?
	;

macroKeyword
	: {p.isMacroWordAhead()}? IDENTIFIER
	;

asyncBindingPrefix
	: {p.isAsyncLetAhead()}? IDENTIFIER
	;

awaitKeyword
	: {p.isAwaitWordAhead()}? IDENTIFIER
	;

operatorReference: operatorSymbol;

operatorSymbol
	: PLUS | MINUS | STAR | SLASH | PERCENT | AMP | PIPE | CARET | TILDE
	| BANG | LT | GT | LE | GE | EQ | NEQ | EQ_EQ_EQ | NEQ_EQ_EQ
	| AND_AND | OR_OR | NIL_COALESCING | ARROW | DOT | QUESTION
	| AND_ASSIGN | OR_ASSIGN | XOR_ASSIGN | PLUS_ASSIGN | MINUS_ASSIGN
	| STAR_ASSIGN | SLASH_ASSIGN | PERCENT_ASSIGN | NIL_COALESCE_ASSIGN
	| LSHIFT | RSHIFT | DOTDOT | DOTDOTDOT | DOTDOTLT | Operator
	;

// ---------------------------------------------------------------------------
// Generic parameters, types, patterns
// ---------------------------------------------------------------------------

genericParameterClause
	: LT genericParameterList GT
	;

genericParameterList
	: genericParameter (COMMA genericParameter)*
	;

genericParameter
	: attributes? identifier (COLON type)? (ASSIGN type)?
	;

genericArgumentClause
	: LT genericArgumentList GT
	;

genericArgumentList
	: genericArgument (COMMA genericArgument)*
	;

genericArgument
	: type
	| DOTDOTDOT
	;

inheritanceClause
	: COLON type (COMMA type)*
	;

whereClause
	: WHERE whereRequirement (COMMA whereRequirement)*
	;

whereRequirement
	: type (COLON type | EQ type)?
	;

whereExpressionClause
	: WHERE expression
	;

type
	: attributes? (INOUT | typeModifierWord)* typeCore
	;

typeModifierWord
	: {p.isTypeModifierWord()}? IDENTIFIER
	;

typePrefixWord
	: {p.isTypePrefixWord()}? IDENTIFIER
	;

typeCore
	: typePrefixWord? typeComposition (functionEffects? ARROW type)? (QUESTION | BANG)?
	;

typeComposition
	: typePostfix (AMP typePostfix)*
	;

typePostfix
	: TILDE? typePrimary
	;

typePrimary
	: tupleType
	| dictionaryType
	| arrayType
	| identifierType
	| UNDERSCORE
	;

identifierType
	: identifier genericArgumentClause? ((DOT | DOUBLE_COLON) identifier genericArgumentClause?)*
	;

tupleType
	: LPAREN tupleTypeElementList? RPAREN
	;

tupleTypeElementList
	: tupleTypeElement (COMMA tupleTypeElement)*
	;

tupleTypeElement
	: attributes? ((parameterName parameterName? COLON)? type) (DOTDOTDOT)?
	;

arrayType
	: LBRACKET type RBRACKET
	;

dictionaryType
	: LBRACKET type COLON type RBRACKET
	;

pattern
	: primaryPattern (AS type | QUESTION)*
	;

primaryPattern
	: UNDERSCORE
	| (LET | VAR) pattern
	| tuplePattern
	| enumCasePattern
	| IS type
	| patternIdentifier
	| expression
	;

patternIdentifier
	: (identifier | SELF) genericArgumentClause? ((DOT | DOUBLE_COLON) identifier genericArgumentClause?)* (LPAREN patternList? RPAREN)?
	;

tuplePattern
	: LPAREN patternList? RPAREN
	;

patternList
	: patternElement (COMMA patternElement)*
	;

patternElement
	: (identifier COLON)? pattern
	;

enumCasePattern
	: DOT identifier (LPAREN patternList? RPAREN)?
	;

// ---------------------------------------------------------------------------
// Statements
// ---------------------------------------------------------------------------

statement
	: ifStatement
	| guardStatement
	| whileStatement
	| repeatWhileStatement
	| forInStatement
	| switchStatement
	| doStatement
	| deferStatement
	| returnStatement
	| throwStatement
	| breakStatement
	| continueStatement
	| fallthroughStatement
	| labeledStatement
	| expressionStatement
	;

codeBlock
	: LBRACE blockItem* RBRACE
	;

ifStatement
	: IF conditionList codeBlock elseClause?
	;

elseClause
	: ELSE (ifStatement | codeBlock)
	;

guardStatement
	: GUARD conditionList ELSE codeBlock
	;

conditionList
	: condition (COMMA condition)*
	;

condition
	: optionalBindingCondition
	| caseCondition
	| availabilityCondition
	| expression
	;

optionalBindingCondition
	: (LET | VAR) pattern typeAnnotation? (ASSIGN expression)?
	;

caseCondition
	: CASE pattern typeAnnotation? ASSIGN expression
	;

availabilityCondition
	: HASH identifier attributeArguments?
	;

whileStatement
	: WHILE conditionList codeBlock
	;

repeatWhileStatement
	: REPEAT codeBlock WHILE expression
	;

forInStatement
	: FOR (TRY | awaitKeyword)* CASE? pattern typeAnnotation? IN expression whereExpressionClause? codeBlock
	;

switchStatement
	: SWITCH expression LBRACE switchCase* RBRACE
	;

switchCase
	: attributes? CASE switchCaseItemList COLON blockItem*
	| attributes? DEFAULT COLON blockItem*
	;

switchCaseItemList
	: switchCaseItem (COMMA switchCaseItem)*
	;

switchCaseItem
	: pattern whereExpressionClause?
	;

doStatement
	: DO codeBlock catchClause*
	;

catchClause
	: CATCH catchPattern? whereExpressionClause? codeBlock
	;

catchPattern
	: pattern
	;

deferStatement
	: DEFER codeBlock
	;

returnStatement
	: RETURN expression?
	;

throwStatement
	: THROW expression
	;

breakStatement
	: BREAK
	;

continueStatement
	: CONTINUE
	;

fallthroughStatement
	: FALLTHROUGH
	;

labeledStatement
	: identifier COLON statement
	;

expressionStatement
	: expression SEMI?
	;

// ---------------------------------------------------------------------------
// Expressions
// ---------------------------------------------------------------------------

expression
	: assignmentExpression
	;

assignmentExpression
	: conditionalExpression (assignmentOperator assignmentExpression)?
	;

assignmentOperator
	: ASSIGN | PLUS_ASSIGN | MINUS_ASSIGN | STAR_ASSIGN | SLASH_ASSIGN
	| PERCENT_ASSIGN | AND_ASSIGN | OR_ASSIGN | XOR_ASSIGN
	| NIL_COALESCE_ASSIGN | AND_AND_ASSIGN | OR_OR_ASSIGN
	| LSHIFT_ASSIGN | RSHIFT_ASSIGN
	| Operator
	;

conditionalExpression
	: nilCoalescingExpression (QUESTION expression COLON conditionalExpression)?
	;

nilCoalescingExpression
	: logicalOrExpression (NIL_COALESCING logicalOrExpression)*
	;

logicalOrExpression
	: logicalAndExpression (OR_OR logicalAndExpression)*
	;

logicalAndExpression
	: equalityExpression (AND_AND equalityExpression)*
	;

equalityExpression
	: relationalExpression ((EQ | NEQ | EQ_EQ_EQ | NEQ_EQ_EQ) relationalExpression)*
	;

relationalExpression
	: castExpression ((LT | LE | GT | GE) castExpression)*
	;

castExpression
	: rangeExpression (((AS (QUESTION | BANG)? type) | (IS type)) rangeExpression?)?
	;

rangeExpression
	: bitwiseExpression ((DOTDOTDOT | DOTDOTLT) bitwiseExpression?)*
	;

bitwiseExpression
	: shiftExpression ((AMP | PIPE | CARET) shiftExpression)*
	;

shiftExpression
	: additiveExpression ((LT LT | GT GT) additiveExpression)*
	;

additiveExpression
	: multiplicativeExpression ((PLUS | MINUS | PIPE | CARET | Operator) multiplicativeExpression)*
	;

multiplicativeExpression
	: unaryExpression ((STAR | SLASH | PERCENT | AMP) unaryExpression)*
	;

unaryExpression
	: prefixOperator unaryExpression
	| {p.isOwnershipOperatorAhead()}? IDENTIFIER unaryExpression
	| AMP unaryExpression
	| TRY (QUESTION | BANG)? unaryExpression
	| awaitKeyword unaryExpression
	| (DOTDOTDOT | DOTDOTLT) unaryExpression
	| postfixExpression
	;

prefixOperator
	: PLUS | MINUS | BANG | TILDE | PLUS_PLUS | MINUS_MINUS | Operator
	;

postfixExpression
	: primaryExpression postfixSuffix*
	;

postfixSuffix
	: (DOT | DOUBLE_COLON) (memberName | IntegerLiteral)
	| LPAREN argumentList? RPAREN
	| LPAREN argumentLabelClause RPAREN
	| LBRACKET argumentList? RBRACKET
	| QUESTION (DOT (memberName | IntegerLiteral) | LPAREN argumentList? RPAREN | LBRACKET argumentList? RBRACKET)
	| PLUS_PLUS
	| MINUS_MINUS
	| BANG
	| genericArgumentClause? LPAREN argumentList? RPAREN
	| trailingClosures
	;

primaryExpression
	: literal
	| functionTypeExpression
	| collectionTypeConstructor
	| ifExpression
	| switchExpression
	| typeExpression
	| emptyDictLiteral
	| arrayLiteral
	| dictionaryLiteral
	| tupleExpression
	| closureExpression
	| implicitMemberExpression
	| selfExpression
	| superExpression
	| hashExpression
	| keyPathExpression
	| operatorReference
	| DollarIdentifier
	| UNDERSCORE
	| identifier genericArgumentClause?
	;

literal
	: IntegerLiteral
	| FloatingLiteral
	| ExtendedRegexLiteral
	| StringLiteral
	| RawStringLiteral
	| TRUE
	| FALSE
	| NIL
	;

selfExpression: SELF;
superExpression: SUPER;

identifier: IDENTIFIER | EscapedIdentifier;

memberName: identifier | keyword;
keyword
	: IMPORT | TYPEALIAS | ASSOCIATEDTYPE | STRUCT | CLASS | ENUM | PROTOCOL
	| EXTENSION | ACTOR | FUNC | INIT | DEINIT | SUBSCRIPT | VAR | LET | CASE
	| SWITCH | DEFAULT | IF | ELSE | GUARD | FOR | IN | WHILE | REPEAT | DO
	| CATCH | DEFER | THROW | RETURN | BREAK | CONTINUE
	| FALLTHROUGH | WHERE | AS | IS | TRY | TRUE | FALSE | NIL
	| SELF | SUPER | PRECEDENCEGROUP | OPERATOR | INOUT
	;

functionTypeExpression
	: LPAREN tupleType functionEffects? ARROW type RPAREN
	;

ifExpression
	: IF conditionList codeBlock elseClause?
	;

switchExpression
	: SWITCH expression LBRACE switchCase* RBRACE
	;

typeExpression
	: typePrefixWord typeComposition
	;

implicitMemberExpression
	: DOT memberName
	;

hashExpression
	: HASH identifier (attributeArguments)?
	;

keyPathExpression
	: BACKSLASH (identifier | SELF)? keyPathComponent*
	;

keyPathComponent
	: DOT (memberName | IntegerLiteral)?
	| LBRACKET argumentList? RBRACKET
	| QUESTION
	| BANG
	;

tupleExpression
	: LPAREN tupleExpressionElementList? RPAREN
	| LPAREN expression RPAREN
	;

tupleExpressionElementList
	: tupleExpressionElement (COMMA tupleExpressionElement)*
	;

tupleExpressionElement
	: (identifier COLON)? expression
	;

arrayLiteral
	: LBRACKET arrayElementList? COMMA? RBRACKET
	;

arrayElementList
	: expression (COMMA expression)*
	;

dictionaryLiteral
	: LBRACKET dictionaryElement (COMMA dictionaryElement)* COMMA? RBRACKET
	;

emptyDictLiteral
	: LBRACKET COLON RBRACKET
	;

collectionTypeConstructor
	: (arrayType | dictionaryType) LPAREN argumentList? RPAREN
	;

trailingClosures
	: closureExpression (parameterName COLON closureExpression)*
	;

dictionaryElement
	: expression COLON expression
	;

argumentList
	: argument (COMMA argument)* COMMA?
	;

argumentLabelClause
	: argumentLabel (COMMA argumentLabel)*
	;

argumentLabel
	: parameterName COLON
	;

argument
	: argumentLabel? expression
	;

closureExpression
	: LBRACE closureSignature? blockItem* RBRACE
	;

closureSignature
	: attributes? captureList? closureParameterClause? functionEffects? (ARROW type)? IN
	;

captureList
	: LBRACKET captureItem (COMMA captureItem)* RBRACKET
	;

captureItem
	: captureModifier? (identifier | SELF) (ASSIGN expression)?
	;

closureParameterClause
	: LPAREN closureParameterList? RPAREN
	| closureShorthandParameter (COMMA closureShorthandParameter)*
	;

closureShorthandParameter
	: identifier
	| UNDERSCORE
	;

closureParameterList
	: closureParameter (COMMA closureParameter)*
	;

closureParameter
	: attributes? (INOUT)? (parameterName parameterName? COLON)? type (DOTDOTDOT)? (ASSIGN expression)?
	;
