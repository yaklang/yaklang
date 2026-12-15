package core

import (
	"encoding/hex"
	"testing"
)

func TestLift05ReadLiteralAndReadImage(t *testing.T) {
	// L5-a, L5-b, L5-c: exact asymmetric 64-bit bytes "3412000000000000".
	raw, err := hex.DecodeString("3412000000000000")
	if err != nil {
		t.Fatal(err)
	}
	// L5-a: LowIR Literal is ALWAYS canonical little-endian, regardless of big-endian target.
	litVal, err := ReadLiteral(raw, 64)
	if err != nil {
		t.Fatalf("ReadLiteral L5-a: %v", err)
	}
	if litVal != 4660 {
		t.Fatalf("L5-a ReadLiteral = %d (0x%x), want 4660 (0x1234)", litVal, litVal)
	}
	// L5-b: target image read with BigEndian.
	imgBig, err := ReadImage(raw, BigEndian, 64)
	if err != nil {
		t.Fatalf("ReadImage L5-b: %v", err)
	}
	if imgBig != 3752061439553044480 {
		t.Fatalf("L5-b ReadImage(big) = %d (0x%x), want 3752061439553044480", imgBig, imgBig)
	}
	// L5-c: target image read with LittleEndian.
	imgLit, err := ReadImage(raw, LittleEndian, 64)
	if err != nil {
		t.Fatalf("ReadImage L5-c: %v", err)
	}
	if imgLit != 4660 {
		t.Fatalf("L5-c ReadImage(little) = %d (0x%x), want 4660", imgLit, imgLit)
	}

	// Asymmetric 8-byte pattern across widths and signedness.
	asym := []byte{0x81, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x88}
	if u16, err := ReadImage(asym, BigEndian, 16); err != nil || u16 != 0x8102 {
		t.Fatalf("ReadImage(big,16) = (0x%x,%v), want 0x8102", u16, err)
	}
	if s16, err := ReadImageSigned(asym, BigEndian, 16); err != nil || s16 != -32510 {
		t.Fatalf("ReadImageSigned(big,16) = (%d,%v), want -32510", s16, err)
	}
	if u16, err := ReadImage(asym, LittleEndian, 16); err != nil || u16 != 0x0281 {
		t.Fatalf("ReadImage(little,16) = (0x%x,%v), want 0x0281", u16, err)
	}
	if s8, err := ReadLiteralSigned([]byte{0x80}, 8); err != nil || s8 != -128 {
		t.Fatalf("ReadLiteralSigned(0x80,8) = (%d,%v), want -128", s8, err)
	}
	// Error cases: unknown order, short slice, invalid width.
	if _, err := ReadImage(asym, ByteOrderUnknown, 32); err == nil {
		t.Fatal("expected error for ByteOrderUnknown")
	}
	if _, err := ReadImage(asym[:2], BigEndian, 32); err == nil {
		t.Fatal("expected error for short slice")
	}
	if _, err := ReadLiteral(nil, 64); err == nil {
		t.Fatal("expected error for empty literal")
	}
	if _, err := ReadLiteral(asym, 128); err == nil {
		t.Fatal("expected error for >64-bit literal")
	}
}

func TestLift05RelocationState(t *testing.T) {
	resolvedZero := Relocation{Address: 0x1002, Value: 0, State: RelocStateResolved, HasValue: true, Type: "R_X86_64_PC32"}
	if !resolvedZero.IsResolved() {
		t.Fatal("resolved zero relocation must report IsResolved()==true")
	}
	unresolved := Relocation{Address: 0x1002, Value: 0, State: RelocStateUnresolved, Symbol: "ext", Type: "R_X86_64_PC32"}
	if unresolved.IsResolved() {
		t.Fatal("unresolved relocation must report IsResolved()==false")
	}
	legacyZero := Relocation{Address: 0x1002, Value: 0, Symbol: "ambiguous", Type: "R_X86_64_PC32"}
	if legacyZero.IsResolved() {
		t.Fatal("legacy unknown state with Value==0 must remain unresolved")
	}
	legacyNonZero := Relocation{Address: 0x1002, Value: 0x2000, Symbol: "legacy", Type: "R_X86_64_PC32"}
	if !legacyNonZero.IsResolved() {
		t.Fatal("legacy unknown state with Value!=0 must remain resolved")
	}
}
