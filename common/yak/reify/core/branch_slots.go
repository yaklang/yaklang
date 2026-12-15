package core

// BranchSlotKind classifies one ordered successor slot of a conditional
// OpBranch terminator: slot 0 is taken (condition true), slot 1 is fallthrough
// (condition false).
type BranchSlotKind string

const (
	BranchSlotLocal      BranchSlotKind = "local"
	BranchSlotExternal   BranchSlotKind = "external"
	BranchSlotUnresolved BranchSlotKind = "unresolved"
)

// BranchSlot describes one semantic branch outcome.
type BranchSlot struct {
	Kind    BranchSlotKind `json:"kind"`
	Block   BlockID        `json:"block,omitempty"`
	Address uint64         `json:"address,omitempty"`
	Symbol  string         `json:"symbol,omitempty"`
	Reason  string         `json:"reason,omitempty"`
}

// LocalBranchSlot constructs an intra-function branch target slot.
func LocalBranchSlot(block BlockID) BranchSlot {
	return BranchSlot{Kind: BranchSlotLocal, Block: block}
}

// ExternalBranchSlot constructs an out-of-region / cross-function branch slot.
func ExternalBranchSlot(address uint64, symbol string) BranchSlot {
	return BranchSlot{Kind: BranchSlotExternal, Address: address, Symbol: symbol}
}

// UnresolvedBranchSlot constructs an undecoded, conflicting, or unknown slot.
func UnresolvedBranchSlot(reason string, address uint64) BranchSlot {
	if reason == "" {
		reason = "unresolved"
	}
	return BranchSlot{Kind: BranchSlotUnresolved, Address: address, Reason: reason}
}

// DecodeLiteralUint64 decodes a LowIR little-endian constant literal.
func DecodeLiteralUint64(literal []byte) uint64 {
	var value uint64
	for i := len(literal) - 1; i >= 0; i-- {
		value = (value << 8) | uint64(literal[i])
	}
	return value
}

func externalSlotFromOperand(op Operand) (BranchSlot, bool) {
	switch op.Kind {
	case OperandConstant:
		if len(op.Literal) > 0 {
			return ExternalBranchSlot(DecodeLiteralUint64(op.Literal), ""), true
		}
	case OperandSymbol:
		if op.Name != "" {
			return ExternalBranchSlot(0, op.Name), true
		}
	}
	return BranchSlot{}, false
}

// ResolveBranchSlots returns the ordered [taken, fallthrough] slots for an
// OpBranch instruction. Explicit BranchSlots take precedence; legacy OpBranch
// encodings without BranchSlots are adapted without losing polarity.
func (ins Instruction) ResolveBranchSlots() [2]BranchSlot {
	if len(ins.BranchSlots) >= 2 {
		return [2]BranchSlot{ins.BranchSlots[0], ins.BranchSlots[1]}
	}
	switch len(ins.Targets) {
	case 0:
		taken := UnresolvedBranchSlot("missing-taken", 0)
		fall := UnresolvedBranchSlot("missing-fallthrough", 0)
		if len(ins.Operands) >= 2 {
			if slot, ok := externalSlotFromOperand(ins.Operands[1]); ok {
				taken = slot
			}
		}
		if len(ins.Operands) >= 3 {
			if slot, ok := externalSlotFromOperand(ins.Operands[2]); ok {
				fall = slot
			}
		}
		return [2]BranchSlot{taken, fall}
	case 1:
		// Legacy x86 lifter convention: when taken left the region, Operands[1]
		// carried the external taken address and Targets[0] was the fallthrough.
		if len(ins.Operands) >= 2 {
			if slot, ok := externalSlotFromOperand(ins.Operands[1]); ok {
				return [2]BranchSlot{slot, LocalBranchSlot(ins.Targets[0])}
			}
		}
		return [2]BranchSlot{LocalBranchSlot(ins.Targets[0]), UnresolvedBranchSlot("missing-fallthrough", 0)}
	default:
		return [2]BranchSlot{LocalBranchSlot(ins.Targets[0]), LocalBranchSlot(ins.Targets[1])}
	}
}

// SetBranchSlots updates BranchSlots, synchronizes Targets to contain only
// local block IDs in slot order, and maintains EffectUnknown when any slot is
// non-local.
func (ins *Instruction) SetBranchSlots(taken, fallthroughSlot BranchSlot) {
	ins.BranchSlots = []BranchSlot{taken, fallthroughSlot}
	var targets []BlockID
	nonLocal := false
	for _, slot := range ins.BranchSlots {
		if slot.Kind == BranchSlotLocal && slot.Block != 0 {
			targets = append(targets, slot.Block)
		} else {
			nonLocal = true
		}
	}
	ins.Targets = targets
	if nonLocal {
		ins.Effects |= EffectUnknown
	} else {
		ins.Effects &^= EffectUnknown
	}
}

// HasNonLocalBranchSlot reports whether an OpBranch has at least one External
// or Unresolved slot.
func (ins Instruction) HasNonLocalBranchSlot() bool {
	if ins.Kind != OpBranch {
		return false
	}
	slots := ins.ResolveBranchSlots()
	return slots[0].Kind != BranchSlotLocal || slots[1].Kind != BranchSlotLocal
}

// LocalBranchTargets returns the local BlockIDs referenced by an OpBranch in
// slot order.
func (ins Instruction) LocalBranchTargets() []BlockID {
	if ins.Kind != OpBranch {
		return ins.Targets
	}
	slots := ins.ResolveBranchSlots()
	out := make([]BlockID, 0, 2)
	for _, slot := range slots {
		if slot.Kind == BranchSlotLocal && slot.Block != 0 {
			out = append(out, slot.Block)
		}
	}
	return out
}
