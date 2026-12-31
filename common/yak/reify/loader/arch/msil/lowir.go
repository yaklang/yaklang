package msil

import (
	"encoding/binary"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/loader/internal/dotnetmeta"
)

// opcodeByName maps the mnemonic a decoded instruction carries back to its
// stack effect. The table is static, so one map is enough.
var opcodeByName = func() map[string]cilOpcode {
	result := make(map[string]cilOpcode, 288)
	for _, op := range cilOneByte {
		if op.name != "" {
			result[op.name] = op
		}
	}
	for _, op := range cilTwoByte {
		if op.name != "" {
			result[op.name] = op
		}
	}
	return result
}()

// liftMethod translates one decoded IL method body into LowIR. Each IL
// instruction becomes a structural intrinsic; control flow becomes LowIR
// blocks and edges. The evaluation stack is tracked inside a block so operands
// that are known are attached as value operands. The translation does not
// verify the IL or model exception edges as SSA edges.
func liftMethod(req core.ParseRequest, meta *dotnetmeta.Image, method *dotnetmeta.Method, body *MethodBody) (*core.LowIR, []core.Diagnostic) {
	ir := &core.LowIR{Target: req.Target}
	facts := Facts()
	ir.Frame = facts.Frame
	ir.Registers = facts.Registers
	if meta == nil || method == nil || body == nil {
		return ir, nil
	}
	function, diagnostics := buildFunction(req, meta, method, body, 1)
	ir.Functions = []core.Function{function}
	return ir, diagnostics
}

// buildFunction splits one method body into basic blocks and emits LowIR.
func buildFunction(req core.ParseRequest, meta *dotnetmeta.Image, method *dotnetmeta.Method, body *MethodBody, id core.FunctionID) (core.Function, []core.Diagnostic) {
	name := functionName(meta, method)
	functionSize := uint64(body.HeaderSize) + uint64(body.CodeSize)
	if req.Reader != nil {
		functionSize = uint64(req.Reader.Size())
	}
	builder := &functionBuilder{
		meta:     meta,
		method:   method,
		body:     body,
		codeBase: req.Address + uint64(body.HeaderSize),
		function: core.Function{
			ID: id, Name: name, Address: req.Address,
			Size: functionSize, Boundary: core.BoundarySymbol,
		},
		blockOf:    make(map[uint32]core.BlockID),
		indexOf:    make(map[uint32]int, len(body.Instructions)),
		blockStart: make(map[core.BlockID]uint32),
		blockEnd:   make(map[core.BlockID]uint32),
		blockNext:  make(map[core.BlockID]core.BlockID),
	}
	for index := range body.Instructions {
		instruction := body.Instructions[index]
		builder.indexOf[instruction.Offset] = index
	}
	leaders := builder.leaders()
	sort.Slice(leaders, func(i, j int) bool { return leaders[i] < leaders[j] })
	filtered := make([]uint32, 0, len(leaders))
	for _, leader := range leaders {
		if _, ok := builder.indexOf[leader]; ok {
			filtered = append(filtered, leader)
		}
	}
	leaders = filtered
	if len(leaders) == 0 || leaders[0] != 0 {
		leaders = append([]uint32{0}, leaders...)
	}
	for index, leader := range leaders {
		builder.blockOf[leader] = core.BlockID(index + 1)
	}
	builder.nextBlock = core.BlockID(len(leaders) + 1)
	for index, leader := range leaders {
		end := uint32(body.CodeSize)
		nextBlockID := core.BlockID(0)
		if index+1 < len(leaders) {
			end = leaders[index+1]
			nextBlockID = builder.blockOf[end]
		}
		blockID := core.BlockID(index + 1)
		builder.blockStart[blockID] = leader
		builder.blockEnd[blockID] = end
		builder.blockNext[blockID] = nextBlockID
	}
	builder.entryDepth = builder.computeEntryDepths()
	for index, leader := range leaders {
		end := builder.blockEnd[core.BlockID(index+1)]
		nextBlockID := builder.blockNext[core.BlockID(index+1)]
		builder.buildBlock(core.BlockID(index+1), leader, end, nextBlockID)
	}
	// Synthetic switch blocks reference selector values defined in an IL block.
	// Appending them after every IL block keeps each value defined before use.
	builder.function.Blocks = append(builder.function.Blocks, builder.synthetic...)
	return builder.function, builder.diagnostics
}

type functionBuilder struct {
	meta        *dotnetmeta.Image
	method      *dotnetmeta.Method
	body        *MethodBody
	codeBase    uint64
	function    core.Function
	blockOf     map[uint32]core.BlockID
	indexOf     map[uint32]int
	blockStart  map[core.BlockID]uint32
	blockEnd    map[core.BlockID]uint32
	blockNext   map[core.BlockID]core.BlockID
	entryDepth  map[core.BlockID]int
	nextBlock   core.BlockID
	nextValue   core.ValueID
	synthetic   []core.Block
	diagnostics []core.Diagnostic
}

// leaders returns the IL offsets that begin a basic block: the method entry,
// every branch target, the instruction after a terminator, and every
// exception-region boundary.
func (b *functionBuilder) leaders() []uint32 {
	leaders := make(map[uint32]bool)
	leaders[0] = true
	for _, instruction := range b.body.Instructions {
		for _, target := range instruction.Targets {
			leaders[target] = true
		}
		if isTerminator(instruction.Name) {
			next := instruction.Offset + instruction.Size
			if next < b.body.CodeSize {
				leaders[next] = true
			}
		}
	}
	for _, handler := range b.body.ExceptionHandlers {
		leaders[handler.TryOffset] = true
		leaders[handler.HandlerOffset] = true
		leaders[handler.TryOffset+handler.TryLength] = true
		leaders[handler.HandlerOffset+handler.HandlerLength] = true
	}
	result := make([]uint32, 0, len(leaders))
	for offset := range leaders {
		if offset < b.body.CodeSize {
			result = append(result, offset)
		}
	}
	return result
}

// computeEntryDepths runs a forward dataflow pass over the IL evaluation stack.
// A block whose entry depth is known and non-zero reads its incoming values from
// virtual slots il_s0..il_sN; predecessors write those slots before branching.
func (b *functionBuilder) computeEntryDepths() map[core.BlockID]int {
	known := make(map[core.BlockID]int)
	known[1] = 0
	if len(b.blockStart) == 0 {
		return known
	}
	for iteration := 0; iteration < len(b.blockStart)*8+8; iteration++ {
		changed := false
		for id := core.BlockID(1); id <= core.BlockID(len(b.blockStart)); id++ {
			depth, ok := known[id]
			if !ok || depth < 0 {
				continue
			}
			exitDepth, successors, ok := b.simulateBlock(id, depth)
			if !ok {
				known[id] = -1
				changed = true
				continue
			}
			for _, succ := range successors {
				if succ == 0 {
					continue
				}
				if previous, exists := known[succ]; !exists {
					known[succ] = exitDepth
					changed = true
				} else if previous >= 0 && previous != exitDepth {
					if succ == 1 {
						continue
					}
					known[succ] = -1
					changed = true
				}
			}
		}
		if !changed {
			break
		}
	}
	result := make(map[core.BlockID]int, len(known))
	for id, depth := range known {
		if depth >= 0 {
			result[id] = depth
		}
	}
	return result
}

func (b *functionBuilder) simulateBlock(id core.BlockID, entryDepth int) (int, []core.BlockID, bool) {
	start, ok := b.blockStart[id]
	if !ok {
		return 0, nil, false
	}
	end := b.blockEnd[id]
	startIndex, ok := b.indexOf[start]
	if !ok {
		return 0, nil, false
	}
	depth := entryDepth
	var last Instruction
	found := false
	for index := startIndex; index < len(b.body.Instructions); index++ {
		instruction := b.body.Instructions[index]
		if instruction.Offset >= end {
			break
		}
		last = instruction
		found = true
		pops, pushes, ok := b.stackEffect(instruction)
		if !ok || depth < pops {
			return 0, nil, false
		}
		depth = depth - pops + pushes
	}
	if !found {
		return depth, b.successors(id, Instruction{}), true
	}
	return depth, b.successors(id, last), true
}

func (b *functionBuilder) successors(id core.BlockID, last Instruction) []core.BlockID {
	result := make([]core.BlockID, 0, 2)
	next := b.blockNext[id]
	addFallthrough := func() {
		if next != 0 {
			result = append(result, next)
		}
	}
	if last.Name == "" {
		addFallthrough()
		return result
	}
	if last.Name == "switch" {
		for _, target := range last.Targets {
			if blockID, ok := b.blockOf[target]; ok {
				result = append(result, blockID)
			}
		}
		if fallthroughBlock, ok := b.blockOf[last.Offset+last.Size]; ok {
			result = append(result, fallthroughBlock)
		} else {
			addFallthrough()
		}
		return result
	}
	op, known := opcodeByName[last.Name]
	if !known {
		addFallthrough()
		return result
	}
	switch op.flow {
	case flowReturn, flowThrow, flowBreak:
		return nil
	case flowBranch:
		for _, target := range last.Targets {
			if blockID, ok := b.blockOf[target]; ok {
				result = append(result, blockID)
			}
		}
		if len(result) == 0 {
			addFallthrough()
		}
		return result
	case flowCondBranch:
		for _, target := range last.Targets {
			if blockID, ok := b.blockOf[target]; ok {
				result = append(result, blockID)
			}
		}
		if fallthroughBlock, ok := b.blockOf[last.Offset+last.Size]; ok {
			result = append(result, fallthroughBlock)
		} else {
			addFallthrough()
		}
		return result
	default:
		addFallthrough()
		return result
	}
}

func (b *functionBuilder) stackEffect(instruction Instruction) (pops, pushes int, ok bool) {
	if instruction.Name == "ret" {
		if b.method.ReturnType != "" && b.method.ReturnType != "void" {
			return 1, 0, true
		}
		return 0, 0, true
	}
	if instruction.Name == "switch" {
		return 1, 0, true
	}
	if op, known := opcodeByName[instruction.Name]; known && op.pop >= 0 && op.push >= 0 {
		return int(op.pop), int(op.push), true
	}
	switch instruction.Name {
	case "call", "callvirt", "newobj", "calli", "jmp":
		return b.callEffect(instruction)
	case "dup":
		return 1, 2, true
	case "pop":
		return 1, 0, true
	}
	return 0, 0, false
}

// buildBlock emits the instructions of one IL block. An IL block may fall
// through to the next block, so a non-terminal end becomes an explicit jump
// instead of an invented trap.
func (b *functionBuilder) buildBlock(id core.BlockID, start, end uint32, nextBlockID core.BlockID) {
	block := core.Block{ID: id, Address: b.codeBase + uint64(start)}
	stack := make([]core.ValueID, 0, 8)
	stackValid := true
	if depth, ok := b.entryDepth[id]; ok && depth > 0 {
		for slot := 0; slot < depth; slot++ {
			valueID := b.newValue()
			block.Instructions = append(block.Instructions, core.Instruction{
				Kind:    core.OpReadRegister,
				Address: block.Address,
				Operands: []core.Operand{{
					Kind: core.OperandRegister, Name: fmt.Sprintf("il_s%d", slot), Type: integerValueType(),
				}},
				Results: []core.Value{{ID: valueID, Type: integerValueType()}},
				Effects: core.EffectReadRegister,
			})
			stack = append(stack, valueID)
		}
	}
	startIndex, ok := b.indexOf[start]
	if !ok {
		return
	}
	for index := startIndex; index < len(b.body.Instructions); index++ {
		instruction := b.body.Instructions[index]
		if instruction.Offset >= end {
			break
		}
		b.emit(&block, instruction, &stack, &stackValid, end)
	}
	if len(block.Instructions) == 0 || !isTerminatorKind(block.Instructions[len(block.Instructions)-1].Kind) {
		if nextBlockID != 0 {
			address := block.Address
			if len(block.Instructions) > 0 {
				address = block.Instructions[len(block.Instructions)-1].Address
			}
			b.writeStackSlots(&block, stack, address)
			block.Instructions = append(block.Instructions, core.Instruction{
				Kind: core.OpJump, Address: block.Address, Targets: []core.BlockID{nextBlockID},
			})
		} else {
			block.Instructions = append(block.Instructions, core.Instruction{
				Kind: core.OpTrap, Address: block.Address,
				Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "il.fallthrough"}},
			})
			b.addDiagnostic("il-block-end", start, "block does not end in a control transfer")
		}
	}
	b.function.Blocks = append(b.function.Blocks, block)
}

func integerValueType() core.ValueType {
	return core.ValueType{Kind: core.TypeInteger, Bits: 64}
}

func registerOperand(name string) core.Operand {
	return core.Operand{Kind: core.OperandRegister, Name: name, Type: integerValueType()}
}

func valueOperand(id core.ValueID) core.Operand {
	return core.Operand{Kind: core.OperandValue, Value: id, Type: integerValueType()}
}

func (b *functionBuilder) writeStackSlots(block *core.Block, stack []core.ValueID, address uint64) {
	for slot, valueID := range stack {
		block.Instructions = append(block.Instructions, core.Instruction{
			Kind:     core.OpWriteRegister,
			Address:  address,
			Operands: []core.Operand{registerOperand(fmt.Sprintf("il_s%d", slot)), valueOperand(valueID)},
			Effects:  core.EffectWriteRegister,
		})
	}
}

// emit appends the LowIR form of one IL instruction.
func (b *functionBuilder) emit(block *core.Block, instruction Instruction, stack *[]core.ValueID, stackValid *bool, blockEnd uint32) {
	op, known := opcodeByName[instruction.Name]
	pops, pushes := 0, 0
	variable := false
	if known {
		pops, pushes = int(op.pop), int(op.push)
		if op.pop < 0 || op.push < 0 {
			variable = true
		}
	} else {
		variable = true
	}
	if instruction.Name == "ret" {
		pops = 0
		if b.method.ReturnType != "" && b.method.ReturnType != "void" {
			pops = 1
		}
		variable = false
	}
	if variable {
		var ok bool
		pops, pushes, ok = b.callEffect(instruction)
		if !ok {
			*stackValid = false
			pops, pushes = 0, 0
		}
	}
	address := b.codeBase + uint64(instruction.Offset)

	// Stack-manipulating instructions need to inspect the live stack before the
	// generic pop logic below.
	if instruction.Name == "dup" {
		if *stackValid && len(*stack) > 0 {
			top := (*stack)[len(*stack)-1]
			result := core.Value{ID: b.newValue(), Type: integerValueType()}
			block.Instructions = append(block.Instructions, core.Instruction{
				Kind: core.OpCopy, Address: address,
				Operands: []core.Operand{valueOperand(top)},
				Results:  []core.Value{result},
			})
			*stack = append(*stack, result.ID)
			return
		}
	}
	if instruction.Name == "pop" {
		if *stackValid && len(*stack) > 0 {
			*stack = (*stack)[:len(*stack)-1]
			block.Instructions = append(block.Instructions, core.Instruction{Kind: core.OpNop, Address: address})
			return
		}
	}

	// Constants, arguments and locals do not consume stack operands.
	if result, handled := b.emitDirectInstruction(block, instruction, address); handled {
		if result != nil {
			*stack = append(*stack, result.ID)
		}
		return
	}

	if pops > len(*stack) {
		*stackValid = false
		pops = len(*stack)
	}
	var values []core.Operand
	knownOperands := *stackValid && len(*stack) >= pops
	if *stackValid && pops > 0 {
		start := len(*stack) - pops
		values = make([]core.Operand, 0, pops)
		for _, value := range (*stack)[start:] {
			values = append(values, valueOperand(value))
		}
		*stack = (*stack)[:start]
	} else {
		*stack = (*stack)[:max(0, len(*stack)-pops)]
	}
	switch instruction.Name {
	case "switch":
		b.writeStackSlots(block, *stack, address)
		b.emitSwitch(block, instruction, values, address, blockEnd)
		return
	}
	switch op.flow {
	case flowReturn:
		block.Instructions = append(block.Instructions, core.Instruction{Kind: core.OpReturn, Address: address, Operands: values})
		return
	case flowThrow:
		operands := values
		if len(operands) == 0 {
			operands = []core.Operand{{Kind: core.OperandSymbol, Name: "il." + instruction.Name}}
		}
		block.Instructions = append(block.Instructions, core.Instruction{Kind: core.OpTrap, Address: address, Operands: operands})
		return
	case flowBranch:
		b.writeStackSlots(block, *stack, address)
		if target, ok := b.targetBlock(instruction); ok {
			block.Instructions = append(block.Instructions, core.Instruction{Kind: core.OpJump, Address: address, Targets: []core.BlockID{target}})
		} else {
			block.Instructions = append(block.Instructions, core.Instruction{Kind: core.OpTrap, Address: address,
				Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "il." + instruction.Name}}})
		}
		return
	case flowCondBranch:
		b.writeStackSlots(block, *stack, address)
		target, ok := b.targetBlock(instruction)
		fallthroughBlock, fallthroughOK := b.blockOf[instruction.Offset+instruction.Size]
		if !ok || !fallthroughOK {
			block.Instructions = append(block.Instructions, core.Instruction{Kind: core.OpTrap, Address: address,
				Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "il." + instruction.Name}}})
			return
		}
		condition := values
		if len(condition) == 0 {
			condition = []core.Operand{{Kind: core.OperandSymbol, Name: "il." + instruction.Name}}
		}
		block.Instructions = append(block.Instructions, core.Instruction{
			Kind: core.OpBranch, Address: address, Operands: condition,
			Targets: []core.BlockID{target, fallthroughBlock},
		})
		return
	case flowBreak, flowMeta:
		block.Instructions = append(block.Instructions, core.Instruction{Kind: core.OpTrap, Address: address,
			Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "il." + instruction.Name}}})
		return
	}
	if instruction.Name == "nop" {
		block.Instructions = append(block.Instructions, core.Instruction{Kind: core.OpNop, Address: address})
		return
	}
	// Standard arithmetic, bitwise, comparison, call and local-store lifting
	// applies only when every stack operand is known.
	if knownOperands {
		if handled := b.emitStandardOperation(block, instruction, values, address, pops, pushes); handled {
			if pushes > 0 {
				last := block.Instructions[len(block.Instructions)-1]
				for _, result := range last.Results {
					*stack = append(*stack, result.ID)
				}
			}
			return
		}
	}
	name := "il." + instruction.Name
	if instruction.Operand != "" {
		name += " " + instruction.Operand
	}
	operands := make([]core.Operand, 0, len(values)+1)
	operands = append(operands, core.Operand{Kind: core.OperandSymbol, Name: name})
	operands = append(operands, values...)
	var results []core.Value
	if pushes > 0 {
		value := core.Value{ID: b.newValue(), Type: core.ValueType{Kind: core.TypeOpaque, Bits: 64}}
		results = append(results, value)
		for index := 0; index < pushes; index++ {
			*stack = append(*stack, value.ID)
		}
	}
	block.Instructions = append(block.Instructions, core.Instruction{
		Kind: core.OpIntrinsic, Address: address, Operands: operands, Results: results,
	})
}

// emitDirectInstruction lifts instructions with no stack operands (constants,
// ldarg and ldloc) or local stores. It returns the pushed result, if any.
func (b *functionBuilder) emitDirectInstruction(block *core.Block, instruction Instruction, address uint64) (*core.Value, bool) {
	switch {
	case instruction.Name == "ldc.i4" || strings.HasPrefix(instruction.Name, "ldc.i4.") || instruction.Name == "ldc.i8":
		value, ok := parseILConstant(instruction)
		if !ok {
			return nil, false
		}
		literal := make([]byte, 8)
		binary.LittleEndian.PutUint64(literal, uint64(value))
		result := core.Value{ID: b.newValue(), Type: integerValueType()}
		block.Instructions = append(block.Instructions, core.Instruction{
			Kind:    core.OpConstant,
			Address: address,
			Operands: []core.Operand{{
				Kind: core.OperandConstant, Type: integerValueType(), Literal: literal,
			}},
			Results: []core.Value{result},
		})
		return &result, true
	case instruction.Name == "ldarg" || strings.HasPrefix(instruction.Name, "ldarg."):
		index, ok := ilArgIndex(instruction)
		if !ok {
			return nil, false
		}
		return b.emitRegisterReadInstruction(block, fmt.Sprintf("p%d", index), address), true
	case instruction.Name == "ldloc" || strings.HasPrefix(instruction.Name, "ldloc."):
		index, ok := ilLocalIndex(instruction)
		if !ok {
			return nil, false
		}
		return b.emitRegisterReadInstruction(block, fmt.Sprintf("il_l%d", index), address), true
	}
	return nil, false
}

func (b *functionBuilder) emitRegisterReadInstruction(block *core.Block, register string, address uint64) *core.Value {
	result := core.Value{ID: b.newValue(), Type: integerValueType()}
	block.Instructions = append(block.Instructions, core.Instruction{
		Kind:     core.OpReadRegister,
		Address:  address,
		Operands: []core.Operand{registerOperand(register)},
		Results:  []core.Value{result},
		Effects:  core.EffectReadRegister,
	})
	return &result
}

func parseILConstant(instruction Instruction) (int64, bool) {
	switch instruction.Name {
	case "ldc.i4.m1":
		return -1, true
	case "ldc.i4.0", "ldc.i4.1", "ldc.i4.2", "ldc.i4.3", "ldc.i4.4", "ldc.i4.5", "ldc.i4.6", "ldc.i4.7", "ldc.i4.8":
		value, err := strconv.ParseInt(strings.TrimPrefix(instruction.Name, "ldc.i4."), 10, 64)
		return value, err == nil
	case "ldc.i4", "ldc.i4.s", "ldc.i8":
		value, err := strconv.ParseInt(strings.TrimSpace(instruction.Operand), 10, 64)
		return value, err == nil
	}
	return 0, false
}

func ilArgIndex(instruction Instruction) (int, bool) {
	if instruction.Name == "ldarg" || instruction.Name == "ldarg.s" {
		return parseIndexedOperand(instruction.Operand, "A_")
	}
	if suffix, ok := strings.CutPrefix(instruction.Name, "ldarg."); ok {
		value, err := strconv.Atoi(suffix)
		return value, err == nil
	}
	return 0, false
}

func ilLocalIndex(instruction Instruction) (int, bool) {
	if instruction.Name == "ldloc" || instruction.Name == "ldloc.s" || instruction.Name == "stloc" || instruction.Name == "stloc.s" {
		return parseIndexedOperand(instruction.Operand, "V_")
	}
	if suffix, ok := strings.CutPrefix(instruction.Name, "ldloc."); ok {
		value, err := strconv.Atoi(suffix)
		return value, err == nil
	}
	if suffix, ok := strings.CutPrefix(instruction.Name, "stloc."); ok {
		value, err := strconv.Atoi(suffix)
		return value, err == nil
	}
	return 0, false
}

func parseIndexedOperand(operand, prefix string) (int, bool) {
	value, err := strconv.Atoi(strings.TrimPrefix(strings.TrimSpace(operand), prefix))
	return value, err == nil
}

// emitStandardOperation lifts arithmetic, comparison, call and local-store
// instructions whose stack operands are known.
func (b *functionBuilder) emitStandardOperation(block *core.Block, instruction Instruction, values []core.Operand, address uint64, pops, pushes int) bool {
	if strings.HasPrefix(instruction.Name, "stloc") {
		index, ok := ilLocalIndex(instruction)
		if !ok || len(values) < 1 {
			return false
		}
		block.Instructions = append(block.Instructions, core.Instruction{
			Kind:     core.OpWriteRegister,
			Address:  address,
			Operands: []core.Operand{registerOperand(fmt.Sprintf("il_l%d", index)), values[0]},
			Effects:  core.EffectWriteRegister,
		})
		return true
	}
	switch instruction.Name {
	case "call", "callvirt", "newobj":
		if len(values) != pops {
			return false
		}
		target := strings.TrimSpace(instruction.Operand)
		if instruction.Token != 0 && b.meta != nil {
			if resolved := strings.TrimSpace(b.meta.MethodDisplayToken(instruction.Token)); resolved != "" {
				target = resolved
			}
		}
		if target == "" {
			target = "il." + instruction.Name
		}
		operands := make([]core.Operand, 0, len(values)+1)
		operands = append(operands, core.Operand{Kind: core.OperandSymbol, Name: target})
		operands = append(operands, values...)
		var results []core.Value
		if pushes > 0 {
			results = append(results, core.Value{ID: b.newValue(), Type: integerValueType()})
		}
		block.Instructions = append(block.Instructions, core.Instruction{
			Kind: core.OpCall, Address: address, Operands: operands, Results: results,
			Effects: core.EffectCall | core.EffectMayTrap | core.EffectUnknown,
		})
		return true
	}
	binaryOp, swap, ok := ilBinaryOpcode(instruction.Name)
	if ok {
		if len(values) != 2 {
			return false
		}
		if swap {
			values[0], values[1] = values[1], values[0]
		}
		result := core.Value{ID: b.newValue(), Type: integerValueType()}
		block.Instructions = append(block.Instructions, core.Instruction{
			Kind: binaryOp, Address: address, Operands: values, Results: []core.Value{result},
		})
		return true
	}
	unaryOp, ok := ilUnaryOpcode(instruction.Name)
	if ok {
		if len(values) != 1 {
			return false
		}
		result := core.Value{ID: b.newValue(), Type: integerValueType()}
		block.Instructions = append(block.Instructions, core.Instruction{
			Kind: unaryOp, Address: address, Operands: values, Results: []core.Value{result},
		})
		return true
	}
	return false
}

func ilBinaryOpcode(name string) (core.Opcode, bool, bool) {
	switch name {
	case "add":
		return core.OpAdd, false, true
	case "sub":
		return core.OpSub, false, true
	case "mul":
		return core.OpMul, false, true
	case "div":
		return core.OpSDiv, false, true
	case "div.un":
		return core.OpUDiv, false, true
	case "rem", "rem.un":
		return core.OpMod, false, true
	case "and":
		return core.OpAnd, false, true
	case "or":
		return core.OpOr, false, true
	case "xor":
		return core.OpXor, false, true
	case "shl":
		return core.OpShl, false, true
	case "shr":
		return core.OpAShr, false, true
	case "shr.un":
		return core.OpLShr, false, true
	case "ceq":
		return core.OpEqual, false, true
	case "clt":
		return core.OpSLess, false, true
	case "clt.un":
		return core.OpULess, false, true
	case "cgt":
		return core.OpSLess, true, true
	case "cgt.un":
		return core.OpULess, true, true
	}
	return "", false, false
}

func ilUnaryOpcode(name string) (core.Opcode, bool) {
	switch name {
	case "neg":
		return core.OpNeg, true
	case "not":
		return core.OpNot, true
	}
	return "", false
}

// emitSwitch converts a switch into a chain of two-way branches so every case
// keeps a control-flow edge. The selector value is attached when the stack
// state before the switch is known.
func (b *functionBuilder) emitSwitch(block *core.Block, instruction Instruction, values []core.Operand, address uint64, blockEnd uint32) {
	fallthroughBlock, fallthroughOK := b.blockOf[instruction.Offset+instruction.Size]
	if len(instruction.Targets) == 0 {
		if fallthroughOK {
			block.Instructions = append(block.Instructions, core.Instruction{Kind: core.OpJump, Address: address, Targets: []core.BlockID{fallthroughBlock}})
		} else {
			block.Instructions = append(block.Instructions, core.Instruction{Kind: core.OpTrap, Address: address,
				Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "il.switch"}}})
		}
		return
	}
	cases := make([]core.BlockID, 0, len(instruction.Targets))
	for _, target := range instruction.Targets {
		if blockID, ok := b.blockOf[target]; ok {
			cases = append(cases, blockID)
		} else {
			b.addDiagnostic("il-block-target", instruction.Offset, fmt.Sprintf("switch targets IL_%04x outside the decoded blocks", target))
		}
	}
	if len(cases) == 0 {
		if fallthroughOK {
			block.Instructions = append(block.Instructions, core.Instruction{Kind: core.OpJump, Address: address, Targets: []core.BlockID{fallthroughBlock}})
		}
		return
	}
	chainStart := b.nextBlock
	b.nextBlock += core.BlockID(len(cases))
	condition := values
	if len(condition) == 0 {
		condition = []core.Operand{{Kind: core.OperandSymbol, Name: "il.switch"}}
	}
	block.Instructions = append(block.Instructions, core.Instruction{Kind: core.OpJump, Address: address, Targets: []core.BlockID{chainStart}})
	for index, caseBlock := range cases {
		chainID := chainStart + core.BlockID(index)
		next := core.BlockID(0)
		if index+1 < len(cases) {
			next = chainID + 1
		} else if fallthroughOK {
			next = fallthroughBlock
		}
		chain := core.Block{ID: chainID, Address: address}
		if next == 0 {
			chain.Instructions = append(chain.Instructions, core.Instruction{Kind: core.OpJump, Address: address, Targets: []core.BlockID{caseBlock}})
		} else {
			chain.Instructions = append(chain.Instructions, core.Instruction{
				Kind: core.OpBranch, Address: address, Operands: condition, Targets: []core.BlockID{caseBlock, next},
			})
		}
		b.synthetic = append(b.synthetic, chain)
	}
}

// callEffect returns the evaluation-stack effect of a call-family instruction.
func (b *functionBuilder) callEffect(instruction Instruction) (pops, pushes int, ok bool) {
	switch instruction.Name {
	case "call", "callvirt", "newobj", "calli", "jmp":
	default:
		return 0, 0, false
	}
	token, err := instructionToken(instruction)
	if err != nil {
		return 0, 0, false
	}
	info, err := b.meta.MethodStackInfo(token, instruction.Name == "calli")
	if err != nil {
		return 0, 0, false
	}
	pops = info.Parameters
	if info.HasThis && instruction.Name != "newobj" {
		pops++
	}
	if instruction.Name == "newobj" {
		return pops, 1, true
	}
	if instruction.Name == "calli" {
		pops++ // the function pointer is on the stack below the arguments
	}
	if info.ReturnType != "" && info.ReturnType != "void" {
		pushes = 1
	}
	return pops, pushes, true
}

// instructionToken returns the raw metadata token a token operand decoded.
func instructionToken(instruction Instruction) (uint32, error) {
	if instruction.Token == 0 {
		return 0, fmt.Errorf("instruction %s carries no numeric token", instruction.Name)
	}
	return instruction.Token, nil
}

func (b *functionBuilder) targetBlock(instruction Instruction) (core.BlockID, bool) {
	if len(instruction.Targets) != 1 {
		return 0, false
	}
	block, ok := b.blockOf[instruction.Targets[0]]
	return block, ok
}

func (b *functionBuilder) newValue() core.ValueID {
	b.nextValue++
	return b.nextValue
}

func (b *functionBuilder) addDiagnostic(code string, offset uint32, message string) {
	b.diagnostics = append(b.diagnostics, core.Diagnostic{
		Code: code, Message: fmt.Sprintf("method 0x%08x IL_%04x: %s", b.method.Token, offset, message),
	})
}

func isTerminator(name string) bool {
	switch name {
	case "ret", "throw", "rethrow", "endfinally", "endfilter", "jmp", "br", "br.s", "leave", "leave.s":
		return true
	}
	op, ok := opcodeByName[name]
	return ok && (op.flow == flowCondBranch || op.flow == flowReturn || op.flow == flowThrow)
}

func isTerminatorKind(kind core.Opcode) bool {
	switch kind {
	case core.OpJump, core.OpBranch, core.OpReturn, core.OpTrap:
		return true
	}
	return false
}

func functionName(meta *dotnetmeta.Image, method *dotnetmeta.Method) string {
	if method == nil {
		return ""
	}
	if name := meta.MethodSymbolName(method); name != "" {
		return name
	}
	if method.Signature != "" {
		return method.Signature
	}
	return method.Name
}
