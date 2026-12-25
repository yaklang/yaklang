package swift2ssa

import (
	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa"
	swiftparser "github.com/yaklang/yaklang/common/yak/swift/parser"
)

func (b *swiftBuilder) buildCodeBlock(cb *swiftparser.CodeBlockContext) ssa.Value {
	if cb == nil {
		return nil
	}
	var last ssa.Value
	for _, raw := range cb.AllBlockItem() {
		if b.IsStop() {
			break
		}
		last = b.buildBlockItemValue(raw)
	}
	return last
}

func (b *swiftBuilder) buildBlockItemValue(raw swiftparser.IBlockItemContext) ssa.Value {
	item, ok := raw.(*swiftparser.BlockItemContext)
	if !ok || item == nil {
		return nil
	}
	if d := item.Declaration(); d != nil {
		b.buildDeclarationWithOwner(d, nil)
		return nil
	}
	if st := item.Statement(); st != nil {
		return b.buildStatementValue(st)
	}
	return nil
}

func (b *swiftBuilder) buildStatement(raw swiftparser.IStatementContext) {
	b.buildStatementValue(raw)
}

func (b *swiftBuilder) buildStatementValue(raw swiftparser.IStatementContext) ssa.Value {
	st, ok := raw.(*swiftparser.StatementContext)
	if !ok || st == nil {
		return nil
	}
	switch {
	case st.IfStatement() != nil:
		if c, ok := st.IfStatement().(*swiftparser.IfStatementContext); ok && c != nil {
			b.buildIfStatement(c)
		}
	case st.GuardStatement() != nil:
		if c, ok := st.GuardStatement().(*swiftparser.GuardStatementContext); ok && c != nil {
			b.buildGuardStatement(c)
		}
	case st.WhileStatement() != nil:
		if c, ok := st.WhileStatement().(*swiftparser.WhileStatementContext); ok && c != nil {
			b.buildWhileStatement(c)
		}
	case st.RepeatWhileStatement() != nil:
		if c, ok := st.RepeatWhileStatement().(*swiftparser.RepeatWhileStatementContext); ok && c != nil {
			b.buildRepeatWhileStatement(c)
		}
	case st.ForInStatement() != nil:
		if c, ok := st.ForInStatement().(*swiftparser.ForInStatementContext); ok && c != nil {
			b.buildForInStatement(c)
		}
	case st.SwitchStatement() != nil:
		if c, ok := st.SwitchStatement().(*swiftparser.SwitchStatementContext); ok && c != nil {
			b.buildSwitchStatement(c)
		}
	case st.DoStatement() != nil:
		if c, ok := st.DoStatement().(*swiftparser.DoStatementContext); ok && c != nil {
			b.buildDoStatement(c)
		}
	case st.DeferStatement() != nil:
		if c, ok := st.DeferStatement().(*swiftparser.DeferStatementContext); ok && c != nil && c.CodeBlock() != nil {
			if cb, ok := c.CodeBlock().(*swiftparser.CodeBlockContext); ok {
				fn := b.newClosureFunction()
				if fn != nil {
					b.withClosure(fn, func() ssa.Value {
						b.buildCodeBlock(cb)
						return nil
					})
					call := b.NewCall(fn, nil)
					if call != nil {
						b.EmitDefer(call)
					}
				}
			}
		}
	case st.ReturnStatement() != nil:
		if c, ok := st.ReturnStatement().(*swiftparser.ReturnStatementContext); ok && c != nil {
			var vals []ssa.Value
			if c.Expression() != nil {
				if v := b.buildExpression(c.Expression()); !utils.IsNil(v) {
					vals = append(vals, v)
				}
			}
			b.EmitReturn(vals)
		}
	case st.ThrowStatement() != nil:
		if c, ok := st.ThrowStatement().(*swiftparser.ThrowStatementContext); ok && c != nil {
			var v ssa.Value
			if c.Expression() != nil {
				v = b.buildExpression(c.Expression())
			}
			if v == nil {
				v = b.EmitConstInstNil()
			}
			b.EmitTerminatingPanic(v)
		}
	case st.BreakStatement() != nil:
		b.Break()
	case st.ContinueStatement() != nil:
		b.Continue()
	case st.FallthroughStatement() != nil:
		if f, ok := st.FallthroughStatement().(*swiftparser.FallthroughStatementContext); ok && f != nil {
			b.Fallthrough()
		}
	case st.LabeledStatement() != nil:
		if c, ok := st.LabeledStatement().(*swiftparser.LabeledStatementContext); ok && c != nil && c.Statement() != nil {
			return b.buildStatementValue(c.Statement())
		}
	case st.ExpressionStatement() != nil:
		if c, ok := st.ExpressionStatement().(*swiftparser.ExpressionStatementContext); ok && c != nil && c.Expression() != nil {
			return b.buildExpression(c.Expression())
		}
	}
	return nil
}

func (b *swiftBuilder) buildIfStatement(c *swiftparser.IfStatementContext) {
	if c == nil {
		return
	}
	b.buildIfClause(c.ConditionList(), c.CodeBlock(), c.ElseClause(), nil)
}

func (b *swiftBuilder) buildIfClause(condList swiftparser.IConditionListContext, thenBlock swiftparser.ICodeBlockContext, elseClause swiftparser.IElseClauseContext, onBranch func(ssa.Value)) {
	cond := b.evalConditionList(condList)
	if cond == nil {
		cond = b.EmitConstInst(true)
	}
	ib := b.CreateIfBuilder()
	ib.SetCondition(func() ssa.Value { return cond }, func() {
		if thenBlock != nil {
			var v ssa.Value
			if cb, ok := thenBlock.(*swiftparser.CodeBlockContext); ok {
				v = b.buildCodeBlock(cb)
			}
			if onBranch != nil {
				onBranch(v)
			}
		} else if onBranch != nil {
			onBranch(b.EmitConstInstNil())
		}
	})
	if elseClause != nil {
		if ec, ok := elseClause.(*swiftparser.ElseClauseContext); ok && ec != nil {
			ib.SetElse(func() {
				if ec.IfStatement() != nil {
					if nested, ok := ec.IfStatement().(*swiftparser.IfStatementContext); ok && nested != nil {
						b.buildIfClause(nested.ConditionList(), nested.CodeBlock(), nested.ElseClause(), onBranch)
					}
					return
				}
				if ec.CodeBlock() != nil {
					if cb, ok := ec.CodeBlock().(*swiftparser.CodeBlockContext); ok {
						v := b.buildCodeBlock(cb)
						if onBranch != nil {
							onBranch(v)
						}
					}
				} else if onBranch != nil {
					onBranch(b.EmitConstInstNil())
				}
			})
		}
	}
	ib.Build()
}

func (b *swiftBuilder) buildGuardStatement(c *swiftparser.GuardStatementContext) {
	if c == nil {
		return
	}
	cond := b.evalConditionList(c.ConditionList())
	if cond == nil {
		cond = b.EmitConstInst(true)
	}
	ib := b.CreateIfBuilder()
	ib.SetCondition(func() ssa.Value { return cond }, func() {})
	ib.SetElse(func() {
		if c.CodeBlock() != nil {
			if cb, ok := c.CodeBlock().(*swiftparser.CodeBlockContext); ok {
				b.buildCodeBlock(cb)
			}
		}
	})
	ib.Build()
}

func (b *swiftBuilder) buildWhileStatement(c *swiftparser.WhileStatementContext) {
	if c == nil {
		return
	}
	loop := b.CreateLoopBuilder()
	loop.SetCondition(func() ssa.Value {
		v := b.evalConditionList(c.ConditionList())
		if v == nil {
			v = b.EmitConstInst(false)
		}
		return v
	})
	loop.SetBody(func() {
		if c.CodeBlock() != nil {
			if cb, ok := c.CodeBlock().(*swiftparser.CodeBlockContext); ok {
				b.buildCodeBlock(cb)
			}
		}
	})
	loop.Finish()
}

func (b *swiftBuilder) buildRepeatWhileStatement(c *swiftparser.RepeatWhileStatementContext) {
	if c == nil {
		return
	}
	loop := b.CreateLoopBuilder()
	loop.SetPostTest(true)
	loop.SetCondition(func() ssa.Value {
		if c.Expression() == nil {
			return b.EmitConstInst(false)
		}
		v := b.buildExpression(c.Expression())
		if v == nil {
			v = b.EmitConstInst(false)
		}
		return v
	})
	loop.SetBody(func() {
		if c.CodeBlock() != nil {
			if cb, ok := c.CodeBlock().(*swiftparser.CodeBlockContext); ok {
				b.buildCodeBlock(cb)
			}
		}
	})
	loop.Finish()
}

func (b *swiftBuilder) buildForInStatement(c *swiftparser.ForInStatementContext) {
	if c == nil {
		return
	}
	iterable := b.buildExpression(c.Expression())
	if iterable == nil {
		iterable = b.EmitConstInstNil()
	}
	pat := c.Pattern()
	name := patternName(pat)
	loop := b.CreateLoopBuilder()
	if name != "" && name != "_" && isSimpleIdentifierPattern(pat) {
		if first, last, inclusive, ok := b.rangeBounds(c.Expression()); ok {
			loop.SetIntegerRange(name, first, last, inclusive)
		} else {
			loop.SetIterator(name, iterable)
			b.localNames[name] = true
		}
	} else {
		tmp := swiftTempName("foritem")
		if first, last, inclusive, ok := b.rangeBounds(c.Expression()); ok && name != "" && name != "_" {
			// Preserve the binding pattern while using the integer-range
			// iterator when the pattern is still a plain identifier.
			loop.SetIntegerRange(name, first, last, inclusive)
		} else {
			loop.SetIterator(tmp, iterable)
			b.localNames[tmp] = true
		}
		loop.SetBody(func() {
			if c.Pattern() != nil {
				b.bindPatternValue(c.Pattern(), b.ReadValue(tmp))
			}
			b.buildForBody(c)
		})
		loop.Finish()
		return
	}
	loop.SetBody(func() {
		b.buildForBody(c)
	})
	loop.Finish()
}

func (b *swiftBuilder) buildForBody(c *swiftparser.ForInStatementContext) {
	if c == nil {
		return
	}
	if c.WhereExpressionClause() != nil {
		if wc, ok := c.WhereExpressionClause().(*swiftparser.WhereExpressionClauseContext); ok && wc != nil && wc.Expression() != nil {
			cond := b.buildExpression(wc.Expression())
			if cond != nil {
				ib := b.CreateIfBuilder()
				ib.SetCondition(func() ssa.Value { return cond }, func() {
					if c.CodeBlock() != nil {
						if cb, ok := c.CodeBlock().(*swiftparser.CodeBlockContext); ok {
							b.buildCodeBlock(cb)
						}
					}
				})
				ib.Build()
				return
			}
		}
	}
	if c.CodeBlock() != nil {
		if cb, ok := c.CodeBlock().(*swiftparser.CodeBlockContext); ok {
			b.buildCodeBlock(cb)
		}
	}
}

func isSimpleIdentifierPattern(raw swiftparser.IPatternContext) bool {
	p, ok := raw.(*swiftparser.PatternContext)
	if !ok || p == nil || p.PrimaryPattern() == nil {
		return false
	}
	primary, ok := p.PrimaryPattern().(*swiftparser.PrimaryPatternContext)
	if !ok || primary == nil {
		return false
	}
	return primary.PatternIdentifier() != nil && primary.TuplePattern() == nil && primary.EnumCasePattern() == nil
}

func (b *swiftBuilder) rangeBounds(raw swiftparser.IExpressionContext) (ssa.Value, ssa.Value, bool, bool) {
	if raw == nil {
		return nil, nil, false, false
	}
	var unwrap func(antlr.Tree) *swiftparser.RangeExpressionContext
	unwrap = func(t antlr.Tree) *swiftparser.RangeExpressionContext {
		if t == nil {
			return nil
		}
		if r, ok := t.(*swiftparser.RangeExpressionContext); ok {
			return r
		}
		prc, ok := t.(antlr.ParserRuleContext)
		if !ok || prc == nil {
			return nil
		}
		var child antlr.Tree
		count := 0
		for i := 0; i < prc.GetChildCount(); i++ {
			ch := prc.GetChild(i)
			if _, terminal := ch.(antlr.TerminalNode); terminal {
				continue
			}
			child = ch
			count++
		}
		if count == 1 {
			return unwrap(child)
		}
		return nil
	}
	re := unwrap(raw)
	if re == nil || len(re.AllBitwiseExpression()) != 2 {
		return nil, nil, false, false
	}
	left := b.evalExpressionTree(re.BitwiseExpression(0))
	right := b.evalExpressionTree(re.BitwiseExpression(1))
	if left == nil || right == nil {
		return nil, nil, false, false
	}
	inclusive := len(re.AllDOTDOTDOT()) > 0
	return left, right, inclusive, true
}

func (b *swiftBuilder) buildSwitchStatement(c *swiftparser.SwitchStatementContext) {
	if c == nil {
		return
	}
	subject := b.buildExpression(c.Expression())
	if subject == nil {
		subject = b.EmitConstInstNil()
	}
	b.buildSwitchCases(subject, c.AllSwitchCase(), nil)
}

func (b *swiftBuilder) buildSwitchCases(subject ssa.Value, rawCases []swiftparser.ISwitchCaseContext, onValue func(ssa.Value)) {
	normal := make([]*swiftparser.SwitchCaseContext, 0, len(rawCases))
	var defaultCase *swiftparser.SwitchCaseContext
	for _, raw := range rawCases {
		cc, ok := raw.(*swiftparser.SwitchCaseContext)
		if !ok || cc == nil {
			continue
		}
		if cc.DEFAULT() != nil {
			defaultCase = cc
			continue
		}
		normal = append(normal, cc)
	}
	if defaultCase != nil {
		normal = append(normal, defaultCase)
	}
	if len(normal) == 0 {
		return
	}
	var build func(idx int)
	build = func(idx int) {
		if idx >= len(normal) {
			return
		}
		cc := normal[idx]
		if cc.DEFAULT() != nil {
			b.buildSwitchCaseBody(subject, cc, onValue)
			return
		}
		cond := b.switchCaseCondition(subject, cc.SwitchCaseItemList())
		if cond == nil {
			cond = b.EmitConstInst(false)
		}
		ib := b.CreateIfBuilder()
		ib.SetCondition(func() ssa.Value { return cond }, func() {
			b.buildSwitchCaseBody(subject, cc, onValue)
		})
		if idx+1 < len(normal) {
			ib.SetElse(func() { build(idx + 1) })
		}
		ib.Build()
	}
	build(0)
}

func (b *swiftBuilder) switchCaseCondition(subject ssa.Value, rawList swiftparser.ISwitchCaseItemListContext) ssa.Value {
	list, ok := rawList.(*swiftparser.SwitchCaseItemListContext)
	if !ok || list == nil {
		return b.EmitConstInst(true)
	}
	var result ssa.Value
	for _, rawItem := range list.AllSwitchCaseItem() {
		item, ok := rawItem.(*swiftparser.SwitchCaseItemContext)
		if !ok || item == nil {
			continue
		}
		cond := b.patternCondition(subject, item.Pattern())
		if cond == nil {
			cond = b.EmitConstInst(true)
		}
		if wc := item.WhereExpressionClause(); wc != nil {
			if where, ok := wc.(*swiftparser.WhereExpressionClauseContext); ok && where != nil && where.Expression() != nil {
				w := b.buildExpression(where.Expression())
				if w != nil {
					cond = b.EmitBinOp(ssa.OpLogicAnd, cond, w)
				}
			}
		}
		if result == nil {
			result = cond
		} else {
			result = b.EmitBinOp(ssa.OpLogicOr, result, cond)
		}
	}
	if result == nil {
		return b.EmitConstInst(true)
	}
	return result
}

func (b *swiftBuilder) buildSwitchCaseBody(subject ssa.Value, cc *swiftparser.SwitchCaseContext, onValue func(ssa.Value)) {
	if cc == nil {
		return
	}
	if items := cc.SwitchCaseItemList(); items != nil {
		if list, ok := items.(*swiftparser.SwitchCaseItemListContext); ok && list != nil {
			for _, rawItem := range list.AllSwitchCaseItem() {
				if item, ok := rawItem.(*swiftparser.SwitchCaseItemContext); ok && item != nil {
					b.bindPatternValue(item.Pattern(), subject)
					b.bindEnumPayloadPattern(subject, item.Pattern())
				}
			}
		}
	}
	var last ssa.Value
	for _, raw := range cc.AllBlockItem() {
		if v := b.buildBlockItemValue(raw); v != nil {
			last = v
		}
	}
	if onValue != nil {
		if last == nil {
			last = b.EmitConstInstNil()
		}
		onValue(last)
	}
}

func (b *swiftBuilder) patternCondition(subject ssa.Value, raw swiftparser.IPatternContext) ssa.Value {
	p, ok := raw.(*swiftparser.PatternContext)
	if !ok || p == nil || p.PrimaryPattern() == nil {
		return b.EmitConstInst(true)
	}
	primary, ok := p.PrimaryPattern().(*swiftparser.PrimaryPatternContext)
	if !ok || primary == nil {
		return b.EmitConstInst(true)
	}
	if primary.UNDERSCORE() != nil {
		return b.EmitConstInst(true)
	}
	if primary.LET() != nil || primary.VAR() != nil {
		if primary.Pattern() != nil {
			b.bindPatternValue(primary.Pattern(), subject)
		}
		return b.EmitConstInst(true)
	}
	if ec := primary.EnumCasePattern(); ec != nil {
		ecc, _ := ec.(*swiftparser.EnumCasePatternContext)
		name := ""
		if ecc != nil && ecc.Identifier() != nil {
			name = ecc.Identifier().GetText()
		}
		tag := b.EmitConstInst(name)
		if subject != nil && b.indexed.Contains(subject) {
			if first := b.indexed.Read(b.FunctionBuilder, subject, b.EmitConstInst(int64(0))); first != nil {
				return b.EmitBinOp(ssa.OpEq, first, tag)
			}
		}
		return b.EmitBinOp(ssa.OpEq, subject, tag)
	}
	if primary.IS() != nil {
		return b.EmitConstInst(true)
	}
	if tp := primary.TuplePattern(); tp != nil {
		tuple, ok := tp.(*swiftparser.TuplePatternContext)
		if ok && tuple != nil && tuple.PatternList() != nil && subject != nil {
			if list, ok := tuple.PatternList().(*swiftparser.PatternListContext); ok && list != nil {
				var result ssa.Value
				for i, rawElem := range list.AllPatternElement() {
					elem, ok := rawElem.(*swiftparser.PatternElementContext)
					if !ok || elem == nil {
						continue
					}
					item := b.indexed.Read(b.FunctionBuilder, subject, b.EmitConstInst(int64(i)))
					if item == nil {
						item = b.ReadMemberCallValue(subject, b.EmitConstInst(int64(i)))
					}
					cond := b.patternCondition(item, elem.Pattern())
					if result == nil {
						result = cond
					} else if cond != nil {
						result = b.EmitBinOp(ssa.OpLogicAnd, result, cond)
					}
				}
				if result != nil {
					return result
				}
			}
		}
		return b.EmitConstInst(true)
	}
	if pi := primary.PatternIdentifier(); pi != nil {
		pic, _ := pi.(*swiftparser.PatternIdentifierContext)
		name := ""
		if pic != nil && len(pic.AllIdentifier()) > 0 {
			name = pic.Identifier(0).GetText()
		}
		if name == "_" || name == "" {
			return b.EmitConstInst(true)
		}
		if pic != nil && (len(pic.AllDOT()) > 0 || len(pic.AllDOUBLE_COLON()) > 0) {
			val := b.EmitConstInst(name)
			return b.EmitBinOp(ssa.OpEq, subject, val)
		}
		// A bare identifier pattern in a switch compares constants; binding
		// forms are wrapped in let/var and handled above.
		val := b.lookupValue(name)
		if val == nil {
			val = b.EmitConstInst(name)
		}
		return b.EmitBinOp(ssa.OpEq, subject, val)
	}
	if expr := primary.Expression(); expr != nil {
		val := b.buildExpression(expr)
		if val == nil {
			val = b.EmitConstInstNil()
		}
		return b.EmitBinOp(ssa.OpEq, subject, val)
	}
	return b.EmitConstInst(true)
}

func (b *swiftBuilder) evalConditionList(raw swiftparser.IConditionListContext) ssa.Value {
	list, ok := raw.(*swiftparser.ConditionListContext)
	if !ok || list == nil {
		return b.EmitConstInst(true)
	}
	var result ssa.Value
	for _, rawCond := range list.AllCondition() {
		cond := b.evalCondition(rawCond)
		if cond == nil {
			continue
		}
		if result == nil {
			result = cond
		} else {
			result = b.EmitBinOp(ssa.OpLogicAnd, result, cond)
		}
	}
	if result == nil {
		return b.EmitConstInst(true)
	}
	return result
}

func (b *swiftBuilder) evalCondition(raw swiftparser.IConditionContext) ssa.Value {
	c, ok := raw.(*swiftparser.ConditionContext)
	if !ok || c == nil {
		return b.EmitConstInstNil()
	}
	if e := c.Expression(); e != nil {
		v := b.buildExpression(e)
		if v == nil {
			v = b.EmitConstInstNil()
		}
		return v
	}
	if ob := c.OptionalBindingCondition(); ob != nil {
		oc, ok := ob.(*swiftparser.OptionalBindingConditionContext)
		if !ok || oc == nil {
			return b.EmitConstInst(false)
		}
		var val ssa.Value
		if oc.Expression() != nil {
			val = b.buildExpression(oc.Expression())
		} else if name := patternName(oc.Pattern()); name != "" {
			val = b.lookupValue(name)
		}
		if val == nil {
			val = b.EmitConstInstNil()
		}
		b.bindPatternValue(oc.Pattern(), val)
		return b.EmitBinOp(ssa.OpNotEq, val, b.EmitConstInstNil())
	}
	if cc := c.CaseCondition(); cc != nil {
		cacc, ok := cc.(*swiftparser.CaseConditionContext)
		if !ok || cacc == nil || cacc.Expression() == nil {
			return b.EmitConstInst(false)
		}
		val := b.buildExpression(cacc.Expression())
		if val == nil {
			val = b.EmitConstInstNil()
		}
		cond := b.patternCondition(val, cacc.Pattern())
		b.bindPatternValue(cacc.Pattern(), val)
		return cond
	}
	if ac := c.AvailabilityCondition(); ac != nil {
		if acc, ok := ac.(*swiftparser.AvailabilityConditionContext); ok && acc != nil && acc.Identifier() != nil && acc.Identifier().GetText() == "unavailable" {
			return b.EmitConstInst(false)
		}
		return b.EmitConstInst(true)
	}
	return b.EmitConstInstNil()
}

func (b *swiftBuilder) buildDoStatement(c *swiftparser.DoStatementContext) {
	if c == nil {
		return
	}
	tb := b.BuildTry()
	tb.BuildTryBlock(func() {
		if c.CodeBlock() != nil {
			if cb, ok := c.CodeBlock().(*swiftparser.CodeBlockContext); ok {
				b.buildCodeBlock(cb)
			}
		}
	})
	for _, raw := range c.AllCatchClause() {
		cc, ok := raw.(*swiftparser.CatchClauseContext)
		if !ok || cc == nil {
			continue
		}
		clause := cc
		tb.BuildErrorCatch(func() string { return "error" }, func() {
			b.localNames["error"] = true
			if clause.CatchPattern() != nil {
				if cp, ok := clause.CatchPattern().(*swiftparser.CatchPatternContext); ok && cp != nil && cp.Pattern() != nil {
					b.bindPatternValue(cp.Pattern(), b.ReadValue("error"))
				}
			}
			if clause.CodeBlock() != nil {
				if cb, ok := clause.CodeBlock().(*swiftparser.CodeBlockContext); ok {
					b.buildCodeBlock(cb)
				}
			}
		}, func(v ssa.Value) {
			if v != nil {
				v.SetType(ssa.CreateErrorType())
			}
		})
	}
	tb.Finish()
}

// bindPatternValue for switch/let patterns is defined in decl.go; the
// switch payload helper updates enum contributions here.
func (b *swiftBuilder) bindEnumPayloadPattern(subject ssa.Value, raw swiftparser.IPatternContext) {
	if raw == nil || subject == nil {
		return
	}
	// PatternList elements of an enum case carry associated values starting at
	// slot 1 in the enum value container.
	p, ok := raw.(*swiftparser.PatternContext)
	if !ok || p == nil || p.PrimaryPattern() == nil {
		return
	}
	primary, ok := p.PrimaryPattern().(*swiftparser.PrimaryPatternContext)
	if !ok || primary == nil || primary.EnumCasePattern() == nil {
		return
	}
	ec, ok := primary.EnumCasePattern().(*swiftparser.EnumCasePatternContext)
	if !ok || ec == nil || ec.PatternList() == nil {
		return
	}
	list, ok := ec.PatternList().(*swiftparser.PatternListContext)
	if !ok || list == nil {
		return
	}
	for i, rawElem := range list.AllPatternElement() {
		elem, ok := rawElem.(*swiftparser.PatternElementContext)
		if !ok || elem == nil {
			continue
		}
		val := b.indexed.Read(b.FunctionBuilder, subject, b.EmitConstInst(int64(i+1)))
		if val == nil {
			val = b.ReadMemberCallValue(subject, b.EmitConstInst(int64(i+1)))
		}
		if val != nil {
			b.bindPatternValue(elem.Pattern(), val)
		}
	}
}
