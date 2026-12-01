package clr

import (
	"strings"
	"testing"
)

func TestReadCompressedUint(t *testing.T) {
	cases := []struct {
		data  []byte
		value uint32
		width int
	}{
		{[]byte{0x03}, 3, 1},
		{[]byte{0x7f}, 0x7f, 1},
		{[]byte{0x80, 0x80}, 0x80, 2},
		{[]byte{0xbf, 0xff}, 0x3fff, 2},
		{[]byte{0xc0, 0x00, 0x40, 0x00}, 0x4000, 4},
		{[]byte{0xdf, 0xff, 0xff, 0xff}, 0x1fffffff, 4},
	}
	for _, item := range cases {
		value, width, err := readCompressedUint(item.data)
		if err != nil || value != item.value || width != item.width {
			t.Fatalf("readCompressedUint(%x) = %d, %d, %v; want %d, %d", item.data, value, width, err, item.value, item.width)
		}
	}
	for _, bad := range [][]byte{nil, {0xe0}, {0x80}, {0xc0, 0x00}} {
		if _, _, err := readCompressedUint(bad); err == nil {
			t.Fatalf("readCompressedUint(%x) accepted a malformed prefix", bad)
		}
	}
}

func TestOpcodeTableHasLegacyEncodings(t *testing.T) {
	for _, name := range []string{"nop", "ret", "switch", "ldstr", "callvirt", "stfld", "arglist", "ldftn", "rethrow"} {
		if _, ok := opcodeByName[name]; !ok {
			t.Fatalf("opcode %q is missing", name)
		}
	}
	if got := cilOneByte[0x2a].name; got != "ret" {
		t.Fatalf("0x2a = %q, want ret", got)
	}
	if got := cilTwoByte[0x00].name; got != "arglist" {
		t.Fatalf("0xfe00 = %q, want arglist", got)
	}
}

func TestAttributesRenderExpectedBits(t *testing.T) {
	typeNames := strings.Join(typeAttributes(0x00100101), " ")
	for _, want := range []string{"public", "class", "sealed", "beforefieldinit"} {
		if !strings.Contains(typeNames, want) {
			t.Fatalf("type attributes %q do not contain %q", typeNames, want)
		}
	}
	methodNames := strings.Join(methodAttributes(0x0016, 0), " ")
	if !strings.Contains(methodNames, "public") || !strings.Contains(methodNames, "static") {
		t.Fatalf("method attributes = %q", methodNames)
	}
	fieldNames := strings.Join(fieldAttributes(0x0026), " ")
	if !strings.Contains(fieldNames, "public") || !strings.Contains(fieldNames, "initonly") {
		t.Fatalf("field attributes = %q", fieldNames)
	}
	if got := CLIHeaderFlags(0x9); len(got) != 2 || got[0] != "il-only" || got[1] != "strong-name-signed" {
		t.Fatalf("CLI flags = %v", got)
	}
}

func TestParseMetadataRejectsBadSignature(t *testing.T) {
	if _, _, err := ParseMetadata([]byte("MZ not a BSJB root")); err == nil {
		t.Fatal("non-BSJB data accepted")
	}
	// A root with a stream that points past the metadata must also fail.
	root := make([]byte, 32)
	copy(root, "BSJB")
	root[12] = 4
	root[16] = 1
	if _, _, err := ParseMetadata(root); err == nil {
		t.Fatal("truncated metadata root accepted")
	}
}

func TestUTF16DecodeSurrogatePair(t *testing.T) {
	got := string(utf16Decode([]uint16{0xD83D, 0xDE00, 'a'}))
	if got != "\U0001F600a" {
		t.Fatalf("utf16Decode = %q", got)
	}
}
