package pickle

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
)

func TestProtocolConstant(t *testing.T) {
	if Protocol != 2 {
		t.Fatalf("Protocol = %d, want 2", Protocol)
	}
	got := Proto(Protocol)
	want := []byte{OpProto, 0x02}
	if !bytes.Equal(got, want) {
		t.Fatalf("Proto(2) = % x, want % x", got, want)
	}
}

func TestGlobalEncoding(t *testing.T) {
	got := Global("posix", "system")
	want := []byte("cposix\nsystem\n")
	if !bytes.Equal(got, want) {
		t.Fatalf("Global = %q, want %q", got, want)
	}
	if len(got) != 1+len("posix")+1+len("system")+1 {
		t.Fatalf("Global length = %d", len(got))
	}
}

// checkPrefixed verifies opcode + fixed-width LE length + payload.
func checkPrefixed(t *testing.T, got []byte, opcode byte, lenWidth int, payload []byte) {
	t.Helper()
	if len(got) != 1+lenWidth+len(payload) {
		t.Fatalf("encoded length = %d, want %d", len(got), 1+lenWidth+len(payload))
	}
	if got[0] != opcode {
		t.Fatalf("opcode = 0x%02x, want 0x%02x", got[0], opcode)
	}
	var n uint64
	switch lenWidth {
	case 1:
		n = uint64(got[1])
	case 4:
		n = uint64(binary.LittleEndian.Uint32(got[1:5]))
	case 8:
		n = binary.LittleEndian.Uint64(got[1:9])
	default:
		t.Fatalf("unsupported length width %d", lenWidth)
	}
	if n != uint64(len(payload)) {
		t.Fatalf("length prefix = %d, want %d", n, len(payload))
	}
	if !bytes.Equal(got[1+lenWidth:], payload) {
		t.Fatalf("payload mismatch")
	}
}

func TestShortLengthEmitters(t *testing.T) {
	t.Run("short binunicode at 255-byte cap", func(t *testing.T) {
		payload := strings.Repeat("a", 0xff)
		got, ok := ShortBinUnicode(payload)
		if !ok {
			t.Fatal("ShortBinUnicode returned ok=false at cap")
		}
		checkPrefixed(t, got, OpShortBinUnicode, 1, []byte(payload))
	})

	t.Run("short binunicode overflow", func(t *testing.T) {
		got, ok := ShortBinUnicode(strings.Repeat("a", 0x100))
		if ok || got != nil {
			t.Fatalf("ShortBinUnicode overflow = (% x, %v), want (nil, false)", got, ok)
		}
	})

	t.Run("short binbytes at cap", func(t *testing.T) {
		payload := bytes.Repeat([]byte{0x00, 0xff}, 0x80)[:0xff]
		got, ok := ShortBinBytes(payload)
		if !ok {
			t.Fatal("ShortBinBytes returned ok=false at cap")
		}
		checkPrefixed(t, got, OpShortBinBytes, 1, payload)
	})

	t.Run("short binbytes overflow", func(t *testing.T) {
		got, ok := ShortBinBytes(make([]byte, 0x100))
		if ok || got != nil {
			t.Fatalf("ShortBinBytes overflow = (% x, %v), want (nil, false)", got, ok)
		}
	})
}

func TestFourByteLengthEmitters(t *testing.T) {
	t.Run("empty binunicode", func(t *testing.T) {
		got, ok := BinUnicode("")
		if !ok {
			t.Fatal("BinUnicode(\"\") returned ok=false")
		}
		checkPrefixed(t, got, OpBinUnicode, 4, nil)
	})

	t.Run("medium binunicode", func(t *testing.T) {
		payload := strings.Repeat("x", 70000)
		got, ok := BinUnicode(payload)
		if !ok {
			t.Fatal("BinUnicode returned ok=false")
		}
		checkPrefixed(t, got, OpBinUnicode, 4, []byte(payload))
	})

	t.Run("utf8 multibyte length counts bytes", func(t *testing.T) {
		payload := "h\u00e9llo"
		got, ok := BinUnicode(payload)
		if !ok {
			t.Fatal("BinUnicode returned ok=false")
		}
		checkPrefixed(t, got, OpBinUnicode, 4, []byte(payload))
		if got[1] != byte(len([]byte(payload))) {
			t.Fatalf("length prefix = %d, want byte length %d", got[1], len([]byte(payload)))
		}
	})

	t.Run("medium binbytes", func(t *testing.T) {
		payload := bytes.Repeat([]byte{0xde, 0xad, 0xbe, 0xef}, 20000)
		got, ok := BinBytes(payload)
		if !ok {
			t.Fatal("BinBytes returned ok=false")
		}
		checkPrefixed(t, got, OpBinBytes, 4, payload)
	})
}

func TestEightByteLengthEmitters(t *testing.T) {
	t.Run("large binunicode8", func(t *testing.T) {
		payload := strings.Repeat("z", 70000)
		got, ok := BinUnicode8(payload)
		if !ok {
			t.Fatal("BinUnicode8 returned ok=false")
		}
		checkPrefixed(t, got, OpBinUnicode8, 8, []byte(payload))
	})

	t.Run("large binbytes8", func(t *testing.T) {
		payload := bytes.Repeat([]byte{0x01, 0x02, 0x03}, 30000)
		got, ok := BinBytes8(payload)
		if !ok {
			t.Fatal("BinBytes8 returned ok=false")
		}
		checkPrefixed(t, got, OpBinBytes8, 8, payload)
	})
}

func TestBinIntEncodings(t *testing.T) {
	cases := []struct {
		name string
		got  []byte
		want []byte
	}{
		{"binint1 zero", BinInt1(0), []byte{OpBinInt1, 0x00}},
		{"binint1 max", BinInt1(0xff), []byte{OpBinInt1, 0xff}},
		{"binint2", BinInt2(0x1234), []byte{OpBinInt2, 0x34, 0x12}},
		{"binint2 max", BinInt2(0xffff), []byte{OpBinInt2, 0xff, 0xff}},
		{"binint positive", BinInt(0x01020304), []byte{OpBinInt, 0x04, 0x03, 0x02, 0x01}},
		{"binint negative", BinInt(-1), []byte{OpBinInt, 0xff, 0xff, 0xff, 0xff}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if !bytes.Equal(tc.got, tc.want) {
				t.Fatalf("got % x, want % x", tc.got, tc.want)
			}
		})
	}
}

func TestIntSelectsSmallestWidth(t *testing.T) {
	cases := []struct {
		value int32
		op    byte
	}{
		{0, OpBinInt1},
		{1, OpBinInt1},
		{0xff, OpBinInt1},
		{0x100, OpBinInt2},
		{0xffff, OpBinInt2},
		{0x10000, OpBinInt},
		{-1, OpBinInt},
		{-0x80000000, OpBinInt},
	}
	for _, tc := range cases {
		frag := Int(tc.value)
		if len(frag) == 0 || frag[0] != tc.op {
			t.Fatalf("Int(%d) opcode = 0x%02x, want 0x%02x", tc.value, frag[0], tc.op)
		}
	}
}
