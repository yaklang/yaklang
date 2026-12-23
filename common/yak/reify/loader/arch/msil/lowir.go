package msil

import (
	"fmt"
	"sort"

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
		blockOf: make(map[uint32]core.BlockID),
		indexOf: make(map[uint32]int, len(body.Instructions)),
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

// buildBlock emits the instructions of one IL block. An IL block may fall
// through to the next block, so a non-terminal end becomes an explicit jump
// instead of an invented trap.
func (b *functionBuilder) buildBlock(id core.BlockID, start, end uint32, nextBlockID core.BlockID) {
	block := core.Block{ID: id, Address: b.codeBase + uint64(start)}
	stack := make([]core.ValueID, 0, 8)
	stackValid := true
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
	if pops > len(*stack) {
		*stackValid = false
		pops = len(*stack)
	}
	var values []core.Operand
	if *stackValid && pops > 0 {
		start := len(*stack) - pops
		values = make([]core.Operand, 0, pops)
		for _, value := range (*stack)[start:] {
			values = append(values, core.Operand{Kind: core.OperandValue, Value: value})
		}
		*stack = (*stack)[:start]
	} else {
		*stack = (*stack)[:max(0, len(*stack)-pops)]
	}
	address := b.codeBase + uint64(instruction.Offset)
	switch instruction.Name {
	case "switch":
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
		if target, ok := b.targetBlock(instruction); ok {
			block.Instructions = append(block.Instructions, core.Instruction{Kind: core.OpJump, Address: address, Targets: []core.BlockID{target}})
		} else {
			block.Instructions = append(block.Instructions, core.Instruction{Kind: core.OpTrap, Address: address,
				Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "il." + instruction.Name}}})
		}
		return
	case flowCondBranch:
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
