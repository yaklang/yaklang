package ssaapi

import (
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yaklang/yaklang/common/utils/memorybudget"
)

// valueTTLCache stores analysis-local Values for a short sliding window.
// Large scans hit it concurrently from many rule workers (mostly reads with
// periodic writes), so the cache shards the key space across cache-line-padded
// buckets, serves Get hits and in-place Set updates under a shared RLock with
// coalesced atomic TTL refreshes, and maintains a per-shard inline pointer
// min-heap for bounded incremental expiry.
const (
	valueTTLCacheShards    = 64
	valueTTLCacheSweepOps  = 256
	valueTTLCacheSweepMax  = 256
	valueTTLCacheHeapNoIdx = -1
)

type valueTTLEntry struct {
	key string
	val atomic.Pointer[Value]
	// expiresAt holds the latest monotonic expiry timestamp in nanoseconds
	// since cache.epoch (0 when TTL is disabled). It may advance ahead of
	// heapExp during RLock reads/updates and is always >= heapExp while in
	// the heap.
	expiresAt atomic.Int64
	// heapExp and heapIdx are protected by the owning shard's mutex (read-only
	// under RLock, mutated only under Lock).
	heapExp int64
	heapIdx int
}

type valueTTLShard struct {
	mu         sync.RWMutex
	items      map[string]*valueTTLEntry
	heap       []*valueTTLEntry
	writes     atomic.Uint64
	count      atomic.Int64
	minHeapExp atomic.Int64
	// maxEntries is this shard's share of the cache entry budget. 0 disables
	// eviction for this shard.
	maxEntries int
	// Pad beyond 64B (to 128B on 64-bit) to prevent false sharing between
	// adjacent shard locks/counters, including L2 spatial prefetch pairs.
	_ [32]byte
}

type valueTTLCache struct {
	ttl         time.Duration
	refreshStep int64
	epoch       time.Time
	clock       func() int64
	shards      [valueTTLCacheShards]valueTTLShard
}

const (
	// valueCacheEntryWeight estimates the retained footprint of one cached
	// *Value, including its struct header, map/heap entry and a light allowance
	// for the analysis edges it owns. It turns the byte budget into an entry
	// budget without reading mutable Value fields concurrently with rules.
	valueCacheEntryWeight int64 = 512
	// defaultValueCacheMaxEntries bounds the sharded map and entry overhead even
	// when the machine reports a very large byte budget.
	defaultValueCacheMaxEntries = 1 << 18
)

// defaultValueCacheBudgetBytes scales the nodeId2ValueCache budget with the
// cgroup/host memory. A cached Value can retain Predecessors/EffectOn/DependOn
// graphs, so this is a soft per-program cap, not a substitute for the runtime
// memory guard.
func defaultValueCacheBudgetBytes() int64 {
	if raw := strings.TrimSpace(os.Getenv("YAK_SSA_VALUE_CACHE_MB")); raw != "" {
		if mb, err := strconv.ParseInt(raw, 10, 64); err == nil && mb > 0 {
			return mb << 20
		}
	}
	const (
		floor   = int64(64) << 20
		ceiling = int64(2) << 30
	)
	if usable := memorybudget.Usable(); usable > 0 {
		budget := usable / 16
		if budget < floor {
			budget = floor
		}
		if budget > ceiling {
			budget = ceiling
		}
		return budget
	}
	return 1 << 30
}

func newValueTTLCache(ttl time.Duration) *valueTTLCache {
	return newValueTTLCacheWithBudget(ttl, defaultValueCacheBudgetBytes(), defaultValueCacheMaxEntries)
}

// newValueTTLCacheWithBudget builds a sharded TTL cache with an approximate
// global byte budget and an entry budget. Each shard receives ceil(entries/
// shards) slots so a single hot shard cannot grow without bound; the total
// bound is therefore at most maxEntries rounded up to a shard boundary.
func newValueTTLCacheWithBudget(ttl time.Duration, maxBytes int64, maxEntries int) *valueTTLCache {
	var refreshStep int64
	if ttl > 0 {
		refreshStep = int64(ttl) / 64
	}
	if maxBytes > 0 {
		byBytes := int(maxBytes / valueCacheEntryWeight)
		if byBytes < 1 {
			byBytes = 1
		}
		if maxEntries <= 0 || byBytes < maxEntries {
			maxEntries = byBytes
		}
	}
	shardCap := 0
	if maxEntries > 0 {
		shardCap = (maxEntries + valueTTLCacheShards - 1) / valueTTLCacheShards
		if shardCap < 1 {
			shardCap = 1
		}
	}
	c := &valueTTLCache{
		ttl:         ttl,
		refreshStep: refreshStep,
		epoch:       time.Now(),
	}
	for i := range c.shards {
		c.shards[i].maxEntries = shardCap
	}
	return c
}

func (c *valueTTLCache) nowNano() int64 {
	if c.clock != nil {
		return c.clock()
	}
	// Adding 1 guarantees now >= 1 so every positive TTL produces expiresAt > 0.
	return int64(time.Since(c.epoch)) + 1
}

func valueTTLShardIndex(key string) uint32 {
	// FNV-1a with final upper-bit mix so short decimal/hex node IDs spread
	// uniformly across power-of-two shards.
	h := uint32(2166136261)
	for i := 0; i < len(key); i++ {
		h ^= uint32(key[i])
		h *= 16777619
	}
	h ^= h >> 16
	return h & (valueTTLCacheShards - 1)
}

func (c *valueTTLCache) shardFor(key string) *valueTTLShard {
	return &c.shards[valueTTLShardIndex(key)]
}

func storeMaxInt64(a *atomic.Int64, candidate int64, minDelta int64) {
	cur := a.Load()
	if candidate-cur < minDelta {
		return
	}
	for {
		if candidate <= cur || a.CompareAndSwap(cur, candidate) {
			return
		}
		cur = a.Load()
	}
}

func (s *valueTTLShard) heapPush(e *valueTTLEntry) {
	e.heapIdx = len(s.heap)
	s.heap = append(s.heap, e)
	s.heapSiftUp(e.heapIdx)
}

func (s *valueTTLShard) heapPop() *valueTTLEntry {
	last := len(s.heap) - 1
	top := s.heap[0]
	if last > 0 {
		tail := s.heap[last]
		s.heap[0] = tail
		tail.heapIdx = 0
	}
	s.heap[last] = nil
	s.heap = s.heap[:last]
	top.heapIdx = valueTTLCacheHeapNoIdx
	if last > 0 {
		s.heapSiftDown(0)
	}
	return top
}

func (s *valueTTLShard) heapRemove(idx int) {
	last := len(s.heap) - 1
	if idx < 0 || idx > last {
		return
	}
	removed := s.heap[idx]
	if idx != last {
		tail := s.heap[last]
		s.heap[idx] = tail
		tail.heapIdx = idx
	}
	s.heap[last] = nil
	s.heap = s.heap[:last]
	removed.heapIdx = valueTTLCacheHeapNoIdx
	if idx < last {
		if !s.heapSiftDown(idx) {
			s.heapSiftUp(idx)
		}
	}
}

func (s *valueTTLShard) heapSiftUp(i int) {
	e := s.heap[i]
	for i > 0 {
		parent := (i - 1) >> 1
		p := s.heap[parent]
		if e.heapExp >= p.heapExp {
			break
		}
		s.heap[i] = p
		p.heapIdx = i
		i = parent
	}
	s.heap[i] = e
	e.heapIdx = i
}

func (s *valueTTLShard) heapSiftDown(i int) bool {
	start := i
	n := len(s.heap)
	e := s.heap[i]
	for {
		left := (i << 1) + 1
		if left >= n || left < 0 {
			break
		}
		smallest := left
		if right := left + 1; right < n && s.heap[right].heapExp < s.heap[left].heapExp {
			smallest = right
		}
		child := s.heap[smallest]
		if e.heapExp <= child.heapExp {
			break
		}
		s.heap[i] = child
		child.heapIdx = i
		i = smallest
	}
	s.heap[i] = e
	e.heapIdx = i
	return i > start
}

// sweepLocked drops expired entries (and lazily re-positions entries whose
// sliding TTL was extended under RLock) from the heap top.
// Because heapExp <= expiresAt for every entry in the shard, stopping once
// s.heap[0].heapExp >= now guarantees no expired entries remain when limit <= 0.
func (s *valueTTLShard) syncStatsLocked() {
	if len(s.heap) > 0 {
		s.minHeapExp.Store(s.heap[0].heapExp)
	} else {
		s.minHeapExp.Store(0)
	}
	s.count.Store(int64(len(s.items)))
}

func (s *valueTTLShard) sweepLocked(now int64, limit int) int {
	ops := 0
	for len(s.heap) > 0 && s.heap[0].heapExp < now {
		if limit > 0 && ops >= limit {
			break
		}
		e := s.heap[0]
		trueExp := e.expiresAt.Load()
		if trueExp >= now {
			e.heapExp = trueExp
			s.heapSiftDown(0)
			ops++
			continue
		}
		s.heapPop()
		delete(s.items, e.key)
		ops++
	}
	if ops > 0 {
		s.syncStatsLocked()
	}
	return ops
}

// evictOldestLocked removes the least-recently accessed entry from a shard.
// The heap is ordered by heapExp, which is only refreshed when an atomic Get
// renews expiresAt under RLock; before evicting, refresh the top's heapExp so a
// recently read hot entry is not mistaken for the oldest one.
func (s *valueTTLShard) evictOldestLocked() *valueTTLEntry {
	for len(s.heap) > 0 {
		top := s.heap[0]
		trueExp := top.expiresAt.Load()
		if trueExp > top.heapExp {
			top.heapExp = trueExp
			s.heapSiftDown(0)
			continue
		}
		s.heapPop()
		delete(s.items, top.key)
		s.syncStatsLocked()
		return top
	}
	return nil
}

func (s *valueTTLShard) enforceMaxEntriesLocked(now int64) {
	if s.maxEntries <= 0 || len(s.items) <= s.maxEntries {
		return
	}
	// Drop already-expired entries before evicting live ones.
	s.sweepLocked(now, 0)
	for len(s.items) > s.maxEntries {
		if s.evictOldestLocked() == nil {
			break
		}
	}
}

func (c *valueTTLCache) deleteIfExpired(s *valueTTLShard, key string, now int64) {
	s.mu.Lock()
	if e, ok := s.items[key]; ok {
		if curExp := e.expiresAt.Load(); curExp > 0 && now > curExp {
			if e.heapIdx >= 0 && e.heapIdx < len(s.heap) {
				s.heapRemove(e.heapIdx)
			}
			delete(s.items, key)
			s.syncStatsLocked()
		}
	}
	s.mu.Unlock()
}

func (c *valueTTLCache) Get(key string) (*Value, bool) {
	if c == nil {
		return nil, false
	}
	s := c.shardFor(key)
	if c.ttl <= 0 {
		s.mu.RLock()
		e, ok := s.items[key]
		if !ok {
			s.mu.RUnlock()
			return nil, false
		}
		val := e.val.Load()
		s.mu.RUnlock()
		return val, true
	}

	now := c.nowNano()
	s.mu.RLock()
	e, ok := s.items[key]
	if !ok {
		s.mu.RUnlock()
		return nil, false
	}
	exp := e.expiresAt.Load()
	if exp > 0 && now > exp {
		s.mu.RUnlock()
		c.deleteIfExpired(s, key, now)
		return nil, false
	}
	val := e.val.Load()
	// Coalesce sliding-TTL refreshes so concurrent readers on hot keys do not
	// bounce cache lines on every read. Monotonic CAS preserves heapExp <= expiresAt.
	newExp := now + int64(c.ttl)
	if newExp-exp >= c.refreshStep {
		for {
			if newExp <= exp || e.expiresAt.CompareAndSwap(exp, newExp) {
				break
			}
			exp = e.expiresAt.Load()
		}
	}
	s.mu.RUnlock()
	return val, true
}

func (c *valueTTLCache) Set(key string, val *Value) {
	if c == nil {
		return
	}
	s := c.shardFor(key)
	if c.ttl <= 0 {
		s.mu.RLock()
		if e, ok := s.items[key]; ok {
			e.val.Store(val)
			s.mu.RUnlock()
			return
		}
		s.mu.RUnlock()

		s.mu.Lock()
		if s.items == nil {
			s.items = make(map[string]*valueTTLEntry)
		}
		if e, ok := s.items[key]; ok {
			e.val.Store(val)
		} else {
			e := &valueTTLEntry{key: key, heapIdx: valueTTLCacheHeapNoIdx}
			e.val.Store(val)
			s.items[key] = e
			s.count.Store(int64(len(s.items)))
		}
		s.mu.Unlock()
		return
	}

	now := c.nowNano()
	exp := now + int64(c.ttl)

	// Fast path: updating an existing live entry needs only a shared RLock
	// because neither the map nor the heap changes shape. Only fall back to an
	// exclusive Lock when inserting a new key, refreshing a past-due heap entry,
	// or running a periodic bounded expiry sweep.
	s.mu.RLock()
	if e, ok := s.items[key]; ok && e.heapIdx >= 0 && e.heapExp >= now {
		e.val.Store(val)
		storeMaxInt64(&e.expiresAt, exp, c.refreshStep)
		needSweep := len(s.heap) > 0 && s.heap[0].heapExp < now &&
			s.writes.Add(1)&(valueTTLCacheSweepOps-1) == 0
		s.mu.RUnlock()
		if needSweep {
			s.mu.Lock()
			s.sweepLocked(now, valueTTLCacheSweepMax)
			s.mu.Unlock()
		}
		return
	}
	s.mu.RUnlock()

	s.mu.Lock()
	if s.items == nil {
		s.items = make(map[string]*valueTTLEntry)
	}
	if e, ok := s.items[key]; ok {
		e.val.Store(val)
		storeMaxInt64(&e.expiresAt, exp, 0)
		if e.heapIdx < 0 {
			e.heapExp = e.expiresAt.Load()
			s.heapPush(e)
			s.syncStatsLocked()
		} else if e.heapExp < now {
			e.heapExp = e.expiresAt.Load()
			s.heapSiftDown(e.heapIdx)
			s.syncStatsLocked()
		}
	} else {
		e := &valueTTLEntry{
			key:     key,
			heapExp: exp,
		}
		e.val.Store(val)
		e.expiresAt.Store(exp)
		s.items[key] = e
		s.heapPush(e)
		s.syncStatsLocked()
	}
	if s.writes.Add(1)&(valueTTLCacheSweepOps-1) == 0 {
		s.sweepLocked(now, valueTTLCacheSweepMax)
	}
	s.enforceMaxEntriesLocked(now)
	s.mu.Unlock()
}

func (c *valueTTLCache) Count() int {
	if c == nil {
		return 0
	}
	if c.ttl <= 0 {
		n := 0
		for i := range c.shards {
			n += int(c.shards[i].count.Load())
		}
		return n
	}

	now := c.nowNano()
	n := 0
	for i := range c.shards {
		s := &c.shards[i]
		cnt := s.count.Load()
		if cnt == 0 {
			continue
		}
		// Lock-free fast path: when the shard's heap minimum is still >= now,
		// every entry in the shard is live because heapExp <= expiresAt.
		if minExp := s.minHeapExp.Load(); minExp >= now {
			n += int(cnt)
			continue
		}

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
	now := int64(0)
	if c.ttl > 0 {
		now = c.nowNano()
	}
	hint := 0
	for i := range c.shards {
		hint += int(c.shards[i].count.Load())
	}
	out := make(map[string]*Value, hint)
	for i := range c.shards {
		s := &c.shards[i]
		if c.ttl <= 0 {
			s.mu.RLock()
			for k, e := range s.items {
				out[k] = e.val.Load()
			}
			s.mu.RUnlock()
			continue
		}
		s.mu.RLock()
		if len(s.heap) == 0 || s.heap[0].heapExp >= now {
			for k, e := range s.items {
				out[k] = e.val.Load()
			}
			s.mu.RUnlock()
			continue
		}
		s.mu.RUnlock()

		s.mu.Lock()
		s.sweepLocked(now, 0)
		for k, e := range s.items {
			out[k] = e.val.Load()
		}
		s.mu.Unlock()
	}
	return out
}

// DrainValues detaches and clears each shard in O(1) lock hold time, then
// collects all non-expired values into a flat slice without building a combined
// map. Used by Program.ResetInterRuleState at heavy-rule boundaries.
func (c *valueTTLCache) DrainValues() []*Value {
	if c == nil {
		return nil
	}
	now := int64(0)
	if c.ttl > 0 {
		now = c.nowNano()
	}
	var detached [valueTTLCacheShards]map[string]*valueTTLEntry
	total := 0
	for i := range c.shards {
		s := &c.shards[i]
		s.mu.Lock()
		if len(s.items) > 0 {
			detached[i] = s.items
			total += len(s.items)
			s.items = nil
			s.heap = nil
			s.writes.Store(0)
			s.minHeapExp.Store(0)
			s.count.Store(0)
		}
		s.mu.Unlock()
	}
	if total == 0 {
		return nil
	}
	out := make([]*Value, 0, total)
	for i := range detached {
		for _, e := range detached[i] {
			if c.ttl > 0 {
				if exp := e.expiresAt.Load(); exp > 0 && now > exp {
					continue
				}
			}
			out = append(out, e.val.Load())
		}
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
		s.items = nil
		s.heap = nil
		s.writes.Store(0)
		s.minHeapExp.Store(0)
		s.count.Store(0)
		s.mu.Unlock()
	}
}
