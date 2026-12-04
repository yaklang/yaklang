//go:build windows

package wintun

import (
	"encoding/binary"
	"testing"
)

func TestGetWintunDLLDataIsPE(t *testing.T) {
	data := GetWintunDLLData()
	if len(data) < 0x40 {
		t.Fatalf("embedded wintun dll is too short: %d", len(data))
	}
	if string(data[:2]) != "MZ" {
		t.Fatalf("embedded wintun dll is not a PE image")
	}
	offset := int(binary.LittleEndian.Uint32(data[0x3c:0x40]))
	if offset <= 0 || offset+4 > len(data) {
		t.Fatalf("invalid PE header offset %d", offset)
	}
	if string(data[offset:offset+4]) != "PE\x00\x00" {
		t.Fatalf("embedded wintun dll has no PE signature")
	}
}

func TestLazyProviderIsDeferredUntilLoad(t *testing.T) {
	calls := 0
	dll := newLazyAutoReleaseDLL("yak-missing-embedded-test.dll", func() []byte {
		calls++
		return nil
	}, nil)
	if calls != 0 {
		t.Fatalf("provider called during construction")
	}
	_ = dll.NewProc("MissingProc")
	if calls != 0 {
		t.Fatalf("provider called before Load")
	}
	if err := dll.Load(); err == nil {
		t.Fatalf("expected missing DLL load to fail")
	}
	if calls != 1 {
		t.Fatalf("provider calls = %d, want 1", calls)
	}
}
