package detect

import (
	"archive/zip"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/yaklang/yaklang/common/yak/binary/schema"
)

func writeFile(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestClassifyMagic(t *testing.T) {
	elf := make([]byte, 16)
	copy(elf, "\x7fELF\x02\x01\x01")
	if info, err := Classify(writeFile(t, "a.out", elf)); err != nil || info.Kind != schema.KindNative || info.Format != "elf" {
		t.Fatalf("elf: %+v %v", info, err)
	}

	ar := writeFile(t, "lib.a", []byte("!<arch>\n"))
	if info, err := Classify(ar); err != nil || info.Format != "archive" {
		t.Fatalf("ar: %+v %v", info, err)
	}

	class := make([]byte, 16)
	binary.BigEndian.PutUint32(class[0:4], 0xcafebabe)
	binary.BigEndian.PutUint16(class[4:6], 0)
	binary.BigEndian.PutUint16(class[6:8], 61)
	if info, err := Classify(writeFile(t, "A.class", class)); err != nil || info.Kind != schema.KindJava || info.Format != "class" {
		t.Fatalf("java: %+v %v", info, err)
	}

	fat := make([]byte, 16)
	binary.BigEndian.PutUint32(fat[0:4], 0xcafebabe)
	binary.BigEndian.PutUint32(fat[4:8], 2)
	if info, err := Classify(writeFile(t, "fat", fat)); err != nil || info.Kind != schema.KindNative || info.Format != "macho" {
		t.Fatalf("fat macho: %+v %v", info, err)
	}

	fat64 := make([]byte, 16)
	binary.BigEndian.PutUint32(fat64[0:4], 0xcafebabf)
	binary.BigEndian.PutUint32(fat64[4:8], 50)
	if info, err := Classify(writeFile(t, "fat64", fat64)); err != nil || info.Kind != schema.KindNative || info.Format != "macho" {
		t.Fatalf("fat64 macho: %+v %v", info, err)
	}
}

func TestClassifyPE(t *testing.T) {
	data := make([]byte, 0x200)
	copy(data, "MZ")
	binary.LittleEndian.PutUint32(data[0x3c:], 0x80)
	copy(data[0x80:], "PE\x00\x00")
	if info, err := Classify(writeFile(t, "a.exe", data)); err != nil || info.Format != "pe" {
		t.Fatalf("pe: %+v %v", info, err)
	}
}

func TestClassifyJarAndDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.jar")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	entry, err := writer.Create("a/B.class")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = entry.Write([]byte("not a real class"))
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if info, err := Classify(path); err != nil || info.Kind != schema.KindJava || info.Format != "jar" {
		t.Fatalf("jar: %+v %v", info, err)
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "A.class"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if info, err := Classify(dir); err != nil || info.Kind != schema.KindJava || info.Format != "directory" {
		t.Fatalf("dir: %+v %v", info, err)
	}
}

func TestClassifyUnknown(t *testing.T) {
	if info, err := Classify(writeFile(t, "x.bin", []byte("plain text"))); err != nil || info.Kind != schema.KindUnknown {
		t.Fatalf("unknown: %+v %v", info, err)
	}
}

func TestClassifyCOFFObject(t *testing.T) {
	for _, tc := range []struct {
		name    string
		machine uint16
	}{
		{"amd64.obj", 0x8664},
		{"i386.obj", 0x014c},
		{"arm64.obj", 0xaa64},
	} {
		// Minimal valid COFF object header (20 bytes) + 1 section header (40 bytes).
		buf := make([]byte, 64)
		binary.LittleEndian.PutUint16(buf[0:2], tc.machine)
		binary.LittleEndian.PutUint16(buf[2:4], 1)   // NumberOfSections
		binary.LittleEndian.PutUint16(buf[16:18], 0) // SizeOfOptionalHeader
		copy(buf[20:28], ".text\x00\x00\x00")
		if info, err := Classify(writeFile(t, tc.name, buf)); err != nil || info.Kind != schema.KindNative || info.Format != "coff" {
			t.Fatalf("%s: got %+v err=%v, want native/coff", tc.name, info, err)
		}
	}
	// Truncated header smaller than COFF header + section table must stay unknown.
	bad := make([]byte, 24)
	binary.LittleEndian.PutUint16(bad[0:2], 0x8664)
	binary.LittleEndian.PutUint16(bad[2:4], 4)
	if info, err := Classify(writeFile(t, "bad.obj", bad)); err != nil || info.Kind != schema.KindUnknown {
		t.Fatalf("truncated coff: got %+v err=%v, want unknown", info, err)
	}
}
