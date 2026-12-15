package kotlin2ssa

import (
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/utils"
	kotlinparser "github.com/yaklang/yaklang/common/yak/kotlin/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

type contextParameter struct{ name, typ string }
type contextValue struct {
	typ   string
	value ssa.Value
}

func (b *singleFileBuilder) contextTypeName(name string) string {
	base, args, parameterized := strings.Cut(name, "<")
	if parameterized {
		return b.contextTypeName(base) + "<" + args
	}
	for local := b.locals; local != nil; local = local.parent {
		if local.name == name {
			return local.info.class.Name
		}
	}
	if ref := b.aliases[name]; ref != "" {
		return ref
	}
	switch name {
	case "Int", "String", "Boolean":
		return "kotlin." + name
	}
	if strings.Contains(name, ".") {
		return name
	}
	return qualified(b.pkg, name)
}

func (b *singleFileBuilder) contextParameters(mods kotlinparser.IExtensionModifiersContext) []contextParameter {
	if mods == nil || mods.ContextReceivers() == nil {
		return nil
	}
	return b.contextReceivers(mods.ContextReceivers())
}

func (b *singleFileBuilder) contextReceivers(ctx kotlinparser.IContextReceiversContext) []contextParameter {
	if ctx == nil {
		return nil
	}
	var out []contextParameter
	for _, p := range ctx.AllParameter() {
		if id, t := p.SimpleIdentifier(), p.Type_(); id != nil && t != nil {
			out = append(out, contextParameter{id.GetText(), b.contextTypeName(t.GetText())})
		}
	}
	return out
}

func (b *singleFileBuilder) declareContexts(params []contextParameter) {
	if len(params) == 0 {
		return
	}
	var frame []contextValue
	for i, p := range params {
		name := p.name
		if name == "_" {
			name = "$context" + strconv.Itoa(i)
		}
		v := b.NewParam(name)
		if b.parameterTypes == nil {
			b.parameterTypes = make(map[int64]string)
		}
		b.parameterTypes[v.GetId()] = p.typ
		frame = append(frame, contextValue{p.typ, v})
	}
	b.contexts = append(b.contexts, frame)
}

// Resolve from the innermost scope outwards. Values in the same frame
// have equal priority, so neither an ambiguous nor an absent match can
// justify reporting a complete negative result.
func (b *singleFileBuilder) contextArgument(typ string) ssa.Value {
	for i := len(b.contexts) - 1; i >= 0; i-- {
		var found ssa.Value
		for _, v := range b.contexts[i] {
			if b.assignableContext(v.typ, typ) {
				if found != nil {
					return nil
				}
				found = v.value
			}
		}
		if found != nil {
			return found
		}
	}
	// A dispatch receiver provides an implicit value within its own class.
	if b.self != nil && b.assignableContext(b.contextType(b.self), typ) {
		return b.self
	}
	return nil
}

func (b *singleFileBuilder) fillContextArguments(params []contextParameter, args []ssa.Value) {
	for i, p := range params {
		if args[i] != nil {
			continue
		}
		v := b.contextArgument(p.typ)
		if utils.IsNil(v) {
			b.unsupported("cannot resolve unique Kotlin context value of type " + p.typ)
			v = b.EmitUndefined("$context" + strconv.Itoa(i))
		}
		args[i] = v
	}
}

func (b *singleFileBuilder) contextType(v ssa.Value) string {
	if utils.IsNil(v) {
		return ""
	}
	if name := b.parameterTypes[v.GetId()]; name != "" {
		return name
	}
	if c, ok := ssa.ToBluePrintType(v.GetType()); ok {
		return c.Name
	}
	if t := v.GetType(); t != nil {
		switch t.GetTypeKind() {
		case ssa.StringTypeKind:
			return "kotlin.String"
		case ssa.BooleanTypeKind:
			return "kotlin.Boolean"
		case ssa.NumberTypeKind:
			return "kotlin.Int"
		}
	}
	return ""
}

// The standard context and with blocks execute once. Do not intercept a
// project declaration or a lexical variable with the same spelling.
func (b *singleFileBuilder) contextScope(callee ssa.Value, call kotlinparser.ICallSuffixContext, args []ssa.Value) (ssa.Value, bool) {
	if call.AnnotatedLambda() == nil || len(args) == 0 || utils.IsNil(callee) {
		return nil, false
	}
	with := ssa.UnresolvedPath(callee, "with") && len(args) == 1
	if !with && !ssa.UnresolvedPath(callee, "context") {
		return nil, false
	}
	if path := b.aliases[callee.GetName()]; path != "" && path != "kotlin."+callee.GetName() {
		return nil, false
	}
	lambda := call.AnnotatedLambda().LambdaLiteral()
	if lambda == nil || lambda.LambdaParameters() != nil {
		return nil, false
	}
	frame := make([]contextValue, 0, len(args))
	for _, arg := range args {
		frame = append(frame, contextValue{b.contextType(arg), arg})
	}
	b.contexts = append(b.contexts, frame)
	saved, fields := b.self, b.classFields
	if with {
		b.self, b.classFields = args[0], nil
	}
	var result ssa.Value
	b.BuildSyntaxBlock(func() { result = b.visitStatementsValue(lambda.Statements()) })
	b.self, b.classFields = saved, fields
	b.contexts = b.contexts[:len(b.contexts)-1]
	if utils.IsNil(result) {
		result = b.EmitConstInstNil()
	}
	return result, true
}

func (d *declaration) hasField(name string) bool {
	if _, ok := d.fields[name]; ok {
		return true
	}
	for _, p := range d.params {
		if p.field && name == p.name {
			return true
		}
	}
	for _, p := range d.initializers {
		if p.field && name == p.name {
			return true
		}
	}
	return false
}

func (b *singleFileBuilder) unsupported(message string) {
	file := ""
	if ed := b.GetEditor(); ed != nil {
		file = ed.GetUrl()
	}
	b.GetProgram().RecordCompileDiagnostic("unsupported", file, message)
}

// Do not resolve ordinary overloads by name. For overloads with context
// parameters check both supplied arguments and implicit context values.
// If multiple candidates remain a full Kotlin type check is required.
func (b *singleFileBuilder) contextOverload(list []*declaration, call kotlinparser.ICallSuffixContext) *declaration {
	count := 0
	if call.ValueArguments() != nil {
		count = len(call.ValueArguments().AllValueArgument())
	}
	if call.AnnotatedLambda() != nil {
		count++
	}
	var found *declaration
	anyContext, ambiguous := false, false
	for _, d := range list {
		if d.getter {
			continue
		}
		anyContext = anyContext || len(d.contexts) > 0
		if !b.acceptsCall(d, call, count) {
			continue
		}
		if found != nil {
			ambiguous = true
		}
		found = d
	}
	if !anyContext {
		return nil
	}
	if ambiguous || found == nil {
		b.unsupported("cannot resolve unique Kotlin overload with context parameters")
		return &declaration{unresolved: true}
	}
	return found
}

func (b *singleFileBuilder) acceptsCall(d *declaration, call kotlinparser.ICallSuffixContext, count int) bool {
	n := len(d.params) + len(d.contexts)
	if count > n {
		return false
	}
	provided := make([]bool, n)
	for i := 0; i < count; i++ {
		at := d.argumentSlot(call, i, count)
		if at < 0 || provided[at] {
			return false
		}
		provided[at] = true
	}
	for i, p := range d.params {
		if !provided[i] && p.defaultFn == nil {
			return false
		}
	}
	for i, p := range d.contexts {
		if !provided[len(d.params)+i] && b.contextArgument(p.typ) == nil {
			return false
		}
	}
	return true
}

func (b *singleFileBuilder) implicitField(name string) bool {
	if b.self == nil {
		return false
	}
	if _, ok := b.classFields[name]; ok {
		return true
	}
	cls := b.classOf(b.self)
	return cls != nil && cls.hasField(name)
}

// A lexical local shadows the implicit receiver. A package binding with
// the same name has lower priority, even when it is already initialized.
func (b *singleFileBuilder) hasLocal(name string) bool {
	return ssa.GetFristLocalVariableFromScopeAndParent(b.CurrentBlock.ScopeTable, name) != nil
}
