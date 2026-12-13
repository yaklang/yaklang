package ssaapi

import (
	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func nativeCallOpCodes(v sfvm.Values, frame *sfvm.SFFrame, params *sfvm.NativeCallActualParams) (bool, sfvm.Values, error) {
	var vals []sfvm.ValueOperator
	opCodeMap := make(map[ssa.Opcode]struct{})
	prog, err := fetchProgram(v)
	if err != nil {
		return false, nil, err
	}

	checkAndAddOpCode := func(block int64, f *ssa.Function) {
		b, ok := f.GetBasicBlockByID(block)
		if !ok || b == nil {
			log.Warnf("function %s has a non-block instruction: %T", f, block)
			return
		}
		for _, p := range b.Phis {
			p, ok := b.GetValueById(p)
			if !ok {
				continue
			}
			opCodeMap[p.GetOpcode()] = struct{}{}
		}
		for _, id := range b.Insts {
			inst, ok := b.GetInstructionById(id)
			if !ok {
				continue
			}
			opCodeMap[inst.GetOpcode()] = struct{}{}
		}
	}

	v.Recursive(func(operator sfvm.ValueOperator) error {
		val, ok := operator.(*Value)
		if !ok {
			return nil
		}
		f, ok := ssa.ToFunction(val.GetFunction().getValue())
		if !ok {
			log.Warnf("value %s is not a function", val.GetName())
			return nil
		}
		opCodeMap[f.GetOpcode()] = struct{}{}

		for _, freeValue := range f.FreeValues {
			freeValue, ok := f.GetValueById(freeValue)
			if !ok {
				continue
			}
			opCodeMap[freeValue.GetOpcode()] = struct{}{}
		}
		for _, param := range f.Params {
			param, ok := f.GetValueById(param)
			if !ok {
				continue
			}
			opCodeMap[param.GetOpcode()] = struct{}{}
		}
		for _, paramMember := range f.ParameterMembers {
			paramMember, ok := f.GetValueById(paramMember)
			if !ok {
				continue
			}
			opCodeMap[paramMember.GetOpcode()] = struct{}{}
		}
		for _, returnIns := range f.Return {
			returnIns, ok := f.GetValueById(returnIns)
			if !ok {
				continue
			}
			opCodeMap[returnIns.GetOpcode()] = struct{}{}
		}

		for _, b := range f.Blocks {
			checkAndAddOpCode(b, f)
		}
		return nil
	})
	for opCode := range opCodeMap {
		result := prog.NewConstValue(ssa.SSAOpcode2Name[opCode])
		for _, source := range v {
			_ = result.AppendPredecessor(source, frame.WithPredecessorContext("opcodes"))
		}
		vals = append(vals, result)
	}
	return true, sfvm.NewValues(vals), nil
}

func nativeCallSourceCode(v sfvm.Values, frame *sfvm.SFFrame, params *sfvm.NativeCallActualParams) (bool, sfvm.Values, error) {
	// Independent windows let a rule anchor a check at the instruction's
	// last line without also matching an unrelated call below it. Each
	// side defaults to the original symmetric context.
	context := max(0, params.GetInt("context"))
	before, after := params.GetInt("before"), params.GetInt("after")
	if before < 0 {
		before = context
	}
	if after < 0 {
		after = context
	}
	var vals []sfvm.ValueOperator
	prog, err := fetchProgram(v)
	if err != nil {
		return false, nil, err
	}

	v.Recursive(func(operator sfvm.ValueOperator) error {
		val, ok := operator.(*Value)
		if !ok {
			return nil
		}
		var text string
		r := val.GetRange()
		if r == nil || r.GetEditor() == nil {
			return nil
		}
		if before == after {
			text = r.GetTextContext(before)
		} else {
			editor := r.GetEditor()
			lines := editor.GetLineCount()
			first := max(1, r.GetStart().GetLine()-min(before, lines))
			last := min(lines, r.GetEnd().GetLine()+min(after, lines))
			text, _ = editor.GetContextAroundRange(memedit.NewPosition(first, 1), memedit.NewPosition(last, 1), 0)
		}
		if text == "" {
			return nil
		}
		result := prog.NewConstValue(text, r)
		result.AppendPredecessor(val, frame.WithPredecessorContext("source-code"))
		sfvm.MergeAnchor(val, result)
		vals = append(vals, result)
		return nil
	})
	return true, sfvm.NewValues(vals), nil
}
