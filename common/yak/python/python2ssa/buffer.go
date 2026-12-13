package python2ssa

import (
	"strconv"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Use the provenance of the imported value, not the spelling of the local
// name. A project-defined class or parameter with the same API is unrelated.
func ioBufferConstructor(callee ssa.Value) bool {
	if callee == nil {
		return false
	}
	callee = resolvePythonCapturedImport(callee)
	if _, ok := ssa.ToUndefined(callee); !ok {
		return false
	}
	imported := func(v ssa.Value) string {
		if v == nil {
			return ""
		}
		v = resolvePythonCapturedImport(v)
		if links := pythonImportPlaceholders(v.GetProgram()); links != nil {
			entry, _ := links.Load(v.GetId())
			name, _ := entry.(string)
			return name
		}
		return ""
	}
	switch imported(callee) {
	case "io.StringIO", "io.BytesIO":
		return true
	}
	switch ssa.GetKeyString(callee.GetKey()) {
	case "StringIO", "BytesIO":
		return imported(callee.GetObject()) == "io"
	}
	return false
}

func (b *singleFileBuilder) initIOBuffer(args pythonArguments, result *ssa.Call) {
	var initial ssa.Value
	for i, arg := range args {
		if arg.name == "initial_value" || arg.name == "initial_bytes" || i == 0 && arg.name == "" {
			initial = arg.value
			break
		}
	}
	if initial == nil {
		initial = b.EmitConstInst("")
	}
	// Give each snapshot a separate SSA version, including the first
	// write after an empty literal or an earlier truncate.
	slot := "$python.io.contents." + strconv.FormatInt(result.GetId(), 10)
	if b.bufferSlots == nil {
		b.bufferSlots = make(map[int64]string)
	}
	b.bufferSlots[result.GetId()] = slot
	b.AssignVariable(b.CreateVariableForce(slot), initial)
}

// A write on an untyped formal is only a candidate. Instantiate it at a
// call site with a known io buffer (or forward it through another formal).
type bufferWrite struct {
	receiver *ssa.Parameter
	value    ssa.Value
}

func (b *singleFileBuilder) bufferWrite(receiver, value ssa.Value) {
	if receiver == nil || value == nil {
		return
	}
	if p, ok := ssa.ToParameter(receiver); ok {
		if b.bufferWrites == nil {
			b.bufferWrites = make(map[*ssa.Function][]bufferWrite)
		}
		// A pair of forwarding calls at each level must not double the
		// number of effects carried into the next caller. Summarize a
		// formal once per function, retaining both possible sources.
		for k, write := range b.bufferWrites[b.Function] {
			if write.receiver != p {
				continue
			}
			if write.value.GetId() != value.GetId() {
				b.bufferWrites[b.Function][k].value = b.bufferContributors(write.value, value)
			}
			return
		}
		b.bufferWrites[b.Function] = append(b.bufferWrites[b.Function], bufferWrite{p, value})
		return
	}
	slot := b.bufferSlots[receiver.GetId()]
	if slot == "" {
		return
	}
	previous := b.PeekValueInThisFunction(slot)
	if previous == nil {
		return
	}
	if text, ok := constStringValue(previous); !ok || text != "" {
		value = b.bufferContributors(previous, value)
	}
	b.AssignVariable(b.CreateVariableForce(slot), value)
}

func (b *singleFileBuilder) bufferContributors(previous, next ssa.Value) ssa.Value {
	return b.EmitCall(b.NewCall(b.newDynamicPlaceholder("io.buffer.contents"), []ssa.Value{previous, next}))
}

func bufferActual(call *ssa.Call, p *ssa.Parameter) ssa.Value {
	if p.IsFreeValue {
		if id := call.Binding[p.GetName()]; id > 0 {
			if value, ok := call.GetValueById(id); ok {
				return value
			}
		}
		return p.GetDefault()
	}
	i := p.FormalParameterIndex
	if i < 0 || i >= len(call.Args) {
		return nil
	}
	v, _ := call.GetValueById(call.Args[i])
	return v
}

func (b *singleFileBuilder) applyIOBufferEffects(callee ssa.Value, args pythonArguments, call *ssa.Call) {
	if ioBufferConstructor(callee) {
		b.initIOBuffer(args, call)
		return
	}
	if len(b.bufferSlots) == 0 && len(b.bufferWrites) == 0 {
		return
	}
	if p, ok := ssa.ToFreeValue(callee); ok && p.GetDefault() != nil {
		callee = p.GetDefault()
	}
	fn, ok := ssa.ToFunction(callee)
	if !ok {
		// An opaque helper may mutate the buffer via its other arguments.
		// Keep these as potential contributors rather than freezing the state.
		if !isReadOnlyExtern(callee) {
			for _, arg := range args {
				if b.bufferSlots[arg.value.GetId()] != "" {
					b.bufferWrite(arg.value, call)
				}
			}
		}
		return
	}
	if fn == b.Function {
		return
	}
	for _, write := range b.bufferWrites[fn] {
		receiver := bufferActual(call, write.receiver)
		if receiver == nil {
			continue
		}
		if _, formal := ssa.ToParameter(receiver); !formal && b.bufferSlots[receiver.GetId()] == "" {
			continue
		}
		if effect := b.EmitSideEffect("$python.io.write", call, write.value); effect != nil {
			b.bufferWrite(receiver, effect)
		}
	}
	// Preserve identity only for an unambiguous direct return of a formal.
	if len(b.bufferSlots) > 0 {
		if arg := returnedBufferArgument(fn, call); arg != nil {
			if slot := b.bufferSlots[arg.GetId()]; slot != "" {
				b.bufferSlots[call.GetId()] = slot
			}
		}
	}
}

func returnedBufferArgument(fn *ssa.Function, call *ssa.Call) ssa.Value {
	if len(fn.Return) != 1 {
		return nil
	}
	inst, _ := fn.GetValueById(fn.Return[0])
	ret, ok := ssa.ToReturn(inst)
	if !ok || len(ret.Results) != 1 {
		return nil
	}
	value, _ := fn.GetValueById(ret.Results[0])
	param, ok := ssa.ToParameter(value)
	if !ok || param.GetFunc() != fn {
		return nil
	}
	return bufferActual(call, param)
}

// Track sources contributing to a whole-buffer snapshot without changing
// the method's return type or adding synthetic positional arguments.
// A cursor move isn't an erase. For partial overwrites, retain both possible
// contributors. An explicit truncate(0) discards them all.
func (b *singleFileBuilder) bindIOBuffer(method ssa.Value, args pythonArguments, call *ssa.Call) {
	key := method.GetKey()
	if key == nil {
		return
	}
	name := ssa.GetKeyString(key)
	switch name {
	case "getvalue", "write", "writelines", "truncate":
	default:
		return
	}
	receiver := method.GetObject()
	if receiver == nil {
		return
	}
	slot := b.bufferSlots[receiver.GetId()]
	if name == "getvalue" && len(args) == 0 && slot != "" {
		if previous := b.PeekValueInThisFunction(slot); previous != nil {
			call.Binding[ssa.ModeledResultBinding] = previous.GetId()
		}
		return
	}
	if len(args) != 1 || args[0].name != "" || args[0].unpacked != "" {
		return
	}
	value := args[0].value
	switch name {
	case "truncate":
		if size, ok := constantInt(value); ok && size == 0 && slot != "" {
			b.AssignVariable(b.CreateVariableForce(slot), b.EmitConstInst(""))
		}
	case "write", "writelines":
		b.bufferWrite(receiver, value)
	}
}
