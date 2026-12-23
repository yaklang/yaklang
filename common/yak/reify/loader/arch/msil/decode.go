package msil

import (
	"encoding/binary"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/loader/internal/dotnetmeta"
)

// Instruction is one decoded CIL instruction. Offset is relative to the method
// header; Address is computed from the request address plus Offset.
type Instruction struct {
	Offset  uint32   `json:"offset"`
	Size    uint32   `json:"size"`
	Opcode  string   `json:"opcode"`
	Name    string   `json:"name"`
	Operand string   `json:"operand,omitempty"`
	Token   uint32   `json:"token,omitempty"`
	Targets []uint32 `json:"targets,omitempty"`
	Raw     []byte   `json:"raw,omitempty"`
}

// ExceptionHandler is one EH clause of a method body.
type ExceptionHandler struct {
	Kind          string `json:"kind"`
	TryOffset     uint32 `json:"try_offset"`
	TryLength     uint32 `json:"try_length"`
	HandlerOffset uint32 `json:"handler_offset"`
	HandlerLength uint32 `json:"handler_length"`
	CatchType     string `json:"catch_type,omitempty"`
}

// MethodBody is one decoded CIL body.
type MethodBody struct {
	HeaderSize        uint32             `json:"header_size,omitempty"`
	MaxStack          uint16             `json:"max_stack,omitempty"`
	InitLocals        bool               `json:"init_locals,omitempty"`
	CodeSize          uint32             `json:"code_size"`
	LocalVariables    []string           `json:"local_variables,omitempty"`
	Instructions      []Instruction      `json:"instructions,omitempty"`
	ExceptionHandlers []ExceptionHandler `json:"exception_handlers,omitempty"`
}

// decodeBody reads the tiny/fat header and IL stream from req.Reader. The
// caller's region starts at the method header. Exception sections may live
// past that region; decodeSections reaches them through req.ReadMemory.
func decodeBody(req core.ParseRequest, meta *dotnetmeta.Image, method *dotnetmeta.Method) (*MethodBody, []core.Diagnostic, error) {
	if method == nil {
		return nil, nil, fmt.Errorf("msil: nil method")
	}
	if method.RVA == 0 {
		return nil, nil, fmt.Errorf("msil: method %s has no body RVA", method.Name)
	}
	if !method.IsIL() {
		return nil, nil, fmt.Errorf("msil: method %s has implementation flags 0x%x, not IL", method.Name, method.ImplFlags)
	}
	if req.Reader == nil {
		return nil, nil, fmt.Errorf("msil: method request has no reader")
	}
	if meta == nil {
		return nil, nil, fmt.Errorf("msil: method request has no metadata")
	}
	first, err := req.Reader.Bytes(0, 1)
	if err != nil || len(first) < 1 {
		return nil, nil, fmt.Errorf("method header: %w", err)
	}
	headerBytes := first
	if first[0]&0x3 == dotnetmeta.CorILMethodFatFormat {
		headerBytes, err = req.Reader.Bytes(0, 12)
		if err != nil {
			return nil, nil, fmt.Errorf("fat method header: %w", err)
		}
	}
	header, err := dotnetmeta.ParseBodyHeader(headerBytes)
	if err != nil {
		return nil, nil, fmt.Errorf("method header: %w", err)
	}
	if uint64(header.HeaderSize)+uint64(header.CodeSize) > uint64(req.Reader.Size()) {
		return nil, nil, fmt.Errorf("method body needs %d bytes, region has %d", uint64(header.HeaderSize)+uint64(header.CodeSize), req.Reader.Size())
	}
	code, err := req.Reader.Bytes(uint64(header.HeaderSize), uint64(header.CodeSize))
	if err != nil {
		return nil, nil, fmt.Errorf("method IL: %w", err)
	}
	body := &MethodBody{
		HeaderSize: header.HeaderSize, MaxStack: header.MaxStack,
		InitLocals: header.InitLocals, CodeSize: header.CodeSize,
	}
	if header.LocalToken != 0 {
		blob, err := meta.StandaloneSignature(header.LocalToken)
		if err != nil {
			body.LocalVariables = nil
			return body, []core.Diagnostic{{
				Code:    "il-local-signature",
				Message: fmt.Sprintf("method 0x%08x: %v", method.Token, err),
			}}, nil
		}
		variables, err := meta.LocalSignature(blob)
		if err != nil {
			return body, []core.Diagnostic{{
				Code:    "il-local-signature",
				Message: fmt.Sprintf("method 0x%08x: %v", method.Token, err),
			}}, nil
		}
		body.LocalVariables = variables
	}
	decoder := &ilDecoder{meta: meta, req: req, method: method, code: code}
	decoder.decode()
	body.Instructions = decoder.instructions
	body.ExceptionHandlers = decoder.decodeSections(method, header.HeaderSize, header.CodeSize, header.MoreSections)
	return body, bodyDiagnostics(method, decoder.diagnostics), nil
}

// FormatBody renders one decoded method body as CIL text.
func FormatBody(method *dotnetmeta.Method, body *MethodBody) string {
	if method == nil || body == nil {
		return ""
	}
	var builder strings.Builder
	if method.Signature != "" {
		builder.WriteString(method.Signature)
	} else {
		builder.WriteString(method.Name)
	}
	builder.WriteString("\n")
	if body.MaxStack > 0 {
		fmt.Fprintf(&builder, "  .maxstack %d\n", body.MaxStack)
	}
	if body.InitLocals {
		builder.WriteString("  .locals init (\n")
		for index, variable := range body.LocalVariables {
			fmt.Fprintf(&builder, "    [%d] %s\n", index, variable)
		}
		builder.WriteString("  )\n")
	}
	for _, instruction := range body.Instructions {
		fmt.Fprintf(&builder, "  IL_%04x: %s", instruction.Offset, instruction.Name)
		if instruction.Operand != "" {
			builder.WriteString(" ")
			builder.WriteString(instruction.Operand)
		}
		builder.WriteString("\n")
	}
	for _, handler := range body.ExceptionHandlers {
		catch := ""
		if handler.CatchType != "" {
			catch = " " + handler.CatchType
		}
		fmt.Fprintf(&builder, "  .try IL_%04x..IL_%04x %s%s handler IL_%04x..IL_%04x\n",
			handler.TryOffset, handler.TryOffset+handler.TryLength, handler.Kind, catch,
			handler.HandlerOffset, handler.HandlerOffset+handler.HandlerLength)
	}
	return builder.String()
}

type ilDecoder struct {
	meta         *dotnetmeta.Image
	req          core.ParseRequest
	method       *dotnetmeta.Method
	code         []byte
	offset       int
	instructions []Instruction
	diagnostics  []core.Diagnostic
}

// decode walks the IL stream. A malformed instruction stops that body; the
// diagnostic keeps the offset so the caller can report it.
var (
	singleOpcodeHex [256]string
	doubleOpcodeHex [256]string
)

func init() {
	for value := 0; value < 256; value++ {
		singleOpcodeHex[value] = fmt.Sprintf("0x%02x", value)
		doubleOpcodeHex[value] = fmt.Sprintf("0xfe%02x", value)
	}
}

func (d *ilDecoder) isInstructionBoundary(target uint32) bool {
	index := sort.Search(len(d.instructions), func(index int) bool {
		return d.instructions[index].Offset >= target
	})
	return index < len(d.instructions) && d.instructions[index].Offset == target
}

func (d *ilDecoder) decode() {
	for d.offset < len(d.code) {
		start := uint32(d.offset)
		opcodeBytes := 1
		var op cilOpcode
		first := d.code[d.offset]
		if first == 0xFE {
			if d.offset+1 >= len(d.code) {
				d.add("il-truncated", start, "0xfe prefix has no second byte")
				return
			}
			op = cilTwoByte[d.code[d.offset+1]]
			opcodeBytes = 2
		} else {
			op = cilOneByte[first]
		}
		if op.name == "" {
			d.add("il-unknown-opcode", start, "no opcode is defined for this encoding")
			return
		}
		operandLength, operand, token, targets, err := d.operand(op, start, opcodeBytes)
		if err != nil {
			d.add("il-truncated", start, err.Error())
			return
		}
		size := uint32(opcodeBytes + operandLength)
		if start+size > uint32(len(d.code)) {
			d.add("il-truncated", start, fmt.Sprintf("%s extends %d bytes past the code size", op.name, start+size-uint32(len(d.code))))
			return
		}
		encoded := singleOpcodeHex[first]
		if opcodeBytes == 2 {
			encoded = doubleOpcodeHex[d.code[d.offset+1]]
		}
		instruction := Instruction{
			Offset: start, Size: size, Opcode: encoded, Name: op.name,
			Operand: operand, Token: token, Targets: targets,
			Raw: d.code[d.offset : d.offset+int(size)],
		}
		d.instructions = append(d.instructions, instruction)
		d.offset += int(size)
	}
	// A branch into the middle of an instruction is a malformed body. The
	// decoded offsets are sorted, so each target is verified by binary search.
	for _, instruction := range d.instructions {
		for _, target := range instruction.Targets {
			if !d.isInstructionBoundary(target) {
				d.add("il-branch-target", instruction.Offset,
					fmt.Sprintf("%s targets IL_%04x, which is not an instruction boundary", instruction.Name, target))
			}
		}
	}
}

// operand reads and renders one operand. It returns the number of operand
// bytes, the display text and any direct control-flow targets.
func (d *ilDecoder) operand(op cilOpcode, start uint32, opcodeBytes int) (int, string, uint32, []uint32, error) {
	need := func(count int) error {
		if d.offset+opcodeBytes+count > len(d.code) {
			return fmt.Errorf("%s operand is truncated", op.name)
		}
		return nil
	}
	switch op.operand {
	case opNone:
		return 0, "", 0, nil, nil
	case opI1:
		if err := need(1); err != nil {
			return 0, "", 0, nil, err
		}
		value := int8(d.code[d.offset+opcodeBytes])
		return 1, strconv.FormatInt(int64(value), 10), 0, nil, nil
	case opI4:
		if err := need(4); err != nil {
			return 0, "", 0, nil, err
		}
		value := int32(binary.LittleEndian.Uint32(d.code[d.offset+opcodeBytes:]))
		return 4, strconv.FormatInt(int64(value), 10), 0, nil, nil
	case opI8:
		if err := need(8); err != nil {
			return 0, "", 0, nil, err
		}
		value := int64(binary.LittleEndian.Uint64(d.code[d.offset+opcodeBytes:]))
		return 8, strconv.FormatInt(value, 10), 0, nil, nil
	case opR4:
		if err := need(4); err != nil {
			return 0, "", 0, nil, err
		}
		bits := binary.LittleEndian.Uint32(d.code[d.offset+opcodeBytes:])
		return 4, strconv.FormatFloat(float64(math.Float32frombits(bits)), 'g', -1, 32), 0, nil, nil
	case opR8:
		if err := need(8); err != nil {
			return 0, "", 0, nil, err
		}
		bits := binary.LittleEndian.Uint64(d.code[d.offset+opcodeBytes:])
		return 8, strconv.FormatFloat(math.Float64frombits(bits), 'g', -1, 64), 0, nil, nil
	case opToken:
		if err := need(4); err != nil {
			return 0, "", 0, nil, err
		}
		token := binary.LittleEndian.Uint32(d.code[d.offset+opcodeBytes:])
		return 4, d.tokenText(op.token, token), token, nil, nil
	case opVar1:
		if err := need(1); err != nil {
			return 0, "", 0, nil, err
		}
		index := d.code[d.offset+opcodeBytes]
		return 1, localName(op.name, uint32(index)), 0, nil, nil
	case opVar2:
		if err := need(2); err != nil {
			return 0, "", 0, nil, err
		}
		index := binary.LittleEndian.Uint16(d.code[d.offset+opcodeBytes:])
		return 2, localName(op.name, uint32(index)), 0, nil, nil
	case opBr1:
		if err := need(1); err != nil {
			return 0, "", 0, nil, err
		}
		delta := int8(d.code[d.offset+opcodeBytes])
		target := int64(start) + int64(opcodeBytes) + 1 + int64(delta)
		if target < 0 || target >= int64(len(d.code)) {
			return 1, fmt.Sprintf("IL_%04x", target&0xFFFFFFFF), 0, nil,
				fmt.Errorf("%s target IL_%04x is outside the code", op.name, target)
		}
		return 1, fmt.Sprintf("IL_%04x", target), 0, []uint32{uint32(target)}, nil
	case opBr4:
		if err := need(4); err != nil {
			return 0, "", 0, nil, err
		}
		delta := int32(binary.LittleEndian.Uint32(d.code[d.offset+opcodeBytes:]))
		target := int64(start) + int64(opcodeBytes) + 4 + int64(delta)
		if target < 0 || target >= int64(len(d.code)) {
			return 4, fmt.Sprintf("IL_%04x", target&0xFFFFFFFF), 0, nil,
				fmt.Errorf("%s target IL_%04x is outside the code", op.name, target)
		}
		return 4, fmt.Sprintf("IL_%04x", target), 0, []uint32{uint32(target)}, nil
	case opSwitch:
		if err := need(4); err != nil {
			return 0, "", 0, nil, err
		}
		count := binary.LittleEndian.Uint32(d.code[d.offset+opcodeBytes:])
		if count > 1<<20 || int64(d.offset+opcodeBytes)+4+int64(count)*4 > int64(len(d.code)) {
			return 0, "", 0, nil, fmt.Errorf("switch with %d targets is truncated", count)
		}
		targets := make([]uint32, 0, count)
		text := make([]string, 0, count)
		base := int64(start) + int64(opcodeBytes) + 4 + int64(count)*4
		for index := uint32(0); index < count; index++ {
			delta := int32(binary.LittleEndian.Uint32(d.code[d.offset+opcodeBytes+4+int(index)*4:]))
			target := base + int64(delta)
			if target < 0 || target >= int64(len(d.code)) {
				return 0, "", 0, nil, fmt.Errorf("switch target %d (IL_%04x) is outside the code", index, target)
			}
			targets = append(targets, uint32(target))
			text = append(text, fmt.Sprintf("IL_%04x", target))
		}
		return int(4 + count*4), "(" + strings.Join(text, ", ") + ")", 0, targets, nil
	}
	return 0, "", 0, nil, fmt.Errorf("%s has an unsupported operand encoding", op.name)
}

// tokenText renders a metadata token operand.
func (d *ilDecoder) tokenText(kind cilTokenKind, token uint32) string {
	switch kind {
	case tokString:
		value, err := d.meta.ReadUserString(token & 0xFFFFFF)
		if err != nil {
			d.add("il-token-error", uint32(d.offset), err.Error())
			return fmt.Sprintf("#US(0x%08x)", token)
		}
		return strconv.Quote(value)
	case tokMethod:
		return d.meta.MethodDisplayToken(token)
	case tokField:
		return d.meta.FieldDisplayToken(token)
	case tokType:
		return d.meta.TypeDisplayToken(token)
	case tokSig:
		blob, err := d.meta.StandaloneSignature(token)
		if err != nil {
			d.add("il-token-error", uint32(d.offset), err.Error())
			return fmt.Sprintf("sig(0x%08x)", token)
		}
		if len(blob) > 0 && blob[0]&0x0F == 0x07 {
			variables, err := d.meta.LocalSignature(blob)
			if err != nil {
				return fmt.Sprintf("sig(0x%08x)", token)
			}
			return "locals(" + strings.Join(variables, ", ") + ")"
		}
		callConv, returnType, parameters, _, err := d.meta.MethodSignature(blob)
		if err != nil {
			return fmt.Sprintf("sig(0x%08x)", token)
		}
		return callConv + returnType + "(" + strings.Join(parameters, ", ") + ")"
	case tokTok:
		return d.genericTokenText(token)
	default:
		return fmt.Sprintf("token(0x%08x)", token)
	}
}

// genericTokenText resolves an InlineTok whose table depends on the encoding.
func (d *ilDecoder) genericTokenText(token uint32) string {
	switch token >> 24 {
	case tokenMethodDef, tokenMemberRef, tokenMethodSpec:
		return d.meta.MethodDisplayToken(token)
	case tokenField:
		return d.meta.FieldDisplayToken(token)
	case tokenTypeDef, tokenTypeRef, tokenTypeSpec:
		return d.meta.TypeDisplayToken(token)
	case tokenString:
		// 0x70 is the #US heap token used by ldstr, but it is not a table.
		value, err := d.meta.ReadUserString(token & 0xFFFFFF)
		if err != nil {
			return fmt.Sprintf("#US(0x%08x)", token)
		}
		return strconv.Quote(value)
	}
	return fmt.Sprintf("token(0x%08x)", token)
}

func localName(opcode string, index uint32) string {
	if strings.Contains(opcode, "arg") {
		return fmt.Sprintf("A_%d", index)
	}
	return fmt.Sprintf("V_%d", index)
}

func (d *ilDecoder) add(code string, offset uint32, message string) {
	d.diagnostics = append(d.diagnostics, core.Diagnostic{
		Code: code, Message: fmt.Sprintf("IL_%04x: %s", offset, message),
	})
}

// decodeSections reads the exception-handler sections that follow the code.
func (d *ilDecoder) decodeSections(method *dotnetmeta.Method, headerSize, codeSize uint32, more bool) []ExceptionHandler {
	var handlers []ExceptionHandler
	offset := align4(int(headerSize + codeSize))
	methodAddr := d.req.Address
	for more {
		section, err := readMethodBytes(d.req, methodAddr, offset, 4)
		if err != nil {
			d.add("il-eh-section", 0, err.Error())
			break
		}
		kind := section[0]
		dataSize := int(section[1]) | int(section[2])<<8 | int(section[3])<<16
		if kind&dotnetmeta.CorILMethodSectFat == 0 {
			dataSize = int(section[1])
		}
		if dataSize < 4 {
			d.add("il-eh-section", 0, fmt.Sprintf("section size %d is smaller than its header", dataSize))
			break
		}
		if kind&0x3F != dotnetmeta.CorILMethodSectEHTable {
			// Optional IL tables are not exception handlers. Skip the section
			// and keep following MoreSects when the flag says so.
			more = kind&dotnetmeta.CorILMethodSectMore != 0
			offset += align4(dataSize)
			continue
		}
		entrySize := 12
		if kind&dotnetmeta.CorILMethodSectFat != 0 {
			entrySize = 24
		}
		count := (dataSize - 4) / entrySize
		sectionBytes, err := readMethodBytes(d.req, methodAddr, offset, dataSize)
		if err != nil {
			d.add("il-eh-section", 0, err.Error())
			break
		}
		for index := 0; index < count; index++ {
			entry := sectionBytes[4+index*entrySize:]
			handler, err := decodeEH(entry, entrySize, d.meta)
			if err != nil {
				d.add("il-eh-section", 0, err.Error())
				break
			}
			if handler.TryOffset+handler.TryLength > codeSize || handler.HandlerOffset+handler.HandlerLength > codeSize {
				d.add("il-eh-section", 0, "exception handler range is outside the code")
			}
			handlers = append(handlers, handler)
		}
		more = kind&dotnetmeta.CorILMethodSectMore != 0
		offset += align4(dataSize)
	}
	return handlers
}

// decodeEH reads one small or fat exception clause.
func decodeEH(entry []byte, entrySize int, meta *dotnetmeta.Image) (ExceptionHandler, error) {
	handler := ExceptionHandler{}
	if entrySize == 12 {
		flags := binary.LittleEndian.Uint16(entry)
		handler.TryOffset = uint32(binary.LittleEndian.Uint16(entry[2:]))
		handler.TryLength = uint32(entry[4])
		handler.HandlerOffset = uint32(binary.LittleEndian.Uint16(entry[5:]))
		handler.HandlerLength = uint32(entry[7])
		classToken := binary.LittleEndian.Uint32(entry[8:])
		handler.Kind = exceptionKind(uint32(flags))
		if flags&0x1 != 0 {
			handler.Kind = "filter"
			handler.CatchType = fmt.Sprintf("IL_%04x", classToken)
		} else if classToken != 0 {
			handler.CatchType = meta.TypeName(classToken)
		}
		return handler, nil
	}
	if entrySize != 24 {
		return handler, fmt.Errorf("exception clause size %d is not 12 or 24", entrySize)
	}
	flags := binary.LittleEndian.Uint32(entry)
	handler.TryOffset = binary.LittleEndian.Uint32(entry[4:])
	handler.TryLength = binary.LittleEndian.Uint32(entry[8:])
	handler.HandlerOffset = binary.LittleEndian.Uint32(entry[12:])
	handler.HandlerLength = binary.LittleEndian.Uint32(entry[16:])
	classToken := binary.LittleEndian.Uint32(entry[20:])
	handler.Kind = exceptionKind(uint32(flags))
	if flags&0x1 != 0 {
		handler.Kind = "filter"
		handler.CatchType = fmt.Sprintf("IL_%04x", classToken)
	} else if classToken != 0 {
		handler.CatchType = meta.TypeName(classToken)
	}
	return handler, nil
}

func exceptionKind(flags uint32) string {
	switch {
	case flags&0x4 != 0:
		return "fault"
	case flags&0x2 != 0:
		return "finally"
	case flags&0x1 != 0:
		return "filter"
	default:
		return "catch"
	}
}

// align4 rounds a section offset up to the next 4-byte boundary.
func align4(value int) int { return (value + 3) &^ 3 }

// readMethodBytes reads bytes relative to the method header. The region reader
// covers the header and code; exception sections can live after it and use
// the image-wide ReadMemory hook.
func readMethodBytes(req core.ParseRequest, methodAddr uint64, offset, size int) ([]byte, error) {
	if offset < 0 || size < 0 {
		return nil, fmt.Errorf("method section offset %d size %d is invalid", offset, size)
	}
	if req.Reader != nil && uint64(offset+size) <= uint64(req.Reader.Size()) {
		return req.Reader.Bytes(uint64(offset), uint64(size))
	}
	if req.ReadMemory != nil {
		data, ok := req.ReadMemory(methodAddr+uint64(offset), size)
		if !ok || len(data) < size {
			return nil, fmt.Errorf("method section at 0x%x size %d is outside the image", methodAddr+uint64(offset), size)
		}
		return data[:size], nil
	}
	return nil, fmt.Errorf("method section at offset %d size %d is outside the decoded region", offset, size)
}

// bodyDiagnostics prefixes a body diagnostic with its method token.
func bodyDiagnostics(method *dotnetmeta.Method, diagnostics []core.Diagnostic) []core.Diagnostic {
	if len(diagnostics) == 0 {
		return nil
	}
	result := make([]core.Diagnostic, 0, len(diagnostics))
	for _, diagnostic := range diagnostics {
		result = append(result, core.Diagnostic{
			Code:    diagnostic.Code,
			Message: fmt.Sprintf("method 0x%08x %s: %s", method.Token, method.Name, diagnostic.Message),
		})
	}
	return result
}

const (
	tokenTypeRef    = 0x01
	tokenTypeDef    = 0x02
	tokenField      = 0x04
	tokenMethodDef  = 0x06
	tokenMemberRef  = 0x0A
	tokenTypeSpec   = 0x1B
	tokenMethodSpec = 0x2B
	tokenString     = 0x70
)
