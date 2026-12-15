package ts2ssa

import "github.com/yaklang/yaklang/common/yak/ssa"

type proxyBinding struct {
	target, handler ssa.Value
}

// Preserve the constructor in the graph. Reads invoke the handler with the
// original target, key and receiver. A literal handler without a get trap
// forwards the read to the target. Unknown handlers retain the dynamic read.
func (b *builder) proxyRead(obj, key ssa.Value) ssa.Value {
	if len(b.proxies) == 0 {
		return nil
	}
	p, ok := b.proxies[obj.GetId()]
	if !ok {
		return nil
	}
	if _, ok := ssa.ToMake(p.handler); !ok {
		return nil
	}
	getter, found := ssa.GetLatestMemberByKeyString(p.handler, "get")
	if !found && !p.handler.Masked() {
		return b.ReadMemberCallValue(p.target, key)
	}
	fn, ok := ssa.ToFunction(getter)
	if !ok {
		return nil
	}
	// Pass the implicit receiver only when the trap can bind it. An
	// unbound extra argument would create a spurious edge from the
	// entire proxy (including unrelated target fields) to the result.
	fn.Build()
	args := []ssa.Value{p.target, key}
	if len(fn.Params) > 2 || fn.VariadicParameterIndex() >= 0 {
		args = append(args, obj)
	}
	return b.EmitCall(b.NewCall(getter, args))
}
