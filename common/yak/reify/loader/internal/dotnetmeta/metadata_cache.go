package dotnetmeta

import (
	"encoding/binary"
	"fmt"
	"io"
	"sync"
	"sync/atomic"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// MetadataKey identifies one parsed BSJB metadata image by a compact 128-bit
// fingerprint of the metadata size and deterministic samples. It is not a
// cryptographic digest; the samples cover the root, stream headers and table
// payload so unrelated assemblies do not share a cache entry in practice.
type MetadataKey [16]byte

// CachedMetadata is the immutable shared result of parsing one metadata image.
// CLIHeader and ImageBase let the MSIL parser avoid rereading the CLI and PE
// headers on every method request.
type CachedMetadata struct {
	Image       *Image
	Diagnostics []core.Diagnostic
	CLIHeader   CLIHeader
	ImageBase   uint64
}

type metadataCacheKey struct {
	key  MetadataKey
	size uint64
}

type metadataCacheEntry struct {
	key      metadataCacheKey
	data     *CachedMetadata
	lastUsed atomic.Uint64
}

type metadataLoad struct {
	done chan struct{}
	data *CachedMetadata
	err  error
}

const (
	metadataCacheMaxEntries = 8
	metadataCacheByteLimit  = uint64(256 << 20)
)

var metadataCache = struct {
	mu       sync.RWMutex
	entries  map[metadataCacheKey]*metadataCacheEntry
	inflight map[metadataCacheKey]*metadataLoad
	bytes    uint64
	clock    atomic.Uint64
	hot      atomic.Pointer[metadataCacheEntry]
}{
	entries:  make(map[metadataCacheKey]*metadataCacheEntry),
	inflight: make(map[metadataCacheKey]*metadataLoad),
}

// MetadataSample is one deterministic slice of a metadata payload included in
// its cache key.
type MetadataSample struct {
	Offset uint64
	Length int
}

// MetadataSampleSet contains up to four samples covering the root, middle and
// tail of a metadata payload. It is returned by value to avoid allocations.
type MetadataSampleSet struct {
	Samples [4]MetadataSample
	Count   int
}

// MetadataSamples returns the sample ranges used by MetadataKey. The sizes are
// bounded to 64 bytes per sample.
func MetadataSamples(size uint64) MetadataSampleSet {
	offsets := [4]uint64{0, size / 3, size * 2 / 3, 0}
	count := 3
	if size > 64 {
		offsets[3] = size - 64
		count = 4
	}
	var set MetadataSampleSet
	for index := 0; index < count; index++ {
		offset := offsets[index]
		if offset >= size {
			continue
		}
		length := uint64(64)
		if size-offset < length {
			length = size - offset
		}
		set.Samples[set.Count] = MetadataSample{Offset: offset, Length: int(length)}
		set.Count++
	}
	return set
}

func hashMetadataBytes(data []byte, h1, h2 *uint64) {
	for _, b := range data {
		*h1 = (*h1 ^ uint64(b)) * 1099511628211
		*h2 = (*h2 + uint64(b) + 1) * 0x9e3779b185ebca87
		*h2 ^= *h2 >> 29
	}
}

// MetadataKeyBuilder incrementally hashes one metadata payload.
type MetadataKeyBuilder struct {
	h1 uint64
	h2 uint64
}

// NewMetadataKeyBuilder starts a key for a payload of size bytes.
func NewMetadataKeyBuilder(size uint64) MetadataKeyBuilder {
	builder := MetadataKeyBuilder{
		h1: 14695981039346656037,
		h2: 0x9e3779b97f4a7c15,
	}
	var sizeBytes [8]byte
	binary.LittleEndian.PutUint64(sizeBytes[:], size)
	hashMetadataBytes(sizeBytes[:], &builder.h1, &builder.h2)
	return builder
}

// Write adds one sample slice to the key.
func (b *MetadataKeyBuilder) Write(data []byte) {
	hashMetadataBytes(data, &b.h1, &b.h2)
}

// Key returns the finished 128-bit metadata key.
func (b *MetadataKeyBuilder) Key() MetadataKey {
	var key MetadataKey
	binary.LittleEndian.PutUint64(key[0:], b.h1)
	binary.LittleEndian.PutUint64(key[8:], b.h2)
	return key
}

// MetadataKeyFor computes the cache key used for one metadata payload of size
// bytes. readAt receives offsets relative to the metadata start and must fill p.
func MetadataKeyFor(size uint64, readAt func(offset uint64, p []byte) (int, error)) (MetadataKey, error) {
	if readAt == nil {
		return MetadataKey{}, fmt.Errorf("metadata key requires a reader")
	}
	builder := NewMetadataKeyBuilder(size)
	samples := MetadataSamples(size)
	var sample [64]byte
	for index := 0; index < samples.Count; index++ {
		item := samples.Samples[index]
		n, err := readAt(item.Offset, sample[:item.Length])
		if err != nil && !(err == io.EOF && n == item.Length) {
			return MetadataKey{}, err
		}
		if n != item.Length {
			return MetadataKey{}, io.ErrUnexpectedEOF
		}
		builder.Write(sample[:n])
	}
	return builder.Key(), nil
}

// MetadataKeyFromData computes a cache key from an in-memory metadata buffer.
func MetadataKeyFromData(data []byte) MetadataKey {
	builder := NewMetadataKeyBuilder(uint64(len(data)))
	samples := MetadataSamples(uint64(len(data)))
	for index := 0; index < samples.Count; index++ {
		item := samples.Samples[index]
		builder.Write(data[item.Offset : item.Offset+uint64(item.Length)])
	}
	return builder.Key()
}

// MetadataKeyFromReader computes a cache key by sampling a metadata section
// without reading the whole section.
func MetadataKeyFromReader(reader *core.ByteReader, offset, size uint64) (MetadataKey, error) {
	if reader == nil {
		return MetadataKey{}, fmt.Errorf("metadata key requires a byte reader")
	}
	if offset > uint64(reader.Size()) || size > uint64(reader.Size())-offset {
		return MetadataKey{}, fmt.Errorf("metadata range at 0x%x of 0x%x bytes exceeds input size 0x%x", offset, size, reader.Size())
	}
	builder := NewMetadataKeyBuilder(size)
	samples := MetadataSamples(size)
	var sample [64]byte
	for index := 0; index < samples.Count; index++ {
		item := samples.Samples[index]
		n, err := reader.ReadAt(sample[:item.Length], int64(offset+item.Offset))
		if n < item.Length || (err != nil && !(err == io.EOF && n == item.Length)) {
			if err == nil {
				err = io.ErrUnexpectedEOF
			}
			return MetadataKey{}, err
		}
		builder.Write(sample[:item.Length])
	}
	return builder.Key(), nil
}

// LookupMetadata returns a cached parse without invoking a loader.
func LookupMetadata(key MetadataKey, size uint64) *CachedMetadata {
	return metadataCacheLookup(metadataCacheKey{key: key, size: size})
}

func metadataCacheLookup(key metadataCacheKey) *CachedMetadata {
	if hot := metadataCache.hot.Load(); hot != nil && hot.key == key {
		hot.lastUsed.Store(metadataCache.clock.Add(1))
		return hot.data
	}
	metadataCache.mu.RLock()
	entry := metadataCache.entries[key]
	metadataCache.mu.RUnlock()
	if entry == nil {
		return nil
	}
	entry.lastUsed.Store(metadataCache.clock.Add(1))
	metadataCache.hot.Store(entry)
	return entry.data
}

func metadataCacheStoreLocked(key metadataCacheKey, data *CachedMetadata) {
	if existing := metadataCache.entries[key]; existing != nil {
		metadataCache.hot.CompareAndSwap(existing, nil)
		delete(metadataCache.entries, key)
		metadataCache.bytes -= existing.key.size
	}
	if key.size > metadataCacheByteLimit {
		return
	}
	evict := func() {
		var oldest *metadataCacheEntry
		var oldestKey metadataCacheKey
		for candidateKey, candidate := range metadataCache.entries {
			if oldest == nil || candidate.lastUsed.Load() < oldest.lastUsed.Load() {
				oldest, oldestKey = candidate, candidateKey
			}
		}
		if oldest == nil {
			return
		}
		metadataCache.hot.CompareAndSwap(oldest, nil)
		delete(metadataCache.entries, oldestKey)
		metadataCache.bytes -= oldest.key.size
	}
	for len(metadataCache.entries) >= metadataCacheMaxEntries ||
		metadataCache.bytes+key.size > metadataCacheByteLimit {
		before := len(metadataCache.entries)
		evict()
		if len(metadataCache.entries) == before {
			break
		}
	}
	entry := &metadataCacheEntry{key: key, data: data}
	entry.lastUsed.Store(metadataCache.clock.Add(1))
	metadataCache.entries[key] = entry
	metadataCache.bytes += key.size
	metadataCache.hot.Store(entry)
}

// StoreMetadata replaces the cached parse for key. It is used after a caller
// finds that the cached CLI header or image base belongs to another mapping of
// the same metadata bytes.
func StoreMetadata(key MetadataKey, size uint64, data *CachedMetadata) {
	if data == nil {
		return
	}
	cacheKey := metadataCacheKey{key: key, size: size}
	metadataCache.mu.Lock()
	metadataCacheStoreLocked(cacheKey, data)
	metadataCache.mu.Unlock()
}

// LoadMetadata returns a cached metadata parse or runs load exactly once for a
// missing key. Concurrent callers for the same key wait for the active load.
func LoadMetadata(key MetadataKey, size uint64, load func() (*CachedMetadata, error)) (*CachedMetadata, error) {
	if load == nil {
		return nil, fmt.Errorf("metadata cache requires a loader")
	}
	cacheKey := metadataCacheKey{key: key, size: size}
	if data := metadataCacheLookup(cacheKey); data != nil {
		return data, nil
	}

	metadataCache.mu.Lock()
	if entry := metadataCache.entries[cacheKey]; entry != nil {
		metadataCache.mu.Unlock()
		entry.lastUsed.Store(metadataCache.clock.Add(1))
		metadataCache.hot.Store(entry)
		return entry.data, nil
	}
	if active := metadataCache.inflight[cacheKey]; active != nil {
		metadataCache.mu.Unlock()
		<-active.done
		return active.data, active.err
	}
	active := &metadataLoad{done: make(chan struct{})}
	metadataCache.inflight[cacheKey] = active
	metadataCache.mu.Unlock()

	data, err := load()
	if err == nil && data == nil {
		err = fmt.Errorf("metadata loader returned no data")
	}

	metadataCache.mu.Lock()
	delete(metadataCache.inflight, cacheKey)
	if err == nil {
		metadataCacheStoreLocked(cacheKey, data)
	}
	active.data, active.err = data, err
	close(active.done)
	metadataCache.mu.Unlock()
	return data, err
}
