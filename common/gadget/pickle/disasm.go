package pickle

import (
	"bytes"
	"errors"
	"fmt"
	"io"
)

// Op is a decoded pickle opcode. Arg is nil for no-arg opcodes; a
// string for BINUNICODE / SHORT_BINUNICODE / GLOBAL; a []byte for
// BINBYTES / SHORT_BINBYTES; an int for BININTx / PROTO / FRAME.
// GLOBAL packs (module, attr) into a [2]string.
type Op struct {
	Name string
	Code byte
	Arg  any
}

// String formats an Op the way pickletools.dis does.
func (o Op) String() string {
	if o.Arg == nil {
		return o.Name
	}
	switch v := o.Arg.(type) {
	case string:
		return fmt.Sprintf("%s %q", o.Name, v)
	case [2]string:
		return fmt.Sprintf("%s %q %q", o.Name, v[0], v[1])
	case []byte:
		return fmt.Sprintf("%s %q", o.Name, v)
	case int:
		return fmt.Sprintf("%s %d", o.Name, v)
	default:
		return fmt.Sprintf("%s %v", o.Name, v)
	}
}

// Sentinel errors for errors.Is matching.
var (
	ErrUnknownOpcode = errors.New("pickle: unknown opcode")
	ErrTruncated     = errors.New("pickle: truncated stream")
)

// noArgOps maps opcodes that take no argument to their symbolic name.
var noArgOps = map[byte]string{
	OpStop:       "STOP",
	OpMark:       "MARK",
	OpReduce:     "REDUCE",
	OpBuild:      "BUILD",
	OpEmptyTuple: "EMPTY_TUPLE",
	OpTuple:      "TUPLE",
	OpTuple1:     "TUPLE1",
	OpTuple2:     "TUPLE2",
	OpTuple3:     "TUPLE3",
	OpEmptyList:  "EMPTY_LIST",
	OpEmptyDict:  "EMPTY_DICT",
	OpAppend:     "APPEND",
	OpAppends:    "APPENDS",
	OpSetItem:    "SETITEM",
	OpSetItems:   "SETITEMS",
	OpNewTrue:    "NEWTRUE",
	OpNewFalse:   "NEWFALSE",
	OpNone:       "NONE",
	OpMemoize:    "MEMOIZE",
	OpDup:        "DUP",
	OpPop:        "POP",
	OpPopMark:    "POP_MARK",
}

// Disassemble walks a pickle stream into a list of named opcodes.
// Returns an error on truncated input or unknown opcodes rather than
// silently skipping.
func Disassemble(data []byte) ([]Op, error) {
	r := bytes.NewReader(data)
	ops := []Op{}

	for r.Len() > 0 {
		code, err := r.ReadByte()
		if err != nil {
			return ops, fmt.Errorf("read opcode: %w", err)
		}
		op, err := decodeOp(code, r)
		if err != nil {
			return ops, fmt.Errorf("at byte %d (opcode 0x%02x): %w",
				len(data)-r.Len()-1, code, err)
		}
		ops = append(ops, op)
		if code == OpStop {
			break
		}
	}

	return ops, nil
}

// argSpec describes how to decode an opcode's argument. read pulls the
// arg value from r and returns it ready to drop into Op.Arg. Centralising
// the (name, reader) pair as data lets decodeOp stay a one-liner lookup.
type argSpec struct {
	name string
	read func(*bytes.Reader) (any, error)
}

// argOps maps every opcode that carries an argument to its spec. The
// no-arg opcodes live in noArgOps above.
var argOps = map[byte]argSpec{
	OpProto:           {"PROTO", readUintArg(1)},
	OpBinPut:          {"BINPUT", readUintArg(1)},
	OpBinGet:          {"BINGET", readUintArg(1)},
	OpBinInt1:         {"BININT1", readUintArg(1)},
	OpBinInt2:         {"BININT2", readUintArg(2)},
	OpBinInt:          {"BININT", readSignedInt32Arg},
	OpFrame:           {"FRAME", readUintArg(8)},
	OpGlobal:          {"GLOBAL", readGlobalArg},
	OpBinUnicode:      {"BINUNICODE", readStringArg(4)},
	OpShortBinUnicode: {"SHORT_BINUNICODE", readStringArg(1)},
	OpBinUnicode8:     {"BINUNICODE8", readStringArg(8)},
	OpBinBytes:        {"BINBYTES", readBytesArg(4)},
	OpShortBinBytes:   {"SHORT_BINBYTES", readBytesArg(1)},
	OpBinBytes8:       {"BINBYTES8", readBytesArg(8)},
}

// decodeOp dispatches an opcode to its argument reader.
func decodeOp(code byte, r *bytes.Reader) (Op, error) {
	if name, ok := noArgOps[code]; ok {
		return Op{Name: name, Code: code}, nil
	}
	spec, ok := argOps[code]
	if !ok {
		return Op{}, fmt.Errorf("%w: 0x%02x", ErrUnknownOpcode, code)
	}
	arg, err := spec.read(r)
	if err != nil {
		return Op{}, fmt.Errorf("%w reading %s arg: %w", ErrTruncated, spec.name, err)
	}

	return Op{Name: spec.name, Code: code, Arg: arg}, nil
}

// readUintArg returns a reader that pulls byteCount little-endian bytes
// as an unsigned int.
func readUintArg(byteCount int) func(*bytes.Reader) (any, error) {
	return func(r *bytes.Reader) (any, error) {
		u, err := readUint(r, byteCount)

		return int(u), err
	}
}

// readSignedInt32Arg pulls 4 LE bytes as a signed int (BININT).
func readSignedInt32Arg(r *bytes.Reader) (any, error) {
	u, err := readUint(r, 4)

	return int(int32(u)), err
}

// readStringArg / readBytesArg share readPrefixedBytes; they differ only
// in how the payload is typed.
func readStringArg(lenBytes int) func(*bytes.Reader) (any, error) {
	return func(r *bytes.Reader) (any, error) {
		body, err := readPrefixedBytes(r, lenBytes)

		return string(body), err
	}
}

func readBytesArg(lenBytes int) func(*bytes.Reader) (any, error) {
	return func(r *bytes.Reader) (any, error) {
		body, err := readPrefixedBytes(r, lenBytes)

		return body, err
	}
}

// readGlobalArg pulls (module, attr) as two newline-terminated strings.
func readGlobalArg(r *bytes.Reader) (any, error) {
	mod, err := readLine(r)
	if err != nil {
		return nil, err
	}
	attr, err := readLine(r)
	if err != nil {
		return nil, err
	}

	return [2]string{mod, attr}, nil
}

// readUint reads byteCount little-endian bytes as a uint64. byteCount
// must be 1, 2, 4 or 8 (the widths used by every pickle integer /
// length opcode).
func readUint(r *bytes.Reader, byteCount int) (uint64, error) {
	if byteCount < 1 || byteCount > 8 {
		return 0, fmt.Errorf("%w: invalid byte count %d", ErrTruncated, byteCount)
	}
	buf := make([]byte, byteCount)
	if _, err := io.ReadFull(r, buf); err != nil {
		return 0, fmt.Errorf("read %d bytes: %w", byteCount, err)
	}
	var v uint64
	for i := byteCount - 1; i >= 0; i-- {
		v = v<<8 | uint64(buf[i])
	}

	return v, nil
}

func readLine(r *bytes.Reader) (string, error) {
	var buf bytes.Buffer
	for {
		b, err := r.ReadByte()
		if err != nil {
			return "", fmt.Errorf("read line byte: %w", err)
		}
		if b == '\n' {
			return buf.String(), nil
		}
		buf.WriteByte(b)
	}
}

// readPrefixedBytes reads a 1/4/8-byte LE length then that many bytes.
func readPrefixedBytes(r *bytes.Reader, lenBytes int) ([]byte, error) {
	n, err := readUint(r, lenBytes)
	if err != nil {
		return nil, fmt.Errorf("read length: %w", err)
	}
	if n > uint64(r.Len()) {
		return nil, fmt.Errorf("%w: length %d exceeds remaining %d", ErrTruncated, n, r.Len())
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, fmt.Errorf("read body: %w", err)
	}

	return buf, nil
}
