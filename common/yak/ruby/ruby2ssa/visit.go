package ruby2ssa

import (
	"fmt"
	"strconv"
	"strings"

	rubyparser "github.com/yaklang/yaklang/common/yak/ruby/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

type rubyVisitor struct {
	*ssa.FunctionBuilder
	root           *ssa.Function
	ast            rubyparser.IProgramContext
	currentClass   *ssa.Blueprint
	singletonDepth int
}

func (v *rubyVisitor) nilValue(val ssa.Value) ssa.Value {
	if val == nil {
		return v.EmitConstInstNil()
	}
	return val
}

func (v *rubyVisitor) visitRoot() {
	if v.ast == nil {
		return
	}
	for _, stmt := range v.ast.AllStatement() {
		if v.IsStop() || v.IsBlockFinish() {
			return
		}
		v.visitStatement(stmt)
	}
}

func (v *rubyVisitor) visitStatement(raw rubyparser.IStatementContext) ssa.Value {
	if raw == nil || v.IsStop() || v.IsBlockFinish() {
		return v.EmitConstInstNil()
	}
	stmt, ok := raw.(*rubyparser.StatementContext)
	if !ok || stmt == nil {
		return v.EmitConstInstNil()
	}
	if stmt.Rightward_assignment() != nil {
		return v.evalRightwardAssignment(stmt.Rightward_assignment())
	}
	if stmt.Multiple_assignment() != nil {
		return v.evalMultipleAssignment(stmt.Multiple_assignment())
	}
	if stmt.ALIAS() != nil || stmt.UNDEF() != nil {
		return v.EmitConstInstNil()
	}
	if stmt.Expression() != nil {
		return v.evalStatement(stmt.Expression())
	}
	return v.EmitConstInstNil()
}

func (v *rubyVisitor) evalRightwardAssignment(n rubyparser.IRightward_assignmentContext) ssa.Value {
	ra, ok := n.(*rubyparser.Rightward_assignmentContext)
	if !ok || ra == nil {
		return v.EmitConstInstNil()
	}
	left := v.nilValue(v.eval(ra.GetLeft()))
	v.bindRubyPattern(ra.GetRight(), left)
	return v.EmitConstInstNil()
}

func (v *rubyVisitor) bindRubyPattern(raw rubyparser.IExpressionContext, val ssa.Value) {
	if raw == nil {
		return
	}
	switch n := raw.(type) {
	case *rubyparser.IdentifierContext:
		v.assignName(n.GetText(), val)
	case *rubyparser.Hash_exprContext:
		if n.Hash() == nil {
			return
		}
		h, ok := n.Hash().(*rubyparser.HashContext)
		if !ok {
			return
		}
		for _, rawPair := range h.AllPair() {
			pair, ok := rawPair.(*rubyparser.PairContext)
			if !ok {
				continue
			}
			if pair.POW() != nil {
				exprs := pair.AllExpression()
				if len(exprs) > 0 {
					v.bindRubyPattern(exprs[0], val)
				}
				continue
			}
			keyName := ""
			if pair.Hash_key_symbol() != nil {
				keyName = strings.TrimSpace(pair.Hash_key_symbol().GetText())
			}
			member := v.nilValue(val)
			if keyName != "" {
				if m := v.readRubyMember(val, v.EmitConstInst(keyName)); m != nil {
					member = m
				}
			}
			if exprs := pair.AllExpression(); len(exprs) > 0 {
				v.bindRubyPattern(exprs[0], member)
			} else if keyName != "" && isRubyIdentStart(keyName[0]) {
				v.assignName(keyName, member)
			}
		}
	case *rubyparser.Paren_expressionContext:
		v.bindRubyPattern(n.Expression(), val)
	}
}

func (v *rubyVisitor) evalStatement(expr rubyparser.IExpressionContext) ssa.Value {
	if expr == nil || v.IsStop() || v.IsBlockFinish() {
		return v.EmitConstInstNil()
	}
	switch n := expr.(type) {
	case *rubyparser.MethodContext:
		v.defineMethod(n, v.currentClass, n.DOT() != nil || v.singletonDepth > 0)
		return v.EmitConstInstNil()
	case *rubyparser.ClassContext:
		v.defineClass(n)
		return v.EmitConstInstNil()
	case *rubyparser.ModuleContext:
		v.defineModule(n)
		return v.EmitConstInstNil()
	case *rubyparser.Endless_methodContext:
		v.defineEndlessMethod(n)
		return v.EmitConstInstNil()
	default:
		return v.eval(expr)
	}
}

func (v *rubyVisitor) eval(ctx rubyparser.IExpressionContext) ssa.Value {
	if ctx == nil || v.IsStop() || v.IsBlockFinish() {
		return v.EmitConstInstNil()
	}
	restore := v.SetRange(ctx)
	defer restore()
	return v.nilValue(v.evalInner(ctx))
}

func (v *rubyVisitor) evalBody(body rubyparser.IBody_statementContext) ssa.Value {
	if body == nil {
		return v.EmitConstInstNil()
	}
	b, ok := body.(*rubyparser.Body_statementContext)
	if !ok || b == nil {
		return v.EmitConstInstNil()
	}
	var last ssa.Value
	for _, stmt := range b.AllStatement() {
		if v.IsStop() || v.IsBlockFinish() {
			break
		}
		last = v.visitStatement(stmt)
	}
	return v.nilValue(last)
}

func (v *rubyVisitor) isRubyMemberTarget(obj ssa.Value) bool {
	if obj == nil {
		return false
	}
	if typ := obj.GetType(); typ != nil {
		if bp, ok := ssa.ToBluePrintType(typ); ok && bp != nil {
			return true
		}
	}
	_, ok := ssa.ToMake(obj)
	return ok
}

// Ruby calls [] on every dynamic object. Only use the member call path when
// the receiver has a definite member/index layout for this key; otherwise
// record a runtime call instead of emitting an ObjectError in strict mode.
func (v *rubyVisitor) canUseRubyMember(obj, key ssa.Value) bool {
	if obj == nil || key == nil || !v.isRubyMemberTarget(obj) {
		return false
	}
	typ := obj.GetType()
	if _, ok := ssa.ToBluePrintType(typ); ok {
		return true
	}
	if _, ok := ssa.ToMake(obj); !ok {
		return false
	}
	switch typ.GetTypeKind() {
	case ssa.SliceTypeKind:
		return ssa.TypeCompare(ssa.CreateNumberType(), key.GetType())
	case ssa.MapTypeKind:
		if objectType, ok := ssa.ToObjectType(typ); ok && objectType.KeyTyp != nil {
			return ssa.TypeCompare(objectType.KeyTyp, key.GetType())
		}
	}
	return true
}

func (v *rubyVisitor) ensureRubyBlueprintMember(obj, key ssa.Value) {
	if obj == nil || key == nil {
		return
	}
	typ := obj.GetType()
	if typ == nil {
		return
	}
	bp, ok := ssa.ToBluePrintType(typ)
	if !ok || bp == nil {
		return
	}
	keyName := ssa.GetKeyString(key)
	if keyName == "" {
		keyName = key.String()
	}
	if keyName != "" && bp.GetNormalMember(keyName) == nil {
		bp.RegisterNormalMember(keyName, v.EmitUndefined(keyName), false)
	}
}

func (v *rubyVisitor) readRubyMember(obj, key ssa.Value) ssa.Value {
	if obj == nil {
		return v.EmitConstInstNil()
	}
	if v.canUseRubyMember(obj, key) {
		v.ensureRubyBlueprintMember(obj, key)
		return v.nilValue(v.ReadMemberCallValue(obj, key))
	}
	return v.nilValue(v.callRuntime("__ruby_member_get", []ssa.Value{obj, key}))
}

func (v *rubyVisitor) writeRubyMember(obj, key, val ssa.Value) {
	if obj == nil || key == nil {
		return
	}
	if v.canUseRubyMember(obj, key) {
		v.ensureRubyBlueprintMember(obj, key)
		if variable := v.CreateMemberCallVariable(obj, key); variable != nil {
			v.AssignVariable(variable, v.nilValue(val))
		}
		return
	}
	v.callRuntime("__ruby_member_set", []ssa.Value{obj, key, v.nilValue(val)})
}

func (v *rubyVisitor) readIdentifier(name string) ssa.Value {
	name = strings.TrimSpace(name)
	if name == "" {
		return v.EmitConstInstNil()
	}
	switch name {
	case "true":
		return v.EmitConstInst(true)
	case "false":
		return v.EmitConstInst(false)
	case "nil":
		return v.EmitConstInstNil()
	case "self":
		if val := v.ReadValue("self"); val != nil {
			return val
		}
		return v.EmitUndefined("self")
	}
	if val := v.ReadValue(name); val != nil {
		return val
	}
	if v.currentClass != nil {
		if member := v.currentClass.GetNormalMember(name); member != nil {
			if self := v.ReadValue("self"); self != nil {
				return v.readRubyMember(self, v.EmitConstInst(name))
			}
		}
	}
	return v.EmitUndefined(name)
}

func (v *rubyVisitor) assignName(name string, val ssa.Value) {
	if name == "" {
		return
	}
	val = v.nilValue(val)
	if v.currentClass != nil && strings.HasPrefix(name, "@") {
		if self := v.ReadValue("self"); self != nil {
			key := name
			v.currentClass.RegisterNormalMember(key, v.EmitUndefined(key), false)
			v.writeRubyMember(self, v.EmitConstInst(key), val)
			return
		}
	}
	v.AssignVariable(v.CreateVariable(name), val)
	if fn, ok := ssa.ToFunction(val); ok && fn != nil {
		v.GetProgram().SetExportValue(name, fn)
	}
}

func (v *rubyVisitor) readIVar(name string) ssa.Value {
	if self := v.ReadValue("self"); self != nil && v.currentClass != nil {
		if member := v.currentClass.GetNormalMember(name); member == nil {
			v.currentClass.RegisterNormalMember(name, v.EmitUndefined(name), false)
		}
		return v.readRubyMember(self, v.EmitConstInst(name))
	}
	if val := v.ReadValue(name); val != nil {
		return val
	}
	return v.EmitUndefined(name)
}

func (v *rubyVisitor) assignIVar(name string, val ssa.Value) {
	if self := v.ReadValue("self"); self != nil && v.currentClass != nil {
		if member := v.currentClass.GetNormalMember(name); member == nil {
			v.currentClass.RegisterNormalMember(name, v.EmitUndefined(name), false)
		}
		v.writeRubyMember(self, v.EmitConstInst(name), v.nilValue(val))
		return
	}
	v.assignName(name, val)
}

func (v *rubyVisitor) callByName(name string, args []ssa.Value) ssa.Value {
	if v.IsBlockFinish() {
		return v.EmitConstInstNil()
	}
	if args == nil {
		args = []ssa.Value{}
	}
	target := v.ReadValue(name)
	if target == nil {
		target = v.EmitUndefined(name)
	}
	return v.EmitCall(v.NewCall(target, args))
}

func (v *rubyVisitor) callRuntime(name string, args []ssa.Value) ssa.Value {
	if v.IsBlockFinish() {
		return v.EmitConstInstNil()
	}
	if args == nil {
		args = []ssa.Value{}
	}
	target := v.ReadValue(name)
	if target == nil {
		target = v.EmitUndefined(name)
	}
	return v.EmitCall(v.NewCall(target, args))
}

func (v *rubyVisitor) send(receiver ssa.Value, name string, args []ssa.Value) ssa.Value {
	if v.IsBlockFinish() {
		return v.EmitConstInstNil()
	}
	if receiver == nil {
		receiver = v.EmitUndefined("receiver")
	}
	if args == nil {
		args = []ssa.Value{}
	}
	if bp, ok := ssa.ToBluePrintType(receiver.GetType()); ok && bp != nil {
		if fnVal := bp.GetNormalMethod(name); fnVal != nil {
			if fn, ok := ssa.ToFunction(fnVal); ok && fn != nil {
				return v.EmitCallWithReceiver(v.NewCall(fn, args), receiver)
			}
		}
		if fnVal := bp.GetStaticMethod(name); fnVal != nil {
			if fn, ok := ssa.ToFunction(fnVal); ok && fn != nil {
				return v.EmitCallWithReceiver(v.NewCall(fn, args), receiver)
			}
		}
		return v.dynamicCall(receiver, name, args)
	}
	target := v.ReadMemberCallValueByName(receiver, name)
	if target == nil {
		target = v.EmitUndefined(name)
	}
	return v.EmitCallWithReceiver(v.NewCall(target, args), receiver)
}

func (v *rubyVisitor) dynamicCall(receiver ssa.Value, name string, args []ssa.Value) ssa.Value {
	if args == nil {
		args = []ssa.Value{}
	}
	return v.EmitCallWithReceiver(v.NewCall(v.EmitUndefined(name), args), receiver)
}

func (v *rubyVisitor) tempName(prefix string, ctx interface{ GetStart() interface{} }) string {
	return prefix
}

func rubyValueString(val ssa.Value) string {
	if val == nil {
		return ""
	}
	if c, ok := ssa.ToConstInst(val); ok && c != nil {
		switch raw := c.GetRawValue().(type) {
		case string:
			return raw
		case bool:
			if raw {
				return "true"
			}
			return "false"
		case int64:
			return strconv.FormatInt(raw, 10)
		case int:
			return strconv.Itoa(raw)
		case float64:
			return strconv.FormatFloat(raw, 'f', -1, 64)
		default:
			return fmt.Sprint(raw)
		}
	}
	return val.String()
}

func (v *rubyVisitor) valueString(val ssa.Value) string {
	return rubyValueString(val)
}

func (v *rubyVisitor) evalMultipleAssignment(n rubyparser.IMultiple_assignmentContext) ssa.Value {
	ma, ok := n.(*rubyparser.Multiple_assignmentContext)
	if !ok || ma == nil {
		return v.EmitConstInstNil()
	}
	var rhs []ssa.Value
	if el, ok := ma.Expression_list().(*rubyparser.Expression_listContext); ok && el != nil {
		for _, expr := range el.AllExpression() {
			rhs = append(rhs, v.nilValue(v.eval(expr)))
		}
	}
	if len(rhs) == 0 {
		rhs = append(rhs, v.EmitConstInstNil())
	}
	if tl, ok := ma.Target_list().(*rubyparser.Target_listContext); ok && tl != nil {
		for i, target := range tl.AllTarget() {
			val := rhs[0]
			if i < len(rhs) {
				val = rhs[i]
			}
			v.assignTargetNode(target, val)
		}
	}
	return rhs[0]
}
