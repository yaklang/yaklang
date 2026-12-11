package core

import (
	"errors"
	"testing"
)

func TestExecutableRegionAt(t *testing.T) {
	image := make([]byte, 0x2000)
	reader, err := NewByteReader("fixture", sliceReader(image), int64(len(image)))
	if err != nil {
		t.Fatal(err)
	}
	artifact := &Artifact{
		Image: &Image{Sections: []Section{
			{Name: ".text", VirtualAddress: 0x1000, FileOffset: 0x1000, FileSize: 0x100, MemorySize: 0x100},
			{Name: ".rodata", VirtualAddress: 0x1100, FileOffset: 0x1100, FileSize: 0x100, MemorySize: 0x100},
		}},
		Hints:  &BoundaryHints{ExecSections: []Region{{Address: 0x1000, Offset: 0x1000, Size: 0x100}}},
		Reader: reader,
	}
	if _, err := artifact.ExecutableRegionAt(0x1010, 8); err != nil {
		t.Fatalf("text: %v", err)
	}
	_, err = artifact.ExecutableRegionAt(0x1100, 8)
	if !errors.Is(err, ErrNotExecutable) {
		t.Fatalf("rodata: %v", err)
	}
	if _, err := artifact.RegionAt(0x1100, 8); err != nil {
		t.Fatalf("RegionAt must stay data-permissive: %v", err)
	}
}

type sliceReader []byte

func (r sliceReader) ReadAt(p []byte, off int64) (int, error) {
	if off >= int64(len(r)) {
		return 0, errors.New("eof")
	}
	return copy(p, r[off:]), nil
}
