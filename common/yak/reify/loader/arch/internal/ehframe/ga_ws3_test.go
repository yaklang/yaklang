package ehframe

import (
	"encoding/binary"
	"testing"
)

func TestWS3DefaultAbsPtrWithoutRAugmentationAndBigEndian(t *testing.T) {
	// Build a big-endian 32-bit .eh_frame with a CIE that omits 'R' augmentation
	// (defaulting to DW_EH_PE_absptr) and one FDE pointing at 0x00401200 (size 0x48).
	var buf []byte
	appendU32 := func(v uint32) {
		var tmp [4]byte
		binary.BigEndian.PutUint32(tmp[:], v)
		buf = append(buf, tmp[:]...)
	}

	// CIE: length=12, id=0, version=1, aug="", code_align=1, data_align=-4, ret_reg=31, pad
	cieBody := []byte{
		0, 0, 0, 0, // CIE_id = 0
		1,       // version = 1
		0,       // augmentation = "" (no 'z', no 'R' -> DW_EH_PE_absptr)
		1,       // code alignment = 1
		0x7c,    // data alignment = -4 (SLEB128)
		31,      // return address register
		0, 0, 0, // padding to 4-byte alignment
	}
	appendU32(uint32(len(cieBody)))
	buf = append(buf, cieBody...)

	// FDE at offset 16: length=12, cie_pointer = (16+4) - 0 = 20, initial_loc=0x00401200, range=0x48
	fdeStart := len(buf)
	ciePtr := uint32(fdeStart + 4)
	var fdeBody []byte
	var tmp [4]byte
	binary.BigEndian.PutUint32(tmp[:], ciePtr)
	fdeBody = append(fdeBody, tmp[:]...)
	binary.BigEndian.PutUint32(tmp[:], 0x00401200)
	fdeBody = append(fdeBody, tmp[:]...)
	binary.BigEndian.PutUint32(tmp[:], 0x48)
	fdeBody = append(fdeBody, tmp[:]...)
	appendU32(uint32(len(fdeBody)))
	buf = append(buf, fdeBody...)

	entries := EntriesWithOrder(buf, 0x00405000, binary.BigEndian, 4)
	if len(entries) != 1 {
		t.Fatalf("expected 1 FDE, got %d: %+v", len(entries), entries)
	}
	if entries[0].Location != 0x00401200 || entries[0].Range != 0x48 {
		t.Fatalf("unexpected FDE: %+v", entries[0])
	}
}

func TestWS3DWARF4CIEHeader(t *testing.T) {
	// Big-endian 64-bit DWARF v4 CIE with address_size=8, segment_selector_size=0, aug="zR" (pcrel|sdata4 = 0x1b).
	var buf []byte
	appendU32 := func(v uint32) {
		var tmp [4]byte
		binary.BigEndian.PutUint32(tmp[:], v)
		buf = append(buf, tmp[:]...)
	}
	cieBody := []byte{
		0, 0, 0, 0, // CIE_id = 0
		4, // DWARF version 4
		'z', 'R', 0,
		8, 0, // address_size=8, segment_selector_size=0
		1,       // code_align
		0x78,    // data_align (-8)
		65,      // ret_reg (ULEB128)
		1, 0x1b, // aug len=1, encoding = DW_EH_PE_pcrel | DW_EH_PE_sdata4
		0, // pad
	}
	appendU32(uint32(len(cieBody)))
	buf = append(buf, cieBody...)

	fdeStart := len(buf)
	ehBase := uint64(0x10008000)
	fieldAddr := ehBase + uint64(fdeStart+8)
	targetAddr := uint64(0x10001000)
	delta := int32(int64(targetAddr) - int64(fieldAddr))

	var fdeBody []byte
	var tmp [4]byte
	binary.BigEndian.PutUint32(tmp[:], uint32(fdeStart+4))
	fdeBody = append(fdeBody, tmp[:]...)
	binary.BigEndian.PutUint32(tmp[:], uint32(delta))
	fdeBody = append(fdeBody, tmp[:]...)
	binary.BigEndian.PutUint32(tmp[:], 0x80)
	fdeBody = append(fdeBody, tmp[:]...)
	appendU32(uint32(len(fdeBody)))
	buf = append(buf, fdeBody...)

	entries := EntriesWithOrder(buf, ehBase, binary.BigEndian, 8)
	if len(entries) != 1 || entries[0].Location != targetAddr || entries[0].Range != 0x80 {
		t.Fatalf("unexpected DWARF4 FDEs: %+v", entries)
	}
}
