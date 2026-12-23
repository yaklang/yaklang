package dotnetmeta

import (
	"encoding/binary"
	"fmt"
	"strings"
)

// Fixed synthetic image addresses use a high 64-bit range that no ordinary PE
// image maps. The PE loader maps original file bytes into read-only views so
// the MSIL parser and the language layer use standard ReadMemory / section
// access without format-specific request fields.
const (
	MetaBaseAddr      uint64 = 0x7000000000000000
	CLIBaseAddr       uint64 = 0x7000000001000000
	PEBaseAddr        uint64 = 0x7000000002000000
	CLIHeaderSize            = 72
	MaxMethodCodeSize        = 1 << 26
)

// CLIHeader is the parsed IMAGE_COR20_HEADER (ECMA-335 II.25.3.3).
type CLIHeader struct {
	HeaderSize      uint32
	RuntimeMajor    uint16
	RuntimeMinor    uint16
	MetadataRVA     uint32
	MetadataSize    uint32
	Flags           uint32
	EntryPointToken uint32
}

// ParseCLIHeader decodes the fixed-layout COR20 header. The mapped view
// carries the standard 72-byte header, not a synthetic structure.
func ParseCLIHeader(data []byte) (CLIHeader, error) {
	if len(data) < 24 {
		return CLIHeader{}, fmt.Errorf("CLI header is %d bytes, shorter than 24", len(data))
	}
	headerSize := binary.LittleEndian.Uint32(data[0:])
	if headerSize < CLIHeaderSize {
		return CLIHeader{}, fmt.Errorf("CLI header size %d is smaller than %d", headerSize, CLIHeaderSize)
	}
	return CLIHeader{
		HeaderSize:      headerSize,
		RuntimeMajor:    binary.LittleEndian.Uint16(data[4:]),
		RuntimeMinor:    binary.LittleEndian.Uint16(data[6:]),
		MetadataRVA:     binary.LittleEndian.Uint32(data[8:]),
		MetadataSize:    binary.LittleEndian.Uint32(data[12:]),
		Flags:           binary.LittleEndian.Uint32(data[16:]),
		EntryPointToken: binary.LittleEndian.Uint32(data[20:]),
	}, nil
}

// RuntimeVersion returns the "major.minor" CLI runtime version.
func (h CLIHeader) RuntimeVersion() string {
	return fmt.Sprintf("%d.%d", h.RuntimeMajor, h.RuntimeMinor)
}

// ReadPEImageBase reads the PE optional header's ImageBase through the
// read-only PE header view at PEBaseAddr. It handles both PE32 and PE32+.
func ReadPEImageBase(readMem func(uint64, int) ([]byte, bool)) (uint64, error) {
	if readMem == nil {
		return 0, fmt.Errorf("PE header view is unavailable")
	}
	dos, ok := readMem(PEBaseAddr, 64)
	if !ok || len(dos) < 64 {
		return 0, fmt.Errorf("PE DOS header is unavailable")
	}
	if dos[0] != 'M' || dos[1] != 'Z' {
		return 0, fmt.Errorf("PE DOS header has no MZ signature")
	}
	peOffset := uint64(binary.LittleEndian.Uint32(dos[0x3c:]))
	if peOffset < 0x40 || peOffset > 1<<20 {
		return 0, fmt.Errorf("PE header offset 0x%x is outside the mapped header", peOffset)
	}
	coff, ok := readMem(PEBaseAddr+peOffset, 24)
	if !ok || len(coff) < 24 {
		return 0, fmt.Errorf("PE COFF header is unavailable")
	}
	if string(coff[:4]) != "PE\x00\x00" {
		return 0, fmt.Errorf("PE header has no PE signature")
	}
	optionalSize := int(binary.LittleEndian.Uint16(coff[20:]))
	if optionalSize < 32 {
		return 0, fmt.Errorf("PE optional header size %d is too small", optionalSize)
	}
	optional, ok := readMem(PEBaseAddr+peOffset+24, 32)
	if !ok || len(optional) < 32 {
		return 0, fmt.Errorf("PE optional header is unavailable")
	}
	switch binary.LittleEndian.Uint16(optional[0:]) {
	case 0x10b:
		return uint64(binary.LittleEndian.Uint32(optional[28:])), nil
	case 0x20b:
		return binary.LittleEndian.Uint64(optional[24:]), nil
	default:
		return 0, fmt.Errorf("PE optional header magic 0x%x is unsupported", binary.LittleEndian.Uint16(optional[0:]))
	}
}

// IL method header flags (ECMA-335 II.25.4.2).
const (
	CorILMethodTinyFormat  = 0x2
	CorILMethodFatFormat   = 0x3
	CorILMethodMoreSects   = 0x0008
	CorILMethodInitLocals  = 0x0010
	CorILMethodSectEHTable = 0x01
	CorILMethodSectFat     = 0x40
	CorILMethodSectMore    = 0x80
)

// BodyHeader is the decoded tiny or fat IL method header.
type BodyHeader struct {
	HeaderSize   uint32
	CodeSize     uint32
	MaxStack     uint16
	LocalToken   uint32
	InitLocals   bool
	MoreSections bool
}

// TotalSize is the header plus IL code bytes. Exception-handler sections, when
// present, follow after 4-byte alignment and are not included.
func (h BodyHeader) TotalSize() uint64 {
	return uint64(h.HeaderSize) + uint64(h.CodeSize)
}

// ParseBodyHeader decodes a tiny or fat method header from the leading bytes.
// The input may be as short as the 1-byte tiny header; a fat header needs 12.
func ParseBodyHeader(data []byte) (BodyHeader, error) {
	if len(data) == 0 {
		return BodyHeader{}, fmt.Errorf("method header is empty")
	}
	first := data[0]
	switch first & 0x3 {
	case CorILMethodTinyFormat:
		codeSize := uint32(first >> 2)
		if codeSize == 0 {
			return BodyHeader{}, fmt.Errorf("method body has zero code size")
		}
		return BodyHeader{HeaderSize: 1, CodeSize: codeSize, MaxStack: 8}, nil
	case CorILMethodFatFormat:
		if len(data) < 12 {
			return BodyHeader{}, fmt.Errorf("fat method header needs 12 bytes, got %d", len(data))
		}
		flags := binary.LittleEndian.Uint16(data)
		headerSize := uint32(flags>>12) * 4
		if headerSize < 12 {
			return BodyHeader{}, fmt.Errorf("fat method header size %d is smaller than 12", headerSize)
		}
		codeSize := binary.LittleEndian.Uint32(data[4:])
		if codeSize == 0 {
			return BodyHeader{}, fmt.Errorf("method body has zero code size")
		}
		if codeSize > MaxMethodCodeSize {
			return BodyHeader{}, fmt.Errorf("method body code size %d is implausibly large", codeSize)
		}
		return BodyHeader{
			HeaderSize:   headerSize,
			CodeSize:     codeSize,
			MaxStack:     binary.LittleEndian.Uint16(data[2:]),
			LocalToken:   binary.LittleEndian.Uint32(data[8:]),
			InitLocals:   flags&CorILMethodInitLocals != 0,
			MoreSections: flags&CorILMethodMoreSects != 0,
		}, nil
	default:
		return BodyHeader{}, fmt.Errorf("method header 0x%02x is neither tiny nor fat", first)
	}
}

// MethodStackInfo carries the stack-relevant part of a method signature.
type MethodStackInfo struct {
	Parameters int
	ReturnType string
	HasThis    bool
}

func methodDefStackInfo(method *Method) MethodStackInfo {
	if method == nil {
		return MethodStackInfo{}
	}
	return MethodStackInfo{
		Parameters: len(method.Parameters), ReturnType: method.ReturnType,
		HasThis: strings.HasPrefix(method.Signature, "instance "),
	}
}

// MethodStackInfo resolves the call-site stack effect of a method token.
func (m *Image) MethodStackInfo(token uint32, calli bool) (MethodStackInfo, error) {
	if m == nil || m.resolution == nil {
		return MethodStackInfo{}, fmt.Errorf("metadata is not initialized")
	}
	if calli {
		blob, err := m.StandaloneSignature(token)
		if err != nil {
			return MethodStackInfo{}, err
		}
		callConv, returnType, parameters, _, err := m.resolution.methodSignature(blob)
		if err != nil {
			return MethodStackInfo{}, err
		}
		return MethodStackInfo{Parameters: len(parameters), ReturnType: returnType, HasThis: strings.HasPrefix(callConv, "instance ")}, nil
	}
	if info, ok := m.resolution.methodStack[token]; ok {
		return info, nil
	}
	switch tableID(token >> 24) {
	case tableMethodDef:
		if method := m.MethodByToken(token); method != nil {
			return methodDefStackInfo(method), nil
		}
	case tableMemberRef:
		row := token & 0xFFFFFF
		cursor, err := m.tables.rowCursor(tableMemberRef, row)
		if err != nil {
			return MethodStackInfo{}, err
		}
		_ = cursor.codedIndex(codedMemberRefParent)
		_ = cursor.string()
		blob := cursor.blob()
		if cursor.err != nil {
			return MethodStackInfo{}, cursor.err
		}
		callConv, returnType, parameters, _, err := m.resolution.methodSignature(blob)
		if err != nil {
			return MethodStackInfo{}, err
		}
		return MethodStackInfo{Parameters: len(parameters), ReturnType: returnType, HasThis: strings.HasPrefix(callConv, "instance ")}, nil
	case tableMethodSpec:
		row := token & 0xFFFFFF
		cursor, err := m.tables.rowCursor(tableMethodSpec, row)
		if err != nil {
			return MethodStackInfo{}, err
		}
		methodRaw := cursor.codedIndex(codedMethodDefOrRef)
		if cursor.err != nil {
			return MethodStackInfo{}, cursor.err
		}
		methodTable, methodRow, ok := decodeCodedIndex(codedMethodDefOrRef, methodRaw)
		if !ok {
			return MethodStackInfo{}, fmt.Errorf("MethodSpec has an invalid method token")
		}
		return m.MethodStackInfo(tokenOf(methodTable, methodRow), false)
	}
	return MethodStackInfo{}, fmt.Errorf("token 0x%08x does not name a method", token)
}

// StandaloneSignature returns the blob of a StandAloneSig token.
func (m *Image) StandaloneSignature(token uint32) ([]byte, error) {
	if m == nil || m.tables == nil {
		return nil, fmt.Errorf("metadata is not initialized")
	}
	if token>>24 != uint32(tableStandAloneSig) {
		return nil, fmt.Errorf("token 0x%08x is not a StandAloneSig", token)
	}
	row := token & 0xFFFFFF
	c, err := m.tables.rowCursor(tableStandAloneSig, row)
	if err != nil {
		return nil, err
	}
	blob := c.blob()
	if c.err != nil {
		return nil, c.err
	}
	return blob, nil
}

// ReadUserString reads a #US entry by heap index (token masked to 24 bits).
func (m *Image) ReadUserString(index uint32) (string, error) {
	if m == nil || m.tables == nil {
		return "", fmt.Errorf("metadata is not initialized")
	}
	return m.tables.readUserString(index)
}

// TypeDisplayToken renders a TypeDef, TypeRef or TypeSpec token.
func (m *Image) TypeDisplayToken(token uint32) string {
	if m == nil || m.resolution == nil {
		return fmt.Sprintf("token(0x%08x)", token)
	}
	return m.resolution.typeDisplayToken(token)
}

// MethodDisplayToken renders a method or member reference token.
func (m *Image) MethodDisplayToken(token uint32) string {
	if m == nil || m.resolution == nil {
		return fmt.Sprintf("token(0x%08x)", token)
	}
	return m.resolution.methodDisplayToken(token)
}

// FieldDisplayToken renders a field or field member reference token.
func (m *Image) FieldDisplayToken(token uint32) string {
	if m == nil || m.resolution == nil {
		return fmt.Sprintf("token(0x%08x)", token)
	}
	return m.resolution.fieldDisplayToken(token)
}

// TypeName resolves a type token used by an exception clause.
func (m *Image) TypeName(token uint32) string {
	if m == nil {
		return fmt.Sprintf("token(0x%08x)", token)
	}
	switch tableID(token >> 24) {
	case tableTypeDef:
		if m.resolution != nil {
			if name, ok := m.resolution.typeDefNames[token]; ok {
				return name
			}
		}
		if typ := m.TypeByToken(token); typ != nil {
			return typ.FullName
		}
	case tableTypeRef:
		if m.resolution != nil {
			if name, ok := m.resolution.typeRefNames[token]; ok {
				return name
			}
		}
		for index := range m.TypeRefs {
			if m.TypeRefs[index].Token == token {
				return m.TypeRefs[index].FullName
			}
		}
	case tableTypeSpec:
		if m.resolution != nil {
			if name, ok := m.resolution.typeSpecNames[token]; ok {
				return name
			}
		}
		for index := range m.TypeSpecs {
			if m.TypeSpecs[index].Token == token {
				return m.TypeSpecs[index].Name
			}
		}
	}
	return fmt.Sprintf("token(0x%08x)", token)
}

// LocalSignature renders a StandAloneSig local-variable blob.
func (m *Image) LocalSignature(blob []byte) ([]string, error) {
	if m == nil || m.resolution == nil {
		return nil, fmt.Errorf("metadata is not initialized")
	}
	return m.resolution.localSignature(blob)
}

// MethodSignature decodes a method signature blob.
func (m *Image) MethodSignature(blob []byte) (callConv, returnType string, parameters []string, generic int, err error) {
	if m == nil || m.resolution == nil {
		return "", "", nil, 0, fmt.Errorf("metadata is not initialized")
	}
	return m.resolution.methodSignature(blob)
}

// GenericInstanceArguments decodes a MethodSpec instantiation blob.
func (m *Image) GenericInstanceArguments(blob []byte) ([]string, error) {
	if m == nil || m.resolution == nil {
		return nil, fmt.Errorf("metadata is not initialized")
	}
	return m.resolution.genericInstanceArguments(blob)
}
