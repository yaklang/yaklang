// Package antlr4ast adapts generated ANTLR4 parse trees to the small named
// node model used by the ANTLR-based SSA frontends.
package antlr4ast

import (
	"reflect"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Language is kept as an opaque marker so visitors can keep their existing
// node.Type(v.lang) call sites after moving from another parser backend.
type Language struct{}

var defaultLanguage = &Language{}

func DefaultLanguage() *Language { return defaultLanguage }

// Point mirrors a source position (zero-based line and byte column).
type Point struct {
	Row    uint32
	Column uint32
}

// Node is one named parse-tree node. Parser rule contexts become named nodes;
// direct punctuation tokens are not part of the named child list. Field labels
// from the grammar are resolved lazily through the generated context getters.
type Node struct {
	typ        string
	text       string
	startByte  int
	endByte    int
	startPoint Point
	endPoint   Point
	children   []*Node

	ctx   antlr.ParserRuleContext
	conv  *converter
	field map[string][]*Node
}

func (n *Node) Type(_ *Language) string {
	if n == nil {
		return ""
	}
	return n.typ
}

func (n *Node) Text(_ []byte) string {
	if n == nil {
		return ""
	}
	return n.text
}

func (n *Node) StartByte() int {
	if n == nil {
		return 0
	}
	return n.startByte
}
func (n *Node) EndByte() int {
	if n == nil {
		return 0
	}
	return n.endByte
}
func (n *Node) StartPoint() Point {
	if n == nil {
		return Point{}
	}
	return n.startPoint
}
func (n *Node) EndPoint() Point {
	if n == nil {
		return Point{}
	}
	return n.endPoint
}

func (n *Node) IsNamed() bool   { return n != nil }
func (n *Node) IsMissing() bool { return false }
func (n *Node) IsError() bool   { return false }

func (n *Node) ChildCount() int {
	if n == nil {
		return 0
	}
	return len(n.children)
}

func (n *Node) Child(i int) *Node {
	if n == nil || i < 0 || i >= len(n.children) {
		return nil
	}
	return n.children[i]
}

func (n *Node) NamedChildCount() int                    { return n.ChildCount() }
func (n *Node) NamedChild(i int) *Node                  { return n.Child(i) }
func (n *Node) FieldNameForChild(int, *Language) string { return "" }

func (n *Node) ChildByFieldName(name string, _ *Language) *Node {
	vs := n.fieldChildren(name)
	if len(vs) == 0 {
		return nil
	}
	return vs[0]
}

func (n *Node) fieldChildren(name string) []*Node {
	if n == nil {
		return nil
	}
	if n.field != nil {
		if vs, ok := n.field[name]; ok {
			return vs
		}
	}
	if n.ctx == nil || n.conv == nil {
		return nil
	}
	if n.field == nil {
		n.field = make(map[string][]*Node)
	}
	mv := reflect.ValueOf(n.ctx).MethodByName("Get" + exportFirst(name))
	if !mv.IsValid() || mv.Type().NumIn() != 0 {
		mv = reflect.ValueOf(n.ctx).MethodByName(exportFirst(name))
	}
	if !mv.IsValid() || mv.Type().NumIn() != 0 {
		n.field[name] = nil
		return nil
	}
	outs := mv.Call(nil)
	if len(outs) == 0 {
		n.field[name] = nil
		return nil
	}
	vs := n.conv.fromReflect(outs[0])
	n.field[name] = vs
	return vs
}

func exportFirst(s string) string {
	if s == "" {
		return s
	}
	r, size := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[size:]
}

// AST carries the raw ANTLR parse tree and its exact source. Conversion to
// named nodes is deferred until an SSA builder asks for it.
type AST struct {
	Context antlr.ParserRuleContext
	Source  []byte
	Root    *Node
	lang    *Language
}

func (a *AST) Convert() *AST {
	if a == nil {
		return nil
	}
	if a.Root == nil && a.Context != nil {
		a.Root = Convert(a.Context, a.Source)
	}
	return a
}

func (a *AST) Release() {
	if a == nil {
		return
	}
	a.Context = nil
	a.Root = nil
}

type releaser struct{ ast *AST }

func (r *releaser) ReleaseParseState() {
	if r != nil {
		r.ast.Release()
	}
}

func (a *AST) GetParser() any { return &releaser{ast: a} }

type converter struct {
	src        []byte
	runeStarts []int
	lineStarts []int
	cache      map[antlr.ParserRuleContext]*Node
	tokens     map[antlr.Token]*Node
}

func Convert(ctx antlr.ParserRuleContext, src []byte) *Node {
	if ctx == nil {
		return nil
	}
	c := newConverter(src)
	return c.node(ctx)
}

func newConverter(src []byte) *converter {
	c := &converter{
		src:    src,
		cache:  make(map[antlr.ParserRuleContext]*Node),
		tokens: make(map[antlr.Token]*Node),
	}
	// Token start/stop indices are rune indices unless the ANTLR stream chose
	// the ASCII fast path (where rune==byte). Keeping a rune->byte table covers
	// both cases and aligns node offsets with the []byte source slices visitors
	// use for interpolation and range checks.
	runes := []rune(string(src))
	c.runeStarts = make([]int, len(runes)+1)
	off := 0
	for i, r := range runes {
		c.runeStarts[i] = off
		off += utf8.RuneLen(r)
	}
	c.runeStarts[len(runes)] = off
	c.lineStarts = []int{0}
	for i, b := range src {
		if b == '\n' {
			c.lineStarts = append(c.lineStarts, i+1)
		}
	}
	return c
}

func (c *converter) byteOffset(runeIdx int) int {
	if runeIdx <= 0 {
		return 0
	}
	if runeIdx >= len(c.runeStarts) {
		return len(c.src)
	}
	return c.runeStarts[runeIdx]
}

func (c *converter) pointAt(byteOff int) Point {
	if byteOff < 0 {
		byteOff = 0
	}
	if byteOff > len(c.src) {
		byteOff = len(c.src)
	}
	lo, hi := 0, len(c.lineStarts)-1
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if c.lineStarts[mid] <= byteOff {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return Point{Row: uint32(lo), Column: uint32(byteOff - c.lineStarts[lo])}
}

func (c *converter) node(ctx antlr.ParserRuleContext) *Node {
	if ctx == nil {
		return nil
	}
	if n, ok := c.cache[ctx]; ok {
		return n
	}
	n := &Node{typ: contextTypeName(ctx), ctx: ctx, conv: c}
	c.cache[ctx] = n
	start, end := c.contextSpan(ctx)
	n.startByte, n.endByte = start, end
	n.startPoint, n.endPoint = c.pointAt(start), c.pointAt(end)
	if start < end && end <= len(c.src) {
		n.text = string(c.src[start:end])
	} else {
		n.text = ctx.GetText()
	}
	for i := 0; i < ctx.GetChildCount(); i++ {
		if child, ok := ctx.GetChild(i).(antlr.ParserRuleContext); ok && child != nil {
			if cn := c.node(child); cn != nil {
				n.children = append(n.children, cn)
			}
		}
	}
	return n
}

func (c *converter) contextSpan(ctx antlr.ParserRuleContext) (int, int) {
	startTok, stopTok := ctx.GetStart(), ctx.GetStop()
	if startTok == nil {
		return 0, 0
	}
	startIdx := startTok.GetStart()
	if startIdx < 0 {
		startIdx = 0
	}
	start := c.byteOffset(startIdx)
	end := start
	if stopTok != nil {
		stopIdx := stopTok.GetStop()
		if stopIdx >= startIdx {
			end = c.byteOffset(stopIdx + 1)
		} else if stopIdx >= 0 {
			end = c.byteOffset(stopIdx)
		}
	}
	if q, ok := ctx.(interface{ GetStop() antlr.Token }); ok {
		_ = q
	}
	if end < start {
		end = start
	}
	return start, end
}

func (c *converter) token(tok antlr.Token) *Node {
	if tok == nil {
		return nil
	}
	if n, ok := c.tokens[tok]; ok {
		return n
	}
	n := &Node{typ: tok.GetText(), text: tok.GetText(), conv: c}
	c.tokens[tok] = n
	startIdx, stopIdx := tok.GetStart(), tok.GetStop()
	if startIdx >= 0 {
		start := c.byteOffset(startIdx)
		end := start
		if stopIdx >= startIdx {
			end = c.byteOffset(stopIdx + 1)
		} else if stopIdx >= 0 {
			end = c.byteOffset(stopIdx)
		}
		if end < start {
			end = start
		}
		if end <= len(c.src) {
			n.startByte, n.endByte = start, end
			n.startPoint, n.endPoint = c.pointAt(start), c.pointAt(end)
			if n.text == "" {
				n.text = string(c.src[start:end])
			}
		}
	}
	if n.typ == "" {
		n.typ = n.text
	}
	return n
}

func (c *converter) fromReflect(v reflect.Value) []*Node {
	if !v.IsValid() {
		return nil
	}
	switch v.Kind() {
	case reflect.Interface, reflect.Ptr:
		if v.IsNil() {
			return nil
		}
		x := v.Interface()
		switch y := x.(type) {
		case antlr.ParserRuleContext:
			return []*Node{c.node(y)}
		case antlr.Token:
			if n := c.token(y); n != nil {
				return []*Node{n}
			}
		case antlr.TerminalNode:
			if sym := y.GetSymbol(); sym != nil {
				if n := c.token(sym); n != nil {
					return []*Node{n}
				}
			}
		}
		// A pointer to a concrete context or token often arrives through
		// reflection as Ptr before it matches an interface type.
		if v.Kind() == reflect.Ptr {
			rv := reflect.ValueOf(x)
			if rv.CanInterface() {
				if ctx, ok := rv.Interface().(antlr.ParserRuleContext); ok {
					return []*Node{c.node(ctx)}
				}
			}
		}
		return nil
	case reflect.Slice, reflect.Array:
		var out []*Node
		for i := 0; i < v.Len(); i++ {
			out = append(out, c.fromReflect(v.Index(i))...)
		}
		return out
	default:
		return nil
	}
}

func contextTypeName(ctx antlr.ParserRuleContext) string {
	t := reflect.TypeOf(ctx)
	for t != nil && t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	name := ""
	if t != nil {
		name = t.Name()
	}
	name = strings.TrimSuffix(name, "Context")
	if name == "" {
		return ""
	}
	runes := []rune(name)
	var b strings.Builder
	for i, r := range runes {
		if i == 0 {
			b.WriteRune(unicode.ToLower(r))
			continue
		}
		if unicode.IsUpper(r) {
			b.WriteByte('_')
			b.WriteRune(unicode.ToLower(r))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// NamedChildren returns the named parser-context children of n.
func NamedChildren(n *Node) []*Node {
	if n == nil {
		return nil
	}
	return n.children
}

// ChildrenField returns all field-labeled children for field.
func ChildrenField(n *Node, _ *Language, field string) []*Node {
	if n == nil {
		return nil
	}
	return n.fieldChildren(field)
}

// Field returns the first field-labeled child for field.
func Field(n *Node, _ *Language, field string) *Node {
	if n == nil {
		return nil
	}
	return n.ChildByFieldName(field, nil)
}

// FieldExpr returns the first meaningful expression child in field.
func FieldExpr(n *Node, field string) *Node {
	if n == nil {
		return nil
	}
	for _, c := range n.fieldChildren(field) {
		if c == nil || c.IsMissing() {
			continue
		}
		switch c.typ {
		case "comma", "comment":
			continue
		}
		return c
	}
	return nil
}

// WithRange runs fn with the builder range set to node's span.
func WithRange(b *ssa.FunctionBuilder, n *Node, fn func()) {
	if b == nil || n == nil {
		fn()
		return
	}
	sp, ep := n.StartPoint(), n.EndPoint()
	loc := ssa.NewCommonTokenLoc("", int(sp.Row), int(sp.Column), int(ep.Row), int(ep.Column))
	restore := b.SetRangeWithCommonTokenLoc(loc)
	defer restore()
	fn()
}

// Call creates a call to name, using an undefined placeholder when needed.
func Call(b *ssa.FunctionBuilder, name string, args []ssa.Value) ssa.Value {
	if b == nil {
		return nil
	}
	target := b.ReadValue(name)
	if target == nil {
		target = b.EmitUndefined(name)
	}
	if args == nil {
		args = []ssa.Value{}
	}
	return b.EmitCall(b.NewCall(target, args))
}

// Assign stores value into the named variable and returns the value.
func Assign(b *ssa.FunctionBuilder, name string, value ssa.Value) ssa.Value {
	if b == nil || name == "" {
		return value
	}
	if value == nil {
		value = b.EmitConstInst(nil)
	}
	b.AssignVariable(b.CreateVariable(name), value)
	return value
}

// Read reads a variable, falling back to an undefined value.
func Read(b *ssa.FunctionBuilder, name string) ssa.Value {
	if b == nil || name == "" {
		return nil
	}
	if v := b.ReadValue(name); v != nil {
		return v
	}
	return b.EmitUndefined(name)
}

// NodeText returns the precomputed source text for n.
func NodeText(n *Node, _ []byte) string {
	if n == nil {
		return ""
	}
	return n.text
}
