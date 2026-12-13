package elf

import (
	"bytes"
	"context"
	"debug/elf"
	"encoding/binary"
	"testing"
)

type relrReader struct {
	*bytes.Reader
	reads map[int64]int
}

func (r *relrReader) ReadAt(p []byte, off int64) (int, error) {
	r.reads[off]++
	return r.Reader.ReadAt(p, off)
}

func TestRELRReadsEachSectionOncePerRun(t *testing.T) {
	// Use a direct relocation and a bitmap in each of two adjacent sections.
	// The last address lies outside both and must not reuse the prior addend.
	var buf bytes.Buffer
	put := func(v any) {
		if err := binary.Write(&buf, binary.LittleEndian, v); err != nil {
			t.Fatal(err)
		}
	}
	put(elf.Header64{
		Ident:   [16]byte{0x7f, 'E', 'L', 'F', 2, 1, 1},
		Version: 1, Machine: uint16(elf.EM_X86_64),
		Ehsize: 64, Shoff: 64, Shentsize: 64, Shnum: 4,
	})
	const streams = 64 + 4*64
	const first = streams + 5*8
	const second = first + 3*8
	put(elf.Section64{})
	put(elf.Section64{Type: 19, Off: streams, Size: 5 * 8})
	put(elf.Section64{Type: uint32(elf.SHT_PROGBITS), Addr: 0x1000, Off: first, Size: 3 * 8})
	put(elf.Section64{Type: uint32(elf.SHT_PROGBITS), Addr: 0x1018, Off: second, Size: 2 * 8})
	put([]uint64{0x1000, 7, 0x1018, 3, 0x1028})
	put([]uint64{11, 22, 33, 44, 55})

	source := &relrReader{Reader: bytes.NewReader(buf.Bytes()), reads: map[int64]int{}}
	file, err := elf.NewFile(source)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	file.Sections[1].Name = ".relr.dyn"
	got := relrRelocations(context.Background(), file)
	want := []uint64{11, 22, 33, 44, 55, 0}
	if len(got) != len(want) {
		t.Fatalf("relocations = %v", got)
	}
	for i, value := range want {
		if got[i].Address != 0x1000+uint64(i)*8 || got[i].Value != value {
			t.Fatalf("slot %d = %+v, want value %d", i, got[i], value)
		}
	}
	if source.reads[first] != 1 || source.reads[second] != 1 {
		t.Fatalf("unexpected data section reads: %v", source.reads)
	}
}
