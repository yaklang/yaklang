package core

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"sync"
)

const (
	pageCacheShift  = 16
	pageCacheSize   = 1 << pageCacheShift // 64 KiB pages
	pageCacheMask   = pageCacheSize - 1
	pageCacheShards = 16
	pageCacheSlots  = 8 // max 8 MiB per open ByteReader
)

type pageSlot struct {
	page  uint64
	valid int
	data  []byte
}

type pageShard struct {
	mu    sync.Mutex
	hand  int
	slots [pageCacheSlots]pageSlot
}

type pageCache struct {
	src      io.ReaderAt
	rootSize uint64
	shards   [pageCacheShards]pageShard
}

func newPageCache(src io.ReaderAt, size uint64) *pageCache {
	return &pageCache{src: src, rootSize: size}
}

func (c *pageCache) readAt(p []byte, off uint64) (int, error) {
	total := 0
	for len(p) > 0 && off < c.rootSize {
		pageIdx := off >> pageCacheShift
		pageOff := int(off & pageCacheMask)
		n, err := c.readPageSlice(p, pageIdx, pageOff)
		total += n
		if err != nil {
			return total, err
		}
		if n == 0 {
			return total, io.ErrUnexpectedEOF
		}
		p = p[n:]
		off += uint64(n)
	}
	return total, nil
}

func (c *pageCache) readPageSlice(dst []byte, pageIdx uint64, pageOff int) (int, error) {
	shard := &c.shards[pageIdx&(pageCacheShards-1)]
	shard.mu.Lock()
	defer shard.mu.Unlock()

	for i := range shard.slots {
		if shard.slots[i].valid > 0 && shard.slots[i].page == pageIdx {
			if pageOff >= shard.slots[i].valid {
				return 0, io.EOF
			}
			return copy(dst, shard.slots[i].data[pageOff:shard.slots[i].valid]), nil
		}
	}

	victim := shard.hand
	slot := &shard.slots[victim]
	if slot.data == nil {
		slot.data = make([]byte, pageCacheSize)
	}
	pageStart := pageIdx << pageCacheShift
	expect := pageCacheSize
	if rem := c.rootSize - pageStart; rem < uint64(expect) {
		expect = int(rem)
	}
	rn, rerr := c.src.ReadAt(slot.data[:expect], int64(pageStart))
	if rerr != nil && !(rerr == io.EOF && rn == expect) {
		slot.valid = 0
		copied := 0
		if rn > pageOff {
			copied = copy(dst, slot.data[pageOff:rn])
		}
		return copied, rerr
	}
	if rn < expect {
		slot.valid = 0
		copied := 0
		if rn > pageOff {
			copied = copy(dst, slot.data[pageOff:rn])
		}
		if rerr == nil {
			rerr = io.ErrUnexpectedEOF
		}
		return copied, rerr
	}

	slot.page = pageIdx
	slot.valid = rn
	shard.hand = (victim + 1) % pageCacheSlots
	if pageOff >= rn {
		return 0, io.EOF
	}
	return copy(dst, slot.data[pageOff:rn]), nil
}

// ByteReader is the per-input byte view shared by loaders and parsers. It
// bounds every access to the declared input size and applies one byte order to
// multi-byte integer reads. Create one reader per input; call WithOrder after
// the container header determines the target byte order.
type ByteReader struct {
	name    string
	src     io.ReaderAt
	rawData []byte
	base    uint64
	size    uint64
	order   ByteOrder
	owned   bool
	cache   *pageCache
}

func NewByteReader(name string, src io.ReaderAt, size int64) (*ByteReader, error) {
	if name == "" || src == nil {
		return nil, fmt.Errorf("byte reader requires a name and source")
	}
	if size < 0 {
		return nil, fmt.Errorf("byte reader size must be non-negative")
	}
	var cache *pageCache
	if _, inMem := src.(*bytes.Reader); !inMem && size >= 4096 {
		cache = newPageCache(src, uint64(size))
	}
	return &ByteReader{name: name, src: src, size: uint64(size), order: ByteOrderUnknown, cache: cache}, nil
}

// NewSliceReader creates a ByteReader backed directly by an immutable byte slice
// so callers reading contiguous windows avoid extra copy allocations.
func NewSliceReader(name string, data []byte) (*ByteReader, error) {
	if name == "" {
		return nil, fmt.Errorf("byte reader requires a name")
	}
	return &ByteReader{
		name:    name,
		src:     bytes.NewReader(data),
		rawData: data,
		size:    uint64(len(data)),
		order:   ByteOrderUnknown,
	}, nil
}

// RawSlice exposes the underlying read-only byte slice when backed by NewSliceReader
// at offset 0 for the full reader size. Callers must not mutate it.
func (r *ByteReader) RawSlice() ([]byte, bool) {
	if r == nil || r.rawData == nil || r.base != 0 || r.size > uint64(len(r.rawData)) {
		return nil, false
	}
	return r.rawData[:r.size], true
}

func (r *ByteReader) Name() string { return r.name }

func (r *ByteReader) Size() int64 { return int64(r.size) }

// Kind reports the byte order applied to multi-byte reads.
func (r *ByteReader) Kind() ByteOrder { return r.order }

// Source exposes the borrowed source for format parsers. It does not transfer
// ownership; Artifact.Close only closes sources that implement io.Closer.
func (r *ByteReader) Source() io.ReaderAt { return r.src }

// WithOrder returns a view that shares the source and size. The receiver keeps
// its own order, so a raw view can coexist with an ordered view.
func (r *ByteReader) WithOrder(order ByteOrder) (*ByteReader, error) {
	if order != LittleEndian && order != BigEndian {
		return nil, fmt.Errorf("invalid byte order: %q", order)
	}
	view := *r
	view.order = order
	return &view, nil
}

// Slice returns a borrowed view of [offset, offset+size). The view keeps the
// parent's source and byte order. All reads on the view use offsets relative to
// the slice, and the view never closes the source.
func (r *ByteReader) Slice(offset, size uint64) (*ByteReader, error) {
	if r == nil {
		return nil, fmt.Errorf("byte reader is nil")
	}
	if err := r.CheckRange(offset, size); err != nil {
		return nil, err
	}
	view := *r
	view.base += offset
	view.size = size
	view.owned = false
	return &view, nil
}

// CheckRange verifies that [offset, offset+size) lies within the input.
func (r *ByteReader) CheckRange(offset, size uint64) error {
	if offset > r.size || size > r.size-offset {
		return fmt.Errorf("range at 0x%x of 0x%x bytes exceeds input size 0x%x", offset, size, r.size)
	}
	return nil
}

// WithOwner marks the reader as owning the source. Catalog.OpenFile uses this
// for files it opened; loaders never set it for borrowed inputs.
func (r *ByteReader) WithOwner() *ByteReader {
	view := *r
	view.owned = true
	return &view
}

// Close closes the source only when this reader owns it.
func (r *ByteReader) Close() error {
	if r == nil || !r.owned {
		return nil
	}
	if closer, ok := r.src.(io.Closer); ok {
		return closer.Close()
	}
	return nil
}

func (r *ByteReader) readUnderlying(p []byte, absolute uint64) (int, error) {
	if r.cache != nil && len(p) < pageCacheSize*2 {
		return r.cache.readAt(p, absolute)
	}
	return r.src.ReadAt(p, int64(absolute))
}

func (r *ByteReader) readSmall(offset, size uint64, buf []byte) error {
	if err := r.CheckRange(offset, size); err != nil {
		return err
	}
	n, err := r.readUnderlying(buf[:int(size)], r.base+offset)
	if err != nil && !(err == io.EOF && n == int(size)) {
		return err
	}
	if n != int(size) {
		return io.ErrUnexpectedEOF
	}
	return nil
}

// ReadAt implements io.ReaderAt with the declared size as a hard boundary.
func (r *ByteReader) ReadAt(p []byte, off int64) (int, error) {
	if r == nil {
		return 0, fmt.Errorf("byte reader is nil")
	}
	if off < 0 {
		return 0, fmt.Errorf("negative read offset: %d", off)
	}
	if uint64(off) >= r.size {
		if len(p) == 0 {
			return 0, nil
		}
		return 0, io.EOF
	}
	if len(p) == 0 {
		return 0, nil
	}
	absolute := r.base + uint64(off)
	remain := r.size - uint64(off)
	if uint64(len(p)) > remain {
		n, err := r.readUnderlying(p[:int(remain)], absolute)
		if err == nil || err == io.EOF {
			err = io.EOF
		}
		return n, err
	}
	n, err := r.readUnderlying(p, absolute)
	if err == nil && n < len(p) {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}

// Bytes returns a copy of the requested range.
func (r *ByteReader) Bytes(offset, size uint64) ([]byte, error) {
	if err := r.CheckRange(offset, size); err != nil {
		return nil, err
	}
	if size > uint64(math.MaxInt) {
		return nil, fmt.Errorf("requested range is too large")
	}
	raw := make([]byte, int(size))
	if size == 0 {
		return raw, nil
	}
	n, err := r.readUnderlying(raw, r.base+offset)
	if err != nil && !(err == io.EOF && n == len(raw)) {
		return nil, err
	}
	if n != len(raw) {
		return nil, io.ErrUnexpectedEOF
	}
	return raw, nil
}

func (r *ByteReader) Uint8(offset uint64) (uint8, error) {
	var raw [1]byte
	if err := r.readSmall(offset, 1, raw[:]); err != nil {
		return 0, err
	}
	return raw[0], nil
}

func (r *ByteReader) Uint16(offset uint64) (uint16, error) {
	var raw [2]byte
	if err := r.readSmall(offset, 2, raw[:]); err != nil {
		return 0, err
	}
	order, err := r.binaryOrder()
	if err != nil {
		return 0, err
	}
	return order.Uint16(raw[:]), nil
}

func (r *ByteReader) Uint32(offset uint64) (uint32, error) {
	var raw [4]byte
	if err := r.readSmall(offset, 4, raw[:]); err != nil {
		return 0, err
	}
	order, err := r.binaryOrder()
	if err != nil {
		return 0, err
	}
	return order.Uint32(raw[:]), nil
}

func (r *ByteReader) Uint64(offset uint64) (uint64, error) {
	var raw [8]byte
	if err := r.readSmall(offset, 8, raw[:]); err != nil {
		return 0, err
	}
	order, err := r.binaryOrder()
	if err != nil {
		return 0, err
	}
	return order.Uint64(raw[:]), nil
}

func (r *ByteReader) binaryOrder() (binary.ByteOrder, error) {
	switch r.order {
	case LittleEndian:
		return binary.LittleEndian, nil
	case BigEndian:
		return binary.BigEndian, nil
	default:
		return nil, fmt.Errorf("byte order is not set")
	}
}
