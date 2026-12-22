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
	r.cacheMu.RLock()
	variable := r.variable
	r.cacheMu.RUnlock()
	if variable != nil {
		return variable.Len()
	}
	r.GetAllVariable()
	r.cacheMu.RLock()
	defer r.cacheMu.RUnlock()
	if r.variable == nil {
		return 0
	}
	return r.variable.Len()
}

func (r *SyntaxFlowResult) GetAllVariable() *orderedmap.OrderedMap {
	if r == nil {
		return nil
	}
	r.cacheMu.RLock()
	variable := r.variable
	memResult := r.memResult
	dbResult := r.dbResult
	r.cacheMu.RUnlock()
	if variable != nil {
		return variable
	}

	variable = orderedmap.New()
	var alertVariable []string
	if memResult != nil {
		memResult.SymbolTable.ForEach(func(name string, value sfvm.Values) bool {
			variable.Set(name, sfvm.ValuesLen(value))
			return true
		})
		memResult.AlertSymbolTable.ForEach(func(key string, value sfvm.Values) bool {
			if _, ok := memResult.SymbolTable.Get(key); !ok {
				return true
			}
			if v, ok := variable.Get(key); ok && v.(int) > 0 {
				alertVariable = append(alertVariable, key)
			}
			return true
		})
	}

	if dbResult != nil {
		res, err := ssadb.GetResultVariableByID(ssadb.GetDB(), r.GetResultID())
		if err != nil {
			log.Errorf("err: %v", err)
			r.publishVariable(variable, alertVariable)
			return nil
		}
		for _, v := range res {
			if v.Name == "_" {
				continue
			}
			variable.Set(v.Name, int(v.ValueNum))
			if v.HasRisk {
				alertVariable = append(alertVariable, v.Name)
			}
		}
		for _, name := range dbResult.UnValueVariable {
			if _, ok := variable.Get(name); !ok {
				variable.Set(name, 0)
			}
		}
	}

	return r.publishVariable(variable, alertVariable)
}

func (r *SyntaxFlowResult) publishVariable(variable *orderedmap.OrderedMap, alertVariable []string) *orderedmap.OrderedMap {
	r.cacheMu.Lock()
	defer r.cacheMu.Unlock()
	if r.variable == nil {
		r.variable = variable
		r.alertVariable = alertVariable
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

	r.cacheMu.RLock()
	variable := r.variable
	r.cacheMu.RUnlock()
	if variable == nil {
		r.GetAllVariable()
		r.cacheMu.RLock()
		variable = r.variable
		r.cacheMu.RUnlock()
	}
	if variable == nil {
		if name == "_" {
			return len(r.GetUnNameValues())
		}
		return 0
	}
	if v, ok := variable.Get(name); ok {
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
	// cache
	r.cacheMu.RLock()
	if vs, ok := r.symbol[name]; ok {
		r.cacheMu.RUnlock()
		return vs
	}
	memResult := r.memResult
	dbResult := r.dbResult
	r.cacheMu.RUnlock()

	var vs Values
	cache := false
	// memory
	if memResult != nil {
		if v, ok := memResult.SymbolTable.Get(name); ok {
			vs = FromSFVMValues(v)
			cache = true
		}
	}
	if !cache && dbResult != nil {
		vs = r.getValueFromDB(name)
		cache = true
	}
	if cache {
		r.cacheMu.Lock()
		if r.symbol == nil {
			r.symbol = make(map[string]Values)
		}
		if existing, ok := r.symbol[name]; ok {
			vs = existing
		} else {
			r.symbol[name] = vs
		}
		r.cacheMu.Unlock()
	}
	return vs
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
	r.cacheMu.RLock()
	alertVariable := r.alertVariable
	r.cacheMu.RUnlock()
	if alertVariable == nil {
		r.GetAllVariable()
		r.cacheMu.RLock()
		alertVariable = r.alertVariable
		r.cacheMu.RUnlock()
	}
	return alertVariable
}

// UnName value
func (r *SyntaxFlowResult) GetUnNameValues() Values {
	if r == nil {
		return nil
	}
	r.cacheMu.RLock()
	unName := r.unName
	memResult := r.memResult
	dbResult := r.dbResult
	r.cacheMu.RUnlock()
	if unName != nil {
		return unName
	}
	if memResult != nil {
		// memory
		unName = FromSFVMValues(memResult.UnNameValue)
	} else if dbResult != nil {
		// database
		unName = r.getValueFromDB("_")
	}
	if unName != nil {
		r.cacheMu.Lock()
		if r.unName == nil {
			r.unName = unName
		} else {
			unName = r.unName
		}
		r.cacheMu.Unlock()
	}
	return unName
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
