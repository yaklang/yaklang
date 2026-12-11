package project

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
)

const sourceSampleWindow = 4096

// sourceFingerprint records the cheap drift checks stored with a binary:
// nanosecond mtime plus a hash of the first, middle and last sample windows.
func sourceFingerprint(path string, size int64) (int64, string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, "", fmt.Errorf("reify project: stat binary: %w", err)
	}
	sample, err := sourceSampleSHA256(path, size)
	if err != nil {
		return 0, "", err
	}
	return info.ModTime().UnixNano(), sample, nil
}

// sourceSampleSHA256 hashes fixed-size windows instead of the whole file. A
// same-size in-place rebuild changes at least one window in practice; the full
// sha256 is still the project identity and Reimport is the authoritative path.
func sourceSampleSHA256(path string, size int64) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("reify project: open binary for sample: %w", err)
	}
	defer file.Close()
	hasher := sha256.New()
	if size <= int64(sourceSampleWindow)*3 {
		if _, err := io.Copy(hasher, file); err != nil {
			return "", fmt.Errorf("reify project: sample binary: %w", err)
		}
		return hex.EncodeToString(hasher.Sum(nil)), nil
	}
	offsets := []int64{0, size / 2, size - sourceSampleWindow}
	buf := make([]byte, sourceSampleWindow)
	for _, offset := range offsets {
		if _, err := file.ReadAt(buf, offset); err != nil && err != io.EOF {
			return "", fmt.Errorf("reify project: sample binary at %d: %w", offset, err)
		}
		if _, err := hasher.Write(buf); err != nil {
			return "", fmt.Errorf("reify project: hash sample: %w", err)
		}
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}
