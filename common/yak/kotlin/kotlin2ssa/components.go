package kotlin2ssa

import (
	"strconv"
	"strings"

	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/utils"
	kotlinparser "github.com/yaklang/yaklang/common/yak/kotlin/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

var tupleNames = [...]string{"first", "second", "third"}

// The operands have already been evaluated in source order. Match named
// arguments to the corresponding properties without evaluating them again.
func tupleArgs(call kotlinparser.ICallSuffixContext, args []ssa.Value) []ssa.Value {
	if call.ValueArguments() == nil || call.AnnotatedLambda() != nil {
		return nil
	}
	ordered := make([]ssa.Value, len(args))
	for i, value := range args {
		arg := call.ValueArguments().ValueArgument(i)
		if arg == nil || arg.MULT() != nil {
			return nil
		}
		at := i
		if name := arg.SimpleIdentifier(); name != nil && arg.ASSIGNMENT() != nil {
			at = -1
			for j := range ordered {
				if tupleNames[j] == name.GetText() {
					at = j
					break
				}
			}
		}
		if at < 0 || ordered[at] != nil {
			return nil
		}
		ordered[at] = value
	}
	return ordered
}

func (b *singleFileBuilder) bindTuple(result ssa.Value, args []ssa.Value) {
	if utils.IsNil(result) || len(args) < 2 || len(args) > len(tupleNames) {
		return
	}
	if len(args) == 2 {
		if b.tuplePairs == nil {
			b.tuplePairs = make(map[int64][2]ssa.Value)
		}
		b.tuplePairs[result.GetId()] = [2]ssa.Value{args[0], args[1]}
	}
	// Installing a known literal on both positional and named members would
	// give the caller's scalar multiple owners, losing its identity as a map
	// key or branch condition. Preserve the use edge on a tuple-local copy.
	slots := make([]ssa.Value, len(args))
	for i, v := range args {
		slots[i] = v
		if scalar, ok := ssa.ReachingConstant(v); ok {
			slots[i] = b.EmitFoldedConst(scalar.GetRawValue(), scalar)
		}
	}
	b.indexed.Bind(b.FunctionBuilder, result, slots, true)
	for i, arg := range slots {
		if !utils.IsNil(arg) {
			b.AssignVariable(b.CreateMemberCallVariable(result, b.EmitConstInst(tupleNames[i])), arg)
		}
	}
}

type destructuring interface {
	AllVariableDeclaration() []kotlinparser.IVariableDeclarationContext
	AllDestructuringEntry() []kotlinparser.IDestructuringEntryContext
}

func (b *singleFileBuilder) bindComponents(m destructuring, object ssa.Value) {
	if !utils.IsNil(object) {
		b.bindRows(m, ssa.Values{object})
	}
}

func (b *singleFileBuilder) bindRows(m destructuring, rows ssa.Values) {
	// Brackets always select positions. With parentheses the explicit
	// (val x, var y) form selects properties. Keep the classic val (x,y)
	// semantics unless a rename makes name-based resolution explicit.
	for i, part := range m.AllVariableDeclaration() {
		b.bindComponent(part, rows, i, "")
	}
	entries := m.AllDestructuringEntry()
	_, named := m.(kotlinparser.IExplicitDestructuringContext)
	for _, e := range entries {
		if e.SimpleIdentifier() != nil {
			named = true
			break
		}
	}
	for i, e := range entries {
		part := e.VariableDeclaration()
		property := ""
		if id := e.SimpleIdentifier(); id != nil {
			property = id.GetText()
		} else if named && part != nil && part.SimpleIdentifier() != nil {
			property = part.SimpleIdentifier().GetText()
		}
		b.bindComponent(part, rows, i, property)
	}
}

func (b *singleFileBuilder) bindComponent(part kotlinparser.IVariableDeclarationContext, rows ssa.Values, index int, property string) {
	if part == nil || part.SimpleIdentifier() == nil {
		return
	}
	name := part.SimpleIdentifier().GetText()
	// Ignored components do not evaluate their operator.
	if name == "_" {
		return
	}
	defer b.SetRange(part)()
	// Merge projections of the same component. Merging the rows first
	// would introduce dependencies between unrelated fields.
	var column ssa.Values
	for _, row := range rows {
		var v ssa.Value
		if property == "" {
			v = b.component(row, index)
		} else if d := b.lookup(property, row); d != nil && d.getter {
			v = b.invoke(d, row, nil, nil)
		} else {
			v = b.ReadMemberCallValue(row, b.EmitConstInst(property))
		}
		if !utils.IsNil(v) && (len(column) == 0 || column[0].GetId() != v.GetId()) {
			column = append(column, v)
		}
	}
	if len(column) == 0 {
		return
	}
	value := column[0]
	if len(column) > 1 {
		value = b.EmitPhi("foreach."+name, column)
	}
	b.AssignVariable(b.CreateLocalVariable(name), value)
}

// Constructor calls carry their blueprint. Typed parameters are kept
// separate so projecting a member does not change unrelated SSA types.
func (b *singleFileBuilder) className(obj ssa.Value) string {
	if utils.IsNil(obj) {
		return ""
	}
	if bp, ok := ssa.ToBluePrintType(obj.GetType()); ok {
		return bp.Name
	}
	return b.parameterTypes[obj.GetId()]
}

func (b *singleFileBuilder) classOf(obj ssa.Value) *declaration {
	if name := b.className(obj); name != "" {
		name, _, _ = strings.Cut(name, "<")
		if d := b.lookup(name, nil); d != nil && d.class != nil {
			return d
		}
	}
	return nil
}

func (b *singleFileBuilder) component(object ssa.Value, index int) ssa.Value {
	if member := b.lookup("component"+strconv.Itoa(index+1), object); member != nil && len(member.params) == 0 && member.fn != nil {
		return b.invoke(member, object, nil, nil)
	}
	return b.projectComponent(object, index)
}

// Data classes generate componentN in primary constructor order. Always
// read the current field, including writes through a different alias.
func (b *singleFileBuilder) projectComponent(object ssa.Value, index int) ssa.Value {
	if cls := b.classOf(object); cls != nil && cls.data && index < len(cls.params) {
		return b.ReadMemberCallValue(object, b.EmitConstInst(cls.params[index].name))
	}
	return b.indexed.Read(b.FunctionBuilder, object, b.EmitConstInst(int64(index)))
}

func (b *singleFileBuilder) generatedComponent(obj ssa.Value, name string, call kotlinparser.ICallSuffixContext) ssa.Value {
	suffix, has := strings.CutPrefix(name, "component")
	if !has || suffix == "" || suffix[0] < '1' || suffix[0] > '9' || call.AnnotatedLambda() != nil || call.ValueArguments() == nil || len(call.ValueArguments().AllValueArgument()) != 0 {
		return nil
	}
	n, err := strconv.Atoi(suffix)
	if err != nil {
		return nil
	}
	if length, ok := b.indexed.Length(obj); ok && n <= length && n <= 5 {
		return b.projectComponent(obj, n-1)
	}
	if cls := b.classOf(obj); cls != nil && cls.data && n <= len(cls.params) {
		return b.projectComponent(obj, n-1)
	}
	return nil
}

func callbackArity(t kotlinparser.IType_Context) *int {
	if t == nil || t.FunctionType() == nil {
		return nil
	}
	params := t.FunctionType().FunctionTypeParameters()
	if params == nil {
		return nil
	}
	n := len(params.AllType_()) + len(params.AllParameter())
	return &n
}
func (d *declaration) trailingArity() *int {
	if d == nil || len(d.params) == 0 {
		return nil
	}
	return d.params[len(d.params)-1].arity
}

func literalLambda(node antlr.Tree) kotlinparser.ILambdaLiteralContext {
	for node != nil {
		if lambda, ok := node.(kotlinparser.ILambdaLiteralContext); ok {
			return lambda
		}
		if node.GetChildCount() != 1 {
			break
		}
		node = node.GetChild(0)
	}
	return nil
}

// Use the expected function type where available. Otherwise look for reads
// owned by this lambda, skipping member names and nested lambdas.
func usesImplicitIt(root antlr.Tree) bool {
	stack := []antlr.Tree{root}
	for len(stack) > 0 {
		last := len(stack) - 1
		node := stack[last]
		stack = stack[:last]
		if node == nil {
			continue
		}
		switch n := node.(type) {
		case kotlinparser.ILambdaLiteralContext, kotlinparser.IAnonymousFunctionContext:
			continue
		case kotlinparser.IPrimaryExpressionContext:
			if id := n.SimpleIdentifier(); id != nil && id.GetText() == "it" {
				return true
			}
		}
		for i := node.GetChildCount() - 1; i >= 0; i-- {
			stack = append(stack, node.GetChild(i))
		}
	}
	return false
}

// Only fixed-size arrays and read-only factory lists have a guaranteed
// non-empty shape. A mutable list could have been cleared through an alias.
func (b *singleFileBuilder) componentRows(sequence ssa.Value, m kotlinparser.IMultiVariableDeclarationContext) ssa.Values {
	n, ok := b.indexed.Length(sequence)
	if !ok || n <= 0 {
		return nil
	}
	call, ok := ssa.ToCall(sequence)
	if !ok {
		return nil
	}
	fn, ok := call.GetValueById(call.Method)
	if !ok || utils.IsNil(fn) || !kotlinIndexedFactory(fn.GetName()) || fn.GetName() == "mutableListOf" || fn.GetName() == "arrayListOf" {
		return nil
	}
	var budget ssa.AggregateCopyBudget
	if !budget.Reserve(b.FunctionBuilder, n*(1+len(m.AllVariableDeclaration())+len(m.AllDestructuringEntry()))) {
		return nil
	}
	rows := make(ssa.Values, n)
	for i := range rows {
		item := b.indexed.Read(b.FunctionBuilder, sequence, b.EmitConstInst(int64(i)))
		if utils.IsNil(item) {
			return nil
		}
		if !b.indexed.Contains(item) {
			cls := b.classOf(item)
			if cls == nil || !cls.data {
				return nil
			}
		}
		rows[i] = item
	}
	return rows
}
