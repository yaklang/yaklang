package go2ssa

import (
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/utils"
	gol "github.com/yaklang/yaklang/common/yak/antlr4go/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func (b *astbuilder) buildBoolLiteral(name string) ssa.Value {
	boolLit, err := strconv.ParseBool(name)
	if err != nil {
		b.NewError(ssa.Error, TAG, UnhandledBool())
	}
	return b.EmitConstInst(boolLit)
}

func (b *astbuilder) buildLiteral(exp *gol.LiteralContext) ssa.Value {
	recoverRange := b.SetRange(&exp.BaseParserRuleContext)
	defer recoverRange()

	if lit := exp.BasicLit(); lit != nil {
		return b.buildBasicLit(lit.(*gol.BasicLitContext))
	}

	if lit := exp.CompositeLit(); lit != nil {
		return b.buildCompositeLit(lit.(*gol.CompositeLitContext))
	}

	if lit := exp.FunctionLit(); lit != nil {
		return b.buildFunctionLit(lit.(*gol.FunctionLitContext))
	}

	b.NewError(ssa.Error, TAG, Unreachable())
	return b.EmitConstInst(0)
}

func (b *astbuilder) buildFunctionLit(exp *gol.FunctionLitContext) ssa.Value {
	recoverRange := b.SetRange(&exp.BaseParserRuleContext)
	defer recoverRange()

	newFunc := b.NewFunc("")

	hitDefinedFunction := false
	MarkedFunctionType := b.GetMarkedFunction()
	handleFunctionType := func(fun *ssa.Function) {
		fun.ParamLength = len(fun.Params)
		if MarkedFunctionType == nil {
			return
		}
		if len(fun.Params) != len(MarkedFunctionType.Parameter) {
			return
		}

		for i, p := range fun.Params {
			val, ok := fun.GetValueById(p)
			if !ok {
				continue
			}
			val.SetType(MarkedFunctionType.Parameter[i])
		}
		hitDefinedFunction = true
	}

	{
		recoverRange := b.SetRange(&exp.BaseParserRuleContext)
		// Restore the lexical builder directly. Body construction can switch
		// the active builder while resolving other deferred declarations.
		outer := b.FunctionBuilder
		b.FunctionBuilder = b.PushFunction(newFunc)
		b.SupportClosure = true
		b.SetForceCapture(true)

		b.BuildSyntaxBlock(func() {
			if para, ok := exp.Signature().(*gol.SignatureContext); ok {
				b.buildSignature(para)
			}

			handleFunctionType(b.Function)

			b.SetGlobal = false
			// Load global variables before compiling the closure body so
			// that global variables are visible inside the closure. The
			// old code used buildBlock(block, false) which skipped
			// LoadGlobalVariable, causing globals to be invisible in
			// closures (resolved as FreeValue wrappers that SyntaxFlow
			// cannot follow to the actual value).
			b.LoadGlobalVariable()
			if block, ok := exp.Block().(*gol.BlockContext); ok {
				b.buildBlock(block, false)
			}
		})

		b.Finish()
		b.SetForceCapture(false)
		b.SupportClosure = false
		b.FunctionBuilder = outer
		if hitDefinedFunction {
			b.MarkedFunctions = append(b.MarkedFunctions, newFunc)
		}
		recoverRange()
	}

	return newFunc
}

type keyValue struct {
	key   ssa.Value
	value ssa.Value
	kv    []keyValue
}

func inferCompositeLiteralElementType(kv keyValue) ssa.Type {
	if kv.value != nil {
		return kv.value.GetType()
	}
	if len(kv.kv) > 0 {
		return inferUnknownCompositeLiteralType(kv.kv)
	}
	return ssa.CreateAnyType()
}

func inferUnknownCompositeLiteralType(kvs []keyValue) ssa.Type {
	if len(kvs) == 0 {
		return ssa.CreateAnyType()
	}

	// TODO: when imported composite literal types are unresolved, fall back to
	// structural inference so build can continue without panicking.
	if kvs[0].key == nil {
		return ssa.NewSliceType(inferCompositeLiteralElementType(kvs[0]))
	}

	objtyp := ssa.NewStructType()
	for _, kv := range kvs {
		if kv.key == nil {
			continue
		}
		objtyp.AddField(kv.key, inferCompositeLiteralElementType(kv))
	}
	return objtyp
}

func (b *astbuilder) buildCompositeLit(exp *gol.CompositeLitContext) ssa.Value {
	recoverRange := b.SetRange(&exp.BaseParserRuleContext)
	defer recoverRange()

	var kvs []keyValue

	var declaredLength int
	typ := b.buildLiteralType(exp.LiteralType().(*gol.LiteralTypeContext), &declaredLength)
	declared := typ
	if value := exp.LiteralValue(); value != nil {
		if s, ok := value.(*gol.LiteralValueContext); ok {
			switch t := typ.(type) {
			case *ssa.ObjectType:
				if t.GetTypeKind() == ssa.StructTypeKind {
					kvs = b.buildLiteralValue(s, true)
				} else if t.GetTypeKind() == ssa.SliceTypeKind {
					kvs = b.buildLiteralValue(s, false)
				} else {
					kvs = b.buildLiteralValue(s, false)
				}
			case *ssa.BasicType:
				// []byte uses a BasicType but its keyed literal still has
				// integer offsets, just like []T.
				kvs = b.buildLiteralValue(s, t.GetTypeKind() != ssa.BytesTypeKind)
			case *ssa.AliasType:
				if a, ok := ssa.ToAliasType(t); ok {
					typ = a.GetType()
					kvs = b.buildLiteralValue(s, !ssa.IsGoSliceType(typ))
				}
			case *ssa.Blueprint: // 处理golang库
				if bp, ok := ssa.ToBluePrintType(t); ok {
					bp.Build()
					newtyp := ssa.CreateAnyType()
					newtyp.SetFullTypeNames(typ.GetFullTypeNames())
					typ = newtyp
					kvs = b.buildLiteralValue(s, true)
				}
			default:
				typ = ssa.CreateAnyType()
				kvs = b.buildLiteralValue(s, true)
			}
		}
	}

	getUndefinedObj := func() ssa.Value {
		obj := b.InterfaceAddFieldBuild(0,
			func(i int) ssa.Value {
				return b.EmitConstInst(i)
			},
			func(i int) ssa.Value {
				return b.EmitConstInst(i)
			})
		return obj
	}

	// A composite literal can parse successfully with a scalar type.
	// Report the type error without turning an element into the whole
	// expression or aborting construction of the remaining declarations.
	invalid := func() ssa.Value {
		b.NewError(ssa.Error, TAG, "invalid composite literal type")
		return b.EmitUndefined(b.nextGoStableName("invalid_literal"))
	}
	if typ != nil {
		switch typ.GetTypeKind() {
		case ssa.NumberTypeKind, ssa.StringTypeKind, ssa.BooleanTypeKind, ssa.ByteTypeKind:
			return invalid()
		}
	}
	var typeHandler func(ssa.Type, []keyValue) ssa.Value
	typeHandler = func(typ ssa.Type, kvs []keyValue) ssa.Value {
		var obj ssa.Value

		if typ == nil {
			if len(kvs) == 0 {
				return getUndefinedObj()
			}
			return typeHandler(inferUnknownCompositeLiteralType(kvs), kvs)
		}

		if len(kvs) == 0 {
			return b.GetDefaultValue(typ)
		}
		switch typ.GetTypeKind() {
		case ssa.SliceTypeKind, ssa.BytesTypeKind:
			if len(kvs) == 0 {
				obj = b.CreateObjectWithMap(nil, nil)
				obj.SetType(typ)
				return obj
			}
			if kvs[0].value != nil {
				return kvs[0].value
			}
			objt, ok := ssa.ToObjectType(typ)
			if typ.GetTypeKind() == ssa.BytesTypeKind {
				objt, ok = ssa.NewSliceType(ssa.CreateByteType()), true
			}
			if !ok || objt == nil {
				return getUndefinedObj()
			}
			var lastExplicit ssa.Value
			var explicitPos int
			obj = b.InterfaceAddFieldBuild(len(kvs),
				func(i int) ssa.Value {
					if key := kvs[i].key; key != nil {
						lastExplicit, explicitPos = key, i
						return key
					}
					if lastExplicit != nil {
						return b.EmitBinOp(ssa.OpAdd, lastExplicit, b.EmitConstInst(i-explicitPos))
					}
					return b.EmitConstInst(i)
				},
				func(i int) ssa.Value {
					fieldType := objt.FieldType
					if fieldType == nil {
						fieldType = inferCompositeLiteralElementType(kvs[i])
					}
					return typeHandler(fieldType, kvs[i].kv)
				})
			if !utils.IsNil(obj) {
				elemWidth := ssa.ComputeTypeByteWidth(objt.FieldType)
				if elemWidth <= 0 {
					elemWidth = 8
				}
				size := objt.Len
				if typ == declared && declaredLength > 0 {
					size = declaredLength
				}
				ssa.MarkObjectFact(obj, 5 /* MemObjectAggregate */, literalStorageSize(kvs, size, elemWidth), elemWidth, 1 /* MemObjFlagZeroInit */)
			}
		case ssa.MapTypeKind:
			if len(kvs) == 0 {
				obj = b.CreateObjectWithMap(nil, nil)
				obj.SetType(typ)
				return obj
			}
			if kvs[0].value != nil {
				return kvs[0].value
			}
			objt, ok := ssa.ToObjectType(typ)
			if !ok || objt == nil {
				return getUndefinedObj()
			}
			obj = b.InterfaceAddFieldBuild(len(kvs),
				func(i int) ssa.Value {
					if kvs[i].key != nil {
						return kvs[i].key
					}
					return b.EmitConstInst(i)
				},
				func(i int) ssa.Value {
					fieldType := objt.FieldType
					if fieldType == nil {
						fieldType = inferCompositeLiteralElementType(kvs[i])
					}
					return typeHandler(fieldType, kvs[i].kv)
				})
		case ssa.StructTypeKind:
			objt, ok := ssa.ToObjectType(typ)
			if !ok || objt == nil {
				return getUndefinedObj()
			}

			fullInit := func() {
				obj = b.InterfaceAddFieldBuild(len(objt.Keys),
					func(i int) ssa.Value {
						if i < len(objt.Keys) {
							return objt.Keys[i]
						} else {
							return b.EmitConstInst("")
						}
					},
					func(i int) ssa.Value {
						if i >= len(kvs) {
							return b.GetDefaultValue(objt.FieldTypes[i])
						}
						return typeHandler(objt.FieldTypes[i], kvs[i].kv)
					})
			}

			partInit := func() {
				obj = b.InterfaceAddFieldBuild(len(objt.Keys),
					func(i int) ssa.Value {
						return objt.Keys[i]
					},
					func(i int) ssa.Value {
						for y, kv := range kvs {
							if kv.key == nil {
								continue
							}
							if objt.Keys[i].String() == kv.key.String() {
								return typeHandler(objt.FieldTypes[i], kvs[y].kv)
							}
						}
						return b.GetDefaultValue(objt.FieldTypes[i])
					})
			}

			if len(kvs) == 0 {
				partInit()
				return obj
			}

			if kvs[0].value != nil {
				// A pointer field keeps its target identity. Only struct values
				// are copied when initializing an embedded value field.
				if kvs[0].value.GetType().GetTypeKind() == ssa.PointerKind {
					return kvs[0].value
				}
				if m, ok := ssa.ToMake(kvs[0].value); ok {
					var mkeys, mmembers []ssa.Value
					for _, pair := range ssa.GetLastWinsMemberPairs(m) {
						mkeys = append(mkeys, pair.Key)
						mmembers = append(mmembers, pair.Member)
					}
					newObject := b.InterfaceAddFieldBuild(len(mkeys),
						func(i int) ssa.Value {
							return mkeys[i]
						},
						func(i int) ssa.Value {
							fieldType := objt.GetField(mkeys[i])
							if fieldType != nil && fieldType.GetTypeKind() == ssa.StructTypeKind {
								return typeHandler(fieldType, []keyValue{{value: mmembers[i]}})
							}
							return mmembers[i]
						})
					newObject.SetType(typ)
					return newObject
				}
				return kvs[0].value
			}

			if kvs[0].key == nil { // 全部初始化
				fullInit()
			} else { // 部分初始化
				partInit()
			}
		case ssa.InterfaceTypeKind:
			// An interface-typed composite literal element still carries the
			// concrete expression: `map[string]interface{}{"f": Round}` must keep
			// the Round function value, otherwise every yaklib export table
			// loses the mapping between the exported name and the Go function.
			if kvs[0].value != nil {
				return kvs[0].value
			}
			obj = getUndefinedObj()
		case ssa.AliasTypeKind:
			alias := typ.(*ssa.AliasType)
			obj = typeHandler(alias.GetType(), kvs)
		case ssa.AnyTypeKind: // 对于未知类型，这里选择根据LiteralValue的特征来推测其类型
			if kvs[0].value != nil {
				return kvs[0].value
			}
			return typeHandler(inferUnknownCompositeLiteralType(kvs), kvs)
		case ssa.UndefinedTypeKind:
			obj = getUndefinedObj()
		case ssa.NumberTypeKind, ssa.StringTypeKind, ssa.BooleanTypeKind, ssa.ByteTypeKind:
			if utils.IsNil(kvs[0].value) {
				return invalid()
			}
			return kvs[0].value
		case ssa.ClassBluePrintTypeKind:
			obj = getUndefinedObj()
		case ssa.PointerKind:
			if kvs[0].value != nil {
				return kvs[0].value
			}
			return b.GetDefaultValue(typ)
		default:
			if kvs[0].value != nil {
				return kvs[0].value
			}
			b.NewError(ssa.Error, TAG, "unhandled type")
			return b.EmitConstInst(0)
		}
		if utils.IsNil(obj) {
			return invalid()
		}
		coverType(obj.GetType(), typ)
		return obj
	}

	rvalue := typeHandler(typ, kvs)
	if utils.IsNil(rvalue) {
		return invalid()
	}
	// Named types and methods are registered in their declaring package.
	// Re-registering them at each literal writes to a shared method set,
	// and can shadow an unrelated local type with the same short name.
	if ssa.IsGoSliceType(declared) {
		typ = declared
	}
	rvalue.SetType(typ)
	return rvalue
}

func (b *astbuilder) buildLiteralValue(exp *gol.LiteralValueContext, iscreate bool) (ret []keyValue) {
	recoverRange := b.SetRange(&exp.BaseParserRuleContext)
	defer recoverRange()

	if list := exp.ElementList(); list != nil {
		for _, e := range list.(*gol.ElementListContext).AllKeyedElement() {
			kv := b.buildKeyedElement(e.(*gol.KeyedElementContext), iscreate)
			ret = append(ret, kv)
		}
	}

	return ret
}

func (b *astbuilder) buildKeyedElement(exp *gol.KeyedElementContext, iscreate bool) (ret keyValue) {
	recoverRange := b.SetRange(&exp.BaseParserRuleContext)
	defer recoverRange()
	var keys ssa.Value
	var kvs []keyValue

	if key := exp.Key(); key != nil {
		keys = b.buildKey(key.(*gol.KeyContext), iscreate)
	}

	if elem := exp.Element(); elem != nil {
		if s, ok := elem.(*gol.ElementContext); ok {
			kvs = b.buildElement(s, iscreate)
		}
	}

	return keyValue{
		key:   keys,
		value: nil,
		kv:    kvs,
	}
}

func (b *astbuilder) buildKey(exp *gol.KeyContext, iscreate bool) ssa.Value {
	recoverRange := b.SetRange(&exp.BaseParserRuleContext)
	defer recoverRange()

	if e := exp.Expression(); e != nil {
		if iscreate {
			var leftv ssa.Value
			if p := e.(*gol.ExpressionContext).PrimaryExpr(); p != nil {
				if o := p.(*gol.PrimaryExprContext).Operand(); o != nil {
					if n := o.(*gol.OperandContext).OperandName(); n != nil {
						id := n.(*gol.OperandNameContext).IDENTIFIER()
						leftv = b.EmitConstInst(id.GetText())
					}
				}
			}
			return leftv
		} else {
			rightv, _ := b.buildExpression(e.(*gol.ExpressionContext), false)
			return rightv
		}
	}

	if lit := exp.LiteralValue(); lit != nil {
		// TODO(go2ssa): preserve omitted-type composite literal keys structurally instead of
		// collapsing them to source text; compile stability matters more than exact IR here.
		return b.EmitConstInst(lit.GetText())
	}

	b.NewError(ssa.Error, TAG, Unreachable())
	return b.EmitConstInst(0)
}

func (b *astbuilder) buildElement(exp *gol.ElementContext, iscreate bool) (ret []keyValue) {
	recoverRange := b.SetRange(&exp.BaseParserRuleContext)
	defer recoverRange()

	if e := exp.Expression(); e != nil {
		right, _ := b.buildExpression(e.(*gol.ExpressionContext), false)
		if right != nil && right.GetOpcode() == ssa.SSAOpcodeUndefined {
			if pair, ok := ssa.GetLatestObjectKeyPair(right); ok && b.IsPackageRecord(pair.Object) && ssa.UnderlyingObjectType(right.GetType()) == nil {
				if load := b.EmitTypeCast(right, right.GetType()); load != nil {
					right = load
				}
			}
		}
		kv := keyValue{
			key:   nil,
			value: right,
			kv:    []keyValue{},
		}
		ret = append(ret, kv)
		return ret
	}

	if e := exp.LiteralValue(); e != nil {
		return b.buildLiteralValue(e.(*gol.LiteralValueContext), iscreate)
	}

	b.NewError(ssa.Error, TAG, Unreachable())
	return ret
}

func (b *astbuilder) buildLiteralType(stmt *gol.LiteralTypeContext, declaredLength *int) ssa.Type {
	recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
	defer recoverRange()

	if name := stmt.TypeName(); name != nil {
		return b.buildTypeName(name.(*gol.TypeNameContext))
	}

	if stmt.ELLIPSIS() != nil {
		return b.buildSliceTypeELiteral(stmt)
	}

	// slice type literal
	if s, ok := stmt.SliceType().(*gol.SliceTypeContext); ok {
		return b.buildSliceTypeLiteral(s)
	}

	// array type literal
	if s, ok := stmt.ArrayType().(*gol.ArrayTypeContext); ok {
		return b.buildArrayTypeLiteral(s, declaredLength)
	}

	// map type literal
	if s, ok := stmt.MapType().(*gol.MapTypeContext); ok {
		return b.buildMapTypeLiteral(s)
	}

	// struct type literal
	if s, ok := stmt.StructType().(*gol.StructTypeContext); ok {
		return b.buildStructTypeLiteral(s)
	}

	b.NewError(ssa.Error, TAG, Unreachable())
	return ssa.CreateAnyType()
}

func (b *astbuilder) buildTypeLit(stmt *gol.TypeLitContext) ssa.Type {
	recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
	defer recoverRange()
	text := stmt.GetText()

	// slice type literal
	if s := stmt.SliceType(); s != nil {
		return b.buildSliceTypeLiteral(s.(*gol.SliceTypeContext))
	}

	// array type literal
	if s := stmt.ArrayType(); s != nil {
		return b.buildArrayTypeLiteral(s.(*gol.ArrayTypeContext), nil)
	}

	// map type literal
	if strings.HasPrefix(text, "map") {
		if s := stmt.MapType(); s != nil {
			return b.buildMapTypeLiteral(s.(*gol.MapTypeContext))
		}
	}

	// struct type literal
	if strings.HasPrefix(text, "struct") {
		if s := stmt.StructType(); s != nil {
			return b.buildStructTypeLiteral(s.(*gol.StructTypeContext))
		}
	}

	// pointer type literal
	if strings.HasPrefix(text, "*") {
		if p := stmt.PointerType(); p != nil {
			if t := p.(*gol.PointerTypeContext).Type_(); t != nil {
				ssatyp := b.buildType(t.(*gol.Type_Context))
				// newtyp := ssa.NewPointerType()
				// newtyp.SetName("Pointer")
				// newtyp.SetFullTypeNames(ssatyp.GetFullTypeNames())
				// return newtyp
				return ssatyp
			}
		}
	}

	// function type literal
	if strings.HasPrefix(text, "func") {
		if s := stmt.FunctionType(); s != nil {
			return b.buildFunctionTypeLiteral(s.(*gol.FunctionTypeContext))
		}
	}

	// interface type literal
	if strings.HasPrefix(text, "interface") {
		if s := stmt.InterfaceType(); s != nil {
			return b.buildInterfaceTypeLiteral(s.(*gol.InterfaceTypeContext))
		}
	}

	// channel type literal
	if strings.HasPrefix(text, "chan") ||
		strings.HasPrefix(text, "<-chan") ||
		strings.HasPrefix(text, "chan<-") {
		if s := stmt.ChannelType(); s != nil {
			return b.buildChanTypeLiteral(s.(*gol.ChannelTypeContext))
		}
	}

	b.NewError(ssa.Error, TAG, Unreachable())
	return ssa.CreateAnyType()
}

func (b *astbuilder) buildFunctionTypeLiteral(stmt *gol.FunctionTypeContext) ssa.Type {
	recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
	defer recoverRange()

	if signature := stmt.Signature(); signature != nil {
		// A function type is only a type. buildSignature would emit Parameter
		// instructions into whatever function is current, including @main and
		// every callback parameter of a real function.
		paramt, rett := b.functionTypeSignature(signature.(*gol.SignatureContext))
		return ssa.NewFunctionType("", paramt, rett, false)
	}

	b.NewError(ssa.Error, TAG, Unreachable())
	return ssa.CreateAnyType()
}

func (b *astbuilder) buildInterfaceTypeLiteral(stmt *gol.InterfaceTypeContext) ssa.Type {
	recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
	defer recoverRange()

	interfacetyp := ssa.NewInterfaceType("", "")

	for _, t := range stmt.AllTypeElement() {
		ssatyp := b.buildTypeElement(t.(*gol.TypeElementContext))
		switch t := ssatyp.(type) {
		case *ssa.InterfaceType:
			interfacetyp.AddFatherInterfaceType(t)
			for n, m := range t.GetMethod() {
				interfacetyp.AddMethod(n, m)
			}
		case *ssa.ObjectType:
			interfacetyp.AddStructure(t.Name, t)
		}
	}

	for _, f := range stmt.AllMethodSpec() {
		b.buildMethodSpec(f.(*gol.MethodSpecContext), interfacetyp)
	}

	return interfacetyp
}

func (b *astbuilder) buildChanTypeLiteral(stmt *gol.ChannelTypeContext) ssa.Type {
	recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
	defer recoverRange()

	if etyp := stmt.ElementType(); etyp != nil {
		if typ := etyp.(*gol.ElementTypeContext).Type_(); typ != nil {
			ssatyp := b.buildType(typ.(*gol.Type_Context))
			return ssa.NewChanType(ssatyp)
		}
	}

	b.NewError(ssa.Error, TAG, Unreachable())
	return ssa.CreateAnyType()
}

func (b *astbuilder) buildMapTypeLiteral(stmt *gol.MapTypeContext) ssa.Type {
	recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
	defer recoverRange()

	var keyTyp ssa.Type
	var valueTyp ssa.Type
	if s, ok := stmt.Type_().(*gol.Type_Context); ok {
		keyTyp = b.buildType(s)
	}

	// value
	if s, ok := stmt.ElementType().(*gol.ElementTypeContext); ok {
		valueTyp = b.buildType(s.Type_().(*gol.Type_Context))
	}
	if keyTyp != nil && valueTyp != nil {
		return ssa.NewMapType(keyTyp, valueTyp)
	}

	b.NewError(ssa.Error, TAG, Unreachable())
	return ssa.CreateAnyType()
}

func (b *astbuilder) buildSliceTypeLiteral(stmt *gol.SliceTypeContext) ssa.Type {
	recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
	defer recoverRange()

	var ssatyp ssa.Type
	if stmt.GetText() == "[]byte" || stmt.GetText() == "[]uint8" {
		return ssa.CreateBytesType()
	}
	if s, ok := stmt.ElementType().(*gol.ElementTypeContext); ok {
		if eleTyp := b.buildType(s.Type_().(*gol.Type_Context)); eleTyp != nil {
			if strings.HasPrefix(s.GetText(), "*") {
				eleTyp = goPointerType(eleTyp)
			}
			ssatyp = ssa.NewSliceType(eleTyp)
		}
	}
	return ssatyp
}

func (b *astbuilder) buildSliceTypeELiteral(stmt *gol.LiteralTypeContext) ssa.Type {
	recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
	defer recoverRange()

	var ssatyp ssa.Type
	if s, ok := stmt.ElementType().(*gol.ElementTypeContext); ok {
		if eleTyp := b.buildType(s.Type_().(*gol.Type_Context)); eleTyp != nil {
			if strings.HasPrefix(s.GetText(), "*") {
				eleTyp = goPointerType(eleTyp)
			}
			ssatyp = ssa.NewSliceType(eleTyp)
		}
	}
	return ssatyp
}

func (b *astbuilder) buildArrayTypeLiteral(stmt *gol.ArrayTypeContext, declaredLength *int) ssa.Type {
	recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
	defer recoverRange()

	var value ssa.Value
	var ssatyp ssa.Type
	if s, ok := stmt.ArrayLength().(*gol.ArrayLengthContext); ok {
		if e := s.Expression(); e != nil {
			rightv, _ := b.buildExpression(e.(*gol.ExpressionContext), false)
			value = rightv
		}
	}

	if s, ok := stmt.ElementType().(*gol.ElementTypeContext); ok {
		if eleTyp := b.buildType(s.Type_().(*gol.Type_Context)); eleTyp != nil {
			if strings.HasPrefix(s.GetText(), "*") {
				eleTyp = goPointerType(eleTyp)
			}
			ssatyp = ssa.NewSliceType(eleTyp)
		}
	}
	if declaredLength != nil {
		if n, ok := ssa.ToConstInst(value); ok {
			*declaredLength, _ = n.Int()
		}
	}
	return ssatyp
}

func (b *astbuilder) buildStructTypeLiteral(stmt *gol.StructTypeContext) ssa.Type {
	recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
	defer recoverRange()

	structTyp := ssa.NewStructType()
	for _, s := range stmt.AllFieldDecl() {
		b.buildFieldDecl(s.(*gol.FieldDeclContext), structTyp)
	}
	return structTyp
}

// embeddedTypeQualifier returns the package qualifier of an embedded type
// name ("models" for models.Flow), or "" for an unqualified name.
func embeddedTypeQualifier(tn gol.ITypeNameContext) string {
	if tn == nil {
		return ""
	}
	text := tn.GetText()
	if dot := strings.IndexByte(text, '.'); dot > 0 {
		return text[:dot]
	}
	return ""
}

func (b *astbuilder) buildFieldDecl(stmt *gol.FieldDeclContext, structTyp *ssa.ObjectType) {
	recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
	defer recoverRange()

	var ssatyp ssa.Type = nil
	if typ := stmt.Type_(); typ != nil {
		ssatyp = b.buildType(typ.(*gol.Type_Context))
		// buildType historically resolves *T to T. Preserve the indirection
		// for named fields, as we already do for embedded fields below: a
		// pointer's zero value is nil, not a recursively initialized T.
		if ssatyp != nil && strings.HasPrefix(typ.GetText(), "*") {
			ssatyp = goPointerType(ssatyp)
		}
	}

	if idlist := stmt.IdentifierList(); idlist != nil {
		sList := b.buildStructList(idlist.(*gol.IdentifierListContext))
		if ssatyp != nil {
			for _, p := range sList {
				structTyp.AddField(p, ssatyp)
			}
		}
	}

	if em := stmt.EmbeddedField(); em != nil {
		if typ, ok := em.(*gol.EmbeddedFieldContext); ok {
			parent := b.buildTypeName(typ.TypeName().(*gol.TypeNameContext))
			name := typ.TypeName().GetText()
			if dot := strings.LastIndex(name, "."); dot >= 0 {
				name = name[dot+1:]
			}
			if a := typ.TypeArgs(); a != nil {
				b.tpHandler[b.Function.GetName()] = b.buildTypeArgs(a.(*gol.TypeArgsContext))
			}

			if fromUser := ssa.UnderlyingObjectType(parent); fromUser != nil {
				structTyp.AnonymousField[name] = fromUser
				fieldType := parent
				if strings.HasPrefix(typ.GetText(), "*") {
					fieldType = goPointerType(parent)
				}
				structTyp.AddField(b.EmitConstInst(name), fieldType)
			} else if fromAlias, ok := parent.(*ssa.AliasType); ok {
				structTyp.AddField(b.EmitConstInst(name), fromAlias)
			} else if fromLib, ok := parent.(*ssa.Blueprint); ok {
				// The imported package declared the type name but has not
				// built the declaration yet, so the blueprint carries no
				// fields. Keep the external-member fallback, and bind the
				// field and the embedded object to the real type in this
				// program's binding pass: the declaring unit runs first.
				fieldType := ssa.Type(fromLib)
				var forward *forwardNamedType
				if qualifier := embeddedTypeQualifier(typ.TypeName()); qualifier != "" {
					if importLib, _ := b.GetImportPackage(qualifier); importLib != nil {
						if resolved, ok := b.forwardNamedTypeIn(importLib, name).(*forwardNamedType); ok {
							forward = resolved
							fieldType = resolved
							if strings.HasPrefix(typ.GetText(), "*") {
								fieldType = goPointerType(fieldType)
							}
						}
					}
				}
				structTyp.AddField(b.EmitConstInst(name), fieldType)
				unknown := ssa.NewObjectType()
				unknown.SetName(name)
				unknown.FieldType = fromLib
				structTyp.AnonymousField[name] = unknown
				if forward != nil {
					b.noteEmbeddedForward(structTyp, name, forward)
				}
				for _, fn := range fromLib.GetFullTypeNames() {
					structTyp.AddFullTypeName(fn)
				}
			} else if forward, ok := parent.(*forwardNamedType); ok {
				fieldType := parent
				if strings.HasPrefix(typ.GetText(), "*") {
					fieldType = goPointerType(parent)
				}
				structTyp.AddField(b.EmitConstInst(name), fieldType)
				b.noteEmbeddedForward(structTyp, name, forward)
			} else if notUse, ok := parent.(*ssa.BasicType); ok {
				// b.NewError(ssa.Warn, TAG, Unreachable())
				structTyp.AddField(b.EmitConstInst(name), notUse)
			}
		}
	}
}

func (b *astbuilder) buildBasicLit(exp *gol.BasicLitContext) ssa.Value {
	recoverRange := b.SetRange(&exp.BaseParserRuleContext)
	defer recoverRange()

	if lit := exp.Integer(); lit != nil {
		return b.buildIntegerLiteral(lit.(*gol.IntegerContext))
	}

	if lit := exp.NIL_LIT(); lit != nil {
		return b.EmitConstInstNil()
	}

	if lit := exp.FLOAT_LIT(); lit != nil {
		if value, err := strconv.ParseFloat(lit.GetText(), 64); err == nil {
			return b.EmitConstInst(value)
		}
		return b.unknownNumber(lit.GetText())
	}

	if lit := exp.String_(); lit != nil {
		return b.buildStringLiteral(lit.(*gol.String_Context))
	}

	if lit := exp.Char_(); lit != nil {
		return b.buildCharLiteral(lit.(*gol.Char_Context))
	}

	b.NewError(ssa.Error, TAG, Unreachable())
	return b.EmitConstInst(0)
}

func (b *astbuilder) buildStringLiteral(stmt *gol.String_Context) ssa.Value {
	text := stmt.GetText()
	if text == "" {
		return b.EmitConstInst(text)
	}

	switch text[0] {
	case '"':
		return b.EmitConstInstWithUnary(text[1:len(text)-1], 0)
	case '`':
		return b.EmitConstInstWithUnary(text[1:len(text)-1], 0)
	}

	b.NewError(ssa.Error, TAG, Unreachable())
	return b.EmitConstInst(0)
}

func (b *astbuilder) buildCharLiteral(stmt *gol.Char_Context) ssa.Value {
	recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
	defer recoverRange()

	lit := stmt.GetText()
	// Decode a single Go rune, including escaped quotes and byte
	// escapes. A recovered token need not contain a character.
	if len(lit) < 3 || lit[0] != '\'' || lit[len(lit)-1] != '\'' {
		b.NewError(ssa.Error, TAG, "invalid rune literal")
		return b.EmitUndefined(lit)
	}
	runeChar, _, rest, err := strconv.UnquoteChar(lit[1:len(lit)-1], '\'')
	if err != nil || rest != "" {
		b.NewError(ssa.Error, TAG, "invalid rune literal")
		return b.EmitUndefined(lit)
	}
	if runeChar < 256 {
		return b.EmitConstInst(byte(runeChar))
	} else {
		return b.EmitConstInst(runeChar)
	}
}

func (b *astbuilder) buildIntegerLiteral(stmt *gol.IntegerContext) ssa.Value {
	recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
	defer recoverRange()

	lit := stmt.GetText()
	// Base zero follows Go's prefixes, legacy octal and separator rules.
	// Parsing a prefix-stripped number with an explicit base rejects '_'.
	if stmt.IMAGINARY_LIT() == nil {
		if n, err := strconv.ParseInt(lit, 0, 64); err == nil {
			return b.EmitConstInst(n)
		}
	}
	return b.unknownNumber(lit)
}

// A legal Go constant can be complex or exceed the numeric range supported
// by the IR. Preserve its spelling and type without folding it to zero.
func (b *astbuilder) unknownNumber(text string) ssa.Value {
	value := b.EmitUndefined(text)
	value.SetType(ssa.CreateNumberType())
	return value
}

func coverType(ityp, iwantTyp ssa.Type) {
	typ, ok := ityp.(*ssa.ObjectType)
	if !ok {
		return
	}
	wantTyp, ok := iwantTyp.(*ssa.ObjectType)
	if !ok {
		return
	}

	typ.SetTypeKind(wantTyp.GetTypeKind())
	switch wantTyp.GetTypeKind() {
	case ssa.SliceTypeKind:
		typ.FieldType = wantTyp.FieldType
	case ssa.MapTypeKind:
		typ.FieldType = wantTyp.FieldType
		typ.KeyTyp = wantTyp.KeyTyp
	case ssa.StructTypeKind:
		typ.FieldType = wantTyp.FieldType
		typ.KeyTyp = wantTyp.KeyTyp
		typ.AddMethods(wantTyp.GetMethod())
	}
	for n, a := range wantTyp.AnonymousField {
		typ.AnonymousField[n] = a
	}
	ityp.SetFullTypeNames(iwantTyp.GetFullTypeNames())
}

// Struct default construction expands fields recursively without dedup of
// shared field types: a legal value-type graph can make the raw field tree
// exponential (N levels of two same-typed fields -> 2^N nodes) or cyclic, and
// such types used to never finish compiling. The recursion is bounded inline:
// nesting past defaultValueDepthLimit, more than defaultValueNodeLimit struct
// nodes within one construction, or a type re-entering itself (path table)
// degrades that node to a typed Make placeholder, whose deep members are
// created lazily on member access.
const (
	defaultValueDepthLimit = 64
	defaultValueNodeLimit  = 1024
)

func (b *astbuilder) GetDefaultValue(ityp ssa.Type) ssa.Value {
	nodes := 0
	return b.getDefaultValue(ityp, 0, &nodes, nil)
}

func (b *astbuilder) getDefaultValue(ityp ssa.Type, depth int, nodes *int, path map[ssa.Type]struct{}) ssa.Value {
	if utils.IsNil(ityp) {
		return b.EmitUndefined("default")
	}
	if depth > defaultValueDepthLimit || *nodes > defaultValueNodeLimit {
		return b.EmitMakeBuildWithType(ityp, nil, nil)
	}
	switch ityp.GetTypeKind() {
	case ssa.NumberTypeKind:
		return b.EmitConstInst(0)
	case ssa.StringTypeKind:
		return b.EmitConstInst("")
	case ssa.BooleanTypeKind:
		return b.EmitConstInst(false)
	case ssa.FunctionTypeKind:
		return b.EmitUndefined("func")
	case ssa.AliasTypeKind:
		alias, _ := ssa.ToAliasType(ityp)
		return b.getDefaultValue(alias.GetType(), depth+1, nodes, path)
	case ssa.StructTypeKind:
		if _, cyclic := path[ityp]; cyclic {
			return b.EmitMakeBuildWithType(ityp, nil, nil)
		}
		if path == nil {
			path = make(map[ssa.Type]struct{})
		}
		path[ityp] = struct{}{}
		defer delete(path, ityp)
		*nodes++
		typ := ssa.UnderlyingObjectType(ityp)
		obj := b.InterfaceAddFieldBuild(len(typ.Keys), func(i int) ssa.Value {
			return typ.Keys[i]
		}, func(i int) ssa.Value {
			value := b.getDefaultValue(typ.FieldTypes[i], depth+1, nodes, path)
			if ssa.IsConstInst(value) {
				// Implicit field zeros have no expression at the declaration site.
				value.SetRange(nil)
			}
			return value
		})
		obj.SetType(ityp)
		return obj
	case ssa.PointerKind:
		return b.EmitConstInstNil()
	case ssa.ObjectTypeKind, ssa.InterfaceTypeKind, ssa.SliceTypeKind, ssa.MapTypeKind:
		return b.EmitMakeBuildWithType(ityp, nil, nil)
	case ssa.ClassBluePrintTypeKind:
		value := b.unknownDefault(ityp)
		if isGoStringsBuilder(ityp) {
			key := b.EmitConstInstPlaceholder("@contents")
			b.AssignVariable(b.CreateMemberCallVariable(value, key), b.EmitConstInst(""))
		}
		return value
	default:
		// Any, unresolved and external types are not the number 0. Keep the
		// type identity and say the value is unknown.
		return b.unknownDefault(ityp)
	}
}

func (b *astbuilder) unknownDefault(typ ssa.Type) ssa.Value {
	value := b.EmitUndefined("default")
	if value == nil {
		return b.EmitConstInst(0)
	}
	// Keep the blueprint or any identity. SetType would instantiate a class.
	value.SetTypeExact(typ)
	return value
}
