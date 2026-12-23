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

// variableSummaryCacheKey is the single SafeMap entry that publishes the
// lazily built variable summary.
const variableSummaryCacheKey = "variable"

// unNameValueCacheKey is the SafeMap entry holding GetUnNameValues' result.
const unNameValueCacheKey = "_"

// onValueComputedForTest, when non-nil, pauses GetValues/GetUnNameValues after
// computing a value and before publishing it, so tests can interleave a detach
// with an in-flight query. It is nil outside tests.
var onValueComputedForTest func(name string)

// variableSummary pairs the ordered variable counts returned by
// GetAllVariable with the alert names returned by GetAlertVariables. A
// published snapshot is never mutated in place; DetachExecutionGraph publishes
// a trimmed snapshot instead.
type variableSummary struct {
	variable      *orderedmap.OrderedMap // string - int
	alertVariable []string
}

func (r *SyntaxFlowResult) GetVariableNum() int {
	if r == nil {
		return 0
	}
	summary := r.getVariableSummary()
	if summary == nil || summary.variable == nil {
		return 0
	}
	return summary.variable.Len()
}

func (r *SyntaxFlowResult) GetAllVariable() *orderedmap.OrderedMap {
	if r == nil {
		return nil
	}
	summary, err := r.loadVariableSummary()
	if err != nil {
		log.Errorf("err: %v", err)
		if summary != nil {
			r.publishVariableSummary(summary)
		}
		return nil
	}
	if summary == nil {
		return nil
	}
	return r.publishVariableSummary(summary).variable
}

// getVariableSummary returns the published variable summary, building it on
// first use.
func (r *SyntaxFlowResult) getVariableSummary() *variableSummary {
	if r == nil {
		return nil
	}
	summary, err := r.loadVariableSummary()
	if err != nil {
		log.Errorf("err: %v", err)
	}
	if summary == nil {
		return nil
	}
	return r.publishVariableSummary(summary)
}

// loadVariableSummary builds the variable counts and alert names from the
// memory result and the persisted result. The returned summary is not yet
// published, so concurrent callers may each build one; publishVariableSummary
// keeps only the first so they all share the same snapshot.
func (r *SyntaxFlowResult) loadVariableSummary() (*variableSummary, error) {
	if summary, ok := r.variable.Get(variableSummaryCacheKey); ok {
		return summary, nil
	}

	memResult := r.memResult
	dbResult := r.dbResult
	variable := orderedmap.New()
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
			return &variableSummary{variable: variable, alertVariable: alertVariable}, err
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

	return &variableSummary{variable: variable, alertVariable: alertVariable}, nil
}

// publishVariableSummary stores summary once and returns the shared snapshot.
func (r *SyntaxFlowResult) publishVariableSummary(summary *variableSummary) *variableSummary {
	if r.variable == nil {
		return summary
	}
	prev, loaded := r.variable.Update(variableSummaryCacheKey, func(old *variableSummary, loaded bool) (*variableSummary, bool) {
		if loaded {
			return old, false
		}
		return summary, true
	})
	if loaded {
		return prev
	}
	return summary
}

// storeVariableSummary replaces the published summary; DetachExecutionGraph
// uses it to trim the counts after the symbol table is released.
func (r *SyntaxFlowResult) storeVariableSummary(summary *variableSummary) {
	if r.variable == nil {
		return
	}
	r.variable.Set(variableSummaryCacheKey, summary)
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

	summary := r.getVariableSummary()
	var variable *orderedmap.OrderedMap
	if summary != nil {
		variable = summary.variable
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
	for {
		// cache
		if vs, ok := r.symbol.Get(name); ok {
			return vs
		}
		gen := r.cacheGeneration.Load()

		var vs Values
		cache := false
		// memory
		if r.memResult != nil {
			if v, ok := r.memResult.SymbolTable.Get(name); ok {
				vs = FromSFVMValues(v)
				cache = true
			}
		}
		if !cache && r.dbResult != nil {
			vs = r.getValueFromDB(name)
			cache = true
		}
		if hook := onValueComputedForTest; hook != nil {
			hook(name)
		}
		if r.cacheGeneration.Load() != gen {
			// The result was detached or reset while this value was being
			// computed; recompute from the new snapshot instead of publishing
			// entries that belong to the released graph.
			continue
		}
		if !cache {
			return nil
		}
		prev, loaded, stale := r.publishValue(name, gen, vs)
		if stale {
			continue
		}
		if loaded {
			return prev
		}
		return vs
	}
}

// publishValue stores a computed value only if the snapshot it was computed
// from is still current. stale reports that the caller must recompute from the
// new snapshot.
func (r *SyntaxFlowResult) publishValue(name string, gen uint64, vs Values) (prev Values, loaded bool, stale bool) {
	prev, loaded = r.symbol.Update(name, func(old Values, loaded bool) (Values, bool) {
		if loaded {
			return old, false
		}
		if r.cacheGeneration.Load() != gen {
			return old, false
		}
		return vs, true
	})
	if r.cacheGeneration.Load() != gen {
		return prev, loaded, true
	}
	return prev, loaded, false
}

// resetValueCache drops the cached GetValues results; GetValues rebuilds them
// from the memory/DB snapshot on demand. Bumping cacheGeneration makes any
// in-flight query computed from the previous snapshot recompute instead of
// publishing stale values after the reset.
func (r *SyntaxFlowResult) resetValueCache() {
	if r == nil {
		return
	}
	r.cacheGeneration.Inc()
	if r.symbol == nil {
		return
	}
	r.symbol.Clear()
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
	summary := r.getVariableSummary()
	if summary == nil {
		return nil
	}
	return summary.alertVariable
}

// UnName value
func (r *SyntaxFlowResult) GetUnNameValues() Values {
	if r == nil {
		return nil
	}
	for {
		if vs, ok := r.symbol.Get(unNameValueCacheKey); ok {
			return vs
		}
		gen := r.cacheGeneration.Load()
		var vs Values
		if r.memResult != nil {
			// memory
			vs = FromSFVMValues(r.memResult.UnNameValue)
		} else if r.dbResult != nil {
			// database
			vs = r.getValueFromDB("_")
		} else {
			return nil
		}
		if hook := onValueComputedForTest; hook != nil {
			hook(unNameValueCacheKey)
		}
		if r.cacheGeneration.Load() != gen {
			continue
		}
		if vs == nil {
			return nil
		}
		prev, loaded, stale := r.publishValue(unNameValueCacheKey, gen, vs)
		if stale {
			continue
		}
		if loaded {
			return prev
		}
		return vs
	}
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
