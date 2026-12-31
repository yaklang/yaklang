package schema

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func writeInput(t *testing.T, head, tail byte) string {
	t.Helper()
	data := make([]byte, 128<<10)
	for index := range data {
		data[index] = tail
	}
	data[0] = head
	path := filepath.Join(t.TempDir(), "input.bin")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	return path
}

func TestDescribeInputLiteSkipsFullHash(t *testing.T) {
	path := writeInput(t, 0x11, 0x22)
	input, err := DescribeInputWith(path, DescribeOptions{})
	if err != nil {
		t.Fatalf("describe: %v", err)
	}
	if input.SHA256 != "" {
		t.Fatalf("lite profile computed sha256 %q", input.SHA256)
	}
	if input.Fingerprint == "" {
		t.Fatalf("lite profile returned no fingerprint")
	}
	if input.Size != 128<<10 {
		t.Fatalf("size=%d", input.Size)
	}
}

func TestDescribeInputFullKeepsFingerprint(t *testing.T) {
	path := writeInput(t, 0x11, 0x22)
	lite, err := DescribeInputWith(path, DescribeOptions{})
	if err != nil {
		t.Fatalf("lite: %v", err)
	}
	full, err := DescribeInput(path)
	if err != nil {
		t.Fatalf("full: %v", err)
	}
	if full.SHA256 == "" || full.Fingerprint == "" {
		t.Fatalf("full profile is missing a digest: %+v", full)
	}
	if full.Fingerprint != lite.Fingerprint {
		t.Fatalf("fingerprint depends on the full hash: %q vs %q", full.Fingerprint, lite.Fingerprint)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	sum := sha256.Sum256(data)
	if full.SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("sha256=%q, want the file digest", full.SHA256)
	}
}

func TestDescribeInputFingerprintTracksContent(t *testing.T) {
	first, err := DescribeInputWith(writeInput(t, 0x11, 0x22), DescribeOptions{})
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	second, err := DescribeInputWith(writeInput(t, 0x33, 0x22), DescribeOptions{})
	if err != nil {
		t.Fatalf("second: %v", err)
	}
	if first.Fingerprint == second.Fingerprint {
		t.Fatalf("fingerprint ignored a head change: %q", first.Fingerprint)
	}
}
