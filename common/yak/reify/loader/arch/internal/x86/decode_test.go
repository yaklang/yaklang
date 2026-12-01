package x86

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func parseTestRegion(t *testing.T, code []byte, address uint64) *core.ParseResult {
	t.Helper()
	reader, err := core.NewByteReader("test", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	reader, err = reader.WithOrder(core.LittleEndian)
	if err != nil {
		t.Fatal(err)
	}
	target := core.Target{OS: core.OSLinux, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian}
	result, err := Parse(context.Background(), Profile64(), core.ParseRequest{Target: target, Address: address, Reader: reader})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return result
}

// TestTruncatedTailStopsQuietly covers a function boundary that ends inside an
// instruction. x86asm answers a one-byte short-jump prefix with a zero opcode
// and no error, which used to be reported as a disassembly failure.
func TestTruncatedTailStopsQuietly(t *testing.T) {
	result := parseTestRegion(t, []byte{0x55, 0xeb}, 0x1000)
	for _, diagnostic := range result.Diagnostics {
		if diagnostic.Code == "decode-error" {
			t.Fatalf("truncated tail reported %q: %s", diagnostic.Code, diagnostic.Message)
		}
	}
}

// TestZeroOpcodeWithFullWindowIsAnError keeps the truncation exception narrow:
// a complete window that still cannot be decoded stays an error.
func TestZeroOpcodeWithFullWindowIsAnError(t *testing.T) {
	code := append([]byte{0x90, 0x0f, 0x0f}, bytes.Repeat([]byte{0x90}, 12)...)
	result := parseTestRegion(t, code, 0x1000)
	found := false
	for _, diagnostic := range result.Diagnostics {
		if diagnostic.Code == "decode-error" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected a decode-error for the undecodable window, got %v", result.Diagnostics)
	}
}

// TestDecodeErrorSurvivesDiagnosticCap keeps the one finding that ends a region
// visible after the repetitive notes filled the cap.
func TestDecodeErrorSurvivesDiagnosticCap(t *testing.T) {
	d := &diagnostics{profile: Profile64()}
	for i := 0; i < maxDiagnostics; i++ {
		d.add("block-falls-off-region", "note")
	}
	d.add("decode-error", "cannot decode instruction at 0x1000")
	found := false
	for _, diagnostic := range d.finish() {
		if diagnostic.Code == "decode-error" {
			found = true
		}
	}
	if !found {
		t.Fatalf("decode error was dropped after %d notes", maxDiagnostics)
	}
}

// TestTruncatedVectorTailStopsQuietly covers a VEX encoding cut by the region
// end: vpaddd needs five bytes and the boundary leaves four.
func TestTruncatedVectorTailStopsQuietly(t *testing.T) {
	result := parseTestRegion(t, []byte{0x90, 0xc5, 0xf9, 0xfe, 0x65}, 0x1000)
	for _, diagnostic := range result.Diagnostics {
		if diagnostic.Code == "decode-error" {
			t.Fatalf("truncated vector tail reported %q: %s", diagnostic.Code, diagnostic.Message)
		}
	}
}

func TestInvalidEncodingIsData(t *testing.T) {
	profile := Profile{Name: "amd64", Mode: 64, Bits: 64}
	for _, code := range [][]byte{
		{0x60, 0x20, 0x60, 0x20},
		{0xff, 0xff, 0x1b, 0xfe},
		{0xfe, 0xfe, 0xfe, 0xfe},
		{0x1f, 0x00, 0x00, 0x00},
		{0xd6, 0x90, 0x90, 0x90, 0x90, 0x90, 0x90, 0x90, 0x90, 0x90, 0x90, 0x90, 0x90, 0x90, 0x90},
	} {
		if _, _, err := decodeInstruction(profile, code, 0x1000); !errors.Is(err, errInvalidEncoding) {
			t.Fatalf("% x: err = %v, want errInvalidEncoding", code, err)
		}
	}
	// A valid instruction the tables do not know keeps a plain decode error.
	if _, _, err := decodeInstruction(profile, []byte{0x0f, 0x0b}, 0x1000); err != nil {
		t.Fatalf("UD2 rejected: %v", err)
	}
}
