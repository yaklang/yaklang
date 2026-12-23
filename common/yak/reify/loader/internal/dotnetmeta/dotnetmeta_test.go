package dotnetmeta

import (
	"encoding/binary"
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

func TestParseCLIHeader(t *testing.T) {
	raw := make([]byte, CLIHeaderSize)
	binary.LittleEndian.PutUint32(raw[0:], CLIHeaderSize)
	binary.LittleEndian.PutUint16(raw[4:], 2)
	binary.LittleEndian.PutUint16(raw[6:], 5)
	binary.LittleEndian.PutUint32(raw[8:], 0x2020)
	binary.LittleEndian.PutUint32(raw[12:], 0x180)
	binary.LittleEndian.PutUint32(raw[16:], 1)
	binary.LittleEndian.PutUint32(raw[20:], 0x06000001)
	header, err := ParseCLIHeader(raw)
	if err != nil {
		t.Fatal(err)
	}
	if header.HeaderSize != CLIHeaderSize || header.RuntimeVersion() != "2.5" ||
		header.MetadataRVA != 0x2020 || header.MetadataSize != 0x180 ||
		header.Flags != 1 || header.EntryPointToken != 0x06000001 {
		t.Fatalf("header = %+v", header)
	}
	if _, err := ParseCLIHeader(raw[:20]); err == nil {
		t.Fatal("truncated CLI header accepted")
	}
	bad := append([]byte(nil), raw...)
	binary.LittleEndian.PutUint32(bad[0:], 64)
	if _, err := ParseCLIHeader(bad); err == nil {
		t.Fatal("small CLI header size accepted")
	}
}

func TestParseBodyHeader(t *testing.T) {
	tiny, err := ParseBodyHeader([]byte{0x06})
	if err != nil {
		t.Fatal(err)
	}
	if tiny.HeaderSize != 1 || tiny.CodeSize != 1 || tiny.TotalSize() != 2 {
		t.Fatalf("tiny = %+v", tiny)
	}

	fat := make([]byte, 12)
	binary.LittleEndian.PutUint16(fat[0:], 0x301b) // fat, 3 dwords, init-locals, more-sects
	binary.LittleEndian.PutUint16(fat[2:], 4)
	binary.LittleEndian.PutUint32(fat[4:], 5)
	binary.LittleEndian.PutUint32(fat[8:], 0x11000001)
	header, err := ParseBodyHeader(fat)
	if err != nil {
		t.Fatal(err)
	}
	if header.HeaderSize != 12 || header.CodeSize != 5 || header.MaxStack != 4 ||
		header.LocalToken != 0x11000001 || !header.InitLocals || !header.MoreSections ||
		header.TotalSize() != 17 {
		t.Fatalf("fat = %+v", header)
	}

	for _, bad := range [][]byte{nil, {0x00}, {0x03}, fat[:11]} {
		if _, err := ParseBodyHeader(bad); err == nil {
			t.Fatalf("malformed body header %x accepted", bad)
		}
	}
	badFlags := append([]byte(nil), fat...)
	binary.LittleEndian.PutUint16(badFlags[0:], 0x2003) // header size 8
	if _, err := ParseBodyHeader(badFlags); err == nil {
		t.Fatal("fat header smaller than 12 bytes accepted")
	}
	badCode := append([]byte(nil), fat...)
	clear(badCode[4:8])
	if _, err := ParseBodyHeader(badCode); err == nil {
		t.Fatal("zero code size accepted")
	}
}
