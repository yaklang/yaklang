package clr

import (
	"fmt"
	"sort"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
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

// LowIR translates IL method bodies into LowIR. Each IL instruction becomes a
// structural intrinsic; control flow becomes LowIR blocks and edges. The
// evaluation stack is tracked inside a block so operands that are known are
// attached as value operands. The translation does not verify the IL or model
// exception edges as SSA edges.
//
// A nil selected slice means every method that carries an IL body.
func (s *Session) LowIR(selected []*core.ManagedMethod) (*core.LowIR, []core.Diagnostic, error) {
	if selected == nil {
		for index := range s.image.Methods {
			if s.image.Methods[index].IsIL() {
				selected = append(selected, &s.image.Methods[index])
			}
		}
	}
	ir := &core.LowIR{Target: s.target}
	var diagnostics []core.Diagnostic
	for _, method := range selected {
		if method == nil || !method.IsIL() {
			continue
		}
		body := method.Body
		if body == nil {
			decoded, methodDiagnostics, err := s.DecodeMethod(method)
			diagnostics = append(diagnostics, methodDiagnostics...)
			if err != nil {
				diagnostics = append(diagnostics, core.Diagnostic{
					Code:    "il-decode-error",
					Message: fmt.Sprintf("method 0x%08x %s: %v", method.Token, method.Name, err),
				})
				continue
			}
			body = decoded
		}
		function, functionDiagnostics := s.buildFunction(method, body, core.FunctionID(len(ir.Functions)+1))
		diagnostics = append(diagnostics, functionDiagnostics...)
		ir.Functions = append(ir.Functions, function)
	}
	if len(ir.Functions) == 0 {
		return nil, diagnostics, fmt.Errorf("CLR: no IL method bodies to lift")
	}
	return ir, diagnostics, nil
}

// buildFunction splits one method body into basic blocks and emits LowIR.
func (s *Session) buildFunction(method *core.ManagedMethod, body *core.ManagedMethodBody, id core.FunctionID) (core.Function, []core.Diagnostic) {
	builder := &functionBuilder{
		session: s,
		method:  method,
		body:    body,
		function: core.Function{
			ID: id, Name: functionName(method), Address: s.sections.Base + uint64(method.RVA),
			Size: uint64(body.CodeSize), Boundary: core.BoundarySymbol,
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
	session     *Session
	method      *core.ManagedMethod
	body        *core.ManagedMethodBody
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
	block := core.Block{ID: id, Address: b.function.Address + uint64(start)}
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
func (b *functionBuilder) emit(block *core.Block, instruction core.ManagedInstruction, stack *[]core.ValueID, stackValid *bool, blockEnd uint32) {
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
	address := b.function.Address + uint64(instruction.Offset)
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
func (b *functionBuilder) emitSwitch(block *core.Block, instruction core.ManagedInstruction, values []core.Operand, address uint64, blockEnd uint32) {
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
func (b *functionBuilder) callEffect(instruction core.ManagedInstruction) (pops, pushes int, ok bool) {
	switch instruction.Name {
	case "call", "callvirt", "newobj", "calli", "jmp":
	default:
		return 0, 0, false
	}
	token, err := instructionToken(instruction)
	if err != nil {
		return 0, 0, false
	}
	signature, err := b.session.signatureOfToken(token, instruction.Name == "calli")
	if err != nil {
		return 0, 0, false
	}
	pops = signature.parameters
	if signature.hasThis && instruction.Name != "newobj" {
		pops++
	}
	if instruction.Name == "newobj" {
		return pops, 1, true
	}
	if instruction.Name == "calli" {
		pops++ // the function pointer is on the stack below the arguments
	}
	if signature.returnType != "" && signature.returnType != "void" {
		pushes = 1
	}
	return pops, pushes, true
}

// signatureInfo is the stack-relevant part of a method signature.
type signatureInfo struct {
	parameters int
	returnType string
	hasThis    bool
}

// signatureOfToken resolves a method token to its stack effect.
func (s *Session) signatureOfToken(token uint32, calli bool) (signatureInfo, error) {
	if calli {
		blob, err := s.standaloneSignature(token)
		if err != nil {
			return signatureInfo{}, err
		}
		callConv, returnType, parameters, _, err := s.resolution.methodSignature(blob)
		if err != nil {
			return signatureInfo{}, err
		}
		return signatureInfo{parameters: len(parameters), returnType: returnType, hasThis: strings.HasPrefix(callConv, "instance ")}, nil
	}
	switch tableID(token >> 24) {
	case tableMethodDef:
		if method := s.image.MethodByToken(token); method != nil {
			return signatureInfo{
				parameters: len(method.Parameters), returnType: method.ReturnType,
				hasThis: strings.HasPrefix(method.Signature, "instance "),
			}, nil
		}
	case tableMemberRef:
		row := token & 0xFFFFFF
		cursor, err := s.tables.rowCursor(tableMemberRef, row)
		if err != nil {
			return signatureInfo{}, err
		}
		_ = cursor.codedIndex(codedMemberRefParent)
		_ = cursor.string()
		blob := cursor.blob()
		if cursor.err != nil {
			return signatureInfo{}, cursor.err
		}
		callConv, returnType, parameters, _, err := s.resolution.methodSignature(blob)
		if err != nil {
			return signatureInfo{}, err
		}
		return signatureInfo{parameters: len(parameters), returnType: returnType, hasThis: strings.HasPrefix(callConv, "instance ")}, nil
	case tableMethodSpec:
		row := token & 0xFFFFFF
		cursor, err := s.tables.rowCursor(tableMethodSpec, row)
		if err != nil {
			return signatureInfo{}, err
		}
		methodRaw := cursor.codedIndex(codedMethodDefOrRef)
		if cursor.err != nil {
			return signatureInfo{}, cursor.err
		}
		methodToken, ok := codedToken(codedMethodDefOrRef, methodRaw)
		if !ok {
			return signatureInfo{}, fmt.Errorf("MethodSpec has an invalid method token")
		}
		return s.signatureOfToken(methodToken, false)
	}
	return signatureInfo{}, fmt.Errorf("token 0x%08x does not name a method", token)
}

// codedToken decodes a coded index into a metadata token.
func codedToken(index codedIndex, raw uint32) (uint32, bool) {
	table, row, ok := decodeCodedIndex(index, raw)
	if !ok {
		return 0, false
	}
	return tokenOf(table, row), true
}

// instructionToken extracts the token operand stored at the end of the
// instruction's operand text is not reliable, so the decoder keeps the raw
// token in the operand only for tokens. This helper re-reads it from the
// instruction text when the operand has a token-shaped hex prefix is not
// possible; callers therefore pass the token through ManagedInstruction.
func instructionToken(instruction core.ManagedInstruction) (uint32, error) {
	if instruction.Token == 0 {
		return 0, fmt.Errorf("instruction %s carries no numeric token", instruction.Name)
	}
	return instruction.Token, nil
}

func (b *functionBuilder) targetBlock(instruction core.ManagedInstruction) (core.BlockID, bool) {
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

func functionName(method *core.ManagedMethod) string {
	if method == nil {
		return ""
	}
	if method.Signature != "" {
		return method.Signature
	}
	return method.Name
}
