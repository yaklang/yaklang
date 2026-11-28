package core

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"sync"
	"sync/atomic"
	"testing"
)

func newReader(t *testing.T, raw []byte) *ByteReader {
	t.Helper()
	reader, err := NewByteReader("fixture", bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	return reader
}

func TestByteReaderConstruction(t *testing.T) {
	if _, err := NewByteReader("", bytes.NewReader(nil), 0); err == nil {
		t.Fatal("empty name accepted")
	}
	if _, err := NewByteReader("x", nil, 0); err == nil {
		t.Fatal("nil source accepted")
	}
	if _, err := NewByteReader("x", bytes.NewReader(nil), -1); err == nil {
		t.Fatal("negative size accepted")
	}
	reader := newReader(t, []byte{1, 2, 3})
	if reader.Name() != "fixture" || reader.Size() != 3 || reader.Kind() != ByteOrderUnknown {
		t.Fatalf("unexpected reader metadata: %+v", reader)
	}
}

func TestByteReaderOrderedReads(t *testing.T) {
	raw := []byte{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08}
	reader := newReader(t, raw)
	for _, read := range []func() error{
		func() error { _, err := reader.Uint16(0); return err },
		func() error { _, err := reader.Uint32(0); return err },
		func() error { _, err := reader.Uint64(0); return err },
	} {
		if err := read(); err == nil {
			t.Fatal("multi-byte read without byte order accepted")
		}
	}
	little, err := reader.WithOrder(LittleEndian)
	if err != nil {
		t.Fatal(err)
	}
	if value, err := little.Uint16(1); err != nil || value != 0x0302 {
		t.Fatalf("little u16: %#x %v", value, err)
	}
	if value, err := little.Uint32(1); err != nil || value != 0x05040302 {
		t.Fatalf("little u32: %#x %v", value, err)
	}
	if value, err := little.Uint64(0); err != nil || value != 0x0807060504030201 {
		t.Fatalf("little u64: %#x %v", value, err)
	}
	big, err := reader.WithOrder(BigEndian)
	if err != nil {
		t.Fatal(err)
	}
	if value, err := big.Uint16(1); err != nil || value != 0x0203 {
		t.Fatalf("big u16: %#x %v", value, err)
	}
	if value, err := big.Uint32(1); err != nil || value != 0x02030405 {
		t.Fatalf("big u32: %#x %v", value, err)
	}
	if value, err := big.Uint64(0); err != nil || value != 0x0102030405060708 {
		t.Fatalf("big u64: %#x %v", value, err)
	}
	if reader.Kind() != ByteOrderUnknown {
		t.Fatal("WithOrder changed the receiver")
	}
	if _, err := reader.WithOrder(ByteOrderUnknown); err == nil {
		t.Fatal("unknown byte order accepted")
	}
}

func TestByteReaderBounds(t *testing.T) {
	reader := newReader(t, []byte{1, 2, 3, 4})
	for _, tc := range []struct{ offset, size uint64 }{
		{0, 5}, {4, 1}, {5, 0}, {math.MaxUint64, 1},
	} {
		if err := reader.CheckRange(tc.offset, tc.size); err == nil {
			t.Fatalf("out-of-range %d/%d accepted", tc.offset, tc.size)
		}
	}
	for _, tc := range []struct{ offset, size uint64 }{
		{0, 0}, {4, 0}, {0, 4}, {3, 1},
	} {
		if err := reader.CheckRange(tc.offset, tc.size); err != nil {
			t.Fatalf("valid range %d/%d rejected: %v", tc.offset, tc.size, err)
		}
	}
	if _, err := reader.Bytes(math.MaxUint64, 2); err == nil {
		t.Fatal("overflowing range accepted")
	}
	if _, err := reader.Uint8(4); err == nil {
		t.Fatal("read past the end accepted")
	}
	if _, err := reader.ReadAt(make([]byte, 2), -1); err == nil {
		t.Fatal("negative read offset accepted")
	}
	n, err := reader.ReadAt(make([]byte, 2), 3)
	if n != 1 || !errors.Is(err, io.EOF) {
		t.Fatalf("truncated read: %d %v", n, err)
	}
	n, err = reader.ReadAt(nil, 4)
	if n != 0 || err != nil {
		t.Fatalf("empty read at end: %d %v", n, err)
	}
}

func TestByteReaderBytesAreCopies(t *testing.T) {
	raw := []byte{1, 2, 3, 4}
	reader := newReader(t, raw)
	got, err := reader.Bytes(1, 2)
	if err != nil {
		t.Fatal(err)
	}
	got[0] = 0xff
	if !bytes.Equal(raw, []byte{1, 2, 3, 4}) {
		t.Fatal("Bytes exposed the source buffer")
	}
}

func TestByteReaderSlice(t *testing.T) {
	base := newReader(t, []byte{1, 2, 3, 4, 5, 6, 7, 8})
	view, err := base.Slice(2, 4)
	if err != nil {
		t.Fatal(err)
	}
	if view.Size() != 4 || view.Name() != "fixture" {
		t.Fatalf("bad view metadata: %+v", view)
	}
	code, err := view.Bytes(0, 4)
	if err != nil || !bytes.Equal(code, []byte{3, 4, 5, 6}) {
		t.Fatalf("view bytes: %v %v", code, err)
	}
	buffer := make([]byte, 2)
	if n, err := view.ReadAt(buffer, 1); err != nil || n != 2 || !bytes.Equal(buffer, []byte{4, 5}) {
		t.Fatalf("view read: %v %v %v", n, buffer, err)
	}
	if _, err := view.Bytes(0, 5); err == nil {
		t.Fatal("view accepted a read past its end")
	}
	if _, err := base.Slice(7, 2); err == nil {
		t.Fatal("slice accepted a range past the parent")
	}
	if base.Size() != 8 {
		t.Fatal("slice changed the parent size")
	}
	if _, err := base.Bytes(0, 8); err != nil {
		t.Fatalf("parent changed: %v", err)
	}
	ordered, err := base.WithOrder(BigEndian)
	if err != nil {
		t.Fatal(err)
	}
	big, err := ordered.Slice(1, 4)
	if err != nil {
		t.Fatal(err)
	}
	if value, err := big.Uint16(0); err != nil || value != 0x0203 {
		t.Fatalf("view byte order: %#x %v", value, err)
	}
}

func TestByteReaderSliceIsBorrowed(t *testing.T) {
	closer := &countingCloser{ReaderAt: bytes.NewReader([]byte{1, 2, 3, 4})}
	reader, err := NewByteReader("owned", closer, 4)
	if err != nil {
		t.Fatal(err)
	}
	owned := reader.WithOwner()
	view, err := owned.Slice(1, 2)
	if err != nil {
		t.Fatal(err)
	}
	if err := view.Close(); err != nil || closer.closed {
		t.Fatalf("slice closed its source: %v %v", err, closer.closed)
	}
	if err := owned.Close(); err != nil || !closer.closed {
		t.Fatalf("owner did not close its source: %v %v", err, closer.closed)
	}
}

func TestByteOrderOf(t *testing.T) {
	if ByteOrderOf(binary.LittleEndian) != LittleEndian {
		t.Fatal("little endian mapping failed")
	}
	if ByteOrderOf(binary.BigEndian) != BigEndian {
		t.Fatal("big endian mapping failed")
	}
}

type shortReaderAt struct{}

func (shortReaderAt) ReadAt(p []byte, _ int64) (int, error) { return len(p) / 2, nil }

func TestByteReaderNormalizesShortReads(t *testing.T) {
	reader, err := NewByteReader("short", shortReaderAt{}, 4)
	if err != nil {
		t.Fatal(err)
	}
	n, err := reader.ReadAt(make([]byte, 4), 0)
	if n != 2 || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("short read without an error: %d %v", n, err)
	}
}

type countingReaderAt struct {
	data  []byte
	reads atomic.Int64
}

func (c *countingReaderAt) ReadAt(p []byte, off int64) (int, error) {
	c.reads.Add(1)
	if off < 0 || off >= int64(len(c.data)) {
		if len(p) == 0 {
			return 0, nil
		}
		return 0, io.EOF
	}
	n := copy(p, c.data[off:])
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

func TestByteReaderPageCacheAndConcurrency(t *testing.T) {
	raw := make([]byte, 200*1024)
	for i := range raw {
		raw[i] = byte((i*31 + 7) & 0xff)
	}
	backing := &countingReaderAt{data: raw}
	reader, err := NewByteReader("cached.bin", backing, int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	ordered, err := reader.WithOrder(LittleEndian)
	if err != nil {
		t.Fatal(err)
	}
	sub, err := ordered.Slice(pageCacheSize-8, 32)
	if err != nil {
		t.Fatal(err)
	}

	// Cross-64KiB-boundary read from sliced view.
	gotCross, err := sub.Bytes(0, 16)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotCross, raw[pageCacheSize-8:pageCacheSize+8]) {
		t.Fatalf("cross-page slice mismatch")
	}

	// Scalar ordered reads from cached pages must match direct backing.
	for _, off := range []uint64{0, 15, pageCacheSize - 4, pageCacheSize, uint64(len(raw) - 8)} {
		gotU64, err := ordered.Uint64(off)
		if err != nil {
			t.Fatalf("Uint64(%d): %v", off, err)
		}
		wantU64 := binary.LittleEndian.Uint64(raw[off : off+8])
		if gotU64 != wantU64 {
			t.Fatalf("Uint64(%d) = %#x, want %#x", off, gotU64, wantU64)
		}
	}

	// Concurrent reads across all 4 pages must hit cache cleanly under -race.
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			var buf [15]byte
			for off := id * 17; off+len(buf) <= len(raw); off += 257 {
				n, err := ordered.ReadAt(buf[:], int64(off))
				if err != nil || n != len(buf) {
					t.Errorf("ReadAt(%d): %d %v", off, n, err)
					return
				}
				if !bytes.Equal(buf[:], raw[off:off+len(buf)]) {
					t.Errorf("data mismatch at %d", off)
					return
				}
			}
		}(g)
	}
	wg.Wait()

	// All 4 64 KiB pages should require at most 4 underlying ReadAt calls.
	if reads := backing.reads.Load(); reads > 4 {
		t.Fatalf("expected <=4 backing ReadAt calls with 64KiB page cache, got %d", reads)
	}

	// Truncated read at EOF must still return partial bytes + io.EOF.
	tail := make([]byte, 10)
	n, err := ordered.ReadAt(tail, int64(len(raw)-4))
	if n != 4 || !errors.Is(err, io.EOF) || !bytes.Equal(tail[:4], raw[len(raw)-4:]) {
		t.Fatalf("EOF read mismatch: n=%d err=%v", n, err)
	}
}
