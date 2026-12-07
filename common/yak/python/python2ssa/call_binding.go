package python2ssa

import (
	pythonparser "github.com/yaklang/yaklang/common/yak/python/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

type pythonParameter struct {
	name             string
	defaultValue     ssa.Value
	posOnly, kwOnly  bool
	star, doubleStar bool
}

// Top-level declarations have an early skeleton pass. Evaluate their defaults
// in the module execution pass, between the surrounding statements.
type pythonDefault struct {
	fn   *ssa.Function
	name string
	expr *pythonparser.TestContext
}

func (d pythonDefault) evaluate(b *singleFileBuilder) {
	value, _ := b.VisitTest(d.expr).(ssa.Value)
	for i, p := range b.signatures[d.fn] {
		if p.name == d.name {
			b.signatures[d.fn][i].defaultValue = value
			break
		}
	}
	// A reference from another module may already have built the body.
	for _, id := range d.fn.Params {
		v, _ := d.fn.GetValueById(id)
		if param, ok := ssa.ToParameter(v); ok && param.GetName() == d.name && value != nil {
			param.SetDefault(value)
			break
		}
	}
}

// Evaluate defaults while defining the function, in its enclosing scope.
// Slots follow buildFuncParamsFromIndex, including its packed argument slots.
func (b *singleFileBuilder) recordSignature(fn *ssa.Function, params pythonparser.ITypedargslistContext) {
	if params == nil {
		return
	}
	var signature []pythonParameter
	keywordOnly := false
	for _, group := range params.AllDef_parameters() {
		if star := params.Args(); star != nil && group.GetStart().GetStart() > star.GetStart().GetStart() {
			keywordOnly = true
		}
		for _, def := range group.AllDef_parameter() {
			switch {
			case def.DIV() != nil:
				for i := range signature {
					signature[i].posOnly = true
				}
			case def.STAR() != nil:
				keywordOnly = true
			default:
				param := pythonParameter{name: extractNameFromNamedParameter(def.Named_parameter()), kwOnly: keywordOnly}
				if expr, ok := def.Test().(*pythonparser.TestContext); ok {
					if stmt := b.skeletonStmt; stmt != nil {
						if b.skeletonDefaults == nil {
							b.skeletonDefaults = make(map[pythonparser.IStmtContext][]pythonDefault)
						}
						b.skeletonDefaults[stmt] = append(b.skeletonDefaults[stmt], pythonDefault{fn, param.name, ssa.DetachAST(expr)})
					} else {
						param.defaultValue, _ = b.VisitTest(expr).(ssa.Value)
					}
				}
				signature = append(signature, param)
			}
		}
	}
	if star := params.Args(); star != nil {
		signature = append(signature, pythonParameter{name: extractNameFromNamedParameter(star.Named_parameter()), star: true})
	}
	if star := params.Kwargs(); star != nil {
		signature = append(signature, pythonParameter{name: extractNameFromNamedParameter(star.Named_parameter()), doubleStar: true})
	}
	if b.signatures == nil {
		b.signatures = make(map[*ssa.Function][]pythonParameter)
	}
	b.signatures[fn] = signature
}

type pythonArgument struct {
	name     string
	value    ssa.Value
	unpacked string
}
type pythonArguments []pythonArgument

func (args pythonArguments) values() []ssa.Value {
	values := make([]ssa.Value, 0, len(args))
	for _, a := range args {
		values = append(values, a.value)
	}
	return values
}

func (b *singleFileBuilder) callArguments(raw pythonparser.IArglistContext) pythonArguments {
	var args pythonArguments
	if raw == nil {
		return args
	}
	for _, arg := range raw.AllArgument() {
		value, _ := b.VisitArgument(arg.(*pythonparser.ArgumentContext)).(ssa.Value)
		if value == nil {
			value = b.EmitUndefined("argument")
		}
		a := pythonArgument{value: value}
		switch {
		case arg.ASSIGN() != nil:
			a.name = arg.Test(0).GetText()
		case arg.STAR() != nil:
			if items, ok := b.extractStaticSequenceValues(value); ok {
				for _, v := range items {
					args = append(args, pythonArgument{value: v})
				}
				continue
			}
			a.unpacked = "*"
		case arg.POWER() != nil:
			if _, ok := ssa.ToMake(value); ok && value.GetType().GetTypeKind() == ssa.MapTypeKind {
				var expanded pythonArguments
				valid := true
				for _, pair := range ssa.GetLastWinsMemberPairs(value) {
					name, ok := constStringValue(pair.Key)
					if !ok {
						valid = false
						break
					}
					expanded = append(expanded, pythonArgument{name: name, value: b.ReadMemberCallValue(value, pair.Key)})
				}
				if valid {
					args = append(args, expanded...)
					continue
				}
			}
			a.unpacked = "**"
		}
		args = append(args, a)
	}
	return args
}

// Source arguments remain visible on Call.Args. A separate binding carries
// each variadic parameter's tuple or mapping for member-sensitive reads.
func (b *singleFileBuilder) boundCall(target ssa.Value, actual pythonArguments, receiver ssa.Value) *ssa.Call {
	fn, ok := ssa.ToFunction(target)
	if !ok {
		fn, _ = ssa.ToFunction(target.GetReference())
	}
	if captured, ok := ssa.ToParameter(target); ok && captured.IsFreeValue {
		if defined, ok := ssa.ToFunction(captured.GetDefault()); ok {
			fn = defined
			// A sibling function body may still be queued when this closure is
			// visited. Resolve its signature before emitting member bindings.
			if _, local := b.signatures[fn]; local {
				fn.Build()
				captured.SetType(fn.GetType())
			}
		}
	}
	args := actual.values()
	var bindings map[string]ssa.Value
	if sig, known := b.signatures[fn]; known {
		if typ, ok := ssa.ToFunctionType(target.GetType()); len(sig) > 0 && (receiver != nil || ok && typ.IsMethod) {
			sig = sig[1:]
		}
		args, bindings = b.bindArguments(sig, actual)
	}
	if receiver != nil {
		args = append([]ssa.Value{receiver}, args...)
	}
	return ssa.NewCall(target, args, bindings, b.CurrentBlock)
}

func packedName(name string) string { return "$python.packed." + name }

func (b *singleFileBuilder) bindArguments(signature []pythonParameter, actual pythonArguments) ([]ssa.Value, map[string]ssa.Value) {
	var positional []ssa.Value
	keywords := make(map[string]ssa.Value)
	for _, a := range actual {
		if a.unpacked != "" {
			return b.forwardArguments(signature, actual)
		}
		if a.name == "" {
			positional = append(positional, a.value)
		} else {
			keywords[a.name] = a.value
		}
	}
	var fixed, extra []ssa.Value
	var bindings map[string]ssa.Value
	lastExplicit := 0
	for _, p := range signature {
		if p.star || p.doubleStar {
			if bindings == nil {
				bindings = make(map[string]ssa.Value)
			}
			if p.star {
				bindings[packedName(p.name)] = b.buildSliceValueFromValues(positional)
				extra = append(extra, positional...)
				positional = nil
			} else {
				d := b.EmitMakeBuildWithType(ssa.NewMapType(ssa.CreateStringType(), ssa.CreateAnyType()), nil, nil)
				for _, a := range actual {
					if v, ok := keywords[a.name]; ok {
						b.AssignVariable(b.CreateMemberCallVariable(d, b.EmitConstInst(a.name)), v)
						delete(keywords, a.name)
						extra = append(extra, v)
					}
				}
				bindings[packedName(p.name)] = d
			}
			continue
		}
		var value ssa.Value
		if !p.kwOnly && len(positional) > 0 {
			value = positional[0]
			positional = positional[1:]
		} else if !p.posOnly {
			value = keywords[p.name]
			delete(keywords, p.name)
		}
		if value != nil {
			lastExplicit = len(fixed) + 1
		} else {
			value = p.defaultValue
		}
		if value == nil {
			return actual.values(), nil
		}
		fixed = append(fixed, value)
	}
	if len(positional) > 0 || len(keywords) > 0 {
		return actual.values(), nil
	}
	if len(extra) == 0 {
		fixed = fixed[:lastExplicit]
	}
	return append(fixed, extra...), bindings
}

// Forward a dynamic tuple or mapping without dropping its member edges.
func (b *singleFileBuilder) forwardArguments(sig []pythonParameter, actual pythonArguments) ([]ssa.Value, map[string]ssa.Value) {
	var star, kw ssa.Value
	for _, a := range actual {
		switch {
		case a.unpacked == "*" && star == nil:
			star = a.value
		case a.unpacked == "**" && kw == nil:
			kw = a.value
		default:
			return actual.values(), nil
		}
	}
	var args []ssa.Value
	bindings := make(map[string]ssa.Value)
	index := int64(0)
	for _, p := range sig {
		switch {
		case p.star && star != nil:
			tail := star
			if index > 0 {
				tail = b.EmitMakeSlice(star, b.EmitConstInst(index), nil, nil)
			}
			args = append(args, tail)
			bindings[packedName(p.name)] = tail
		case p.doubleStar && kw != nil:
			args = append(args, kw)
			bindings[packedName(p.name)] = kw
		case p.star || p.doubleStar:
			return actual.values(), nil
		case star != nil && !p.kwOnly && (p.posOnly || kw == nil):
			args = append(args, b.ReadMemberCallValue(star, b.EmitConstInst(index)))
			index++
		case kw != nil && !p.posOnly && (p.kwOnly || star == nil) && p.defaultValue == nil:
			args = append(args, b.ReadMemberCallValue(kw, b.EmitConstInst(p.name)))
		default:
			return actual.values(), nil
		}
	}
	return args, bindings
}

func (b *singleFileBuilder) constantInstanceCheck(value, typ ssa.Value) ssa.Value {
	c, known := ssa.ReachingConstant(value)
	if !known || typ.GetOpcode() != ssa.SSAOpcodeUndefined {
		return nil
	}
	var matches bool
	switch typ.GetName() {
	case "str":
		matches = c.IsString()
	case "int":
		matches = c.IsInteger() || c.IsBoolean()
	case "bool":
		matches = c.IsBoolean()
	case "float":
		matches = c.IsFloat()
	case "object":
		matches = true
	default:
		return nil
	}
	return b.EmitConstInst(matches)
}

func (b *singleFileBuilder) lambda(raw *pythonparser.TestContext) ssa.Value {
	fn := b.NewFunc("")
	var parameters []pythonParameter
	if params := raw.Varargslist(); params != nil {
		keyOnly := false
		for _, group := range params.AllVardef_parameters() {
			if star := params.Varargs(); star != nil && group.GetStart().GetStart() > star.GetStart().GetStart() {
				keyOnly = true
			}
			for _, def := range group.AllVardef_parameter() {
				if def.STAR() != nil {
					keyOnly = true
					continue
				}
				if def.DIV() != nil {
					for i := range parameters {
						parameters[i].posOnly = true
					}
					continue
				}
				param := pythonParameter{name: def.Name().GetText(), kwOnly: keyOnly}
				if expr, ok := def.Test().(*pythonparser.TestContext); ok {
					param.defaultValue, _ = b.VisitTest(expr).(ssa.Value)
				}
				parameters = append(parameters, param)
			}
		}
		if rest := params.Varargs(); rest != nil {
			parameters = append(parameters, pythonParameter{name: rest.Name().GetText(), star: true})
		}
		if opts := params.Varkwargs(); opts != nil {
			parameters = append(parameters, pythonParameter{name: opts.Name().GetText(), doubleStar: true})
		}
	}
	if b.signatures == nil {
		b.signatures = make(map[*ssa.Function][]pythonParameter)
	}
	b.signatures[fn] = parameters
	b.FunctionBuilder = b.PushFunction(fn)
	for _, p := range parameters {
		b.registerParam(p.name)
	}
	if expr, ok := raw.Test(0).(*pythonparser.TestContext); ok {
		if value, ok := b.VisitTest(expr).(ssa.Value); ok {
			b.EmitReturn([]ssa.Value{value})
		}
	}
	b.Finish()
	b.FunctionBuilder = b.PopFunction()
	return fn
}
