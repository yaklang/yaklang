package dotnet

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// TestStaticArchiveMatchesSources guarantees the XOR-encoded static.tar.gz
// never goes stale: every file under ./static must exist in the decoded archive
// with byte-for-byte identical contents. Regenerate with:
//
//	go generate ./common/gadget/dotnet
func TestStaticArchiveMatchesSources(t *testing.T) {
	const sourceDir = "static"

	diskFiles := map[string][]byte{}
	err := filepath.WalkDir(sourceDir, func(name string, d fs.DirEntry, err error) error {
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
		rel, err := filepath.Rel(sourceDir, name)
		if err != nil {
			return err
		}
		diskFiles[filepath.ToSlash(rel)] = content
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s failed: %v", sourceDir, err)
	}
	if len(diskFiles) == 0 {
		t.Fatalf("no source files found under %s", sourceDir)
	}

	embeddedFiles := map[string][]byte{}
	err = fs.WalkDir(resourceFS, ".", func(name string, d fs.DirEntry, err error) error {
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
	})
	if err != nil {
		t.Fatalf("walk decoded archive failed: %v", err)
	}

	for name, want := range diskFiles {
		got, ok := embeddedFiles[name]
		if !ok {
			t.Errorf("static.tar.gz is stale: %s is missing from the archive", name)
			continue
		}
		if !bytes.Equal(got, want) {
			t.Errorf("static.tar.gz is stale: %s differs (archive %d bytes, disk %d bytes)", name, len(got), len(want))
		}
		delete(embeddedFiles, name)
	}
	for name := range embeddedFiles {
		t.Errorf("static.tar.gz is stale: %s exists only in the archive", name)
	}
}

// TestStaticArchiveObfuscated asserts that the raw static.tar.gz bytes do not
// expose gadget class names or XML/XAML templates to static scanners.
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
	for _, marker := range [][]byte{
		[]byte("System.Data.DataSet"),
		[]byte("ObjectDataProvider"),
		[]byte("ExpandedWrapperOfLosFormatterObjectDataProvider"),
		[]byte("Veeam.Backup.Model"),
		[]byte("<ResourceDictionary"),
		[]byte("<xs:schema"),
	} {
		if bytes.Contains(raw, marker) {
			t.Errorf("static.tar.gz raw bytes contain plaintext marker %q", marker)
		}
	}
}
