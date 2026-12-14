package mz

import (
	"context"
	"encoding/binary"
	"testing"
)

func TestWS3MZInitialCSAndTrailingPayload(t *testing.T) {
	// Build a handcrafted single-page MZ executable whose e_cblp=64 under-reports
	// an 84-byte payload (32-byte header + 52 bytes of 16-bit code), and verify
	// all 52 bytes are mapped so trailing routines like worker16 remain reachable.
	header := make([]byte, 32)
	copy(header, "MZ")
	binary.LittleEndian.PutUint16(header[2:], 64) // e_cblp smaller than file len
	binary.LittleEndian.PutUint16(header[4:], 1)  // 1 page
	binary.LittleEndian.PutUint16(header[8:], 2)  // 32-byte header
	binary.LittleEndian.PutUint16(header[20:], 0) // initial IP = 0
	binary.LittleEndian.PutUint16(header[22:], 0) // initial CS = 0
	code := make([]byte, 52)
	code[0] = 0x55
	code[0x27] = 0x55
	raw := append(header, code...)

	art, err := Loader{}.Load(context.Background(), readerFor(t, raw))
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if len(art.Hints.ExecSections) != 1 || art.Hints.ExecSections[0].Size != 52 {
		t.Fatalf("exec section size = %+v, want 52", art.Hints.ExecSections)
	}

	// Non-zero initialCS=2, initialIP=4 => linear entry = 0x20 + 0x4 = 0x24.
	binary.LittleEndian.PutUint16(raw[20:], 4)
	binary.LittleEndian.PutUint16(raw[22:], 2)
	artCS, err := Loader{}.Load(context.Background(), readerFor(t, raw))
	if err != nil {
		t.Fatalf("Load with CS failed: %v", err)
	}
	entry, ok := artCS.Image.EntryPoint()
	if !ok || entry != 0x24 {
		t.Fatalf("entry = 0x%x (ok=%v), want 0x24", entry, ok)
	}
}
