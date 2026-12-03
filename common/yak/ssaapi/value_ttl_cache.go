package ssaapi

import (
	"container/heap"
	"sync"
	"time"
)

// valueTTLCache stores analysis-local Values for a short window. Large scans
// hit it from many rule workers at once, so the implementation shards the
// key space and keeps a per-shard expiry heap instead of taking one global
// lock and sweeping the whole map every 256 writes.
const (
	valueTTLCacheShards    = 16
	valueTTLCacheSweepOps  = 256
	valueTTLCacheSweepMax  = 256
	valueTTLCacheHeapNoIdx = -1
)

type valueTTLEntry struct {
	val       *Value
	expiresAt int64
	// index is the entry's position in the shard expiry heap, or -1 for
	// entries that never expire.
	index int
}

type valueTTLExpiry struct {
	key string
	at  int64
}

// valueTTLHeap is a min-heap of expiry timestamps. Swap keeps each entry's
// index in sync so heap.Fix/Remove can address an entry in O(log n) without
// scanning the map.
type valueTTLHeap struct {
	items   []valueTTLExpiry
	entries map[string]*valueTTLEntry
}

func (h *valueTTLHeap) Len() int { return len(h.items) }
func (h *valueTTLHeap) Less(i, j int) bool {
	return h.items[i].at < h.items[j].at
}
func (h *valueTTLHeap) Swap(i, j int) {
	h.items[i], h.items[j] = h.items[j], h.items[i]
	if e := h.entries[h.items[i].key]; e != nil {
		e.index = i
	}
	if e := h.entries[h.items[j].key]; e != nil {
		e.index = j
	}
}
func (h *valueTTLHeap) Push(x any) {
	item := x.(valueTTLExpiry)
	h.items = append(h.items, item)
	if e := h.entries[item.key]; e != nil {
		e.index = len(h.items) - 1
	}
}
func (h *valueTTLHeap) Pop() any {
	old := h.items
	n := len(old)
	item := old[n-1]
	h.items = old[:n-1]
	return item
}

type valueTTLShard struct {
	mu     sync.Mutex
	items  map[string]*valueTTLEntry
	heap   valueTTLHeap
	writes uint64
}

type valueTTLCache struct {
	ttl    time.Duration
	shards [valueTTLCacheShards]valueTTLShard
}

func newValueTTLCache(ttl time.Duration) *valueTTLCache {
	c := &valueTTLCache{ttl: ttl}
	for i := range c.shards {
		c.shards[i].items = make(map[string]*valueTTLEntry)
		c.shards[i].heap.entries = c.shards[i].items
	}
	return c
}

func valueTTLShardIndex(key string) uint32 {
	// FNV-1a: keys are short decimal node IDs; this is cheaper than
	// maphash's seed handling and distributes them well enough.
	h := uint32(2166136261)
	for i := 0; i < len(key); i++ {
		h ^= uint32(key[i])
		h *= 16777619
	}
	return h & (valueTTLCacheShards - 1)
}

func (c *valueTTLCache) shardFor(key string) *valueTTLShard {
	return &c.shards[valueTTLShardIndex(key)]
}

// sweepLocked drops expired entries from the heap top. limit <= 0 removes all
// expired entries; a positive limit bounds the work done on the write path.
func (s *valueTTLShard) sweepLocked(now int64, limit int) int {
	removed := 0
	for len(s.heap.items) > 0 && s.heap.items[0].at <= now {
		if limit > 0 && removed >= limit {
			break
		}
		item := s.heap.items[0]
		heap.Pop(&s.heap)
		if e, ok := s.items[item.key]; ok && e.expiresAt == item.at {
			delete(s.items, item.key)
			removed++
		}
	}
	return removed
}

func (c *valueTTLCache) Get(key string) (*Value, bool) {
	if c == nil {
		return nil, false
	}
	now := time.Now().UnixNano()
	s := c.shardFor(key)
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.items[key]
	if !ok {
		return nil, false
	}
	if e.expiresAt > 0 && now > e.expiresAt {
		if e.index >= 0 && e.index < len(s.heap.items) {
			heap.Remove(&s.heap, e.index)
		}
		delete(s.items, key)
		return nil, false
	}
	if c.ttl > 0 && e.index >= 0 {
		e.expiresAt = now + int64(c.ttl)
		s.heap.items[e.index].at = e.expiresAt
		heap.Fix(&s.heap, e.index)
	}
	return e.val, true
}

func (c *valueTTLCache) Set(key string, val *Value) {
	if c == nil {
		return
	}
	now := time.Now().UnixNano()
	s := c.shardFor(key)
	s.mu.Lock()
	defer s.mu.Unlock()
	if c.ttl > 0 {
		exp := now + int64(c.ttl)
		if e, ok := s.items[key]; ok {
			e.val = val
			e.expiresAt = exp
			if e.index >= 0 {
				s.heap.items[e.index].at = exp
				heap.Fix(&s.heap, e.index)
			} else {
				e.index = len(s.heap.items)
				heap.Push(&s.heap, valueTTLExpiry{key: key, at: exp})
			}
		} else {
			e := &valueTTLEntry{val: val, expiresAt: exp, index: len(s.heap.items)}
			s.items[key] = e
			heap.Push(&s.heap, valueTTLExpiry{key: key, at: exp})
		}
		s.writes++
		if s.writes%valueTTLCacheSweepOps == 0 {
			s.sweepLocked(now, valueTTLCacheSweepMax)
		}
		return
	}
	if e, ok := s.items[key]; ok {
		e.val = val
	} else {
		s.items[key] = &valueTTLEntry{val: val, index: valueTTLCacheHeapNoIdx}
	}
}

func (c *valueTTLCache) Count() int {
	if c == nil {
		return 0
	}
	now := time.Now().UnixNano()
	n := 0
	for i := range c.shards {
		s := &c.shards[i]
		s.mu.Lock()
		s.sweepLocked(now, 0)
		n += len(s.items)
		s.mu.Unlock()
	}
	return n
}

func (c *valueTTLCache) GetAll() map[string]*Value {
	if c == nil {
		return nil
	}
	now := time.Now().UnixNano()
	out := make(map[string]*Value)
	for i := range c.shards {
		s := &c.shards[i]
		s.mu.Lock()
		s.sweepLocked(now, 0)
		for k, e := range s.items {
			out[k] = e.val
		}
		s.mu.Unlock()
	}
	return out
}

func (c *valueTTLCache) Purge() {
	if c == nil {
		return
	}
	for i := range c.shards {
		s := &c.shards[i]
		s.mu.Lock()
		s.items = make(map[string]*valueTTLEntry)
		s.heap.items = nil
		s.heap.entries = s.items
		s.writes = 0
		s.mu.Unlock()
	}
}
