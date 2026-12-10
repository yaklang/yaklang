package antlr4util

import (
	"reflect"
	"sync"
	"unsafe"

	"github.com/yaklang/antlr/v4"
)

const antlrRuntimeVersion = "github.com/yaklang/antlr/v4 v4.13.1"

type tokenSourcePairer interface {
	GetTokenSourceCharStreamPair() *antlr.TokenSourceCharStreamPair
}

var (
	antlrTokenType       = reflect.TypeOf((*antlr.Token)(nil)).Elem()
	antlrParserType      = reflect.TypeOf((*antlr.Parser)(nil)).Elem()
	emptyTokenSourcePair = &antlr.TokenSourceCharStreamPair{}
	ruleCtxMetaCache     sync.Map // reflect.Type -> *ruleCtxFieldMeta
)

type ruleCtxFieldMeta struct {
	hasParserOffset   bool
	parserOffset      uintptr
	tokenFieldOffsets []uintptr
	otherParserIndex  []int
	otherTokenFields  []reflect.StructField
}

func getRuleCtxFieldMeta(elemType reflect.Type) *ruleCtxFieldMeta {
	if cached, ok := ruleCtxMetaCache.Load(elemType); ok {
		return cached.(*ruleCtxFieldMeta)
	}
	meta := &ruleCtxFieldMeta{}
	if f, ok := elemType.FieldByName("parser"); ok {
		if len(f.Index) == 1 && f.Type == antlrParserType {
			meta.hasParserOffset = true
			meta.parserOffset = f.Offset
		} else {
			meta.otherParserIndex = f.Index
		}
	}
	for i := 0; i < elemType.NumField(); i++ {
		f := elemType.Field(i)
		if f.Type == antlrTokenType {
			meta.tokenFieldOffsets = append(meta.tokenFieldOffsets, f.Offset)
		} else if f.Type.Implements(antlrTokenType) {
			meta.otherTokenFields = append(meta.otherTokenFields, f)
		}
	}
	actual, _ := ruleCtxMetaCache.LoadOrStore(elemType, meta)
	return actual.(*ruleCtxFieldMeta)
}

// A rule context is a non-empty interface. For pointer-to-struct contexts its
// data word points to the concrete struct. Use the cached offsets only with
// fields whose exact interface type was checked when building the metadata.
type ruleContextInterface struct {
	_    unsafe.Pointer
	data unsafe.Pointer
}

func ruleCtxFields(ctx antlr.ParserRuleContext) (*ruleCtxFieldMeta, unsafe.Pointer) {
	typ := reflect.TypeOf(ctx)
	if typ.Kind() != reflect.Pointer || typ.Elem().Kind() != reflect.Struct {
		return nil, nil
	}
	return getRuleCtxFieldMeta(typ.Elem()), (*ruleContextInterface)(unsafe.Pointer(&ctx)).data
}

// DetachLexerTokenSource clears the tokenSource reference stored in the
// TokenSourceCharStreamPair used by lexer-emitted tokens.
func DetachLexerTokenSource(lexer any) {
	pairer, ok := lexer.(tokenSourcePairer)
	if !ok {
		return
	}
	pair := pairer.GetTokenSourceCharStreamPair()
	if pair == nil {
		return
	}
	pair.DetachTokenSource()
}

// DetachParserATNSimulatorCaches clears BaseATNSimulator's DFA and
// PredictionContextCache references from the parser's interpreter.
func DetachParserATNSimulatorCaches(parser antlr.Parser) {
	if parser == nil {
		return
	}
	interpreter := parser.GetInterpreter()
	if interpreter == nil {
		return
	}
	interpreter.DetachCaches()
}

// SlimParserTree trims a retained ANTLR parse subtree in place.
func SlimParserTree[T antlr.Tree](node T) T {
	slimParserTree(node)
	return node
}

// SlimParserNode trims only the given ANTLR node, without descending into children.
func SlimParserNode[T antlr.Tree](node T) T {
	if isTypedNil(node) {
		return node
	}
	switch n := any(node).(type) {
	case antlr.ParserRuleContext:
		slimParserRuleContext(n, false)
	case antlr.TerminalNode:
		SlimToken(n.GetSymbol())
	}
	return node
}

// DetachParserNode cuts only the direct upward/parser references of a parse tree node.
func DetachParserNode[T antlr.Tree](node T) T {
	if isTypedNil(node) {
		return node
	}
	switch n := any(node).(type) {
	case antlr.ParserRuleContext:
		detachParent(n)
		meta, ptr := ruleCtxFields(n)
		detachParserRuleContext(n, meta, ptr)
	case antlr.TerminalNode:
		detachParent(n)
	}
	return node
}

// DetachParserTreeChildren applies DetachParserNode to a root's direct children.
func DetachParserTreeChildren(root antlr.Tree) {
	if root == nil || isTypedNil(root) {
		return
	}
	for _, child := range root.GetChildren() {
		DetachParserNode(child)
	}
}

func slimParserTree(node antlr.Tree) {
	if node == nil || isTypedNil(node) {
		return
	}

	switch n := node.(type) {
	case antlr.ParserRuleContext:
		slimParserRuleContext(n, true)
	case antlr.TerminalNode:
		slimTerminalNode(n)
	}

	for _, child := range node.GetChildren() {
		slimParserTree(child)
	}
}

func slimParserRuleContext(ctx antlr.ParserRuleContext, detach bool) {
	if detach {
		detachParent(ctx)
	}
	ctx.SetStart(SlimToken(ctx.GetStart()))
	ctx.SetStop(SlimToken(ctx.GetStop()))

	meta, ptr := ruleCtxFields(ctx)
	detachParserRuleContext(ctx, meta, ptr)
	slimTokenFields(meta, ptr)
}

func detachParserRuleContext(ctx antlr.ParserRuleContext, meta *ruleCtxFieldMeta, ptr unsafe.Pointer) {
	if parserProvider, ok := ctx.(interface{ GetParser() antlr.Parser }); ok {
		DetachParserATNSimulatorCaches(parserProvider.GetParser())
	}
	if meta != nil {
		if meta.hasParserOffset {
			*(*antlr.Parser)(unsafe.Add(ptr, meta.parserOffset)) = nil
		} else if meta.otherParserIndex != nil {
			field, err := reflect.ValueOf(ctx).Elem().FieldByIndexErr(meta.otherParserIndex)
			if err == nil {
				reflect.NewAt(field.Type(), field.Addr().UnsafePointer()).Elem().SetZero()
			}
		}
	}
	if clearer, ok := ctx.(interface{ ClearException() }); ok {
		clearer.ClearException()
	} else if base := baseParserRuleContext(ctx); base != nil {
		zeroUnexportedField(base, "exception")
	}
}

func slimTerminalNode(node antlr.TerminalNode) {
	SlimToken(node.GetSymbol())
	detachParent(node)
}

func detachParent(node antlr.Tree) {
	if native, ok := node.(interface{ DetachParent() }); ok {
		native.DetachParent()
	} else {
		node.SetParent(nil)
	}
}

// SlimToken keeps token text/range metadata but drops lexer/input references.
func SlimToken[T antlr.Token](token T) T {
	if isTypedNil(token) {
		return token
	}
	if slimmer, ok := any(token).(interface{ Slim() }); ok {
		slimmer.Slim()
		return token
	}
	token.SetText(token.GetText())
	if base := baseToken(token); base != nil {
		setUnexportedField(base, "source", emptyTokenSourcePair)
	}
	return token
}

func slimTokenFields(meta *ruleCtxFieldMeta, ptr unsafe.Pointer) {
	if meta == nil {
		return
	}
	for _, offset := range meta.tokenFieldOffsets {
		SlimToken(*(*antlr.Token)(unsafe.Add(ptr, offset)))
	}
	// Handwritten contexts can declare concrete tokens or extended interfaces.
	for _, field := range meta.otherTokenFields {
		if token, ok := reflect.NewAt(field.Type, unsafe.Add(ptr, field.Offset)).Elem().Interface().(antlr.Token); ok {
			SlimToken(token)
		}
	}
}

func baseToken(token antlr.Token) *antlr.BaseToken {
	if token == nil || isTypedNil(token) {
		return nil
	}
	if common, ok := token.(*antlr.CommonToken); ok {
		return &common.BaseToken
	}
	v := reflect.ValueOf(token)
	if v.Kind() != reflect.Ptr || v.IsNil() {
		return nil
	}
	elem := v.Elem()
	if elem.Kind() != reflect.Struct {
		return nil
	}
	field, ok := structField(elem, "BaseToken")
	if !ok {
		return nil
	}
	value, ok := fieldInterface(field)
	if !ok {
		return nil
	}
	base, _ := value.(*antlr.BaseToken)
	return base
}

func baseParserRuleContext(ctx antlr.ParserRuleContext) *antlr.BaseParserRuleContext {
	if ctx == nil || isTypedNil(ctx) {
		return nil
	}
	if base, ok := ctx.(*antlr.BaseParserRuleContext); ok {
		return base
	}
	v := reflect.ValueOf(ctx)
	if v.Kind() != reflect.Ptr || v.IsNil() {
		return nil
	}
	elem := v.Elem()
	if elem.Kind() != reflect.Struct {
		return nil
	}
	field, ok := structField(elem, "BaseParserRuleContext")
	if !ok {
		return nil
	}
	value, ok := fieldInterface(field)
	if !ok {
		return nil
	}
	base, _ := value.(*antlr.BaseParserRuleContext)
	return base
}

func zeroUnexportedField(structPtr any, fieldName string) {
	setUnexportedField(structPtr, fieldName, nil)
}

func setUnexportedField(structPtr any, fieldName string, value any) {
	v := reflect.ValueOf(structPtr)
	if v.Kind() != reflect.Ptr || v.IsNil() {
		return
	}
	elem := v.Elem()
	if elem.Kind() != reflect.Struct {
		return
	}
	field, ok := structField(elem, fieldName)
	if !ok || !field.CanAddr() {
		return
	}
	target := reflect.NewAt(field.Type(), unsafe.Pointer(field.UnsafeAddr())).Elem()
	if value == nil {
		target.Set(reflect.Zero(field.Type()))
		return
	}
	source := reflect.ValueOf(value)
	if source.Type().AssignableTo(field.Type()) {
		target.Set(source)
		return
	}
	if source.Type().ConvertibleTo(field.Type()) {
		target.Set(source.Convert(field.Type()))
	}
}

func structField(elem reflect.Value, fieldName string) (reflect.Value, bool) {
	if elem.Kind() != reflect.Struct {
		return reflect.Value{}, false
	}
	field, ok := elem.Type().FieldByName(fieldName)
	if !ok {
		return reflect.Value{}, false
	}
	return elem.FieldByIndex(field.Index), true
}

func fieldInterface(field reflect.Value) (any, bool) {
	if !field.IsValid() {
		return nil, false
	}
	if field.CanInterface() {
		return field.Interface(), true
	}
	if !field.CanAddr() {
		return nil, false
	}
	return reflect.NewAt(field.Type(), unsafe.Pointer(field.UnsafeAddr())).Elem().Interface(), true
}

func isTypedNil(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Ptr, reflect.Slice:
		return v.IsNil()
	default:
		return false
	}
}
