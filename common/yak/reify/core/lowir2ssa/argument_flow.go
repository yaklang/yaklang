package lowir2ssa

import "github.com/yaklang/yaklang/common/yak/reify/core"

type argumentState uint8

const (
	argumentWritten argumentState = 1 << iota
	argumentClobbered
	argumentConsumed
	argumentRead
)

// Track argument preparation along CFG edges, independently of the order
// in which the SSA converter visits siblings. One assignment may merge
// with the original parameter on another path. A call without a later
// assignment on any path prevents the use of a pre-call register value.
func (c *converter) argumentInputs(fn core.Function) map[core.BlockID][]argumentState {
	names := c.argumentRegisters()
	if len(names) == 0 || len(fn.Blocks) <= 1 {
		return nil
	}
	index := make(map[string]int, len(names))
	for i, name := range names {
		index[c.registerView(name, 0).canonical] = i
	}
	returnIndex := -1
	if ret := c.returnRegister(); ret != "" {
		if i, ok := index[c.registerView(ret, 0).canonical]; ok {
			returnIndex = i
		}
	}
	type transfer struct {
		local  []argumentState
		succs  []core.BlockID
		queued bool
	}
	local := make(map[core.BlockID]*transfer, len(fn.Blocks))
	in := make(map[core.BlockID][]argumentState, len(fn.Blocks))
	work := make([]core.BlockID, 0, len(fn.Blocks))
	for _, block := range fn.Blocks {
		g := &transfer{local: make([]argumentState, len(names)), succs: blockSuccessors(block), queued: true}
		local[block.ID] = g
		in[block.ID] = make([]argumentState, len(names))
		work = append(work, block.ID)
		for _, ins := range block.Instructions {
			switch ins.Kind {
			case core.OpCall:
				for i := range g.local {
					g.local[i] = argumentClobbered
				}
				// Targets such as AArch64 and ARM return in the first argument
				// register. The return value is a real prepared argument for a
				// following call even when no explicit move is emitted.
				if returnIndex >= 0 {
					g.local[returnIndex] = argumentWritten
				}
			case core.OpReadRegister, core.OpWriteRegister:
				if len(ins.Operands) == 0 || ins.Kind == core.OpWriteRegister && len(ins.Operands) < 2 {
					continue
				}
				op := ins.Operands[0]
				if i, ok := index[c.registerView(op.Name, op.Type.Bits).canonical]; ok {
					switch {
					case ins.Kind == core.OpWriteRegister:
						g.local[i] = argumentWritten
					case g.local[i] == 0:
						g.local[i] = argumentRead
					case g.local[i] == argumentWritten:
						g.local[i] = argumentConsumed
					}
				}
			}
		}
	}
	for len(work) > 0 && c.ctx.Err() == nil {
		id := work[0]
		work = work[1:]
		g := local[id]
		g.queued = false
		for _, to := range g.succs {
			succ := local[to]
			if succ == nil {
				continue
			}
			for i, state := range g.local {
				switch state {
				case 0:
					state = in[id][i]
				case argumentRead:
					state = in[id][i]
					if state&argumentWritten != 0 {
						state = state&^argumentWritten | argumentConsumed
					}
				}
				if state&^in[to][i] == 0 {
					continue
				}
				in[to][i] |= state
				if !succ.queued && (succ.local[i] == 0 || succ.local[i] == argumentRead) {
					work = append(work, to)
					succ.queued = true
				}
			}
		}
	}
	return in
}

func (c *converter) enterArgumentState(blockID core.BlockID, inputs map[core.BlockID][]argumentState) {
	c.arguments = 0
	c.localArgs = 0
	c.calledInPath = false
	c.inputArgs = inputs[blockID]
	names := c.argumentRegisters()
	for i, state := range c.inputArgs {
		if i >= len(names) {
			break
		}
		if state&argumentClobbered != 0 {
			c.calledInPath = true
		} else if state&(argumentWritten|argumentConsumed) != 0 {
			c.arguments |= c.argumentBitFor(names[i])
		}
	}
}
