package php

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestStaticArchiveMatchesSources guarantees that static.tar.gz never goes
// stale: every file under ./static must exist in the embedded file system with
// byte-for-byte identical contents. Regenerate with:
//
//	go generate ./common/gadget/php
func TestStaticArchiveMatchesSources(t *testing.T) {
	diskFiles := map[string][]byte{}
	if err := filepath.WalkDir("static", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		content, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel("static", name)
		if err != nil {
			return err
		}
		diskFiles[filepath.ToSlash(rel)] = content
		return nil
	}); err != nil {
		t.Fatalf("walk static sources failed: %v", err)
	}
	if len(diskFiles) == 0 {
		t.Fatal("no source files found under static")
	}

	embeddedFiles := map[string][]byte{}
	if err := fs.WalkDir(resourceFS, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		content, err := resourceFS.ReadFile(name)
		if err != nil {
			return err
		}
		embeddedFiles[name] = content
		return nil
	}); err != nil {
		t.Fatalf("walk embedded resources failed: %v", err)
	}

	for name, want := range diskFiles {
		got, ok := embeddedFiles[name]
		if !ok {
			t.Errorf("static.tar.gz is stale: %s is missing from the archive (run go generate)", name)
			continue
		}
		if !bytes.Equal(got, want) {
			t.Errorf("static.tar.gz is stale: %s differs (embedded %d bytes, disk %d bytes)", name, len(got), len(want))
		}
		delete(embeddedFiles, name)
	}
	for name := range embeddedFiles {
		t.Errorf("static.tar.gz is stale: %s exists only in the archive (run go generate)", name)
	}
}

// TestStaticArchiveObfuscated asserts that the checked-in archive does not
// expose the plaintext class names or PHP wrappers. The archive is XOR-encoded
// before being embedded, so neither gzip magic nor gadget identifiers should be
// visible to a scanner reading the file directly.
func TestStaticArchiveObfuscated(t *testing.T) {
	raw, err := os.ReadFile("static.tar.gz")
	if err != nil {
		t.Fatalf("read static.tar.gz failed: %v", err)
	}
	if len(raw) == 0 {
		t.Fatal("static.tar.gz is empty")
	}
	if bytes.HasPrefix(raw, []byte{0x1f, 0x8b, 0x08}) {
		t.Error("static.tar.gz is not XOR-encoded (starts with gzip magic 1f 8b 08)")
	}

	sep := "\\"
	markers := [][]byte{
		[]byte(strings.Join([]string{"Illuminate", "Broadcasting", "PendingBroadcast"}, sep)),
		[]byte(strings.Join([]string{"Symfony", "Component"}, sep) + sep),
		[]byte(strings.Join([]string{"Monolog", "Handler"}, sep) + sep),
		[]byte(strings.Join([]string{"GuzzleHttp"}, sep) + sep),
		[]byte("php://filter"),
		[]byte("<?php "),
		[]byte("__destruct"),
	}
	for _, marker := range markers {
		if bytes.Contains(raw, marker) {
			t.Errorf("static.tar.gz raw bytes contain plaintext marker %q", marker)
		}
	}
}
