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
	return sourceSampleSHA256At(file, size)
}

// sourceSampleSHA256At hashes the sample windows from a source the caller
// already opened. Verification reads through the same handle it later parses,
// so replacing the path after the check cannot change the bytes that are used.
func sourceSampleSHA256At(src io.ReaderAt, size int64) (string, error) {
	hasher := sha256.New()
	if size <= int64(sourceSampleWindow)*3 {
		buf := make([]byte, size)
		n, err := src.ReadAt(buf, 0)
		if err != nil && err != io.EOF {
			return "", fmt.Errorf("reify project: sample binary: %w", err)
		}
		if int64(n) != size {
			return "", fmt.Errorf("reify project: sample binary: short read (%d of %d)", n, size)
		}
		if _, err := hasher.Write(buf); err != nil {
			return "", fmt.Errorf("reify project: hash sample: %w", err)
		}
		return hex.EncodeToString(hasher.Sum(nil)), nil
	}
	offsets := []int64{0, size / 2, size - sourceSampleWindow}
	buf := make([]byte, sourceSampleWindow)
	for _, offset := range offsets {
		n, err := src.ReadAt(buf, offset)
		if err != nil && err != io.EOF {
			return "", fmt.Errorf("reify project: sample binary at %d: %w", offset, err)
		}
		if n != len(buf) {
			return "", fmt.Errorf("reify project: sample binary at %d: short read (%d of %d)", offset, n, len(buf))
		}
		if _, err := hasher.Write(buf); err != nil {
			return "", fmt.Errorf("reify project: hash sample: %w", err)
		}
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

// sourceSHA256At hashes the whole source through an already opened handle. It
// is the fallback for a project record that predates sample fingerprints.
func sourceSHA256At(src io.ReaderAt, size int64) (string, error) {
	hasher := sha256.New()
	buf := make([]byte, 1<<20)
	for offset := int64(0); offset < size; {
		want := int64(len(buf))
		if size-offset < want {
			want = size - offset
		}
		n, err := src.ReadAt(buf[:want], offset)
		if n > 0 {
			if _, writeErr := hasher.Write(buf[:n]); writeErr != nil {
				return "", fmt.Errorf("reify project: hash source: %w", writeErr)
			}
		}
		if err != nil && err != io.EOF {
			return "", fmt.Errorf("reify project: hash source at %d: %w", offset, err)
		}
		offset += int64(n)
		if n == 0 {
			break
		}
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}
