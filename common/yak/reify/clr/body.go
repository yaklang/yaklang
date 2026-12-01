package clr

import (
	"encoding/binary"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// IL method header flags (ECMA-335 II.25.4.2).
const (
	corILMethodTinyFormat  = 0x2
	corILMethodFatFormat   = 0x3
	corILMethodMoreSects   = 0x0008
	corILMethodInitLocals  = 0x0010
	corILMethodSectEHTable = 0x01
	corILMethodSectFat     = 0x40
	corILMethodSectMore    = 0x80
)

// Session decodes CIL method bodies for one loaded artifact. It reuses the
// metadata tables instead of copying the metadata into every method.
type Session struct {
	image      *core.ManagedImage
	target     core.Target
	sections   *core.Image
	reader     *core.ByteReader
	tables     *tables
	resolution *session
}

// NewSession opens the metadata of a managed artifact. The artifact must carry
// Managed metadata and an image that maps its metadata RVA to file bytes.
func NewSession(artifact *core.Artifact) (*Session, error) {
	if artifact == nil || artifact.Managed == nil {
		return nil, fmt.Errorf("CLR: artifact has no managed metadata")
	}
	if artifact.Reader == nil || artifact.Image == nil {
		return nil, fmt.Errorf("CLR: artifact has no readable image")
	}
	managed := artifact.Managed
	if managed.MetadataRVA == 0 || managed.MetadataSize == 0 {
		return nil, fmt.Errorf("CLR: managed image has no metadata location")
	}
	data, err := readImageRVA(artifact.Reader, artifact.Image, managed.MetadataRVA, managed.MetadataSize)
	if err != nil {
		return nil, fmt.Errorf("CLR: read metadata: %w", err)
	}
	meta, err := parseMetadataRoot(data)
	if err != nil {
		return nil, fmt.Errorf("CLR: parse metadata: %w", err)
	}
	resolution := newResolutionSession(managed, meta.tables)
	return &Session{image: managed, target: artifact.Target, sections: artifact.Image, reader: artifact.Reader, tables: meta.tables, resolution: resolution}, nil
}

// newResolutionSession rebuilds the name maps from the already-built model.
// This avoids reading every table twice when a body is decoded.
func newResolutionSession(image *core.ManagedImage, t *tables) *session {
	s := &session{
		t:                  t,
		image:              image,
		typeDefNames:       make(map[uint32]string),
		typeRefNames:       make(map[uint32]string),
		typeSpecNames:      make(map[uint32]string),
		methodDisplays:     make(map[uint32]string),
		memberDisplays:     make(map[uint32]string),
		methodSpecDisplays: make(map[uint32]string),
		fieldDisplays:      make(map[uint32]string),
	}
	for index := range image.Types {
		typ := &image.Types[index]
		s.typeDefNames[typ.Token] = typ.FullName
		for fieldIndex := range typ.Fields {
			field := &typ.Fields[fieldIndex]
			display := field.Name
			if field.Type != "" {
				display = field.Type + " " + field.Name
			}
			if typ.FullName != "" {
				display = field.Type + " " + typ.FullName + "::" + field.Name
			}
			s.fieldDisplays[field.Token] = display
		}
	}
	for index := range image.TypeRefs {
		typ := &image.TypeRefs[index]
		s.typeRefNames[typ.Token] = typ.FullName
	}
	for index := range image.TypeSpecs {
		typ := &image.TypeSpecs[index]
		s.typeSpecNames[typ.Token] = typ.Name
	}
	for index := range image.Methods {
		method := &image.Methods[index]
		display := method.Signature
		if display == "" {
			owner := ""
			if method.DeclaringType >= 0 && int(method.DeclaringType) < len(image.Types) {
				owner = image.Types[method.DeclaringType].FullName
			}
			display = owner + "::" + method.Name
		}
		s.methodDisplays[method.Token] = display
	}
	for index := range image.MemberRefs {
		ref := &image.MemberRefs[index]
		display := ref.Signature
		if ref.Kind == "field" {
			display = ref.Signature + " " + ref.Parent + "::" + ref.Name
		} else if display == "" {
			display = ref.Parent + "::" + ref.Name
		}
		s.memberDisplays[ref.Token] = display
	}
	for index := range image.MethodSpecs {
		spec := &image.MethodSpecs[index]
		s.methodSpecDisplays[spec.Token] = spec.Display
	}
	return s
}

// DecodeMethod decodes one method body. A method without an RVA or with a
// non-IL implementation has no body to decode.
func (s *Session) DecodeMethod(method *core.ManagedMethod) (*core.ManagedMethodBody, []core.Diagnostic, error) {
	if method == nil {
		return nil, nil, fmt.Errorf("CLR: nil method")
	}
	if method.RVA == 0 {
		return nil, nil, fmt.Errorf("CLR: method %s has no body RVA", method.Name)
	}
	if !method.IsIL() {
		return nil, nil, fmt.Errorf("CLR: method %s has implementation flags 0x%x, not IL", method.Name, method.ImplFlags)
	}
	body, diagnostics, err := s.decodeBody(method)
	if err != nil {
		return nil, diagnostics, err
	}
	if method.Body == nil {
		method.Body = body
	}
	return body, diagnostics, nil
}

// DecodeAll decodes every IL method body and returns how many bodies were read.
// A structural error is returned as a diagnostic and does not stop the scan, so
// one malformed method cannot hide the rest of the assembly.
func (s *Session) DecodeAll() (int, []core.Diagnostic, error) {
	count := 0
	var diagnostics []core.Diagnostic
	for index := range s.image.Methods {
		method := &s.image.Methods[index]
		if !method.IsIL() {
			continue
		}
		body, methodDiagnostics, err := s.decodeBody(method)
		diagnostics = append(diagnostics, methodDiagnostics...)
		if err != nil {
			diagnostics = append(diagnostics, core.Diagnostic{
				Code:    "il-decode-error",
				Message: fmt.Sprintf("method 0x%08x %s: %v", method.Token, method.Name, err),
			})
			continue
		}
		method.Body = body
		count++
	}
	return count, diagnostics, nil
}

// Disassemble renders one method body as CIL text.
func (s *Session) Disassemble(method *core.ManagedMethod) (string, error) {
	body := method.Body
	if body == nil {
		decoded, _, err := s.DecodeMethod(method)
		if err != nil {
			return "", err
		}
		body = decoded
	}
	return FormatBody(method, body), nil
}

// FormatBody renders one decoded method body as CIL text.
func FormatBody(method *core.ManagedMethod, body *core.ManagedMethodBody) string {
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
	session      *Session
	code         []byte
	offset       int
	instructions []core.ManagedInstruction
	diagnostics  []core.Diagnostic
}

// decodeBody reads the header, the IL stream and the exception sections.
func (s *Session) decodeBody(method *core.ManagedMethod) (*core.ManagedMethodBody, []core.Diagnostic, error) {
	header, err := readImageRVA(s.reader, s.sections, method.RVA, 1)
	if err != nil {
		return nil, nil, fmt.Errorf("method header: %w", err)
	}
	first := header[0]
	var headerSize, codeSize, maxStack, localToken uint32
	initLocals := false
	moreSections := false
	switch first & 0x3 {
	case corILMethodTinyFormat:
		headerSize = 1
		codeSize = uint32(first >> 2)
		maxStack = 8
	case corILMethodFatFormat:
		fatBytes, err := readImageRVA(s.reader, s.sections, method.RVA, 12)
		if err != nil {
			return nil, nil, fmt.Errorf("fat method header: %w", err)
		}
		flags := binary.LittleEndian.Uint16(fatBytes)
		headerSize = uint32(flags>>12) * 4
		if headerSize < 12 {
			return nil, nil, fmt.Errorf("fat method header size %d is smaller than 12", headerSize)
		}
		maxStack = uint32(binary.LittleEndian.Uint16(fatBytes[2:]))
		codeSize = binary.LittleEndian.Uint32(fatBytes[4:])
		localToken = binary.LittleEndian.Uint32(fatBytes[8:])
		initLocals = flags&corILMethodInitLocals != 0
		moreSections = flags&corILMethodMoreSects != 0
	default:
		return nil, nil, fmt.Errorf("method header 0x%02x is neither tiny nor fat", first)
	}
	if codeSize == 0 {
		return nil, nil, fmt.Errorf("method body has zero code size")
	}
	if codeSize > 1<<26 {
		return nil, nil, fmt.Errorf("method body code size %d is implausibly large", codeSize)
	}
	code, err := readImageRVA(s.reader, s.sections, method.RVA+headerSize, codeSize)
	if err != nil {
		return nil, nil, fmt.Errorf("method IL: %w", err)
	}
	body := &core.ManagedMethodBody{
		MaxStack: uint16(maxStack), InitLocals: initLocals, CodeSize: codeSize,
	}
	if localToken != 0 {
		blob, err := s.standaloneSignature(localToken)
		if err != nil {
			body.LocalVariables = nil
			return body, []core.Diagnostic{{
				Code:    "il-local-signature",
				Message: fmt.Sprintf("method 0x%08x: %v", method.Token, err),
			}}, nil
		}
		variables, err := s.resolution.localSignature(blob)
		if err != nil {
			return body, []core.Diagnostic{{
				Code:    "il-local-signature",
				Message: fmt.Sprintf("method 0x%08x: %v", method.Token, err),
			}}, nil
		}
		body.LocalVariables = variables
	}
	decoder := &ilDecoder{session: s, code: code}
	decoder.decode()
	body.Instructions = decoder.instructions
	body.ExceptionHandlers = decoder.decodeSections(method, headerSize, codeSize, moreSections)
	return body, bodyDiagnostics(method, decoder.diagnostics), nil
}

// decode walks the IL stream. A malformed instruction stops that body; the
// diagnostic keeps the offset so the caller can report it.
func (d *ilDecoder) decode() {
	starts := make(map[uint32]bool)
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
		encoded := fmt.Sprintf("0x%02x", first)
		if opcodeBytes == 2 {
			encoded = fmt.Sprintf("0xfe%02x", d.code[d.offset+1])
		}
		instruction := core.ManagedInstruction{
			Offset: start, Size: size, Opcode: encoded, Name: op.name,
			Operand: operand, Token: token, Targets: targets,
		}
		d.instructions = append(d.instructions, instruction)
		starts[start] = true
		d.offset += int(size)
	}
	// A branch into the middle of an instruction is a malformed body. The
	// targets are already offsets, so one pass over the decoded set is enough.
	for _, instruction := range d.instructions {
		for _, target := range instruction.Targets {
			if !starts[target] {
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
	resolution := d.session.resolution
	switch kind {
	case tokString:
		value, err := d.session.tables.readUserString(token & 0xFFFFFF)
		if err != nil {
			d.add("il-token-error", uint32(d.offset), err.Error())
			return fmt.Sprintf("#US(0x%08x)", token)
		}
		return strconv.Quote(value)
	case tokMethod:
		return resolution.methodDisplayToken(token)
	case tokField:
		return resolution.fieldDisplayToken(token)
	case tokType:
		return resolution.typeDisplayToken(token)
	case tokSig:
		blob, err := d.session.standaloneSignature(token)
		if err != nil {
			d.add("il-token-error", uint32(d.offset), err.Error())
			return fmt.Sprintf("sig(0x%08x)", token)
		}
		if len(blob) > 0 && blob[0]&0x0F == 0x07 {
			variables, err := resolution.localSignature(blob)
			if err != nil {
				return fmt.Sprintf("sig(0x%08x)", token)
			}
			return "locals(" + strings.Join(variables, ", ") + ")"
		}
		callConv, returnType, parameters, _, err := resolution.methodSignature(blob)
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
	switch tableID(token >> 24) {
	case tableMethodDef, tableMemberRef, tableMethodSpec:
		return d.session.resolution.methodDisplayToken(token)
	case tableField:
		return d.session.resolution.fieldDisplayToken(token)
	case tableTypeDef, tableTypeRef, tableTypeSpec:
		return d.session.resolution.typeDisplayToken(token)
	case tableString:
		// 0x70 is the #US heap token used by ldstr, but it is not a table.
		value, err := d.session.tables.readUserString(token & 0xFFFFFF)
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
func (d *ilDecoder) decodeSections(method *core.ManagedMethod, headerSize, codeSize uint32, more bool) []core.ManagedExceptionHandler {
	var handlers []core.ManagedExceptionHandler
	offset := align4(int(headerSize + codeSize))
	for more {
		section, err := readImageRVA(d.session.reader, d.session.sections, method.RVA+uint32(offset), 4)
		if err != nil {
			d.add("il-eh-section", 0, err.Error())
			break
		}
		kind := section[0]
		dataSize := int(section[1]) | int(section[2])<<8 | int(section[3])<<16
		if kind&corILMethodSectFat == 0 {
			dataSize = int(section[1])
		}
		if dataSize < 4 {
			d.add("il-eh-section", 0, fmt.Sprintf("section size %d is smaller than its header", dataSize))
			break
		}
		if kind&0x3F != corILMethodSectEHTable {
			// Optional IL tables are not exception handlers. Skip the section
			// and keep following MoreSects when the flag says so.
			more = kind&corILMethodSectMore != 0
			offset += align4(dataSize)
			continue
		}
		entrySize := 12
		if kind&corILMethodSectFat != 0 {
			entrySize = 24
		}
		count := (dataSize - 4) / entrySize
		sectionBytes, err := readImageRVA(d.session.reader, d.session.sections, method.RVA+uint32(offset), uint32(dataSize))
		if err != nil {
			d.add("il-eh-section", 0, err.Error())
			break
		}
		for index := 0; index < count; index++ {
			entry := sectionBytes[4+index*entrySize:]
			handler, err := decodeEH(entry, entrySize, d.session.image)
			if err != nil {
				d.add("il-eh-section", 0, err.Error())
				break
			}
			if handler.TryOffset+handler.TryLength > codeSize || handler.HandlerOffset+handler.HandlerLength > codeSize {
				d.add("il-eh-section", 0, "exception handler range is outside the code")
			}
			handlers = append(handlers, handler)
		}
		more = kind&corILMethodSectMore != 0
		offset += align4(dataSize)
	}
	return handlers
}

// decodeEH reads one small or fat exception clause.
func decodeEH(entry []byte, entrySize int, image *core.ManagedImage) (core.ManagedExceptionHandler, error) {
	handler := core.ManagedExceptionHandler{}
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
			handler.CatchType = exceptionTypeName(classToken, image)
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
		handler.CatchType = exceptionTypeName(classToken, image)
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

func exceptionTypeName(token uint32, image *core.ManagedImage) string {
	if image == nil {
		return fmt.Sprintf("token(0x%08x)", token)
	}
	switch tableID(token >> 24) {
	case tableTypeDef:
		if typ := image.TypeByToken(token); typ != nil {
			return typ.FullName
		}
	case tableTypeRef:
		for index := range image.TypeRefs {
			if image.TypeRefs[index].Token == token {
				return image.TypeRefs[index].FullName
			}
		}
	case tableTypeSpec:
		for index := range image.TypeSpecs {
			if image.TypeSpecs[index].Token == token {
				return image.TypeSpecs[index].Name
			}
		}
	}
	return fmt.Sprintf("token(0x%08x)", token)
}

// standaloneSignature returns the blob of a StandAloneSig token.
func (s *Session) standaloneSignature(token uint32) ([]byte, error) {
	if token>>24 != uint32(tableStandAloneSig) {
		return nil, fmt.Errorf("token 0x%08x is not a StandAloneSig", token)
	}
	row := token & 0xFFFFFF
	c, err := s.tables.rowCursor(tableStandAloneSig, row)
	if err != nil {
		return nil, err
	}
	blob := c.blob()
	if c.err != nil {
		return nil, c.err
	}
	return blob, nil
}

// readImageRVA maps one RVA to file bytes. The managed metadata and the IL
// bodies live in ordinary sections, so no format-specific loader is needed.
func readImageRVA(reader *core.ByteReader, image *core.Image, rva, size uint32) ([]byte, error) {
	if reader == nil || image == nil {
		return nil, fmt.Errorf("image has no reader")
	}
	if err := checkRange(rva, size); err != nil {
		return nil, err
	}
	address := image.Base + uint64(rva)
	section, ok := image.SectionAt(address)
	if !ok {
		return nil, fmt.Errorf("RVA 0x%x is not inside a section", rva)
	}
	delta := address - section.VirtualAddress
	if delta >= section.FileSize {
		return nil, fmt.Errorf("RVA 0x%x is zero-fill only", rva)
	}
	if uint64(size) > section.FileSize-delta {
		return nil, fmt.Errorf("RVA 0x%x size 0x%x crosses section %q", rva, size, section.Name)
	}
	return reader.Bytes(section.FileOffset+delta, uint64(size))
}

// bodyDiagnostics prefixes a body diagnostic with its method token.
func bodyDiagnostics(method *core.ManagedMethod, diagnostics []core.Diagnostic) []core.Diagnostic {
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
