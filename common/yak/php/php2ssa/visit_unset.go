package php2ssa

import phpparser "github.com/yaklang/yaklang/common/yak/php/parser"

func (y *builder) VisitUnsetStatement(raw phpparser.IUnsetStatementContext) interface{} {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.UnsetStatementContext)
	if i == nil {
		return nil
	}

	if list := i.ChainList(); list != nil {
		for _, chain := range list.AllChain() {
			y.unsetVariable(chain.FlexiVariable())
		}
	}
	return nil
}

func (y *builder) unsetVariable(raw phpparser.IFlexiVariableContext) {
	if raw == nil {
		return
	}
	if name, ok := y.getSimpleFlexiVariableRawName(raw); ok {
		y.detachName(name)
	}
	if left := y.VisitLeftVariable(raw); left != nil {
		if left.IsMemberCall() {
			if r := y.refs(false); r != nil {
				obj, key := left.GetMemberCall()
				if k, ok := phpSlotKey(obj, key); ok {
					r.detachSlot(k)
				}
			}
		}
		y.AssignVariable(left, y.EmitConstInstNil())
	}
}
