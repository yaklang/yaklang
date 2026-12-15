package csharp2ssa

import (
	"github.com/yaklang/yaklang/common/utils"
	csharpparser "github.com/yaklang/yaklang/common/yak/csharp/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Keep the referenced place, not the value stored at declaration time.
// A subscript or a receiver must be evaluated only once.
func (b *singleFileBuilder) referenceAddress(expr csharpparser.IExpressionContext) ssa.Value {
	primary := b.unwrapToPrimary(expr)
	if primary == nil || b.CurrentBlock == nil {
		return nil
	}
	var target *ssa.Variable
	if sn := primary.Simple_name(); sn != nil {
		name := identText(sn.Identifier())
		target = ssa.ReadVariableFromScopeAndParent(b.CurrentBlock.ScopeTable, name)
		if target != nil {
			if v := target.GetValue(); !utils.IsNil(v) && b.localReferences[v.GetId()] != nil {
				return v
			}
		}
	} else if primary.Primary_expression() == nil || primary.TK_LBRACK() == nil && primary.TK_DOT() == nil {
		return nil
	}
	if target == nil {
		target = b.VisitPrimaryLeftValue(primary)
	}
	if target == nil {
		return nil
	}
	if target.IsMemberCall() {
		obj, key := target.GetMemberCall()
		b.ReadMemberCallValue(obj, key)
	} else if utils.IsNil(target.GetValue()) {
		return nil
	}
	ptr := b.EmitConstPointer(target)
	if !utils.IsNil(ptr) {
		if b.localReferences == nil {
			b.localReferences = make(map[int64]*ssa.Variable)
		}
		b.localReferences[ptr.GetId()] = target
	}
	return ptr
}

func (b *singleFileBuilder) readLocalReference(v ssa.Value) ssa.Value {
	if target := b.localReferences[v.GetId()]; target != nil {
		if target.IsMemberCall() {
			obj, key := target.GetMemberCall()
			return b.ReadMemberCallValue(obj, key)
		}
		// A new assignment in the declaring scope may also be a local
		// version. C# forbids shadowing a local while it remains in scope.
		return b.ReadValue(target.GetName())
	}
	return v
}
