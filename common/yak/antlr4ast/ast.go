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

// Node is one named parse-tree node. Parser rule contexts become named nodes;
// direct punctuation tokens are not part of the child list. Field labels from
// the grammar are resolved lazily through the generated context getters.
type Node struct {
	typ       string
	text      string
	startByte int
	endByte   int
	children  []*Node

	ctx   antlr.ParserRuleContext
	conv  *converter
	field map[string][]*Node
}

func (n *Node) Type() string {
	if n == nil {
		return ""
	}
	return n.typ
}

func (n *Node) Text() string {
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

func (n *Node) ChildByFieldName(name string) *Node {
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

// Source returns the exact input parsed by ANTLR. It may be the preprocessed
// text rather than the file on disk, so node offsets match this source.
func Source(ctx antlr.ParserRuleContext) []byte {
	if ctx == nil || ctx.GetStart() == nil {
		return nil
	}
	input := ctx.GetStart().GetInputStream()
	if input == nil || input.Size() <= 0 {
		return nil
	}
	return []byte(input.GetText(0, input.Size()-1))
}

type converter struct {
	src        []byte
	runeStarts []int
	cache      map[antlr.ParserRuleContext]*Node
	tokens     map[antlr.Token]*Node
}

// Convert builds the named-node view of a generated parser context.
func Convert(ctx antlr.ParserRuleContext) *Node {
	if ctx == nil {
		return nil
	}
	c := newConverter(Source(ctx))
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
func ChildrenField(n *Node, field string) []*Node {
	if n == nil {
		return nil
	}
	return n.fieldChildren(field)
}

// FieldExpr returns the first meaningful expression child in field.
func FieldExpr(n *Node, field string) *Node {
	if n == nil {
		return nil
	}
	for _, c := range n.fieldChildren(field) {
		if c == nil {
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

// WithRange runs fn with the builder range set to the parser context.
func WithRange(b *ssa.FunctionBuilder, n *Node, fn func()) {
	if b != nil && n != nil && n.ctx != nil {
		restore := b.SetRange(n.ctx)
		defer restore()
	}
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
