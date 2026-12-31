package utils

import (
	"container/list"
	"sync"
	"time"
)

// WeightedCache is a concurrency-safe TTL cache bounded by both approximate
// byte weight and entry count. Its eviction policy is a segmented LRU:
//
//   - New entries enter a probation segment. A one-pass scan only touches each
//     key once, so those entries stay in probation and are evicted first.
//   - A second access promotes an entry into the protected segment. Hot keys
//     that are revisited across rules survive a scan over cold keys.
//   - When a bound is reached, probation is drained from its least-recently
//     used end first, then protected is drained only if probation is empty.
//
// TTL expiry is checked lazily on Get/Set/ForEach/Count/Bytes. Memory stays
// bounded even when the cache is idle because the byte and entry limits are
// enforced on insertion, not only when a background cleaner runs.
type WeightedCache[K comparable, V any] struct {
	mu sync.Mutex

	ttl        time.Duration
	maxBytes   int64
	maxEntries int
	weightFn   func(V) int64
	now        func() time.Time

	items     map[K]*weightedCacheEntry[K, V]
	probation *list.List
	protected *list.List

	totalBytes     int64
	probationBytes int64
	protectedBytes int64
	evictions      uint64
	expiredCount   uint64
}

type weightedCacheEntry[K comparable, V any] struct {
	key       K
	value     V
	weight    int64
	expiresAt time.Time
	elem      *list.Element
	protected bool
}

// NewWeightedCache creates a cache with the given TTL and capacity bounds.
// A non-positive maxBytes or maxEntries disables that bound. A nil weightFn
// treats every entry as one unit (useful for entry-count-only caches).
func NewWeightedCache[K comparable, V any](ttl time.Duration, maxBytes int64, maxEntries int, weightFn func(V) int64) *WeightedCache[K, V] {
	return &WeightedCache[K, V]{
		ttl:        ttl,
		maxBytes:   maxBytes,
		maxEntries: maxEntries,
		weightFn:   weightFn,
		now:        time.Now,
		items:      make(map[K]*weightedCacheEntry[K, V]),
		probation:  list.New(),
		protected:  list.New(),
	}
}

func (c *WeightedCache[K, V]) entryWeight(v V) int64 {
	if c.weightFn == nil {
		return 1
	}
	w := c.weightFn(v)
	if w <= 0 {
		return 1
	}
	return w
}

func (c *WeightedCache[K, V]) isExpired(e *weightedCacheEntry[K, V], now time.Time) bool {
	return c.ttl > 0 && !e.expiresAt.IsZero() && !now.Before(e.expiresAt)
}

func (c *WeightedCache[K, V]) removeLocked(e *weightedCacheEntry[K, V]) {
	if e == nil {
		return
	}
	if e.elem != nil {
		if e.protected {
			c.protected.Remove(e.elem)
			c.protectedBytes -= e.weight
		} else {
			c.probation.Remove(e.elem)
			c.probationBytes -= e.weight
		}
		e.elem = nil
	}
	delete(c.items, e.key)
	c.totalBytes -= e.weight
	if c.totalBytes < 0 {
		c.totalBytes = 0
	}
	if c.probationBytes < 0 {
		c.probationBytes = 0
	}
	if c.protectedBytes < 0 {
		c.protectedBytes = 0
	}
}

func (c *WeightedCache[K, V]) sweepExpiredLocked(now time.Time) {
	if c.ttl <= 0 {
		return
	}
	for _, e := range c.items {
		if c.isExpired(e, now) {
			c.removeLocked(e)
			c.expiredCount++
		}
	}
}

func (c *WeightedCache[K, V]) protectedLimitBytes() int64 {
	if c.maxBytes <= 0 {
		return 0
	}
	return c.maxBytes / 5 * 4
}

func (c *WeightedCache[K, V]) protectedLimitEntries() int {
	if c.maxEntries <= 0 {
		return 0
	}
	limit := c.maxEntries / 5 * 4
	if limit < 1 {
		limit = 1
	}
	return limit
}

func (c *WeightedCache[K, V]) overBounds() bool {
	if c.maxEntries > 0 && len(c.items) > c.maxEntries {
		return true
	}
	return c.maxBytes > 0 && c.totalBytes > c.maxBytes
}

func (c *WeightedCache[K, V]) evictOneLocked() bool {
	// Prefer evicting probation (cold, scan-once entries) before protected hot
	// entries. Within a segment the tail is least-recently used.
	q := c.probation
	if q.Len() == 0 {
		q = c.protected
	}
	if q.Len() == 0 {
		return false
	}
	tail := q.Back()
	if tail == nil {
		return false
	}
	e, _ := tail.Value.(*weightedCacheEntry[K, V])
	c.removeLocked(e)
	c.evictions++
	return true
}

func (c *WeightedCache[K, V]) enforceLocked() {
	for c.overBounds() {
		if !c.evictOneLocked() {
			return
		}
	}
}

func (c *WeightedCache[K, V]) promoteLocked(e *weightedCacheEntry[K, V]) {
	if e == nil || e.protected || e.elem == nil {
		return
	}
	if c.maxBytes > 0 && c.protectedBytes+e.weight > c.protectedLimitBytes() {
		return
	}
	if c.maxEntries > 0 && c.protected.Len()+1 > c.protectedLimitEntries() {
		return
	}
	c.probation.Remove(e.elem)
	c.probationBytes -= e.weight
	e.protected = true
	e.elem = c.protected.PushFront(e)
	c.protectedBytes += e.weight
}

// Get returns the cached value, if present and unexpired. A hit refreshes the
// TTL and promotes a probation entry into the protected segment when there is
// room.
func (c *WeightedCache[K, V]) Get(key K) (V, bool) {
	var zero V
	if c == nil {
		return zero, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	e, ok := c.items[key]
	if !ok {
		return zero, false
	}
	if c.isExpired(e, now) {
		c.removeLocked(e)
		c.expiredCount++
		return zero, false
	}
	if c.ttl > 0 {
		e.expiresAt = now.Add(c.ttl)
	}
	if e.protected {
		c.protected.MoveToFront(e.elem)
	} else {
		c.probation.MoveToFront(e.elem)
		c.promoteLocked(e)
	}
	return e.value, true
}

// Set inserts or replaces a value. An entry larger than maxBytes is not cached
// (retaining it would force every other entry out and likely never fit).
func (c *WeightedCache[K, V]) Set(key K, value V) {
	if c == nil {
		return
	}
	w := c.entryWeight(value)
	if c.maxBytes > 0 && w > c.maxBytes {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if old, ok := c.items[key]; ok {
		c.removeLocked(old)
	}
	e := &weightedCacheEntry[K, V]{
		key:    key,
		value:  value,
		weight: w,
	}
	if c.ttl > 0 {
		e.expiresAt = now.Add(c.ttl)
	}
	e.elem = c.probation.PushFront(e)
	c.items[key] = e
	c.totalBytes += w
	c.probationBytes += w
	c.enforceLocked()
}

// Remove deletes one key.
func (c *WeightedCache[K, V]) Remove(key K) bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.items[key]
	if !ok {
		return false
	}
	c.removeLocked(e)
	return true
}

// Delete is an alias for Remove.
func (c *WeightedCache[K, V]) Delete(key K) bool {
	return c.Remove(key)
}

// Purge removes every entry.
func (c *WeightedCache[K, V]) Purge() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.items = make(map[K]*weightedCacheEntry[K, V])
	c.probation.Init()
	c.protected.Init()
	c.totalBytes = 0
	c.probationBytes = 0
	c.protectedBytes = 0
}

// Count returns the number of live entries after dropping expired ones.
func (c *WeightedCache[K, V]) Count() int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sweepExpiredLocked(c.now())
	return len(c.items)
}

// Bytes returns the approximate retained weight after dropping expired entries.
func (c *WeightedCache[K, V]) Bytes() int64 {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sweepExpiredLocked(c.now())
	return c.totalBytes
}

// Stats reports capacity bounds and cumulative eviction counters for tests and
// diagnostics.
func (c *WeightedCache[K, V]) Stats() (entries int, bytes int64, evictions, expired uint64) {
	if c == nil {
		return 0, 0, 0, 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sweepExpiredLocked(c.now())
	return len(c.items), c.totalBytes, c.evictions, c.expiredCount
}

// ForEach visits live entries. Callbacks run without the cache lock held.
func (c *WeightedCache[K, V]) ForEach(fn func(K, V)) {
	if c == nil || fn == nil {
		return
	}
	c.mu.Lock()
	c.sweepExpiredLocked(c.now())
	keys := make([]K, 0, len(c.items))
	values := make([]V, 0, len(c.items))
	for k, e := range c.items {
		keys = append(keys, k)
		values = append(values, e.value)
	}
	c.mu.Unlock()
	for i := range keys {
		fn(keys[i], values[i])
	}
}
