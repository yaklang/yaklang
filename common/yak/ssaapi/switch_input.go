package ssaapi

import (
	"reflect"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

// A switch may keep unreachable labels in the IR. Resolve only plain
// comparable constants, optionally through the current call's formal.
func (a *AnalyzeContext) switchOperand(sw *ssa.Switch, site *Value, id int64) (any, bool) {
	value, ok := a.getResolvedValue(sw, id)
	if !ok || value == nil {
		return nil, false
	}
	if p, ok := ssa.ToParameter(value); ok {
		fn := sw.GetFunc()
		if site == nil || fn == nil || p.IsFreeValue || p.Masked() {
			return nil, false
		}
		call, ok := ssa.ToCall(site.getValue())
		i := p.FormalParameterIndex
		if !ok || call.Method != fn.GetId() || call.IsEllipsis || i < 0 || i >= len(call.Args) || i >= len(fn.Params) || fn.Params[i] != id {
			return nil, false
		}
		value, _ = a.getResolvedValue(call, call.Args[i])
	}
	c, ok := ssa.ReachingConstant(value)
	if !ok || c.Const == nil {
		return nil, false
	}
	if c.IsInteger() {
		return c.Int64()
	}
	switch x := c.GetRawValue().(type) {
	case string, bool:
		return x, true
	}
	return nil, false
}

type switchSite struct {
	program        *ssa.Program
	branch, caller int64
	arms           int
}

func (a *AnalyzeContext) switchInput(phi *ssa.Phi, branch ssa.Instruction) ssa.Value {
	sw, ok := ssa.ToSwitchInstruction(branch)
	if !ok || sw == nil || sw.GetId() <= 0 || sw.Cond <= 0 || phi.Masked() {
		return nil
	}
	site := a.getLastCauseCall(a.direct)
	key := switchSite{program: sw.GetProgram(), branch: sw.GetId(), arms: len(phi.Edge) - 1}
	if site != nil {
		key.caller = site.GetId()
	}
	selected, known := a.switchArms[key]
	if !known {
		selected = a.matchSwitch(sw, site, key.arms)
		if a.switchArms == nil {
			a.switchArms = make(map[switchSite]int)
		}
		a.switchArms[key] = selected
	}
	if selected < 0 || selected > key.arms {
		return nil
	}
	id := phi.Edge[selected]
	if id <= 0 || id == phi.GetId() {
		return nil
	}
	value, _ := a.getResolvedValue(phi, id)
	return value
}

// Labels within an arm share their destination. The first match wins,
// unless an earlier label is unknown. Fall back to all edges on uncertainty.
func (a *AnalyzeContext) matchSwitch(sw *ssa.Switch, site *Value, last int) int {
	target, ok := a.switchOperand(sw, site, sw.Cond)
	if !ok {
		return -1
	}
	selected := last
	arm := -1
	var prev int64
	for _, label := range sw.Label {
		if label.Dest <= 0 {
			return -1
		}
		if label.Dest != prev {
			arm++
			prev = label.Dest
		}
		if selected != last {
			continue
		}
		value, known := a.switchOperand(sw, site, label.Value)
		if !known {
			return -1
		}
		// Mixed numeric or string conversions are language-specific.
		if reflect.TypeOf(value) != reflect.TypeOf(target) {
			return -1
		}
		if value == target {
			selected = arm
		}
	}
	if arm+1 != last {
		return -1
	}
	return selected
}
