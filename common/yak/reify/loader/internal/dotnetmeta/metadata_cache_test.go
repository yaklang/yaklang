package dotnetmeta

import (
	"bytes"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func resetMetadataCacheForTests() {
	metadataCache.mu.Lock()
	metadataCache.entries = make(map[metadataCacheKey]*metadataCacheEntry)
	metadataCache.inflight = make(map[metadataCacheKey]*metadataLoad)
	metadataCache.bytes = 0
	metadataCache.hot.Store(nil)
	metadataCache.clock.Store(0)
	metadataCache.mu.Unlock()
}

func TestMetadataKeySamplingIsConsistent(t *testing.T) {
	data := make([]byte, 300)
	for index := range data {
		data[index] = byte(index * 17)
	}
	fromData := MetadataKeyFromData(data)
	fromFunc, err := MetadataKeyFor(uint64(len(data)), func(offset uint64, p []byte) (int, error) {
		return copy(p, data[offset:]), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if fromData != fromFunc {
		t.Fatalf("key from data = %x, key from callback = %x", fromData, fromFunc)
	}
	reader, err := core.NewSliceReader("metadata", data)
	if err != nil {
		t.Fatal(err)
	}
	fromReader, err := MetadataKeyFromReader(reader, 0, uint64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if fromReader != fromData {
		t.Fatalf("key from reader = %x, want %x", fromReader, fromData)
	}
	changed := append([]byte(nil), data...)
	changed[len(changed)/2] ^= 0xff
	if key := MetadataKeyFromData(changed); key == fromData {
		t.Fatal("a sampled byte change did not change the key")
	}
}

func TestLoadMetadataSingleFlight(t *testing.T) {
	resetMetadataCacheForTests()
	t.Cleanup(resetMetadataCacheForTests)
	data := make([]byte, 96)
	for index := range data {
		data[index] = byte(index)
	}
	key := MetadataKeyFromData(data)
	entry := &CachedMetadata{Image: &Image{ModuleName: "shared"}}
	var loads atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	load := func() (*CachedMetadata, error) {
		loads.Add(1)
		once.Do(func() { close(started) })
		<-release
		return entry, nil
	}

	const callers = 12
	var wait sync.WaitGroup
	wait.Add(callers)
	for index := 0; index < callers; index++ {
		go func() {
			defer wait.Done()
			got, err := LoadMetadata(key, uint64(len(data)), load)
			if err != nil || got != entry {
				t.Errorf("LoadMetadata = %p, %v; want %p", got, err, entry)
			}
		}()
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("loader did not start")
	}
	time.Sleep(20 * time.Millisecond)
	close(release)
	wait.Wait()
	if got := loads.Load(); got != 1 {
		t.Fatalf("loader calls = %d, want 1", got)
	}
	if got := LookupMetadata(key, uint64(len(data))); got != entry {
		t.Fatalf("cached entry = %p, want %p", got, entry)
	}
}

func TestMetadataCacheLRUAndReplacement(t *testing.T) {
	resetMetadataCacheForTests()
	t.Cleanup(resetMetadataCacheForTests)
	keys := make([]MetadataKey, metadataCacheMaxEntries+1)
	data := make([]byte, 32)
	for index := 0; index < metadataCacheMaxEntries; index++ {
		data[0] = byte(index)
		keys[index] = MetadataKeyFromData(data)
		entry := &CachedMetadata{Image: &Image{ModuleName: "entry"}}
		got, err := LoadMetadata(keys[index], uint64(len(data)), func() (*CachedMetadata, error) {
			return entry, nil
		})
		if err != nil || got != entry {
			t.Fatalf("entry %d load = %p, %v", index, got, err)
		}
	}
	// Touch entry 0 so entry 1 becomes the least recently used.
	if LookupMetadata(keys[0], uint64(len(data))) == nil {
		t.Fatal("entry 0 missing before eviction")
	}
	last := &CachedMetadata{Image: &Image{ModuleName: "last"}}
	if _, err := LoadMetadata(keys[len(keys)-1], uint64(len(data)), func() (*CachedMetadata, error) {
		return last, nil
	}); err != nil {
		t.Fatal(err)
	}
	metadataCache.mu.RLock()
	count := len(metadataCache.entries)
	metadataCache.mu.RUnlock()
	if count > metadataCacheMaxEntries {
		t.Fatalf("cache entries = %d, limit %d", count, metadataCacheMaxEntries)
	}
	if LookupMetadata(keys[0], uint64(len(data))) == nil {
		t.Fatal("recently used entry was evicted")
	}
	if LookupMetadata(keys[1], uint64(len(data))) != nil {
		t.Fatal("least recently used entry was not evicted")
	}

	replacement := &CachedMetadata{Image: &Image{ModuleName: "replacement"}}
	StoreMetadata(keys[0], uint64(len(data)), replacement)
	if got := LookupMetadata(keys[0], uint64(len(data))); got != replacement {
		t.Fatalf("replacement lookup = %p, want %p", got, replacement)
	}
}

func TestMethodStackInfoUsesCachedMemberRefStack(t *testing.T) {
	const memberRef = uint32(0x0a000001)
	const methodSpec = uint32(0x2b000001)
	image := &Image{resolution: &session{methodStack: map[uint32]MethodStackInfo{
		memberRef:  {Parameters: 2, ReturnType: "int32", HasThis: true},
		methodSpec: {Parameters: 1, ReturnType: "void"},
	}}}
	info, err := image.MethodStackInfo(memberRef, false)
	if err != nil || info.Parameters != 2 || info.ReturnType != "int32" || !info.HasThis {
		t.Fatalf("member ref stack = %+v, %v", info, err)
	}
	info, err = image.MethodStackInfo(methodSpec, false)
	if err != nil || info.Parameters != 1 || info.ReturnType != "void" || info.HasThis {
		t.Fatalf("method spec stack = %+v, %v", info, err)
	}
}

func TestMemberRefSignatureReturnsStackInfo(t *testing.T) {
	// instance method with one int32 parameter and a void return.
	blob := []byte{0x20, 0x01, 0x01, 0x08}
	s := &session{}
	kind, signature, stack, err := s.memberRefSignature(blob, "Demo.Program", "Call")
	if err != nil {
		t.Fatal(err)
	}
	if kind != "method" || !bytes.Contains([]byte(signature), []byte("Demo.Program::Call(int32)")) {
		t.Fatalf("signature = %q, kind = %q", signature, kind)
	}
	if stack.Parameters != 1 || stack.ReturnType != "void" || !stack.HasThis {
		t.Fatalf("stack = %+v", stack)
	}
}
