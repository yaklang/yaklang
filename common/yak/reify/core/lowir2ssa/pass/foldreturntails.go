package pass

import "github.com/yaklang/yaklang/common/yak/reify/core"

// foldReturnTails replaces a jump to an acyclic return-only tail with an
// explicit return. The return operand is the current value of the return
// register the architecture declares, so a shared epilogue cannot overwrite the
// value of an earlier branch.
func foldReturnTails(function *core.Function, facts core.ArchFacts) {
	if function == nil || len(function.Blocks) == 0 {
		return
	}
	// The return register belongs to the architecture. Without it the fold has no
	// operand to read, and the tail stays in place.
	returnRegister := facts.Registers.Return
	if returnRegister == "" {
		return
	}
	returnBits := facts.Registers.Width
	if returnBits == 0 {
		returnBits = 64
	}
	blocks := make(map[core.BlockID]core.Block, len(function.Blocks))
	for _, block := range function.Blocks {
		blocks[block.ID] = block
	}
	returnView := registerViewFor(facts, returnRegister, returnBits)

	// Iterative 3-color DFS over blocks to determine which blocks are acyclic
	// side-effect-free return tails. state: 0=unvisited, 1=visiting,
	// 2=returnLike, 3=notReturnLike. Any cycle reachable from a block forces
	// state 3, so every returnLike block is guaranteed acyclic in O(V+E).
	state := make(map[core.BlockID]uint8, len(function.Blocks))
	blockEligible := make(map[core.BlockID]bool, len(function.Blocks))
	for _, b := range function.Blocks {
		if len(b.Instructions) == 0 {
			continue
		}
		last := b.Instructions[len(b.Instructions)-1]
		switch last.Kind {
		case core.OpReturn:
			// Keep explicit computed returns; only a same-view return-register
			// read is equivalent to the synthesized register return.
			if returnsRegisterValue(b, facts, returnView) &&
				!blockWritesReturnRegister(b, facts, returnView) && !blockHasObservableSideEffect(b) {
				blockEligible[b.ID] = true
			}
		case core.OpJump, core.OpBranch, core.OpSwitch:
			if !blockWritesReturnRegister(b, facts, returnView) && !blockHasObservableSideEffect(b) {
				blockEligible[b.ID] = true
			}
		}
	}
	type dfsFrame struct {
		id      core.BlockID
		targets []core.BlockID
		idx     int
	}
	isReturnLike := func(start core.BlockID) bool {
		if st := state[start]; st != 0 {
			return st == 2
		}
		stack := []dfsFrame{{id: start}}
		for len(stack) > 0 {
			top := &stack[len(stack)-1]
			if st := state[top.id]; st == 0 {
				if !blockEligible[top.id] {
					state[top.id] = 3
					stack = stack[:len(stack)-1]
					continue
				}
				block := blocks[top.id]
				last := block.Instructions[len(block.Instructions)-1]
				switch last.Kind {
				case core.OpReturn:
					state[top.id] = 2
					stack = stack[:len(stack)-1]
					continue
				case core.OpJump:
					if len(last.Targets) != 1 {
						state[top.id] = 3
						stack = stack[:len(stack)-1]
						continue
					}
					top.targets = last.Targets
				case core.OpBranch:
					if last.HasNonLocalBranchSlot() || len(last.Targets) != 2 {
						state[top.id] = 3
						stack = stack[:len(stack)-1]
						continue
					}
					top.targets = last.Targets
				default:
					state[top.id] = 3
					stack = stack[:len(stack)-1]
					continue
				}
				state[top.id] = 1
			}
			if top.idx < len(top.targets) {
				next := top.targets[top.idx]
				top.idx++
				switch state[next] {
				case 0:
					stack = append(stack, dfsFrame{id: next})
				case 1, 3:
					// Cycle (back edge) or non-return-like successor.
					state[top.id] = 3
					stack = stack[:len(stack)-1]
				}
				continue
			}
			// All targets resolved to returnLike without cycles.
			allOK := true
			for _, t := range top.targets {
				if state[t] != 2 {
					allOK = false
					break
				}
			}
			if allOK {
				state[top.id] = 2
			} else {
				state[top.id] = 3
			}
			stack = stack[:len(stack)-1]
		}
		return state[start] == 2
	}
	for index := range function.Blocks {
		block := &function.Blocks[index]
		if len(block.Instructions) == 0 {
			continue
		}
		last := block.Instructions[len(block.Instructions)-1]
		if last.Kind != core.OpJump || len(last.Targets) != 1 {
			continue
		}
		target := last.Targets[0]
		if !isReturnLike(target) {
			continue
		}
		var retOps []core.Operand
		if !blockEndsWithFloatXMM0(*block, facts, returnView) {
			retOps = []core.Operand{{
				Kind: core.OperandRegister,
				Name: returnRegister,
				Type: core.ValueType{Kind: core.TypeInteger, Bits: returnBits},
			}}
		}
		block.Instructions[len(block.Instructions)-1] = core.Instruction{
			Kind:     core.OpReturn,
			Operands: retOps,
			Address:  last.Address,
		}
	}
}

// blockEndsWithFloatXMM0 reports whether block writes a scalar float value to
// xmm0 after its last write (if any) to the integer return register. In that
// case, emitting a bare OpReturn lets lowir2ssa select xmm0 via shouldReturnXMM0
// rather than hardcoding the integer return register.
func blockEndsWithFloatXMM0(block core.Block, facts core.ArchFacts, returnView registerView) bool {
	if facts.Registers.Naming != core.RegisterNamingX86 {
		return false
	}
	lastIsFP := false
	for _, instruction := range block.Instructions {
		if instruction.Kind == core.OpCall {
			lastIsFP = false
			continue
		}
		if instruction.Kind != core.OpWriteRegister || len(instruction.Operands) == 0 {
			continue
		}
		operand := instruction.Operands[0]
		if operand.Kind != core.OperandRegister {
			continue
		}
		canonical := registerViewFor(facts, operand.Name, operand.Type.Bits).canonical
		if canonical == "xmm0" && operand.Type.Kind == core.TypeFloat {
			lastIsFP = true
		} else if returnView.canonical != "" && canonical == returnView.canonical {
			lastIsFP = false
		}
	}
	return lastIsFP
}

// Folding synthesizes a single register return. A LowIR value can stand
// for that register only if this tail reads the same view. An earlier read
// could have captured a different value before control reached the tail.
func returnsRegisterValue(block core.Block, facts core.ArchFacts, returnView registerView) bool {
	last := block.Instructions[len(block.Instructions)-1]
	if len(last.Operands) == 0 {
		return true
	}
	if len(last.Operands) != 1 {
		return false
	}
	op := last.Operands[0]
	if op.Kind == core.OperandValue {
		for _, read := range block.Instructions {
			if read.Kind == core.OpReadRegister && len(read.Results) == 1 &&
				read.Results[0].ID == op.Value && len(read.Operands) == 1 {
				op = read.Operands[0]
				break
			}
		}
	}
	return op.Kind == core.OperandRegister && registerViewFor(facts, op.Name, op.Type.Bits) == returnView
}

// blockWritesReturnRegister reports whether a block writes the value the
// function returns. The write can name a narrow view of the register, so both
// sides are canonicalized first.
func blockWritesReturnRegister(block core.Block, facts core.ArchFacts, returnView registerView) bool {
	if returnView.canonical == "" {
		return false
	}
	for _, instruction := range block.Instructions {
		if instruction.Kind != core.OpWriteRegister || len(instruction.Operands) == 0 {
			continue
		}
		operand := instruction.Operands[0]
		if operand.Kind != core.OperandRegister {
			continue
		}
		canonical := registerViewFor(facts, operand.Name, operand.Type.Bits).canonical
		if canonical == returnView.canonical || canonical == "xmm0" {
			return true
		}
	}
	return false
}

// blockHasObservableSideEffect reports whether a block performs any call
// (including non-returning abort/exit/__assert_fail), trap, memory store,
// volatile/trapping/unknown-effect operation, or PHI. Folding past any of these
// would drop observable program behavior.
func blockHasObservableSideEffect(block core.Block) bool {
	for _, instruction := range block.Instructions {
		switch instruction.Kind {
		case core.OpPhi, core.OpCall, core.OpTrap, core.OpStore:
			return true
		case core.OpReturn, core.OpJump, core.OpBranch, core.OpSwitch:
			continue
		case core.OpIntrinsic:
			if instruction.Effects&(core.EffectWriteMemory|core.EffectCall|core.EffectMayTrap|core.EffectVolatile|core.EffectAtomic|core.EffectUnknown) != 0 {
				return true
			}
		default:
			if instruction.Effects&(core.EffectWriteMemory|core.EffectCall|core.EffectMayTrap|core.EffectVolatile|core.EffectAtomic|core.EffectUnknown) != 0 {
				return true
			}
		}
	}
	return false
}

// FoldReturnTails is the exported pass entry point.
func FoldReturnTails(function *core.Function, facts core.ArchFacts) { foldReturnTails(function, facts) }
