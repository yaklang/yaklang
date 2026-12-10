package resources

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// TestCompressedAssetsMatchSources guarantees that the XOR-encoded
// static.tar.gz never goes stale: every file under ./static must exist in the
// embedded file system with byte-for-byte identical contents. Regenerate with:
//
//	go generate ./common/yso/resources
func TestCompressedAssetsMatchSources(t *testing.T) {
	InitEmbedFS()
	if YsoResourceFS == nil {
		t.Fatal("YsoResourceFS is nil after InitEmbedFS")
	}

	const sourceDir = "static"
	diskFiles := map[string][]byte{}
	err := filepath.WalkDir(sourceDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		diskFiles[filepath.ToSlash(path)] = content
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s failed: %v", sourceDir, err)
	}
	if len(diskFiles) == 0 {
		t.Fatalf("no source files found under %s", sourceDir)
	}

	embeddedFiles := map[string][]byte{}
	err = fs.WalkDir(YsoResourceFS, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		content, err := YsoResourceFS.ReadFile(path)
		if err != nil {
			return err
		}
		embeddedFiles[path] = content
		return nil
	})
	if err != nil {
		t.Fatalf("walk embedded fs failed: %v", err)
	}

	for path, want := range diskFiles {
		got, ok := embeddedFiles[path]
		if !ok {
			t.Errorf("static.tar.gz is stale: %s is missing from the archive", path)
			continue
		}
		if !bytes.Equal(got, want) {
			t.Errorf("static.tar.gz is stale: %s differs (embedded %d bytes, disk %d bytes)", path, len(got), len(want))
		}
		delete(embeddedFiles, path)
	}
	for path := range embeddedFiles {
		t.Errorf("static.tar.gz is stale: %s exists only in the archive", path)
	}
}

// TestCompressedArchiveIsObfuscated asserts that the raw static.tar.gz bytes do
// not expose the serialization templates: no gzip magic, no raw Java
// serialization header, and no plaintext gadget class names.
func TestCompressedArchiveIsObfuscated(t *testing.T) {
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
	for _, marker := range [][]byte{
		[]byte("PoolBackedDataSourceBase"),
		[]byte("TemplatesImpl"),
		[]byte("transform_raw_cmd_GWT"),
		[]byte("transform_python_code_Jython"),
		{0xac, 0xed, 0x00, 0x05},
		{0xca, 0xfe, 0xba, 0xbe},
	} {
		if bytes.Contains(raw, marker) {
			t.Errorf("static.tar.gz raw bytes contain plaintext marker %q", marker)
		}
	}
}
