package pickle

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestDisassembleEmpty(t *testing.T) {
	ops, err := Disassemble(nil)
	if err != nil {
		t.Fatalf("Disassemble(nil) error = %v", err)
	}
	if len(ops) != 0 {
		t.Fatalf("Disassemble(nil) = %v, want empty", opNames(ops))
	}
}

func TestDisassembleValidStream(t *testing.T) {
	payload := Dump(Build(testStr(t, "obj"), None()))
	ops, err := Disassemble(payload)
	if err != nil {
		t.Fatalf("Disassemble error = %v", err)
	}
	assertOpsEqual(t, ops, "PROTO", "BINUNICODE", "NONE", "BUILD", "STOP")
	if version, ok := ops[0].Arg.(int); !ok || version != 2 {
		t.Fatalf("PROTO arg = %#v, want 2", ops[0].Arg)
	}
	if got := ops[1].Arg.(string); got != "obj" {
		t.Fatalf("BINUNICODE arg = %q", got)
	}
}

func TestDisassembleUnknownOpcode(t *testing.T) {
	cases := [][]byte{
		{0xff},
		{OpProto, 2, 0xfe},
		{OpMark, 0x00},
	}
	for _, data := range cases {
		_, err := Disassemble(data)
		if !errors.Is(err, ErrUnknownOpcode) {
			t.Fatalf("Disassemble(% x) error = %v, want ErrUnknownOpcode", data, err)
		}
	}
}

func TestDisassembleTruncated(t *testing.T) {
	cases := []struct {
		name string
		data []byte
	}{
		{"proto missing version", []byte{OpProto}},
		{"binint1 missing byte", []byte{OpBinInt1}},
		{"binint2 partial", []byte{OpBinInt2, 0x01}},
		{"binint partial", []byte{OpBinInt, 0x01, 0x02}},
		{"binunicode missing length", []byte{OpBinUnicode, 0x01}},
		{"binunicode partial body", []byte{OpBinUnicode, 0x04, 0x00, 0x00, 0x00, 'a'}},
		{"binunicode8 huge length", append([]byte{OpBinUnicode8}, []byte{
			0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff,
		}...)},
		{"binbytes8 huge length", append([]byte{OpBinBytes8}, []byte{
			0x00, 0x00, 0x00, 0x00, 0x10, 0x00, 0x00, 0x00,
		}...)},
		{"global missing terminator", []byte{OpGlobal}},
		{"global missing attr", []byte("cposix\n")},
		{"global missing attr terminator", []byte("cposix\nsystem")},
		{"frame missing body", []byte{OpFrame, 0x01}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ops, err := Disassemble(tc.data)
			if !errors.Is(err, ErrTruncated) {
				t.Fatalf("Disassemble(% x) error = %v, want ErrTruncated (ops=%v)", tc.data, err, opNames(ops))
			}
		})
	}
}

func TestDisassembleLengthExceedsRemaining(t *testing.T) {
	// BINBYTES with a 4-byte length prefix claiming 100 bytes, but only
	// three bytes follow.
	data := []byte{OpBinBytes, 0x64, 0x00, 0x00, 0x00, 'a', 'b', 'c'}
	_, err := Disassemble(data)
	if !errors.Is(err, ErrTruncated) {
		t.Fatalf("error = %v, want ErrTruncated", err)
	}
	if !strings.Contains(err.Error(), "exceeds remaining") {
		t.Fatalf("error = %v, want length-exceeds-remaining context", err)
	}
}

func TestDisassembleStopsAtStop(t *testing.T) {
	// Bytes after STOP must be ignored, matching pickle.loads.
	data := []byte{OpProto, 2, OpNone, OpStop, 0xff, 0xff}
	ops, err := Disassemble(data)
	if err != nil {
		t.Fatalf("Disassemble error = %v", err)
	}
	assertOpsEqual(t, ops, "PROTO", "NONE", "STOP")
}

func TestDisassembleErrorContext(t *testing.T) {
	_, err := Disassemble([]byte{OpProto, 2, 0xff})
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "at byte 2") {
		t.Fatalf("error = %v, want byte offset context", err)
	}
	if !strings.Contains(err.Error(), "0xff") {
		t.Fatalf("error = %v, want opcode context", err)
	}
}

func TestDisassembleArgumentTypes(t *testing.T) {
	bytesFrag, ok := BinBytes([]byte{0xde, 0xad})
	if !ok {
		t.Fatal("BinBytes returned ok=false")
	}
	frag := TupleOf(
		Int(-7),
		Int(300),
		testStr(t, "text"),
		Fragment(bytesFrag),
		Bool(true),
		None(),
	)
	ops := mustDisassemble(t, Dump(frag))

	binInt := opsByName(ops, "BININT")
	if len(binInt) != 1 || binInt[0].Arg.(int) != -7 {
		t.Fatalf("BININT ops = %#v", binInt)
	}
	binInt2 := opsByName(ops, "BININT2")
	if len(binInt2) != 1 || binInt2[0].Arg.(int) != 300 {
		t.Fatalf("BININT2 ops = %#v", binInt2)
	}
	unicodeOps := opsByName(ops, "BINUNICODE")
	if len(unicodeOps) != 1 || unicodeOps[0].Arg.(string) != "text" {
		t.Fatalf("BINUNICODE ops = %#v", unicodeOps)
	}
	bytesOps := opsByName(ops, "BINBYTES")
	if len(bytesOps) != 1 || !bytes.Equal(bytesOps[0].Arg.([]byte), []byte{0xde, 0xad}) {
		t.Fatalf("BINBYTES ops = %#v", bytesOps)
	}
}

func TestDisassembleEightByteLengthBody(t *testing.T) {
	body := []byte("eight-byte-length")
	frag, ok := BinBytes8(body)
	if !ok {
		t.Fatal("BinBytes8 returned ok=false")
	}
	ops := mustDisassemble(t, Dump(Fragment(frag)))
	bytesOps := opsByName(ops, "BINBYTES8")
	if len(bytesOps) != 1 {
		t.Fatalf("BINBYTES8 ops = %#v", bytesOps)
	}
	if !bytes.Equal(bytesOps[0].Arg.([]byte), body) {
		t.Fatalf("BINBYTES8 arg = % x, want % x", bytesOps[0].Arg, body)
	}
}

func TestDisassembleOpString(t *testing.T) {
	cases := []struct {
		op   Op
		want string
	}{
		{Op{Name: "STOP", Code: OpStop}, "STOP"},
		{Op{Name: "BINUNICODE", Arg: "hi"}, `BINUNICODE "hi"`},
		{Op{Name: "GLOBAL", Arg: [2]string{"os", "system"}}, `GLOBAL "os" "system"`},
		{Op{Name: "BINBYTES", Arg: []byte("ab")}, `BINBYTES "ab"`},
		{Op{Name: "PROTO", Arg: 2}, "PROTO 2"},
		{Op{Name: "CUSTOM", Arg: true}, "CUSTOM true"},
	}
	for _, tc := range cases {
		if got := tc.op.String(); got != tc.want {
			t.Fatalf("Op.String() = %q, want %q", got, tc.want)
		}
	}
}

func TestReadUintWidths(t *testing.T) {
	cases := []struct {
		width int
		data  []byte
		want  uint64
	}{
		{1, []byte{0xff}, 0xff},
		{2, []byte{0x34, 0x12}, 0x1234},
		{4, []byte{0x04, 0x03, 0x02, 0x01}, 0x01020304},
		{8, []byte{0x08, 0x07, 0x06, 0x05, 0x04, 0x03, 0x02, 0x01}, 0x0102030405060708},
	}
	for _, tc := range cases {
		got, err := readUint(bytes.NewReader(tc.data), tc.width)
		if err != nil {
			t.Fatalf("readUint(width=%d) error = %v", tc.width, err)
		}
		if got != tc.want {
			t.Fatalf("readUint(width=%d) = 0x%x, want 0x%x", tc.width, got, tc.want)
		}
	}
}

func TestReadUintRejectsInvalidWidth(t *testing.T) {
	for _, width := range []int{0, 9, -1} {
		if _, err := readUint(bytes.NewReader(nil), width); err == nil {
			t.Fatalf("readUint(width=%d) error = nil, want error", width)
		}
	}
}
