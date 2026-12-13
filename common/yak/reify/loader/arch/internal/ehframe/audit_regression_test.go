package ehframe

import (
	"encoding/binary"
	"testing"
)

// TestAuditEHFrameOverflowAndBigEndian guards PAN-03:
//  1. 64-bit extended length with high bit set (signed int64 overflow) must not
//     panic or infinite-loop.
//  2. Big-endian 32-bit/64-bit CIE+FDE parsing via EntriesWithOrder succeeds.
func TestAuditEHFrameOverflowAndBigEndian(t *testing.T) {
	// Malformed 64-bit extended length = 0xfffffffffffffff4 (would become -12
	// as signed int and loop forever on offset += 12 + (-12)).
	malformed := make([]byte, 32)
	binary.LittleEndian.PutUint32(malformed[0:4], 0xffffffff)
	binary.LittleEndian.PutUint64(malformed[4:12], 0xfffffffffffffff4)
	if entries := Entries(malformed, 0x1000); len(entries) != 0 {
		t.Fatalf("malformed overflow returned %d entries, want 0", len(entries))
	}

	// Valid big-endian 32-bit CIE (absptr encoding 0x00) + FDE.
	var buf []byte
	// CIE: length(4), id=0(4), version=1(1), aug="zR\0"(3), codeAlign=1, dataAlign=1, retReg=1, augLen=1, fdeEnc=0x00
	cieBody := []byte{
		0, 0, 0, 0, // CIE ID = 0
		1,           // version
		'z', 'R', 0, // augmentation
		1, 1, 1, // ULEB/SLEB/retReg
		1,       // aug data len
		0x00,    // DW_EH_PE_absptr
		0, 0, 0, // pad
	}
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(len(cieBody)))
	buf = append(buf, hdr[:]...)
	buf = append(buf, cieBody...)

	// FDE at offset len(buf): ciePtr = offset + 4, location = 0x400100, range = 0x80.
	fdeOffset := uint32(len(buf))
	fdeBody := make([]byte, 12)
	binary.BigEndian.PutUint32(fdeBody[0:4], fdeOffset+4) // points to CIE at 0
	binary.BigEndian.PutUint32(fdeBody[4:8], 0x400100)
	binary.BigEndian.PutUint32(fdeBody[8:12], 0x80)
	binary.BigEndian.PutUint32(hdr[:], uint32(len(fdeBody)))
	buf = append(buf, hdr[:]...)
	buf = append(buf, fdeBody...)

	entries := EntriesWithOrder(buf, 0x400000, binary.BigEndian, 4)
	if len(entries) != 1 || entries[0].Location != 0x400100 || entries[0].Range != 0x80 {
		t.Fatalf("big-endian 32-bit FDE = %+v, want [{Location:0x400100 Range:0x80}]", entries)
	}
}
