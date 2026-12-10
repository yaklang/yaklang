package ssaapi

import (
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/utils/orderedmap"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// ======================================== All Value/Variable ========================================

func (r *SyntaxFlowResult) GetVariableNum() int {
	if r == nil {
		return 0
	}
	if r.variable != nil {
		return r.variable.Len()
	}
	r.GetAllVariable()
	return r.variable.Len()
}

func (r *SyntaxFlowResult) GetAllVariable() *orderedmap.OrderedMap {
	if r == nil {
		return nil
	}
	if r.variable != nil {
		return r.variable
	}

	r.variable = orderedmap.New()
	if r.memResult != nil {
		r.memResult.SymbolTable.ForEach(func(name string, value sfvm.Values) bool {
			r.variable.Set(name, sfvm.ValuesLen(value))
			return true
		})
		r.memResult.AlertSymbolTable.ForEach(func(key string, value sfvm.Values) bool {
			if _, ok := r.memResult.SymbolTable.Get(key); !ok {
				return true
			}
			if v, ok := r.variable.Get(key); ok && v.(int) > 0 {
				r.alertVariable = append(r.alertVariable, key)
			}
			return true
		})
	}

	if r.dbResult != nil {
		res, err := ssadb.GetResultVariableByID(ssadb.GetDB(), r.GetResultID())
		if err != nil {
			log.Errorf("err: %v", err)
			return nil
		}
		for _, v := range res {
			if v.Name == "_" {
				continue
			}
			r.variable.Set(v.Name, int(v.ValueNum))
			if v.HasRisk {
				r.alertVariable = append(r.alertVariable, v.Name)
			}
		}
		for _, name := range r.dbResult.UnValueVariable {
			if _, ok := r.variable.Get(name); !ok {
				r.variable.Set(name, 0)
			}
		}
	}

	return r.variable
}

func (r *SyntaxFlowResult) GetAllValuesChain() Values {
	var results Values
	m := r.GetAllVariable()
	if m == nil {
		return nil
	}
	m.ForEach(func(name string, value any) {
		vs := r.GetValues(name)
		results = append(results, vs...)
	})
	if len(results) == 0 {
		results = append(results, r.GetUnNameValues()...)
	}
	return results
}

func (r *SyntaxFlowResult) GetValueCount(name string) int {
	if r == nil {
		return 0
	}

	if r.variable == nil {
		r.GetAllVariable()
	}
	if v, ok := r.variable.Get(name); ok {
		if ret, ok := v.(int); ok {
			return ret
		}
	} else if name == "_" {
		return len(r.GetUnNameValues())
	}
	return 0
}

// ======================================== Single Value ========================================

// Normal value
func (r *SyntaxFlowResult) GetValues(name string) Values {
	if r == nil {
		return nil
	}
	// unname
	if name == "_" {
		return r.GetUnNameValues()
	}
	// Fast-path cache hit under RLock (#5690: concurrent GetValues on
	// different variables must not race on r.symbol).
	r.symbolMu.RLock()
	if r.symbol != nil {
		if vs, ok := r.symbol[name]; ok {
			r.symbolMu.RUnlock()
			return vs
		}
	}
	r.symbolMu.RUnlock()

	// Cache miss: compute outside the lock (DB / value conversion can be
	// slow and must not block readers), then store under Lock with a
	// double-check so concurrent misses for the same name keep one entry.
	var vs Values
	found := false
	if r.memResult != nil {
		if v, ok := r.memResult.SymbolTable.Get(name); ok {
			vs = FromSFVMValues(v)
			found = true
		}
	}
	if !found && r.dbResult != nil {
		vs = r.getValueFromDB(name)
		found = true
	} else if !found && r.memResult == nil && r.dbResult == nil {
		return nil
	}
	if !found {
		return nil
	}

	r.symbolMu.Lock()
	if r.symbol == nil {
		r.symbol = make(map[string]Values)
	}
	if cached, ok := r.symbol[name]; ok {
		r.symbolMu.Unlock()
		return cached
	}
	r.symbol[name] = vs
	r.symbolMu.Unlock()
	return vs
}

// resetValueCache drops the cached values (struct scan frees the memory
// result after Save and resets the cache under the same lock readers use).
func (r *SyntaxFlowResult) resetValueCache() {
	if r == nil {
		return
	}
	r.symbolMu.Lock()
	r.symbol = make(map[string]Values)
	r.unName = nil
	r.symbolMu.Unlock()
}

func (r *SyntaxFlowResult) GetValue(name string, index int) (*Value, error) {
	if r == nil {
		return nil, utils.Errorf("result is nil")
	}

	if name == "_" {
		vs := r.GetUnNameValues()
		if index < 0 || index >= len(vs) {
			return nil, utils.Errorf("index out of range: %d (len %d)", index, len(vs))
		}
		return vs[index], nil
	}

	if r.dbResult != nil {
		// for new DB data  have index
		id, err := ssadb.GetResultNodeByVariableIndex(ssadb.GetDB(), r.GetResultID(), name, uint(index))
		if err == nil {
			if r.program != nil {
				return r.program.NewValueFromAuditNode(ssadb.GetDB(), id), nil
			} else {
				// 内存编译的program为空
				return r.getValueFromTmpAuditNode(ssadb.GetDB(), id), nil
			}
		}
	}
	// the old DB data and memory data can get by this
	vs := r.GetValues(name)
	if len(vs) > int(index) {
		return vs[index], nil
	} else {
		return nil, utils.Errorf("index out of range")
	}
}

// Alert value
func (r *SyntaxFlowResult) GetAlertVariables() []string {
	if r == nil {
		return nil
	}
	if r.alertVariable == nil {
		r.GetAllVariable()
	}
	return r.alertVariable
}

// UnName value
func (r *SyntaxFlowResult) GetUnNameValues() Values {
	if r == nil {
		return nil
	}
	r.symbolMu.RLock()
	if r.unName != nil {
		vs := r.unName
		r.symbolMu.RUnlock()
		return vs
	}
	r.symbolMu.RUnlock()
	var vs Values
	if r.memResult != nil {
		vs = FromSFVMValues(r.memResult.UnNameValue)
	} else if r.dbResult != nil {
		vs = r.getValueFromDB("_")
	}
	if vs == nil {
		return nil
	}
	r.symbolMu.Lock()
	defer r.symbolMu.Unlock()
	if r.unName != nil {
		return r.unName
	}
	r.unName = vs
	return vs
}

func (r *SyntaxFlowResult) GetResultSaveKind() ssaconfig.SFResultSaveKind {
	if r == nil {
		return ssaconfig.SFResultSaveNone
	}
	return r.saveKind
}

func (r *SyntaxFlowResult) SetResultID(id uint) {
	if r == nil {
		return
	}
	r.id = id
}

func (r *SyntaxFlowResult) GetResultID() uint {
	if r == nil {
		return 0
	}
	if r.id != 0 {
		return r.id
	}
	if r.dbResult != nil {
		return r.dbResult.ID
	}
	return 0
}

func (r *SyntaxFlowResult) getValueFromDB(name string) Values {
	auditNodeIDs, err := ssadb.GetResultNodeByVariable(ssadb.GetDB(), r.GetResultID(), name)
	if err != nil {
		return nil
	}

	vs := make(Values, 0, len(auditNodeIDs))
	if r.program != nil {
		for _, nodeID := range auditNodeIDs {
			v := r.program.NewValueFromAuditNode(ssadb.GetDB(), nodeID)
			if v != nil {
				vs = append(vs, v)
			}
		}
	} else {
		// 内存编译的时候program为空
		vs = r.getValuesFromTmpAuditNodes(auditNodeIDs)
	}
	return vs
}

func (r *SyntaxFlowResult) getValuesFromTmpAuditNodes(nodeIds []string) Values {
	auditNodes, err := ssadb.GetAuditNodesByIds(ssadb.GetDB(), nodeIds)
	if err != nil {
		log.Errorf("NewValueFromDB: audit node not found: %v", nodeIds)
		return nil
	}

	program := NewTmpProgram(r.Name())
	vs := make(Values, 0, len(auditNodes))
	for _, auditNode := range auditNodes {
		var rangeIf *memedit.Range
		var memEditor *memedit.MemEditor
		if auditNode.TmpValueFileHash != "" {
			memEditor, err = ssadb.GetEditorByHash(auditNode.TmpValueFileHash)
			if err != nil {
				log.Errorf("NewValueFromDB: get ir source from hash failed: %v", err)
			} else {
				if auditNode.TmpStartOffset == -1 || auditNode.TmpEndOffset == -1 {
					rangeIf = memEditor.GetRangeOffset(0, memEditor.CodeLength())
				} else {
					rangeIf = memEditor.GetRangeOffset(auditNode.TmpStartOffset, auditNode.TmpEndOffset)
				}
			}
		}
		val := program.NewConstValue(auditNode.TmpValue, rangeIf)
		val.auditNode = auditNode
		vs = append(vs, val)
	}
	return vs
}

func (r *SyntaxFlowResult) getValueFromTmpAuditNode(db *gorm.DB, nodeId string) *Value {
	if db == nil {
		db = ssadb.GetDB()
	}
	auditNode, err := ssadb.GetAuditNodeById(db, nodeId)
	if err != nil {
		log.Errorf("NewValueFromDB: audit node not found: %v", nodeId)
		return nil
	}

	program := NewTmpProgram(r.Name())
	var rangeIf *memedit.Range
	var memEditor *memedit.MemEditor
	if auditNode.TmpValueFileHash != "" {
		memEditor, err = ssadb.GetEditorByHash(auditNode.TmpValueFileHash)
		if err != nil {
			log.Errorf("NewValueFromDB: get ir source from hash failed: %v", err)
		} else {
			if auditNode.TmpStartOffset == -1 || auditNode.TmpEndOffset == -1 {
				rangeIf = memEditor.GetRangeOffset(0, memEditor.CodeLength())
			} else {
				rangeIf = memEditor.GetRangeOffset(auditNode.TmpStartOffset, auditNode.TmpEndOffset)
			}
		}
	}
	val := program.NewConstValue(auditNode.TmpValue, rangeIf)
	val.auditNode = auditNode
	return val
}
