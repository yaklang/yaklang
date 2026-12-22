package python2ssa

import (
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/yaklang/yaklang/common/utils"
	pythonparser "github.com/yaklang/yaklang/common/yak/python/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func constStringValue(v ssa.Value) (string, bool) {
	inst, ok := v.(ssa.Instruction)
	if !ok {
		return "", false
	}
	constInst, ok := inst.(*ssa.ConstInst)
	if !ok || !constInst.IsString() {
		return "", false
	}
	return constInst.VarString(), true
}

func inferLiteralMapKeyType(values []ssa.Value) ssa.Type {
	if len(values) == 0 {
		return ssa.CreateAnyType()
	}

	type typedKey struct {
		signature string
		typ       ssa.Type
	}

	keys := make([]typedKey, 0, len(values))
	seen := make(map[string]struct{})
	for _, value := range values {
		if value == nil || value.GetType() == nil {
			continue
		}
		signature := value.GetType().String()
		if _, exists := seen[signature]; exists {
			continue
		}
		seen[signature] = struct{}{}
		keys = append(keys, typedKey{
			signature: signature,
			typ:       value.GetType(),
		})
	}

	if len(keys) == 0 {
		return ssa.CreateAnyType()
	}
	sort.Slice(keys, func(i, j int) bool {
		return keys[i].signature < keys[j].signature
	})
	if len(keys) == 1 {
		return keys[0].typ
	}

	types := make([]ssa.Type, 0, len(keys))
	for _, key := range keys {
		types = append(types, key.typ)
	}
	return ssa.NewOrType(types...)
}

func (b *singleFileBuilder) extractStaticIterableItems(value ssa.Value) ([]ssa.Value, bool) {
	if items, ok := b.extractStaticSequenceValues(value); ok {
		return items, true
	}
	if keys, ok := b.extractStaticMapKeys(value); ok {
		return keys, true
	}
	return nil, false
}

// VisitTest visits a test node.
// This handles expressions.
func (b *singleFileBuilder) VisitTest(raw *pythonparser.TestContext) interface{} {
	return b.visitTest(raw, false)
}

func (b *singleFileBuilder) visitTest(raw *pythonparser.TestContext, inCondition bool) interface{} {
	if b == nil || raw == nil || b.IsStop() {
		return nil
	}

	recoverRange := b.SetRange(raw)
	defer recoverRange()

	if raw.LAMBDA() != nil {
		return b.lambda(raw)
	}

	if raw.COLON_ASSIGN() != nil {
		tests := raw.AllTest()
		if len(tests) > 0 {
			if rhs, ok := tests[0].(*pythonparser.TestContext); ok {
				result := b.VisitTest(rhs)
				if value, ok := result.(ssa.Value); ok {
					if logicalTests := raw.AllLogical_test(); len(logicalTests) > 0 {
						if name := b.extractVariableNameFromLogicalTest(logicalTests[0]); name != "" {
							b.AssignVariable(b.createVar(name), value)
						}
					}
					return value
				}
				return result
			}
		}
	}

	// Visit logical_test if present
	logicalTests := raw.AllLogical_test()
	if raw.IF() != nil && len(logicalTests) == 2 {
		whenTrue, trueOK := logicalTests[0].(*pythonparser.Logical_testContext)
		condition, condOK := logicalTests[1].(*pythonparser.Logical_testContext)
		whenFalse, falseOK := raw.Test(0).(*pythonparser.TestContext)
		if trueOK && condOK && falseOK {
			value, _ := b.logicalTest(condition, true).(ssa.Value)
			return b.conditionalValue(value, func() ssa.Value {
				ret, _ := b.VisitLogicalTest(whenTrue).(ssa.Value)
				return ret
			}, func() ssa.Value {
				ret, _ := b.VisitTest(whenFalse).(ssa.Value)
				return ret
			})
		}
	}
	if len(logicalTests) > 0 {
		if lt, ok := logicalTests[0].(*pythonparser.Logical_testContext); ok {
			return b.logicalTest(lt, inCondition)
		}
	}

	return nil
}

// VisitLogicalTest visits a logical_test node.
// This handles logical expressions (and/or).
// logical_test: comparison | NOT logical_test | logical_test AND logical_test | logical_test OR logical_test
func (b *singleFileBuilder) VisitLogicalTest(raw *pythonparser.Logical_testContext) interface{} {
	return b.logicalTest(raw, false)
}

// In a condition, jumping on a short-circuited operand tests its truth
// exactly once. Materializing that operand and testing it again could
// invoke __bool__ twice. A value expression must still return the operand.
func (b *singleFileBuilder) logicalTest(raw *pythonparser.Logical_testContext, condition bool) interface{} {
	if b == nil || raw == nil || b.IsStop() {
		return nil
	}

	recoverRange := b.SetRange(raw)
	defer recoverRange()

	// Check for binary logical expression (AND/OR)
	logicalTests := raw.AllLogical_test()
	if len(logicalTests) == 2 {
		leftLt, lok := logicalTests[0].(*pythonparser.Logical_testContext)
		rightLt, rok := logicalTests[1].(*pythonparser.Logical_testContext)
		if lok && rok {
			left, _ := b.logicalTest(leftLt, condition).(ssa.Value)
			useLeft := func() ssa.Value { return left }
			useRight := func() ssa.Value {
				right, _ := b.logicalTest(rightLt, condition).(ssa.Value)
				if condition {
					return b.pythonCondition(right)
				}
				return right
			}
			if condition {
				useLeft = func() ssa.Value { return b.EmitConstInst(raw.OR() != nil) }
			}
			if raw.AND() != nil {
				return b.conditionalValue(left, useRight, useLeft)
			}
			if raw.OR() != nil {
				return b.conditionalValue(left, useLeft, useRight)
			}
		}
		return nil
	}

	// Check for NOT expression
	if len(logicalTests) == 1 && raw.NOT() != nil {
		ltCtx, ok := logicalTests[0].(*pythonparser.Logical_testContext)
		if ok {
			val := b.logicalTest(ltCtx, true)
			if v, ok := val.(ssa.Value); ok {
				return b.EmitUnOp(ssa.OpNot, b.pythonCondition(v))
			}
		}
		return nil
	}

	// Visit comparison if present (base case)
	if comparison := raw.Comparison(); comparison != nil {
		if comp, ok := comparison.(*pythonparser.ComparisonContext); ok {
			return b.VisitComparison(comp)
		}
	}

	return nil
}

// VisitComparison visits a comparison node.
// This handles comparison expressions (<, >, ==, etc.).
// comparison: comparison (LESS_THAN | GREATER_THAN | ...) comparison | expr
func (b *singleFileBuilder) VisitComparison(raw *pythonparser.ComparisonContext) interface{} {
	if b == nil || raw == nil || b.IsStop() {
		return nil
	}

	recoverRange := b.SetRange(raw)
	defer recoverRange()

	// Check for binary comparison expression first
	comparisons := raw.AllComparison()
	if len(comparisons) == 2 {
		// comparison OP comparison
		leftComp, lok := comparisons[0].(*pythonparser.ComparisonContext)
		rightComp, rok := comparisons[1].(*pythonparser.ComparisonContext)
		if lok && rok {
			leftVal := b.VisitComparison(leftComp)
			rightVal := b.VisitComparison(rightComp)

			var left, right ssa.Value
			if v, ok := leftVal.(ssa.Value); ok {
				left = v
			}
			if v, ok := rightVal.(ssa.Value); ok {
				right = v
			}

			if left != nil && right != nil {
				if raw.IN() != nil || raw.IS() != nil {
					var result ssa.Value
					if raw.IN() != nil {
						haystack, hk := constStringValue(right)
						needle, nk := constStringValue(left)
						if hk && nk {
							result = b.EmitConstInst(strings.Contains(haystack, needle))
						} else {
							result = b.EmitCall(b.NewCall(b.newDynamicPlaceholder("operator.contains"), []ssa.Value{right, left}))
						}
					} else {
						a, ak := ssa.ReachingConstant(left)
						c, ck := ssa.ReachingConstant(right)
						if ak && ck && (a.GetRawValue() == nil || c.GetRawValue() == nil || a.IsBoolean() || c.IsBoolean()) {
							result = b.EmitConstInst(a.GetRawValue() == nil && c.GetRawValue() == nil || a.IsBoolean() && c.IsBoolean() && a.Boolean() == c.Boolean())
						} else {
							result = b.EmitCall(b.NewCall(b.newDynamicPlaceholder("operator.is_"), []ssa.Value{left, right}))
						}
					}
					if raw.NOT() != nil {
						return b.EmitUnOp(ssa.OpNot, result)
					}
					return result
				}
				var op ssa.BinaryOpcode
				switch {
				case raw.LESS_THAN() != nil:
					op = ssa.OpLt
				case raw.GREATER_THAN() != nil:
					op = ssa.OpGt
				case raw.EQUALS() != nil:
					op = ssa.OpEq
				case raw.GT_EQ() != nil:
					op = ssa.OpGtEq
				case raw.LT_EQ() != nil:
					op = ssa.OpLtEq
				case raw.NOT_EQ_1() != nil || raw.NOT_EQ_2() != nil:
					op = ssa.OpNotEq
				default:
					return nil
				}
				if len(leftComp.AllComparison()) > 0 || len(rightComp.AllComparison()) > 0 {
					// The parser nests a chain such as a < b < c. Its outer
					// comparison must not fold the inner Boolean as an integer.
					return b.EmitBinOpWithConstantFold(op, left, right, func(*ssa.ConstInst, *ssa.ConstInst, ssa.BinaryOpcode) *ssa.ConstInst {
						return nil
					})
				}
				return b.EmitBinOp(op, left, right)
			}
		}
		return nil
	}

	// Get the expression in the comparison (base case)
	// comparison: comparison (LESS_THAN | ...) comparison | expr
	expr := raw.Expr()
	if expr == nil {
		return nil
	}

	// Type assert to concrete type
	exprCtx, ok := expr.(*pythonparser.ExprContext)
	if !ok {
		return nil
	}

	// Visit the expression
	return b.VisitExpr(exprCtx)
}

// VisitExpr visits an expr node.
// This handles arithmetic expressions and function calls.
// expr: AWAIT? atom trailer*
//
//	| <assoc = right> expr op = POWER expr
//	| op = (ADD | MINUS | NOT_OP) expr
//	| expr op = (STAR | DIV | MOD | IDIV | AT) expr
//	| expr op = (ADD | MINUS) expr
//	| expr op = (LEFT_SHIFT | RIGHT_SHIFT) expr
//	| expr op = AND_OP expr
//	| expr op = XOR expr
//	| expr op = OR_OP expr
func (b *singleFileBuilder) VisitExpr(raw *pythonparser.ExprContext) interface{} {
	if b == nil || raw == nil || b.IsStop() {
		return nil
	}

	recoverRange := b.SetRange(raw)
	defer recoverRange()

	// Check for binary expressions first
	exprs := raw.AllExpr()
	if len(exprs) == 2 {
		// Binary expression: expr op expr
		leftExpr, lok := exprs[0].(*pythonparser.ExprContext)
		rightExpr, rok := exprs[1].(*pythonparser.ExprContext)
		if lok && rok {
			leftVal := b.VisitExpr(leftExpr)
			rightVal := b.VisitExpr(rightExpr)

			var left, right ssa.Value
			if v, ok := leftVal.(ssa.Value); ok {
				left = v
			}
			if v, ok := rightVal.(ssa.Value); ok {
				right = v
			}

			if left != nil && right != nil {
				op := raw.GetOp()
				if op != nil {
					return b.emitBinaryOp(op.GetTokenType(), left, right)
				}
			}
		}
		return nil
	}

	// Check for unary expressions
	if len(exprs) == 1 {
		// Unary expression: op expr
		exprCtx, ok := exprs[0].(*pythonparser.ExprContext)
		if ok {
			val := b.VisitExpr(exprCtx)
			if v, ok := val.(ssa.Value); ok {
				op := raw.GetOp()
				if op != nil {
					return b.emitUnaryOp(op.GetTokenType(), v)
				}
			}
		}
		return nil
	}

	// Get the atom in the expression (atom trailer* case)
	atom := raw.Atom()
	if atom == nil {
		return nil
	}

	// Type assert to concrete type
	atomCtx, ok := atom.(*pythonparser.AtomContext)
	if !ok {
		return nil
	}

	// Visit the atom to get the base value
	baseValue := b.VisitAtom(atomCtx)
	if baseValue == nil {
		return nil
	}

	// Convert to ssa.Value if needed
	var obj ssa.Value
	if v, ok := baseValue.(ssa.Value); ok {
		obj = v
	} else {
		return baseValue
	}

	// Process all trailers (function calls, attribute access, etc.)
	trailers := raw.AllTrailer()
	for _, trailer := range trailers {
		if trailerCtx, ok := trailer.(*pythonparser.TrailerContext); ok {
			obj = b.VisitTrailer(trailerCtx, obj)
			if obj == nil {
				return nil
			}
		}
	}

	return obj
}

// emitBinaryOp emits a binary operation instruction.
func (b *singleFileBuilder) emitBinaryOp(opType int, left, right ssa.Value) ssa.Value {
	var op ssa.BinaryOpcode
	switch opType {
	case pythonparser.PythonParserADD:
		op = ssa.OpAdd
	case pythonparser.PythonParserMINUS:
		op = ssa.OpSub
	case pythonparser.PythonParserSTAR:
		op = ssa.OpMul
	case pythonparser.PythonParserDIV:
		op = ssa.OpDiv
	case pythonparser.PythonParserMOD:
		if text, ok := constStringValue(left); ok {
			if value := b.percentFormat(text, right); value != nil {
				return value
			}
		}
		op = ssa.OpMod
	case pythonparser.PythonParserIDIV:
		return b.EmitBinOpWithConstantFold(ssa.OpDiv, left, right, foldPythonFloorDivision)
	case pythonparser.PythonParserPOWER:
		op = ssa.OpPow
	case pythonparser.PythonParserLEFT_SHIFT:
		op = ssa.OpShl
	case pythonparser.PythonParserRIGHT_SHIFT:
		op = ssa.OpShr
	case pythonparser.PythonParserAND_OP:
		op = ssa.OpAnd
	case pythonparser.PythonParserOR_OP:
		op = ssa.OpOr
	case pythonparser.PythonParserXOR:
		op = ssa.OpXor
	default:
		return nil
	}
	return b.EmitBinOp(op, left, right)
}

// emitUnaryOp emits a unary operation instruction.
func (b *singleFileBuilder) emitUnaryOp(opType int, val ssa.Value) ssa.Value {
	var op ssa.UnaryOpcode
	switch opType {
	case pythonparser.PythonParserMINUS:
		op = ssa.OpNeg
	case pythonparser.PythonParserADD:
		op = ssa.OpPlus
	case pythonparser.PythonParserNOT_OP:
		op = ssa.OpBitwiseNot
	default:
		return nil
	}
	return b.EmitUnOp(op, val)
}

// VisitAtom visits an atom node.
// This handles basic expressions like names, literals, etc.
func (b *singleFileBuilder) VisitAtom(raw *pythonparser.AtomContext) interface{} {
	if b == nil || raw == nil || b.IsStop() {
		return nil
	}

	recoverRange := b.SetRange(raw)
	defer recoverRange()

	// Handle different types of atoms
	if name := raw.Name(); name != nil {
		if nameCtx, ok := name.(*pythonparser.NameContext); ok {
			return b.VisitName(nameCtx)
		}
	} else if num := raw.Number(); num != nil {
		if numCtx, ok := num.(*pythonparser.NumberContext); ok {
			value, _ := b.VisitNumber(numCtx).(ssa.Value)
			// A numeric atom can include its own sign. Unary expression
			// lowering handles signs before parenthesized expressions.
			if raw.MINUS() != nil && value != nil {
				return b.EmitUnOp(ssa.OpNeg, value)
			}
			return value
		}
	} else if len(raw.AllSTRING()) > 0 {
		return b.VisitString(raw)
	} else if expr := raw.Yield_expr(); expr != nil {
		return b.resumeYield(expr)
	} else if raw.NONE() != nil {
		return b.EmitConstInst(nil)
	} else if raw.OPEN_BRACKET() != nil && raw.CLOSE_BRACKET() != nil {
		// list literal: [a, b, c]
		// For now treat as slice of numbers/any
		if testlist := raw.Testlist_comp(); testlist != nil {
			if tlc, ok := testlist.(*pythonparser.Testlist_compContext); ok {
				if tlc.Comp_for() != nil {
					return b.comprehension(tlc.Comp_for(), nil, tlc.Test(0), tlc.Star_expr(0))
				}
				if tlc.Star_expr(0) != nil {
					return b.sequenceDisplay(tlc.GetChildren(), true)
				}
				elemValues := make([]ssa.Value, 0)
				for _, t := range tlc.AllTest() {
					if tc, ok := t.(*pythonparser.TestContext); ok {
						if val, ok := b.VisitTest(tc).(ssa.Value); ok {
							elemValues = append(elemValues, val)
						}
					}
				}
				return b.pythonList(elemValues)
			}
		}
		return b.pythonList(nil)
	} else if raw.OPEN_BRACE() != nil && raw.CLOSE_BRACE() != nil {
		// dict / set literal
		if dsm := raw.Dictorsetmaker(); dsm != nil {
			if dsCtx, ok := dsm.(*pythonparser.DictorsetmakerContext); ok {
				if len(dsCtx.AllCOLON()) == 0 {
					if testlist := dsCtx.Testlist_comp(); testlist != nil {
						if tlc, ok := testlist.(*pythonparser.Testlist_compContext); ok && tlc != nil && tlc.Comp_for() == nil {
							elemValues := make([]ssa.Value, 0, len(tlc.AllTest()))
							seen := make(map[string]struct{})
							for _, test := range tlc.AllTest() {
								testCtx, ok := test.(*pythonparser.TestContext)
								if !ok || testCtx == nil {
									continue
								}
								val, ok := b.VisitTest(testCtx).(ssa.Value)
								if !ok || val == nil {
									continue
								}
								sortKey := staticValueSortKey(val)
								if _, exists := seen[sortKey]; exists {
									continue
								}
								seen[sortKey] = struct{}{}
								elemValues = append(elemValues, val)
							}
							sort.Slice(elemValues, func(i, j int) bool {
								return staticValueSortKey(elemValues[i]) < staticValueSortKey(elemValues[j])
							})
							return b.buildSliceValueFromValues(elemValues)
						}
						if tlc, ok := testlist.(*pythonparser.Testlist_compContext); ok && tlc != nil && tlc.Comp_for() != nil {
							items := b.comprehension(tlc.Comp_for(), nil, tlc.Test(0), tlc.Star_expr(0))
							if values, ok := b.extractStaticSequenceValues(items); ok {
								seen := make(map[string]struct{})
								filtered := make([]ssa.Value, 0, len(values))
								for _, value := range values {
									signature := staticValueSortKey(value)
									if _, exists := seen[signature]; exists {
										continue
									}
									seen[signature] = struct{}{}
									filtered = append(filtered, value)
								}
								sort.Slice(filtered, func(i, j int) bool {
									return staticValueSortKey(filtered[i]) < staticValueSortKey(filtered[j])
								})
								return b.buildSliceValueFromValues(filtered)
							}
							return items
						}
					}
				}
				if dsCtx.Comp_for() != nil && len(dsCtx.AllCOLON()) > 0 {
					return b.comprehension(dsCtx.Comp_for(), dsCtx.Test(0), dsCtx.Test(1), nil)
				}
				tests := dsCtx.AllTest()
				if len(tests) >= 2 && len(dsCtx.AllCOLON()) > 0 {
					keyValues := make([]ssa.Value, 0, len(tests)/2)
					literalEntries := make([]struct {
						key ssa.Value
						val ssa.Value
					}, 0, len(tests)/2)
					for i := 0; i+1 < len(tests); i += 2 {
						keyTest, valTest := tests[i], tests[i+1]
						keyValRaw := b.VisitTest(keyTest.(*pythonparser.TestContext))
						valValRaw := b.VisitTest(valTest.(*pythonparser.TestContext))
						keyVal, kok := keyValRaw.(ssa.Value)
						valVal, vok := valValRaw.(ssa.Value)
						if !kok || !vok {
							continue
						}
						keyValues = append(keyValues, keyVal)
						literalEntries = append(literalEntries, struct {
							key ssa.Value
							val ssa.Value
						}{
							key: keyVal,
							val: valVal,
						})
					}
					mapType := ssa.NewMapType(inferLiteralMapKeyType(keyValues), ssa.CreateAnyType())
					dict := b.EmitMakeBuildWithType(mapType, nil, nil)
					for _, entry := range literalEntries {
						member := b.CreateMemberCallVariable(dict, entry.key)
						b.AssignVariable(member, entry.val)
					}
					return dict
				}
			}
		}
		// fallback empty map
		return b.EmitMakeBuildWithType(ssa.NewMapType(ssa.CreateAnyType(), ssa.CreateAnyType()), nil, nil)
	} else if raw.OPEN_PAREN() != nil && raw.CLOSE_PAREN() != nil {
		// tuple literal -> treat as immutable slice
		values := make([]ssa.Value, 0)
		if testlist := raw.Testlist_comp(); testlist != nil {
			if tlc, ok := testlist.(*pythonparser.Testlist_compContext); ok {
				if tlc.Star_expr(0) != nil {
					return b.sequenceDisplay(tlc.GetChildren(), false)
				}
				tests := tlc.AllTest()
				if len(tests) == 1 && len(tlc.AllCOMMA()) == 0 && tlc.Comp_for() == nil {
					if group, ok := tests[0].(*pythonparser.TestContext); ok {
						return b.VisitTest(group)
					}
				}
				for _, t := range tests {
					if tc, ok := t.(*pythonparser.TestContext); ok {
						if val, ok := b.VisitTest(tc).(ssa.Value); ok {
							values = append(values, val)
						}
					}
				}
			}
		}
		elemType := ssa.CreateAnyType()
		if len(values) > 0 {
			if c, ok := values[0].(*ssa.ConstInst); ok && c.IsInteger() {
				elemType = ssa.CreateNumberType()
			}
		}
		tupleType := ssa.NewSliceType(elemType)
		tupleVal := b.EmitMakeBuildWithType(tupleType, b.EmitConstInst(int64(len(values))), b.EmitConstInst(int64(len(values))))
		for idx, val := range values {
			idxConst := b.EmitConstInst(int64(idx))
			member := b.CreateMemberCallVariable(tupleVal, idxConst)
			b.AssignVariable(member, val)
		}
		return tupleVal
	}

	// Check for True/False via NAME tokens
	if name := raw.Name(); name != nil {
		if nameCtx, ok := name.(*pythonparser.NameContext); ok {
			if nameCtx.TRUE() != nil {
				return b.EmitConstInst(true)
			} else if nameCtx.FALSE() != nil {
				return b.EmitConstInst(false)
			}
		}
	}

	return nil
}

// VisitName visits a name node.
// This handles variable names and builtins.
func (b *singleFileBuilder) VisitName(raw *pythonparser.NameContext) interface{} {
	if b == nil || raw == nil || b.IsStop() {
		return nil
	}

	recoverRange := b.SetRange(raw)
	defer recoverRange()

	name := raw.GetText()
	if local := b.comprehensionNames[name]; local != "" {
		return b.ReadValue(local)
	}
	if name == "" {
		return nil
	}

	// Handle special names
	switch name {
	case "True":
		return b.EmitConstInst(true)
	case "False":
		return b.EmitConstInst(false)
	case "None":
		return b.EmitConstInst(nil)
	case "super":
		// Return a super proxy value; actual super() call is handled in VisitArguments
		return b.emitSuperValue()
	}

	// Try to read as constant first
	if constVal, ok := b.ReadConst(name); ok {
		return constVal
	}

	// Prefer values already visible in the current function/scope before checking
	// imports, so local variables continue to shadow imported names.
	if varVal := b.PeekValueInThisFunction(name); varVal != nil {
		return resolvePythonCapturedImport(varVal)
	}
	if modExport := b.readVirtualModuleExport(name); modExport != nil {
		return modExport
	}
	if importValue, ok := b.GetProgram().ReadImportValue(name); ok {
		return importValue
	}
	if importType, ok := b.GetProgram().ReadImportType(name); ok {
		if blueprint, ok := ssa.ToBluePrintType(importType); ok {
			return blueprint.Container()
		}
	}
	if wildcardValue := b.resolveWildcardImportName(name); wildcardValue != nil {
		return wildcardValue
	}
	switch name {
	case "getattr", "setattr", "len", "isinstance", "issubclass", "bool", "bytes", "dict", "float", "int", "list", "object", "set", "str", "tuple", "type":
		// Builtin types and type predicates are available even when the
		// caller has no binding for them. Preserve a real shadowing binding.
		if value := b.PeekValue(name); value != nil {
			return value
		}
		return b.EmitUndefined(name)
	}
	// Fall back to the original full lookup path for closure/freevalue resolution,
	// externs, and undefined placeholders.
	if varVal := b.ReadValue(name); varVal != nil {
		return resolvePythonCapturedImport(varVal)
	}

	// Variable doesn't exist yet, emit undefined
	return b.EmitUndefined(name)
}

// emitSuperValue emits a value representing the super() proxy.
// super() in Python returns a proxy to the parent class; we model it as an undefined
// with a special tag so callers can recognize it if needed.
func (b *singleFileBuilder) emitSuperValue() ssa.Value {
	return b.EmitUndefined("super")
}

// VisitNumber visits a number node.
// This handles numeric literals.
func (b *singleFileBuilder) VisitNumber(raw *pythonparser.NumberContext) interface{} {
	if b == nil || raw == nil || b.IsStop() {
		return nil
	}

	recoverRange := b.SetRange(raw)
	defer recoverRange()

	// Handle integer
	if integer := raw.Integer(); integer != nil {
		if intCtx, ok := integer.(*pythonparser.IntegerContext); ok {
			return b.VisitInteger(intCtx)
		}
	}

	// Handle float
	if floatToken := raw.FLOAT_NUMBER(); floatToken != nil {
		text := strings.ReplaceAll(floatToken.GetText(), "_", "")
		if val, err := strconv.ParseFloat(text, 64); err == nil {
			return b.EmitConstInst(val)
		}
	}

	// Handle imaginary number: Python "3j" / "2.5J" is a complex literal whose
	// real part is 0. SSA consts have no complex kind (NumberType covers int /
	// float / complex), so parse the magnitude and keep the number type —
	// downstream arithmetic and type checks still see a valid number.
	if imagToken := raw.IMAG_NUMBER(); imagToken != nil {
		text := strings.TrimRight(strings.TrimSpace(imagToken.GetText()), "jJ")
		if magnitude, err := strconv.ParseFloat(strings.ReplaceAll(text, "_", ""), 64); err == nil {
			return b.EmitConstInstPlaceholder(magnitude)
		}
	}

	return b.EmitUndefined(raw.GetText())
}

// VisitInteger visits an integer node.
func (b *singleFileBuilder) VisitInteger(raw *pythonparser.IntegerContext) interface{} {
	if b == nil || raw == nil || b.IsStop() {
		return nil
	}

	recoverRange := b.SetRange(raw)
	defer recoverRange()

	text := strings.ReplaceAll(raw.GetText(), "_", "")
	if value, err := strconv.ParseInt(text, 0, 64); err == nil {
		return b.EmitConstInst(value)
	}
	// Python integers can exceed the signed range available in this IR.
	return b.EmitUndefined(raw.GetText())
}

// VisitString visits a string literal.
func (b *singleFileBuilder) VisitString(raw *pythonparser.AtomContext) interface{} {
	if b == nil || raw == nil || b.IsStop() {
		return nil
	}

	recoverRange := b.SetRange(raw)
	defer recoverRange()

	var result ssa.Value
	for _, node := range raw.AllSTRING() {
		part := b.stringLiteral(node.GetSymbol())
		if result == nil {
			result = part
		} else {
			result = b.EmitBinOp(ssa.OpAdd, result, part)
		}
	}
	return result
}

// VisitTrailer visits a trailer node.
// trailer: DOT name arguments? | arguments
// This handles function calls and attribute access.
func (b *singleFileBuilder) VisitTrailer(raw *pythonparser.TrailerContext, obj ssa.Value) ssa.Value {
	if b == nil || raw == nil || b.IsStop() || obj == nil {
		return nil
	}

	recoverRange := b.SetRange(raw)
	defer recoverRange()

	// DOT name (with optional call)
	if name := raw.Name(); name != nil {
		if nameCtx, ok := name.(*pythonparser.NameContext); ok {
			attrName := nameCtx.GetText()
			if args, ok := raw.Arguments().(*pythonparser.ArgumentsContext); ok && args.OPEN_BRACKET() != nil {
				member := b.ReadMemberCallValue(b.ensureDynamicObjectType(obj), b.EmitConstInst(attrName))
				return b.VisitArguments(args, member)
			}
			if method := b.instanceMethod(obj, attrName); method != nil {
				if args, ok := raw.Arguments().(*pythonparser.ArgumentsContext); ok {
					return b.VisitArguments(args, method)
				}
				return method
			}
			if arguments := raw.Arguments(); arguments != nil {
				if argCtx, ok := arguments.(*pythonparser.ArgumentsContext); ok {
					if value, handled := b.builtinMethod(obj, attrName, argCtx); handled {
						return value
					}
					if argCtx.Arglist() == nil && obj.GetType() != nil && obj.GetType().GetTypeKind() == ssa.MapTypeKind {
						switch attrName {
						case "keys":
							if keys, ok := b.extractStaticMapKeys(obj); ok {
								return b.buildSliceValueFromValues(keys)
							}
						case "values":
							if keys, ok := b.extractStaticMapKeys(obj); ok {
								values := make([]ssa.Value, 0, len(keys))
								for _, key := range keys {
									value := b.ReadMemberCallValue(obj, key)
									if value == nil {
										value = b.EmitUndefined("dict_value")
									}
									values = append(values, value)
								}
								return b.buildSliceValueFromValues(values)
							}
						case "items":
							if keys, ok := b.extractStaticMapKeys(obj); ok {
								pairs := make([]ssa.Value, 0, len(keys))
								for _, key := range keys {
									value := b.ReadMemberCallValue(obj, key)
									if value == nil {
										value = b.EmitUndefined("dict_item")
									}
									pairs = append(pairs, b.buildSliceValueFromValues([]ssa.Value{key, value}))
								}
								return b.buildSliceValueFromValues(pairs)
							}
						}
					}

				}
			}
			if obj.GetType() != nil {
				switch obj.GetType().GetTypeKind() {
				case ssa.StringTypeKind, ssa.BytesTypeKind:
					syntheticName := "string." + attrName
					if obj.GetType().GetTypeKind() == ssa.BytesTypeKind {
						syntheticName = "bytes." + attrName
					}
					if arguments := raw.Arguments(); arguments != nil {
						if argCtx, ok := arguments.(*pythonparser.ArgumentsContext); ok {
							args := b.VisitArglist(argCtx.Arglist())
							return b.EmitCall(b.NewCall(b.newDynamicPlaceholder(syntheticName), append([]ssa.Value{obj}, args...)))
						}
					}
					return b.newDynamicPlaceholder(syntheticName)
				}
			}
			syntheticName := attrName
			if objName := obj.GetName(); objName != "" {
				syntheticName = objName + "." + attrName
			}
			if obj.GetType() != nil {
				switch obj.GetType().GetTypeKind() {
				case ssa.SliceTypeKind, ssa.TupleTypeKind:
					if arguments := raw.Arguments(); arguments != nil {
						if argCtx, ok := arguments.(*pythonparser.ArgumentsContext); ok {
							return b.VisitArguments(argCtx, b.newDynamicPlaceholder(syntheticName))
						}
					}
					return b.newDynamicPlaceholder(syntheticName)
				}
			}
			memberKey := b.EmitConstInst(attrName)
			if obj.GetType() != nil && obj.GetType().GetTypeKind() == ssa.FunctionTypeKind {
				if stored := b.ReadValue(syntheticName); stored != nil {
					return b.ensureDynamicValueType(stored)
				}
				if arguments := raw.Arguments(); arguments != nil {
					if argCtx, ok := arguments.(*pythonparser.ArgumentsContext); ok {
						return b.VisitArguments(argCtx, b.newDynamicPlaceholder(syntheticName))
					}
				}
				return b.newDynamicPlaceholder(syntheticName)
			}
			if arguments := raw.Arguments(); arguments != nil {
				if argCtx, ok := arguments.(*pythonparser.ArgumentsContext); ok {
					if obj.GetType() != nil && obj.GetType().GetTypeKind() == ssa.ClassBluePrintTypeKind {
						if blueprint, ok := ssa.ToBluePrintType(obj.GetType()); ok && !b.hasBlueprintMemberOrMethod(blueprint, attrName) {
							return b.VisitArguments(argCtx, b.newDynamicPlaceholder(syntheticName))
						}
						b.ensureBlueprintCallableMember(obj, attrName)
						obj = b.ensureDynamicObjectType(obj)
						methodVal := b.ensureDynamicValueType(b.ReadMemberCallMethod(obj, memberKey))
						return b.VisitArguments(argCtx, methodVal)
					}
					if b.shouldUseDynamicMemberFallback(obj) {
						// ph := b.newDynamicPlaceholder(syntheticName)
						// ssa.SetMemberCallRelationship(obj, memberKey, ph)
						ph := b.ReadMemberCallValue(obj, memberKey)
						return b.VisitArguments(argCtx, ph)
					}
					obj = b.ensureDynamicObjectType(obj)
					methodVal := b.ensureDynamicValueType(b.ReadMemberCallMethod(obj, memberKey))
					return b.VisitArguments(argCtx, methodVal)
				}
			}
			if obj.GetType() != nil && obj.GetType().GetTypeKind() == ssa.ClassBluePrintTypeKind {
				b.ensureBlueprintMember(obj, attrName)
				obj = b.ensureDynamicObjectType(obj)
				return b.ensureDynamicValueType(b.ReadMemberCallValue(obj, memberKey))
			}
			if b.shouldUseDynamicMemberFallback(obj) {
				// ph := b.newDynamicPlaceholder(syntheticName)
				// ssa.SetMemberCallRelationship(obj, memberKey, ph)
				ph := b.ReadMemberCallValue(obj, memberKey)
				return b.ensureDynamicValueType(ph)
			}
			obj = b.ensureDynamicObjectType(obj)
			return b.ensureDynamicValueType(b.ReadMemberCallValue(obj, memberKey))
		}
	}

	// Function call with arguments directly
	if arguments := raw.Arguments(); arguments != nil {
		if argCtx, ok := arguments.(*pythonparser.ArgumentsContext); ok {
			return b.VisitArguments(argCtx, obj)
		}
	}

	return obj
}

// VisitArguments visits an arguments node.
// arguments: OPEN_PAREN arglist? CLOSE_PAREN | OPEN_BRACKET subscriptlist CLOSE_BRACKET
// This handles function call arguments.
func (b *singleFileBuilder) VisitArguments(raw *pythonparser.ArgumentsContext, obj ssa.Value) ssa.Value {
	if b == nil || raw == nil || b.IsStop() || obj == nil {
		return nil
	}

	recoverRange := b.SetRange(raw)
	defer recoverRange()

	// Subscript form: obj[...]
	if raw.OPEN_BRACKET() != nil || raw.Subscriptlist() != nil {
		if sl, ok := raw.Subscriptlist().(*pythonparser.SubscriptlistContext); ok && sl != nil {
			subs := sl.AllSubscript()
			if len(subs) > 0 {
				if sub, ok := subs[0].(*pythonparser.SubscriptContext); ok {
					if sub.COLON() != nil {
						return b.pythonSlice(obj, sub)
					}
					if test := sub.Test(0); test != nil {
						if testCtx, ok := test.(*pythonparser.TestContext); ok {
							if idxVal, ok := b.VisitTest(testCtx).(ssa.Value); ok {
								if value := b.literalIndex(obj, idxVal); value != nil {
									return value
								}
								if obj.GetType() != nil {
									switch obj.GetType().GetTypeKind() {
									case ssa.SliceTypeKind, ssa.TupleTypeKind:
										if idxVal.GetType() != nil && idxVal.GetType().GetTypeKind() == ssa.StringTypeKind {
											syntheticName := obj.GetName()
											if syntheticName == "" {
												syntheticName = "item"
											}
											return b.newDynamicPlaceholder(syntheticName + "[" + idxVal.String() + "]")
										}
									}
								}
								return b.readPythonSubscript(obj, idxVal)
							}
						}
					}
				}
			}
		}
		return obj
	}

	actual := b.callArguments(raw.Arglist())
	args := actual.values()
	if obj.GetOpcode() == ssa.SSAOpcodeUndefined && obj.GetName() == "len" && len(args) == 1 {
		if text, ok := constStringValue(args[0]); ok {
			return b.EmitConstInst(int64(utf8.RuneCountInString(text)))
		}
		if seq, ok := ssa.ToMake(args[0]); ok {
			if size := b.PeekValueInThisFunction(listLengthName(args[0])); size != nil {
				return size
			}
			if typ := seq.GetType(); typ != nil && typ.GetTypeKind() == ssa.SliceTypeKind && seq.Len > 0 {
				if size, ok := seq.GetValueById(seq.Len); ok {
					return size
				}
			}
		}
	}
	if obj.GetOpcode() == ssa.SSAOpcodeUndefined && len(args) >= 2 {
		if attr, known := constStringValue(args[1]); known {
			switch {
			case obj.GetName() == "getattr" && (len(args) == 2 || len(args) == 3):
				if v := b.ReadMemberCallValueByName(args[0], attr); v != nil {
					return v
				}
				if method := b.instanceMethod(args[0], attr); method != nil {
					return method
				}
				if len(args) == 2 {
					return b.ReadMemberCallValue(b.ensureDynamicObjectType(args[0]), args[1])
				}
			case obj.GetName() == "setattr" && len(args) == 3:
				b.ensureBlueprintMember(args[0], attr)
				b.AssignVariable(b.CreateMemberCallVariable(b.ensureDynamicObjectType(args[0]), args[1]), args[2])
				return b.EmitConstInstNil()
			}
		}
	}
	if obj.GetOpcode() == ssa.SSAOpcodeUndefined && obj.GetName() == "isinstance" && len(args) == 2 {
		if value := b.constantInstanceCheck(args[0], args[1]); value != nil {
			return value
		}
	}

	// hasattr(self, "__setup__") is a common Python guard before dynamic method
	// dispatch. Register the guarded member on blueprint-backed receivers so later
	// intra-project calls don't fail purely on missing compile-time class metadata.
	if obj.GetName() == "hasattr" && len(args) == 2 {
		if attrName, ok := constStringValue(args[1]); ok {
			if strings.HasPrefix(attrName, "__") && strings.HasSuffix(attrName, "__") {
				b.ensureBlueprintCallableMember(args[0], attrName)
			} else {
				b.ensureBlueprintMember(args[0], attrName)
			}
		}
	}

	// Allocate at the call site so initializer writes and subsequent method
	// reads refer to the same instance.
	classValue := obj
	if captured, ok := ssa.ToFreeValue(obj); ok {
		if value := captured.GetDefault(); value != nil {
			classValue = value
		}
	}
	if blueprint, ok := ssa.ToBluePrintType(classValue.GetType()); ok && classValue == blueprint.Container() {
		b.ensureBlueprintConstructorSlot(blueprint)
		instance := b.EmitMakeWithoutType(nil, nil)
		if utils.IsNil(instance) {
			return nil
		}
		instance.SetType(blueprint)
		ctor := blueprint.GetMagicMethod(ssa.Constructor, b.FunctionBuilder)
		if ctor != nil {
			init := b.boundCall(ctor, actual, instance)
			if call, ok := ssa.ToCall(b.EmitCall(init)); ok {
				// The instance escapes through the value returned below. Its
				// field writes already have individual data edges.
				call.BindInput(ssa.ProjectedReceiverBinding, instance)
			}
		}
		return instance
	}

	for i, a := range actual {
		actual[i].value = b.normalizePythonCallArgument(a.value)
	}
	call := b.boundCall(obj, actual, nil)
	b.bindConfigParserOption(obj, actual, call)
	b.bindIOBuffer(obj, actual, call)
	result := b.ensureDynamicValueType(b.EmitCall(call))
	b.applyIOBufferEffects(obj, actual, call)
	if result == nil {
		return nil
	}
	if !isReadOnlyExtern(obj) {
		for _, arg := range args {
			// A local Python helper may mutate a list through a parameter method.
			// Those calls do not update the caller's synthetic length or index
			// facts, so known functions need the same invalidation as opaque calls.
			// A temporary list literal has no alias to invalidate after the call.
			// Rewriting its members would make the call appear to receive its own effects.
			if arg.GetLastVariable() != nil {
				b.invalidateListFacts(arg, result, 0)
			}
		}
	}
	return result
}

func isReadOnlyExtern(value ssa.Value) bool {
	if !value.IsExtern() || value.GetProgram() == nil {
		return false
	}
	_, readOnly := value.GetProgram().ExternInstance[value.GetName()].(ssa.ExternWithReadOnlyArguments)
	return readOnly
}

// VisitArglist visits an arglist node.
// arglist: argument (COMMA argument)* COMMA?
func (b *singleFileBuilder) VisitArglist(raw pythonparser.IArglistContext) []ssa.Value {
	if b == nil || raw == nil || b.IsStop() {
		return nil
	}

	recoverRange := b.SetRange(raw)
	defer recoverRange()

	arglist, ok := raw.(*pythonparser.ArglistContext)
	if !ok || arglist == nil {
		return nil
	}

	var args []ssa.Value
	for _, argument := range arglist.AllArgument() {
		if argCtx, ok := argument.(*pythonparser.ArgumentContext); ok {
			if argValue := b.VisitArgument(argCtx); argValue != nil {
				if v, ok := argValue.(ssa.Value); ok {
					args = append(args, v)
				}
			}
		}
	}

	return args
}

// VisitArgument visits an argument node.
// argument: test (comp_for | ASSIGN test)? | (POWER | STAR) test
func (b *singleFileBuilder) VisitArgument(raw *pythonparser.ArgumentContext) interface{} {
	if b == nil || raw == nil || b.IsStop() {
		return nil
	}

	recoverRange := b.SetRange(raw)
	defer recoverRange()

	// Handle keyword argument: name=value
	// Test(0) is the key (identifier), Test(1) is the value expression.
	// For SSA dataflow purposes we care about the value flowing into the function,
	// not the key name, so we visit and return the value (Test(1)).
	if raw.ASSIGN() != nil {
		tests := raw.AllTest()
		if len(tests) >= 2 {
			if valCtx, ok := tests[1].(*pythonparser.TestContext); ok {
				return b.VisitTest(valCtx)
			}
		}
		return nil
	}

	// Handle positional argument: test
	if test := raw.Test(0); test != nil {
		if testCtx, ok := test.(*pythonparser.TestContext); ok {
			return b.VisitTest(testCtx)
		}
	}

	return nil
}
