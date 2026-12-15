package ssaapi

import "github.com/yaklang/yaklang/common/yak/ssa"

// A query may enter the receive from a specific caller, or begin at
// a consumer inside the helper. Only the latter can visit other callers.
func (i *Value) channelDefinitions(r *ssa.UnOp, a *AnalyzeContext, opt ...OperationOption) (Values, bool) {
	if r.Message > 0 {
		if send, ok := a.getResolvedValue(r, r.Message); ok && send != nil {
			return i.NewValue(send).getTopDefs(a, opt...), true
		}
		return nil, false
	}
	src, _ := a.getResolvedValue(r, r.X)
	p, ok := ssa.ToParameter(src)
	if !ok || p.IsFreeValue || p.GetFunc() == nil {
		return nil, false
	}
	key := ssa.ChannelReceiveBinding(p.FormalParameterIndex)
	lookup := func(site *Value) ssa.Value {
		call, ok := ssa.ToCall(site.getValue())
		if !ok || call.Method != p.GetFunc().GetId() || call.Binding[key] <= 0 {
			return nil
		}
		value, _ := a.getResolvedValue(call, call.Binding[key])
		return value
	}
	if current := a.getLastCauseCall(TopDefAnalysis); current != nil {
		if send := lookup(current); send != nil {
			a.setRollBack()
			return i.NewValue(send).getTopDefs(a, opt...), true
		}
		return nil, false
	}
	if !a.AllowIgnoreCallStack() || i.GetFunction() == nil {
		return nil, false
	}
	var out Values
	complete := true
	for index, caller := range i.GetFunction().GetCalledBy() {
		if index >= dataflowValueLimit {
			a.interrupted(DataflowFanoutLimit)
			break
		}
		if send := lookup(caller); send != nil {
			out = append(out, i.NewValue(send).getTopDefs(a, opt...)...)
		} else {
			complete = false
		}
	}
	if len(out) == 0 {
		return nil, false
	}
	if !complete && src != nil {
		out = append(out, i.NewValue(src).getTopDefs(a, opt...)...)
	}
	return out, true
}
