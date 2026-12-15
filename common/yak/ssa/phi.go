package ssa

import (
	"fmt"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa/ssautil"
	"golang.org/x/exp/slices"
)

func NewPhi(block *BasicBlock, variable string) *Phi {
	p := &Phi{pending: &loopPhiBindings{},
		Edge: make([]int64, 0, len(block.Preds)),
	}
	p.initValue()
	p.SetName(variable)
	p.SetBlock(block)
	p.SetFunc(block.GetFunc())
	p.GetProgram().SetVirtualRegister(p)
	return p
}

// Loop phis are allocated before their latch is built. Unlike EmitPhi, they
// have no operands when the instruction is registered, so link each use when
// the corresponding input becomes available.
func (p *Phi) appendLoopInput(v Value) {
	v = liveOperand(v)
	if len(p.Edge) == 0 {
		p.closeLoopBindings()
	}
	p.Edge = append(p.Edge, v.GetId())
	v.AddUser(p)
	p.markPersistenceDirty()
}

// SameValue reports whether two handles denote the same SSA definition.
// Multiple wrappers of a persisted instruction denote the same input.
// Unregistered values and rows in different cache generations do not.
func SameValue(a, b Value) bool {
	if a == b {
		return true
	}
	if utils.IsNil(a) || utils.IsNil(b) || a.GetId() <= 0 || a.GetId() != b.GetId() {
		return false
	}
	x, y := a.GetProgram(), b.GetProgram()
	return x != nil && y != nil && (x == y || x.Cache != nil && x.Cache == y.Cache)
}

func SpinHandle(name string, phiValue, header, latch Value) map[string]Value {
	/*
		loop-header:
			init

		loop-condition:
			loop[init, condition,] jump loop-body

		loop-body:
			...
			jump loop-latch;

		loop-latch:
			...
			jump loop-header;
	*/
	ret := make(map[string]Value)
	retT := make(map[string]Value)
	func() {
		// step 1
		// this  value not change in this loop, should replace phi-value to header value
		if SameValue(phiValue, latch) || SameValue(header, latch) {
			ReplaceAllValue(phiValue, header)
			// Member rebinding still needs to resolve the old owner by ID.
			// Drop the loop placeholder once that walk is complete.
			defer retireFoldedValue(phiValue, header)
			defer unlinkMemberUses(phiValue, phiValue.getAnValue().snapshotMemberPairs())

			for name, v := range ReplaceMemberCall(phiValue, header) {
				ret[name] = v
			}

			var CreatePhi func(Value)
			pass := make(map[Value]struct{})
			CreatePhi = func(start Value) {
				if _, ok := pass[start]; ok { // Avoid loops
					return
				} else {
					pass[start] = struct{}{}
				}

				for _, pair := range GetLastWinsMemberPairs(start) {
					k := pair.Key
					v := pair.Member
					res := checkCanMemberCallExist(start, k)
					if find, ok := ret[res.name]; ok {
						phi, ok := ToPhi(phiValue)
						if !ok {
							log.Errorf("phiValue is not a phi %s: %v", name, phiValue)
							return
						}
						if !SameValue(find, v) {
							phit := NewPhi(phi.GetBlock(), res.name)
							phit.appendLoopInput(find)
							phit.appendLoopInput(v)
							phit.SetName(res.name)
							phit.GetProgram().SetVirtualRegister(phit)
							if block := phi.GetBlock(); block != nil && !slices.Contains(block.Phis, phit.GetId()) {
								block.Phis = append(block.Phis, phit.GetId())
							}
							phit.CFGEntryBasicBlock = phi.CFGEntryBasicBlock
							retT[res.name] = phit
						}
					}
				}
				for _, pair := range GetLastWinsMemberPairs(start) {
					v := pair.Member
					CreatePhi(v)
				}
			}

			CreatePhi(header)

			for n, r := range retT {
				ret[n] = r
			}

			ret[name] = header
			return
		}

		// only this value change, create a Phi
		phi, ok := ToPhi(phiValue)
		if !ok {
			log.Errorf("phiValue is not a phi %s: %v", name, phiValue)
			return
		}

		// step 2
		if phi2, ok := ToPhi(latch); ok {
			if index := slices.Index(phi2.Edge, phiValue.GetId()); index != -1 {
				// Record that this edge means "unchanged in this iteration"
				// before it is folded to the pre-loop value; code generation
				// must read the phi's own previous value on such an edge.
				for i := index; i < len(phi2.Edge); i++ {
					if phi2.Edge[i] == phiValue.GetId() {
						phi2.MarkLoopCarriedEdge(i)
					}
				}
				phi2.ReplaceValue(phiValue, header)
				header.AddUser(phi2)
				ret[name] = phi2
				// phi2 的 Edge 已在上方把 phiValue 替换为 header，不能再对 phi2 调用 ReplaceValue(v, to)，
				// 否则 Phi.ReplaceValue 里会找不到 v（即 phiValue）在 Edge 中而打 "phi not use this value"。
				// 因此替换时跳过 phi2，并手动从 phiValue 的 users 中移除 phi2。
				ReplaceValue(phiValue, phi2, func(i Instruction) bool { return i == phi2 })
				phiValue.RemoveUser(phi2)
				previousMembers := phiValue.getAnValue().snapshotMemberPairs()
				for name, v := range ReplaceMemberCall(phiValue, phi2) {
					ret[name] = v
				}
				// for _, ptr := range phi.GetPointer() {
				// 	Point(phi2, ptr)
				// }
				unlinkMemberUses(phiValue, previousMembers)
				retireFoldedValue(phiValue, phi2)
				return
			}
		}

		// step 3
		if headerID := header.GetId(); !slices.Contains(phi.Edge, headerID) {
			phi.appendLoopInput(header)
		}
		if latchID := latch.GetId(); !slices.Contains(phi.Edge, latchID) {
			phi.appendLoopInput(latch)
		}
		phi.SetName(name)
		phi.GetProgram().SetVirtualRegister(phi)
		ret[name] = phiValue
	}()
	return ret
}

var _ ssautil.SpinHandle[Value] = SpinHandle

// Phi types follow predecessor order. Basic types have value semantics:
// a DB-backed build may intern them, while a memory build keeps distinct
// instances. Rich types can still acquire members during construction.
func phiInputType(inputs []Value) Type {
	var types []Type
	seen := make(map[Type]struct{})
	var primitives primitiveAlternatives
	for _, v := range inputs {
		typ := v.GetType()
		if typ.GetTypeKind() == AnyTypeKind {
			continue
		}
		if _, ok := seen[typ]; ok {
			continue
		}
		seen[typ] = struct{}{}
		if primitives.seen(typ) {
			continue
		}
		types = append(types, typ)
	}
	if len(types) == 0 {
		return CreateAnyType()
	}
	return NewOrType(types...)
}

func generatePhi(builder *FunctionBuilder, block *BasicBlock, cfgEntryBlock Value) func(name string, t []Value) Value {
	return func(name string, vs []Value) Value {
		defer func() {
			if msg := recover(); msg != nil {
				log.Errorf("generatePhi panic: %s", msg)
				fmt.Println("name: " + name)
				for _, value := range vs {
					fmt.Println("verbose: " + value.GetShortVerboseName())
				}
				utils.PrintCurrentGoroutineRuntimeStack()

			}
		}()
		if !utils.IsNil(block) {
			recoverBlock := builder.CurrentBlock
			builder.CurrentBlock = block
			defer func() {
				builder.CurrentBlock = recoverBlock
			}()
		}

		if len(vs) == 0 {
			return nil
		}
		vs = livePhiInputs(vs)
		t := phiInputType(vs)
		phi := builder.EmitPhi(name, vs)
		if utils.IsNil(phi) {
			return nil
		}
		phi.SetType(t)
		inheritPhiMemberReceiver(phi, vs)
		phi.GetProgram().SetVirtualRegister(phi)
		phi.GetProgram().SetInstructionWithName(name, phi)
		phi.SetVerboseName(vs[0].GetVerboseName())
		// 不能直接进行cfgEntryBlock.GetId()，即便GetId会判断receiver为nil
		// 但是cfgEntryBlock是接口类型，会产生interface panic
		if !utils.IsNil(cfgEntryBlock) {
			phi.CFGEntryBasicBlock = cfgEntryBlock.GetId()
		} else {
			phi.CFGEntryBasicBlock = -1
		}
		return phi
	}
}

var _ ssautil.MergeHandle[Value] = generatePhi(nil, nil, nil)

// The public variable table stores the last version per name. A nested
// loop can rebind the same placeholder to multiple lexical versions
// before deferred closures resolve their captures. Record the displaced
// versions separately while the loop is open.
type loopPhiBindings struct{ earlier []*Variable }

func (p *Phi) AddVariable(v *Variable) {
	if v != nil {
		p.attachVariable(v.GetName(), v, p)
	}
	p.markPersistenceDirty()
}

func (p *Phi) closeLoopBindings() *loopPhiBindings {
	p.relationsMu.Lock()
	defer p.relationsMu.Unlock()
	prior := p.pending
	p.pending = nil
	return prior
}

func (p *Phi) replaceLoopBindings(to Value) {
	bindings := p.closeLoopBindings()
	if bindings == nil || len(bindings.earlier) == 0 {
		return
	}
	next, _ := ToPhi(to)
	for _, v := range bindings.earlier {
		if current := v.GetValue(); utils.IsNil(current) || current.GetId() != p.GetId() {
			continue
		}
		v.Replace(p, to)
		if next != nil {
			// The outer loop may itself be folded later.
			next.relationsMu.Lock()
			if next.pending != nil {
				next.pending.earlier = append(next.pending.earlier, v)
			}
			next.relationsMu.Unlock()
		}
	}
}
