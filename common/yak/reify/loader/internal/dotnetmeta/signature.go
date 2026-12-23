package dotnetmeta

import (
	"fmt"
	"strconv"
	"strings"
)

// ECMA-335 II.23.1.16 element types. Only the encodings a signature can start
// with are handled explicitly; anything else is a structural error.
const (
	elementVoid        = 0x01
	elementBoolean     = 0x02
	elementChar        = 0x03
	elementI1          = 0x04
	elementU1          = 0x05
	elementI2          = 0x06
	elementU2          = 0x07
	elementI4          = 0x08
	elementU4          = 0x09
	elementI8          = 0x0A
	elementU8          = 0x0B
	elementR4          = 0x0C
	elementR8          = 0x0D
	elementString      = 0x0E
	elementPtr         = 0x0F
	elementByRef       = 0x10
	elementValueType   = 0x11
	elementClass       = 0x12
	elementVar         = 0x13
	elementArray       = 0x14
	elementGenericInst = 0x15
	elementTypedByRef  = 0x16
	elementI           = 0x18
	elementU           = 0x19
	elementFnPtr       = 0x1B
	elementObject      = 0x1C
	elementSZArray     = 0x1D
	elementMVar        = 0x1E
	elementCModReqd    = 0x1F
	elementCModOpt     = 0x20
	elementInternal    = 0x21
	elementSentinel    = 0x41
	elementPinned      = 0x45
)

var primitiveTypes = map[byte]string{
	elementVoid:       "void",
	elementBoolean:    "bool",
	elementChar:       "char",
	elementI1:         "int8",
	elementU1:         "uint8",
	elementI2:         "int16",
	elementU2:         "uint16",
	elementI4:         "int32",
	elementU4:         "uint32",
	elementI8:         "int64",
	elementU8:         "uint64",
	elementR4:         "float32",
	elementR8:         "float64",
	elementString:     "string",
	elementTypedByRef: "typedref",
	elementI:          "native int",
	elementU:          "native uint",
	elementObject:     "object",
	elementInternal:   "internal",
}

// sigCursor reads one signature blob. It keeps the first error so a malformed
// blob that names a type before a bad byte still reports the bad byte.
type sigCursor struct {
	session *session
	data    []byte
	offset  int
	err     error
}

func newSigCursor(s *session, data []byte) *sigCursor {
	return &sigCursor{session: s, data: data}
}

func (c *sigCursor) fail(format string, args ...any) {
	if c.err == nil {
		c.err = fmt.Errorf(format, args...)
	}
}

func (c *sigCursor) byte() byte {
	if c.err != nil {
		return 0
	}
	if c.offset >= len(c.data) {
		c.fail("signature is truncated at byte %d", c.offset)
		return 0
	}
	value := c.data[c.offset]
	c.offset++
	return value
}

func (c *sigCursor) u16() uint16 {
	low := c.byte()
	high := c.byte()
	return uint16(low) | uint16(high)<<8
}

func (c *sigCursor) compressed() uint32 {
	if c.err != nil {
		return 0
	}
	value, width, err := readCompressedUint(c.data[c.offset:])
	if err != nil {
		c.fail("%v", err)
		return 0
	}
	c.offset += width
	return value
}

func (c *sigCursor) coded(index codedIndex) uint32 {
	value := c.compressed()
	if c.err != nil {
		return 0
	}
	table, row, ok := decodeCodedIndex(index, value)
	if !ok {
		c.fail("coded index %d has an invalid tag in 0x%x", index, value)
		return 0
	}
	return tokenOf(table, row)
}

// typ renders one type from the signature.
func (c *sigCursor) typ() string {
	element := c.byte()
	if c.err != nil {
		return ""
	}
	if primitive, ok := primitiveTypes[element]; ok {
		return primitive
	}
	switch element {
	case elementPtr:
		return "ptr<" + c.typ() + ">"
	case elementByRef:
		return "ref<" + c.typ() + ">"
	case elementValueType, elementClass:
		return c.session.typeDisplayToken(c.coded(codedTypeDefOrRef))
	case elementVar:
		return "!" + strconv.Itoa(int(c.compressed()))
	case elementMVar:
		return "!!" + strconv.Itoa(int(c.compressed()))
	case elementArray:
		elementType := c.typ()
		rank := int(c.compressed())
		sizes := int(c.compressed())
		for index := 0; index < sizes; index++ {
			_ = c.compressed()
		}
		bounds := int(c.compressed())
		for index := 0; index < bounds; index++ {
			_ = c.compressed()
		}
		if rank <= 0 {
			c.fail("array type has rank %d", rank)
			return ""
		}
		return elementType + "[" + strings.Repeat(",", rank-1) + "]"
	case elementSZArray:
		return c.typ() + "[]"
	case elementGenericInst:
		kind := c.byte()
		if kind != elementClass && kind != elementValueType {
			c.fail("generic instantiation has element type 0x%02x", kind)
			return ""
		}
		base := c.session.typeDisplayToken(c.coded(codedTypeDefOrRef))
		count := int(c.compressed())
		arguments := make([]string, 0, count)
		for index := 0; index < count; index++ {
			arguments = append(arguments, c.typ())
		}
		if count == 0 {
			return base
		}
		return base + "<" + strings.Join(arguments, ", ") + ">"
	case elementFnPtr:
		// A function pointer signature has its own calling convention and
		// parameter list. Keep the shape instead of pretending it is a nominal
		// type.
		callConv, returnType, parameters, _, err := c.methodSignature(false)
		if err != nil {
			c.fail("%v", err)
			return ""
		}
		return "fnptr " + callConv + returnType + "(" + strings.Join(parameters, ", ") + ")"
	case elementCModReqd, elementCModOpt:
		modifier := c.session.typeDisplayToken(c.coded(codedTypeDefOrRef))
		value := c.typ()
		kind := "modreq"
		if element == elementCModOpt {
			kind = "modopt"
		}
		return value + " " + kind + "(" + modifier + ")"
	case elementPinned:
		return c.typ() + " pinned"
	case elementSentinel:
		return "..."
	default:
		c.fail("signature has unknown element type 0x%02x at byte %d", element, c.offset-1)
		return ""
	}
}

// signatureType renders one complete type signature.
func (s *session) signatureType(blob []byte) (string, error) {
	c := newSigCursor(s, blob)
	name := c.typ()
	if c.err != nil {
		return "", c.err
	}
	if c.offset != len(blob) {
		return "", fmt.Errorf("type signature has %d trailing bytes", len(blob)-c.offset)
	}
	return name, nil
}

// methodSignature decodes a MethodDef, MemberRef or StandAloneSig method
// signature. The boolean argument controls whether the generic parameter count
// is consumed from the header; a nested function-pointer signature is not a
// generic method.
func (c *sigCursor) methodSignature(topLevel bool) (callConv, returnType string, parameters []string, generic int, err error) {
	header := c.byte()
	if c.err != nil {
		return "", "", nil, 0, c.err
	}
	if header&0x0F == 0x06 {
		return "", "", nil, 0, fmt.Errorf("signature is a field signature, not a method signature")
	}
	hasThis := header&0x20 != 0
	if hasThis {
		callConv = "instance "
	} else {
		callConv = "static "
	}
	if header&0x0F == 0x05 {
		callConv += "vararg "
	}
	if header&0x10 != 0 && topLevel {
		generic = int(c.compressed())
	}
	count := int(c.compressed())
	returnType = c.typ()
	for index := 0; index < count; index++ {
		if c.offset < len(c.data) && c.data[c.offset] == elementSentinel {
			c.offset++
			if index == 0 {
				c.fail("sentinel appears before the first parameter")
				break
			}
		}
		parameters = append(parameters, c.typ())
	}
	if c.err != nil {
		return "", "", nil, 0, c.err
	}
	if c.offset != len(c.data) {
		return "", "", nil, 0, fmt.Errorf("method signature has %d trailing bytes", len(c.data)-c.offset)
	}
	return callConv, returnType, parameters, generic, nil
}

// methodSignature decodes the signature blob of a method row.
func (s *session) methodSignature(blob []byte) (callConv, returnType string, parameters []string, generic int, err error) {
	c := newSigCursor(s, blob)
	return c.methodSignature(true)
}

func (s *session) unusedFieldSignatureHelper() {}

// fieldSignature renders the type of a Field signature.
func (s *session) fieldSignature(blob []byte) (string, error) {
	c := newSigCursor(s, blob)
	header := c.byte()
	if c.err != nil {
		return "", c.err
	}
	if header&0x0F != 0x06 {
		return "", fmt.Errorf("field signature has calling convention 0x%02x", header)
	}
	name := c.typ()
	if c.err != nil {
		return "", c.err
	}
	if c.offset != len(blob) {
		return "", fmt.Errorf("field signature has %d trailing bytes", len(blob)-c.offset)
	}
	return name, nil
}

// memberRefSignature classifies and renders one MemberRef signature.
func (s *session) memberRefSignature(blob []byte, parent, name string) (kind, signature string, stack MethodStackInfo, err error) {
	if len(blob) == 0 {
		return "", "", MethodStackInfo{}, fmt.Errorf("MemberRef signature is empty")
	}
	if blob[0]&0x0F == 0x06 {
		fieldType, err := s.fieldSignature(blob)
		if err != nil {
			return "field", "", MethodStackInfo{}, err
		}
		return "field", fieldType, MethodStackInfo{}, nil
	}
	c := newSigCursor(s, blob)
	callConv, returnType, parameters, _, err := c.methodSignature(true)
	if err != nil {
		return "method", "", MethodStackInfo{}, err
	}
	stack = MethodStackInfo{
		Parameters: len(parameters), ReturnType: returnType,
		HasThis: strings.HasPrefix(callConv, "instance "),
	}
	return "method", callConv + returnType + " " + parent + "::" + name + "(" + strings.Join(parameters, ", ") + ")", stack, nil
}

// localSignature renders the local variable list of a method body.
func (s *session) localSignature(blob []byte) ([]string, error) {
	if len(blob) == 0 {
		return nil, nil
	}
	c := newSigCursor(s, blob)
	header := c.byte()
	if c.err != nil {
		return nil, c.err
	}
	if header&0x0F != 0x07 {
		return nil, fmt.Errorf("local signature has calling convention 0x%02x", header)
	}
	count := int(c.compressed())
	variables := make([]string, 0, count)
	for index := 0; index < count; index++ {
		variables = append(variables, c.typ())
	}
	if c.err != nil {
		return nil, c.err
	}
	if c.offset != len(blob) {
		return nil, fmt.Errorf("local signature has %d trailing bytes", len(blob)-c.offset)
	}
	return variables, nil
}

// genericInstanceArguments renders the argument list of a MethodSpec
// instantiation blob.
func (s *session) genericInstanceArguments(blob []byte) ([]string, error) {
	// A MethodSpec instantiation uses the GenericInst production, whose
	// leading byte is 0x0A. It is not the ELEMENT_TYPE_GENERICINST (0x15)
	// encoding that a type signature uses.
	const genericInst = 0x0A
	c := newSigCursor(s, blob)
	if c.byte() != genericInst {
		return nil, fmt.Errorf("method instantiation does not start with GenericInst (0x0a)")
	}
	count := int(c.compressed())
	arguments := make([]string, 0, count)
	for index := 0; index < count; index++ {
		arguments = append(arguments, c.typ())
	}
	if c.err != nil {
		return nil, c.err
	}
	if c.offset != len(blob) {
		return nil, fmt.Errorf("method instantiation has %d trailing bytes", len(blob)-c.offset)
	}
	return arguments, nil
}
