package ssaapi

import (
	"slices"
	"strings"

	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
)

// DataflowInterruption identifies why a search could not examine all paths.
// Results found before the interruption are still useful. An empty result
// from an interrupted search cannot establish absence of a dependency.
type DataflowInterruption string

const (
	DataflowDepthLimit           DataflowInterruption = "depth limit"
	DataflowVisitLimit           DataflowInterruption = "node visit limit"
	DataflowFanoutLimit          DataflowInterruption = "fanout limit"
	DataflowWorkLimit            DataflowInterruption = "rule work limit"
	DataflowCancelled            DataflowInterruption = "context cancelled"
	DataflowUnresolvedProjection DataflowInterruption = "unresolved recursive field read"
	DataflowFailure              DataflowInterruption = "internal error"
)

// WithDataflowInterruption observes the first interruption in each descent
// of GetTopDefs or GetBottomUses, synchronously on the visiting goroutine.
func WithDataflowInterruption(fn func(DataflowInterruption)) OperationOption {
	return func(config *OperationConfig) {
		if fn != nil {
			config.onIncomplete = append(config.onIncomplete, fn)
		}
	}
}

func (a *AnalyzeContext) interrupted(reason DataflowInterruption) {
	if a == nil || a.config == nil || a.interruption != "" {
		return
	}
	a.interruption = reason
	for _, notify := range a.config.onIncomplete {
		notify(reason)
	}
}

const incompletePrefix = "incomplete dataflow: "

// IsIncomplete includes partial compilations. A query over the successfully
// translated subset can have no query errors while missing a dependency
// from a failed file or an unsupported operation.
func (r *SyntaxFlowResult) IsIncomplete() bool {
	if r != nil && r.program != nil && r.program.Program.CompileIncomplete() {
		return true
	}
	for _, e := range r.GetErrors() {
		if e == sfvm.ErrRuleWorkLimitExceeded.Error() || strings.HasPrefix(e, incompletePrefix) {
			return true
		}
	}
	return false
}

func recordDataflowInterruption(result *sfvm.SFFrameResult, config *sfvm.Config, direction AnalysisType, reason DataflowInterruption) {
	if result == nil || config == nil || reason == "" {
		return
	}
	// The parent query already reports a shared allowance exactly once.
	if reason == DataflowWorkLimit && config.GetWorkBudget().Exceeded() {
		return
	}
	msg := incompletePrefix + string(direction) + ": " + string(reason)
	config.Mutex.Lock()
	defer config.Mutex.Unlock()
	if !slices.Contains(result.Errors, msg) {
		result.Errors = append(result.Errors, msg)
	}
}
