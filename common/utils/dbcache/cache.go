package dbcache

import (
	"container/list"
	"reflect"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yaklang/yaklang/common/utils"
)

type EnqueuePersist[K comparable] func(K, uint64, utils.EvictionReason) bool
type LoadFuncWithKey[K comparable, T any] func(K) (T, error)

type residentItem[K comparable, T any] struct {
	key                    K
	memoryItem             T
	generation             uint64
	pending                bool
	persisting             bool
	updatedWhilePersisting bool
	persistSnapshot        T
	persistSnapshotSet     bool
	reason                 utils.EvictionReason

	lruElem       *list.Element
	expiresAtNano atomic.Int64
	referenced    atomic.Bool
}

type PersistRequest[K comparable] struct {
	Key        K
	Generation uint64
	Reason     utils.EvictionReason
}

// ResidencyCacheWithKey keeps the live in-memory copy of items and coordinates
// eviction with the async persistence pipeline. A queued item remains resident
// until FinishPersist or RejectPersist settles the matching generation.
//
// Separating the outer handle from residencyCacheCore avoids a self-referential
// GC cycle through evictionCache's callback so dropped write-back caches can
// still be closed by their handle finalizer. Read-only caches (enqueuePersist
// == nil) use passive LRU/TTL tracking with zero background goroutines.
type ResidencyCacheWithKey[K comparable, T any] struct {
	*residencyCacheCore[K, T]
}

type residencyCacheCore[K comparable, T any] struct {
	mu sync.RWMutex

	evictionCache   *utils.CacheExWithKey[K, struct{}]
	passiveTracking bool
	ttl             time.Duration
	maxEntries      int
	lru             *list.List

	data map[K]*residentItem[K, T]

	enqueuePersist EnqueuePersist[K]
	load           LoadFuncWithKey[K, T]
	skipEviction   func(T) bool

	persistWG    sync.WaitGroup
	pendingCount atomic.Int64
	closed       atomic.Bool
	saveDisabled atomic.Bool
}

func NewResidencyCacheWithKey[K comparable, T any](
	ttl time.Duration,
	maxEntries int,
	enqueuePersist EnqueuePersist[K],
	load LoadFuncWithKey[K, T],
	skipEviction ...func(T) bool,
) *ResidencyCacheWithKey[K, T] {
	var evictSkipper func(T) bool
	if len(skipEviction) > 0 {
		evictSkipper = skipEviction[0]
	}
	core := &residencyCacheCore[K, T]{
		data:           make(map[K]*residentItem[K, T]),
		enqueuePersist: enqueuePersist,
		load:           load,
		skipEviction:   evictSkipper,
	}
	ret := &ResidencyCacheWithKey[K, T]{residencyCacheCore: core}

	if ttl <= 0 && maxEntries <= 0 {
		return ret
	}

	if enqueuePersist == nil {
		core.passiveTracking = true
		core.ttl = ttl
		core.maxEntries = maxEntries
		core.lru = list.New()
		return ret
	}

	cache := utils.NewCacheExWithTTLAndCapacity[K, struct{}](ttl, maxEntries)
	cache.SetExpirationCallback(func(key K, _ struct{}, reason utils.EvictionReason) {
		core.handleEviction(key, reason)
	})
	core.evictionCache = cache
	runtime.SetFinalizer(ret, (*ResidencyCacheWithKey[K, T]).finalize)
	return ret
}

func (c *ResidencyCacheWithKey[K, T]) finalize() {
	if c != nil && c.residencyCacheCore != nil {
		go c.residencyCacheCore.CloseWithoutSave()
	}
}

func (c *ResidencyCacheWithKey[K, T]) Close() error {
	if c == nil || c.residencyCacheCore == nil {
		return nil
	}
	runtime.SetFinalizer(c, nil)
	return c.residencyCacheCore.Close()
}

func (c *ResidencyCacheWithKey[K, T]) CloseWithoutSave() {
	if c == nil || c.residencyCacheCore == nil {
		return
	}
	runtime.SetFinalizer(c, nil)
	c.residencyCacheCore.CloseWithoutSave()
}

func (c *ResidencyCacheWithKey[K, T]) Set(key K, memValue T) {
	if c == nil || c.residencyCacheCore == nil {
		return
	}
	c.residencyCacheCore.Set(key, memValue)
	runtime.KeepAlive(c)
}

func (c *ResidencyCacheWithKey[K, T]) GetResident(key K) (T, bool) {
	if c == nil || c.residencyCacheCore == nil {
		var zero T
		return zero, false
	}
	v, ok := c.residencyCacheCore.GetResident(key)
	runtime.KeepAlive(c)
	return v, ok
}

func (c *ResidencyCacheWithKey[K, T]) PeekResident(key K) (T, bool) {
	if c == nil || c.residencyCacheCore == nil {
		var zero T
		return zero, false
	}
	v, ok := c.residencyCacheCore.PeekResident(key)
	runtime.KeepAlive(c)
	return v, ok
}

func (c *ResidencyCacheWithKey[K, T]) Get(key K) (T, bool) {
	if c == nil || c.residencyCacheCore == nil {
		var zero T
		return zero, false
	}
	v, ok := c.residencyCacheCore.Get(key)
	runtime.KeepAlive(c)
	return v, ok
}

func (c *ResidencyCacheWithKey[K, T]) SnapshotForPersist(key K, generation uint64) (T, bool) {
	if c == nil || c.residencyCacheCore == nil {
		var zero T
		return zero, false
	}
	v, ok := c.residencyCacheCore.SnapshotForPersist(key, generation)
	runtime.KeepAlive(c)
	return v, ok
}

func (c *ResidencyCacheWithKey[K, T]) FinishPersist(key K, generation uint64, success bool) {
	if c == nil || c.residencyCacheCore == nil {
		return
	}
	c.residencyCacheCore.FinishPersist(key, generation, success)
	runtime.KeepAlive(c)
}

func (c *ResidencyCacheWithKey[K, T]) RejectPersist(key K, generation uint64) {
	if c == nil || c.residencyCacheCore == nil {
		return
	}
	c.residencyCacheCore.RejectPersist(key, generation)
	runtime.KeepAlive(c)
}

func (c *ResidencyCacheWithKey[K, T]) QueueAll(reason utils.EvictionReason) {
	if c == nil || c.residencyCacheCore == nil {
		return
	}
	c.residencyCacheCore.QueueAll(reason)
	runtime.KeepAlive(c)
}

func (c *ResidencyCacheWithKey[K, T]) QueueKeys(keys []K, reason utils.EvictionReason) {
	if c == nil || c.residencyCacheCore == nil {
		return
	}
	c.residencyCacheCore.QueueKeys(keys, reason)
	runtime.KeepAlive(c)
}

func (c *ResidencyCacheWithKey[K, T]) CoolDownKeys(keys []K, ttl time.Duration) {
	if c == nil || c.residencyCacheCore == nil {
		return
	}
	c.residencyCacheCore.CoolDownKeys(keys, ttl)
	runtime.KeepAlive(c)
}

func (c *ResidencyCacheWithKey[K, T]) TrackKeys(keys []K) {
	if c == nil || c.residencyCacheCore == nil {
		return
	}
	c.residencyCacheCore.TrackKeys(keys)
	runtime.KeepAlive(c)
}

func (c *ResidencyCacheWithKey[K, T]) MarkAllPending(reason utils.EvictionReason) []PersistRequest[K] {
	if c == nil || c.residencyCacheCore == nil {
		return nil
	}
	reqs := c.residencyCacheCore.MarkAllPending(reason)
	runtime.KeepAlive(c)
	return reqs
}

func (c *ResidencyCacheWithKey[K, T]) MarkPending(keys []K, reason utils.EvictionReason) []PersistRequest[K] {
	if c == nil || c.residencyCacheCore == nil {
		return nil
	}
	reqs := c.residencyCacheCore.MarkPending(keys, reason)
	runtime.KeepAlive(c)
	return reqs
}

func (c *ResidencyCacheWithKey[K, T]) Wait() {
	if c == nil || c.residencyCacheCore == nil {
		return
	}
	c.residencyCacheCore.Wait()
	runtime.KeepAlive(c)
}

func (c *ResidencyCacheWithKey[K, T]) WaitForKeysWithCancel(keys []K, cancel <-chan struct{}) bool {
	if c == nil || c.residencyCacheCore == nil {
		return true
	}
	ok := c.residencyCacheCore.WaitForKeysWithCancel(keys, cancel)
	runtime.KeepAlive(c)
	return ok
}

func (c *ResidencyCacheWithKey[K, T]) WaitWithCancel(cancel <-chan struct{}) bool {
	if c == nil || c.residencyCacheCore == nil {
		return true
	}
	ok := c.residencyCacheCore.WaitWithCancel(cancel)
	runtime.KeepAlive(c)
	return ok
}

func (c *ResidencyCacheWithKey[K, T]) GetAll() map[K]T {
	if c == nil || c.residencyCacheCore == nil {
		return map[K]T{}
	}
	ret := c.residencyCacheCore.GetAll()
	runtime.KeepAlive(c)
	return ret
}

func (c *ResidencyCacheWithKey[K, T]) Count() int {
	if c == nil || c.residencyCacheCore == nil {
		return 0
	}
	n := c.residencyCacheCore.Count()
	runtime.KeepAlive(c)
	return n
}

func (c *ResidencyCacheWithKey[K, T]) PendingCount() int64 {
	if c == nil || c.residencyCacheCore == nil {
		return 0
	}
	n := c.residencyCacheCore.PendingCount()
	runtime.KeepAlive(c)
	return n
}

func (c *ResidencyCacheWithKey[K, T]) Keys() []K {
	if c == nil || c.residencyCacheCore == nil {
		return nil
	}
	keys := c.residencyCacheCore.Keys()
	runtime.KeepAlive(c)
	return keys
}

func (c *ResidencyCacheWithKey[K, T]) UpdateWhilePending(key K, value T) {
	if c == nil || c.residencyCacheCore == nil {
		return
	}
	c.residencyCacheCore.UpdateWhilePending(key, value)
	runtime.KeepAlive(c)
}

func (c *ResidencyCacheWithKey[K, T]) Delete(key K) {
	if c == nil || c.residencyCacheCore == nil {
		return
	}
	c.residencyCacheCore.Delete(key)
	runtime.KeepAlive(c)
}

func (c *ResidencyCacheWithKey[K, T]) DeleteWithoutSave(key K) {
	if c == nil || c.residencyCacheCore == nil {
		return
	}
	c.residencyCacheCore.DeleteWithoutSave(key)
	runtime.KeepAlive(c)
}

func (c *ResidencyCacheWithKey[K, T]) DeleteIfSettled(key K) bool {
	if c == nil || c.residencyCacheCore == nil {
		return false
	}
	ok := c.residencyCacheCore.DeleteIfSettled(key)
	runtime.KeepAlive(c)
	return ok
}

func (c *ResidencyCacheWithKey[K, T]) ForEach(f func(K, T) bool) {
	if c == nil || c.residencyCacheCore == nil {
		return
	}
	c.residencyCacheCore.ForEach(f)
	runtime.KeepAlive(c)
}

func (c *ResidencyCacheWithKey[K, T]) EnableSave() {
	if c == nil || c.residencyCacheCore == nil {
		return
	}
	c.residencyCacheCore.EnableSave()
	runtime.KeepAlive(c)
}

func (c *ResidencyCacheWithKey[K, T]) DisableSave() {
	if c == nil || c.residencyCacheCore == nil {
		return
	}
	c.residencyCacheCore.DisableSave()
	runtime.KeepAlive(c)
}

func (c *ResidencyCacheWithKey[K, T]) IsSaveDisabled() bool {
	if c == nil || c.residencyCacheCore == nil {
		return false
	}
	v := c.residencyCacheCore.IsSaveDisabled()
	runtime.KeepAlive(c)
	return v
}

func (c *ResidencyCacheWithKey[K, T]) IsClosed() bool {
	if c == nil || c.residencyCacheCore == nil {
		return false
	}
	v := c.residencyCacheCore.IsClosed()
	runtime.KeepAlive(c)
	return v
}

func (c *ResidencyCacheWithKey[K, T]) MarkClosed() {
	if c == nil || c.residencyCacheCore == nil {
		return
	}
	c.residencyCacheCore.MarkClosed()
	runtime.KeepAlive(c)
}

func (c *ResidencyCacheWithKey[K, T]) ShrinkMap() {
	if c == nil || c.residencyCacheCore == nil {
		return
	}
	c.residencyCacheCore.ShrinkMap()
	runtime.KeepAlive(c)
}

func (c *residencyCacheCore[K, T]) hasEvictionTracking() bool {
	return c != nil && (c.evictionCache != nil || c.passiveTracking)
}

func (c *residencyCacheCore[K, T]) removePassiveElemLocked(item *residentItem[K, T]) {
	if item == nil {
		return
	}
	if item.lruElem != nil && c.lru != nil {
		c.lru.Remove(item.lruElem)
		item.lruElem = nil
	}
	item.expiresAtNano.Store(0)
	item.referenced.Store(false)
}

func (c *residencyCacheCore[K, T]) untrackKey(key K) {
	if c == nil {
		return
	}
	if c.evictionCache != nil {
		c.evictionCache.Delete(key)
		return
	}
	if c.passiveTracking {
		c.mu.Lock()
		if item, ok := c.data[key]; ok {
			c.removePassiveElemLocked(item)
		}
		c.mu.Unlock()
	}
}

func (c *residencyCacheCore[K, T]) trackKey(key K, customTTL time.Duration) {
	if c == nil {
		return
	}
	if c.evictionCache != nil {
		if customTTL > 0 {
			c.evictionCache.SetWithTTL(key, struct{}{}, customTTL)
		} else {
			c.evictionCache.Set(key, struct{}{})
		}
		return
	}
	if !c.passiveTracking {
		return
	}

	effectiveTTL := customTTL
	if effectiveTTL <= 0 {
		effectiveTTL = c.ttl
	}
	now := time.Now()
	nowNano := now.UnixNano()
	type victim struct {
		key    K
		reason utils.EvictionReason
	}
	var victims []victim

	c.mu.Lock()
	if c.closed.Load() || c.IsSaveDisabled() {
		c.mu.Unlock()
		return
	}
	item, ok := c.data[key]
	if !ok || item.pending {
		c.mu.Unlock()
		return
	}
	if c.lru == nil {
		c.lru = list.New()
	}
	if item.lruElem != nil {
		c.lru.MoveToFront(item.lruElem)
	} else {
		item.lruElem = c.lru.PushFront(key)
	}
	item.referenced.Store(false)
	if effectiveTTL > 0 {
		item.expiresAtNano.Store(now.Add(effectiveTTL).UnixNano())
	} else {
		item.expiresAtNano.Store(0)
	}

	if c.ttl > 0 {
		for swept := 0; swept < 8 && c.lru.Len() > 0; swept++ {
			back := c.lru.Back()
			if back == nil {
				break
			}
			candKey := back.Value.(K)
			if candKey == key {
				break
			}
			candItem, exists := c.data[candKey]
			if !exists || candItem.pending {
				c.lru.Remove(back)
				if exists {
					candItem.lruElem = nil
				}
				continue
			}
			exp := candItem.expiresAtNano.Load()
			if exp > 0 && nowNano > exp {
				c.lru.Remove(back)
				candItem.lruElem = nil
				candItem.expiresAtNano.Store(0)
				candItem.referenced.Store(false)
				victims = append(victims, victim{key: candKey, reason: utils.EvictionReasonExpired})
				continue
			}
			break
		}
	}

	if c.maxEntries > 0 {
		steps := 0
		maxSteps := c.lru.Len()*2 + 1
		for c.lru.Len() > c.maxEntries && steps <= maxSteps {
			steps++
			back := c.lru.Back()
			if back == nil {
				break
			}
			candKey := back.Value.(K)
			if candKey == key && c.lru.Len() == 1 {
				break
			}
			candItem, exists := c.data[candKey]
			if !exists || candItem.pending {
				c.lru.Remove(back)
				if exists {
					candItem.lruElem = nil
				}
				continue
			}
			if candItem.referenced.Swap(false) && candKey != key {
				c.lru.MoveToFront(back)
				if c.ttl > 0 {
					candItem.expiresAtNano.Store(now.Add(c.ttl).UnixNano())
				}
				continue
			}
			c.lru.Remove(back)
			candItem.lruElem = nil
			candItem.expiresAtNano.Store(0)
			victims = append(victims, victim{key: candKey, reason: utils.EvictionReasonCapacityReached})
		}
	}
	c.mu.Unlock()

	for _, v := range victims {
		c.handleEviction(v.key, v.reason)
	}
}

func (c *residencyCacheCore[K, T]) isPassiveExpired(item *residentItem[K, T], nowNano int64) bool {
	if !c.passiveTracking || item == nil || c.IsSaveDisabled() || item.pending {
		return false
	}
	exp := item.expiresAtNano.Load()
	return exp > 0 && nowNano > exp
}

func (c *residencyCacheCore[K, T]) Set(key K, memValue T) {
	if c == nil {
		return
	}
	closed := c.closed.Load()

	c.mu.Lock()
	if item, ok := c.data[key]; ok {
		item.memoryItem = memValue
		item.pending = false
		item.persisting = false
		item.updatedWhilePersisting = false
		item.persistSnapshot = *new(T)
		item.persistSnapshotSet = false
		item.generation++
	} else {
		c.data[key] = &residentItem[K, T]{
			key:        key,
			memoryItem: memValue,
		}
	}
	c.mu.Unlock()

	if closed || !c.hasEvictionTracking() || c.IsSaveDisabled() {
		return
	}

	if !c.shouldSkipEviction(memValue) {
		c.trackKey(key, 0)
	} else {
		c.untrackKey(key)
	}
}

func (c *residencyCacheCore[K, T]) GetResident(key K) (T, bool) {
	if c == nil {
		var zero T
		return zero, false
	}

	// Fast path: when the item is not in a "pending persist" state, GetResident
	// is a pure read. Taking the shared RLock instead of the exclusive Lock cuts
	// writer contention on the hot read path (GetResident was ~6% of core CPU,
	// dominated by lockSlow). Only when the item IS pending&&!persisting do we
	// upgrade to the exclusive lock to cancel the stale queued persist.
	c.mu.RLock()
	if item, exists := c.data[key]; exists {
		if item.pending && !item.persisting && item.reason == utils.EvictionReasonExpired {
			// A TTL eviction is cancelled when the value is read again, so
			// FinishPersist does not drop a hot entry. A flush (capacity or
			// delete) must keep pending: cancelling it leaves the object
			// resident after the row is saved.
			c.mu.RUnlock()
			c.mu.Lock()
			item2, exists2 := c.data[key]
			if exists2 && item2.pending && !item2.persisting && item2.reason == utils.EvictionReasonExpired {
				item2.pending = false
				item2.updatedWhilePersisting = false
				item2.persistSnapshot = *new(T)
				item2.persistSnapshotSet = false
			}
			if exists2 {
				c.mu.Unlock()
				value := item2.memoryItem
				return value, true
			}
			c.mu.Unlock()
			return *new(T), false
		}
		if c.passiveTracking && !c.IsSaveDisabled() && !item.pending {
			nowNano := time.Now().UnixNano()
			exp := item.expiresAtNano.Load()
			if exp > 0 && nowNano > exp {
				value := item.memoryItem
				c.mu.RUnlock()
				if !c.shouldSkipEviction(value) {
					c.handleEviction(key, utils.EvictionReasonExpired)
					return *new(T), false
				}
				c.untrackKey(key)
				return value, true
			}
			item.referenced.Store(true)
			if c.ttl > 0 && exp > 0 && exp-nowNano < int64(c.ttl)/2 {
				item.expiresAtNano.Store(nowNano + int64(c.ttl))
			}
			value := item.memoryItem
			c.mu.RUnlock()
			return value, true
		}
		c.mu.RUnlock()
		value := item.memoryItem
		if c.evictionCache != nil && !c.IsSaveDisabled() && !c.shouldSkipEviction(value) {
			if _, tracked := c.evictionCache.Get(key); !tracked {
				c.evictionCache.Set(key, struct{}{})
			}
		}
		return value, true
	}
	c.mu.RUnlock()
	return *new(T), false
}

// PeekResident reads a resident value without cancelling a queued save and
// without refreshing the eviction TTL.
func (c *residencyCacheCore[K, T]) PeekResident(key K) (T, bool) {
	if c == nil {
		var zero T
		return zero, false
	}
	c.mu.RLock()
	item, exists := c.data[key]
	if !exists {
		c.mu.RUnlock()
		return *new(T), false
	}
	value := item.memoryItem
	c.mu.RUnlock()
	return value, true
}

func (c *residencyCacheCore[K, T]) Get(key K) (T, bool) {
	if ret, ok := c.GetResident(key); ok {
		return ret, true
	}
	if c == nil || c.load == nil {
		var zero T
		return zero, false
	}

	memValue, err := c.load(key)
	if err != nil {
		var zero T
		return zero, false
	}

	c.mu.RLock()
	if item, ok := c.data[key]; ok {
		value := item.memoryItem
		if c.passiveTracking && !c.IsSaveDisabled() && !item.pending {
			nowNano := time.Now().UnixNano()
			exp := item.expiresAtNano.Load()
			if exp <= 0 || nowNano <= exp {
				item.referenced.Store(true)
				if c.ttl > 0 && exp > 0 {
					item.expiresAtNano.Store(nowNano + int64(c.ttl))
				}
				c.mu.RUnlock()
				return value, true
			}
		}
		c.mu.RUnlock()
		if c.evictionCache != nil && !c.shouldSkipEviction(value) {
			c.evictionCache.Get(key)
		}
		return value, true
	}
	c.mu.RUnlock()

	c.Set(key, memValue)
	return memValue, true
}

func (c *residencyCacheCore[K, T]) SnapshotForPersist(key K, generation uint64) (T, bool) {
	if c == nil {
		var zero T
		return zero, false
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	item, ok := c.data[key]
	if !ok || !item.pending || item.generation != generation {
		var zero T
		return zero, false
	}
	item.persisting = true
	item.persistSnapshot = item.memoryItem
	item.persistSnapshotSet = true
	return item.memoryItem, true
}

func (c *residencyCacheCore[K, T]) FinishPersist(key K, generation uint64, success bool) {
	if c == nil {
		return
	}

	shouldTouch := false
	var retry *PersistRequest[K]

	c.mu.Lock()
	if item, ok := c.data[key]; ok {
		if item.pending && item.generation == generation {
			item.persisting = false
			if success && item.updatedWhilePersisting {
				item.updatedWhilePersisting = false
				item.persistSnapshot = *new(T)
				item.persistSnapshotSet = false
				item.generation++
				retry = &PersistRequest[K]{
					Key:        key,
					Generation: item.generation,
					Reason:     item.reason,
				}
				c.persistWG.Add(1)
				c.pendingCount.Add(1)
			} else if success {
				c.removePassiveElemLocked(item)
				delete(c.data, key)
			} else {
				item.pending = false
				item.updatedWhilePersisting = false
				item.persistSnapshot = *new(T)
				item.persistSnapshotSet = false
				shouldTouch = true
			}
		}
	}
	c.mu.Unlock()

	if shouldTouch {
		if c.hasEvictionTracking() && !c.IsSaveDisabled() {
			var value T
			exists := false
			c.mu.RLock()
			if item, ok := c.data[key]; ok {
				value = item.memoryItem
				exists = true
			}
			c.mu.RUnlock()
			// Predicate is caller code and may re-enter this cache.
			if exists && c.shouldSkipEviction(value) {
				c.untrackKey(key)
			} else if exists {
				c.trackKey(key, 0)
			}
		}
	}
	c.pendingCount.Add(-1)
	c.persistWG.Done()
	if retry != nil {
		if c.enqueuePersist == nil {
			c.FinishPersist(retry.Key, retry.Generation, true)
		} else if !c.enqueuePersist(retry.Key, retry.Generation, retry.Reason) {
			c.RejectPersist(retry.Key, retry.Generation)
		}
	}
}

func (c *residencyCacheCore[K, T]) RejectPersist(key K, generation uint64) {
	if c == nil {
		return
	}

	c.mu.Lock()
	if item, ok := c.data[key]; ok {
		if item.pending && item.generation == generation {
			item.pending = false
			item.persisting = false
			item.updatedWhilePersisting = false
			item.persistSnapshot = *new(T)
			item.persistSnapshotSet = false
		}
	}
	c.mu.Unlock()
	c.pendingCount.Add(-1)
	c.persistWG.Done()
}

func (c *residencyCacheCore[K, T]) shouldSkipEviction(value T) bool {
	if c == nil || c.skipEviction == nil {
		return false
	}
	return c.skipEviction(value)
}

func (c *residencyCacheCore[K, T]) QueueAll(reason utils.EvictionReason) {
	if c == nil {
		return
	}
	tasks := c.MarkPending(nil, reason)
	for _, task := range tasks {
		if c.enqueuePersist == nil {
			c.FinishPersist(task.Key, task.Generation, true)
			continue
		}
		if !c.enqueuePersist(task.Key, task.Generation, task.Reason) {
			c.RejectPersist(task.Key, task.Generation)
		}
	}
}

func (c *residencyCacheCore[K, T]) QueueKeys(keys []K, reason utils.EvictionReason) {
	if c == nil || len(keys) == 0 {
		return
	}
	tasks := c.MarkPending(keys, reason)
	for _, task := range tasks {
		if c.enqueuePersist == nil {
			c.FinishPersist(task.Key, task.Generation, true)
			continue
		}
		if !c.enqueuePersist(task.Key, task.Generation, task.Reason) {
			c.RejectPersist(task.Key, task.Generation)
		}
	}
}

func (c *residencyCacheCore[K, T]) CoolDownKeys(keys []K, ttl time.Duration) {
	if c == nil || len(keys) == 0 || ttl <= 0 {
		return
	}
	type residentSnap struct {
		key        K
		value      T
		generation uint64
	}
	c.mu.RLock()
	snaps := make([]residentSnap, 0, len(keys))
	for _, key := range keys {
		item, ok := c.data[key]
		if !ok || item.pending {
			continue
		}
		snaps = append(snaps, residentSnap{key: key, value: item.memoryItem, generation: item.generation})
	}
	c.mu.RUnlock()
	for _, snap := range snaps {
		if c.shouldSkipEviction(snap.value) {
			continue
		}
		c.mu.RLock()
		item, ok := c.data[snap.key]
		unchanged := ok && !item.pending && item.generation == snap.generation
		c.mu.RUnlock()
		if !unchanged || !c.hasEvictionTracking() {
			continue
		}
		c.trackKey(snap.key, ttl)
	}
}

func (c *residencyCacheCore[K, T]) TrackKeys(keys []K) {
	if c == nil || len(keys) == 0 || !c.hasEvictionTracking() || c.IsSaveDisabled() {
		return
	}
	type residentSnap struct {
		key        K
		value      T
		generation uint64
	}
	c.mu.RLock()
	snaps := make([]residentSnap, 0, len(keys))
	for _, key := range keys {
		item, ok := c.data[key]
		if !ok || item.pending {
			continue
		}
		snaps = append(snaps, residentSnap{key: key, value: item.memoryItem, generation: item.generation})
	}
	c.mu.RUnlock()
	for _, snap := range snaps {
		if c.shouldSkipEviction(snap.value) {
			continue
		}
		c.mu.RLock()
		item, ok := c.data[snap.key]
		unchanged := ok && !item.pending && item.generation == snap.generation
		c.mu.RUnlock()
		if !unchanged {
			continue
		}
		c.trackKey(snap.key, 0)
	}
}

func (c *residencyCacheCore[K, T]) MarkAllPending(reason utils.EvictionReason) []PersistRequest[K] {
	return c.MarkPending(nil, reason)
}

func (c *residencyCacheCore[K, T]) MarkPending(keys []K, reason utils.EvictionReason) []PersistRequest[K] {
	if c == nil {
		return nil
	}
	if len(keys) == 0 {
		// Snapshot the keys under a read lock. The old implementation held
		// the exclusive lock while walking the whole map, so draining a
		// 100K+ entry cache blocked every resident read for the duration of
		// the walk. Mark in bounded chunks after releasing the snapshot.
		c.mu.RLock()
		keys = make([]K, 0, len(c.data))
		for key := range c.data {
			keys = append(keys, key)
		}
		c.mu.RUnlock()
	}
	if len(keys) == 0 {
		return nil
	}

	tasks := make([]PersistRequest[K], 0, len(keys))
	const markChunkSize = 1024
	for start := 0; start < len(keys); start += markChunkSize {
		end := start + markChunkSize
		if end > len(keys) {
			end = len(keys)
		}
		c.mu.Lock()
		for _, key := range keys[start:end] {
			item, ok := c.data[key]
			if !ok || item.pending {
				continue
			}
			item.pending = true
			item.persisting = false
			item.updatedWhilePersisting = false
			item.persistSnapshot = *new(T)
			item.persistSnapshotSet = false
			item.generation++
			item.reason = reason
			tasks = append(tasks, PersistRequest[K]{Key: key, Generation: item.generation, Reason: reason})
			c.persistWG.Add(1)
			c.pendingCount.Add(1)
		}
		c.mu.Unlock()
	}
	return tasks
}

func (c *residencyCacheCore[K, T]) Wait() {
	if c == nil {
		return
	}
	c.persistWG.Wait()
}

// WaitForKeysWithCancel waits until the given keys are no longer pending
// (persisted, rejected, or removed), without waiting for unrelated keys that
// were enqueued by later batches. This is the batch-scoped barrier used by
// mid-compile flushes: a per-unit drain can report a truthful resident_after
// and shrink the map as soon as its own batch settles, instead of waiting for
// the whole compile to finish.
func (c *residencyCacheCore[K, T]) WaitForKeysWithCancel(keys []K, cancel <-chan struct{}) bool {
	if c == nil || len(keys) == 0 {
		return true
	}
	if c.PendingCount() == 0 {
		return true
	}
	keySet := make(map[K]struct{}, len(keys))
	for _, key := range keys {
		keySet[key] = struct{}{}
	}
	for {
		c.mu.RLock()
		pending := false
		for key := range keySet {
			if item, ok := c.data[key]; ok && item.pending {
				pending = true
				break
			}
		}
		c.mu.RUnlock()
		if !pending {
			return true
		}
		timer := time.NewTimer(time.Millisecond)
		select {
		case <-cancel:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			return false
		case <-timer.C:
		}
	}
}

// WaitWithCancel waits until all pending persistence requests settle. It is
// used by background drain callbacks so cache shutdown can cancel a wait when
// the saver has failed or the cache is intentionally being closed without a
// save. The ordinary Wait method remains the synchronous barrier for callers
// that require persistence completion.
func (c *residencyCacheCore[K, T]) WaitWithCancel(cancel <-chan struct{}) bool {
	if c == nil {
		return true
	}
	for c.PendingCount() > 0 {
		timer := time.NewTimer(time.Millisecond)
		select {
		case <-cancel:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			return false
		case <-timer.C:
		}
	}
	return true
}

func (c *residencyCacheCore[K, T]) GetAll() map[K]T {
	ret := make(map[K]T)
	if c == nil {
		return ret
	}

	nowNano := time.Now().UnixNano()
	c.mu.RLock()
	defer c.mu.RUnlock()
	for key, value := range c.data {
		if c.isPassiveExpired(value, nowNano) {
			continue
		}
		ret[key] = value.memoryItem
	}
	return ret
}

func (c *residencyCacheCore[K, T]) Count() int {
	if c == nil {
		return 0
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if !c.passiveTracking || c.ttl <= 0 || c.IsSaveDisabled() {
		return len(c.data)
	}
	nowNano := time.Now().UnixNano()
	n := 0
	for _, value := range c.data {
		if c.isPassiveExpired(value, nowNano) {
			continue
		}
		n++
	}
	return n
}

func (c *residencyCacheCore[K, T]) PendingCount() int64 {
	if c == nil {
		return 0
	}
	return c.pendingCount.Load()
}

func (c *residencyCacheCore[K, T]) Keys() []K {
	if c == nil {
		return nil
	}
	nowNano := time.Now().UnixNano()
	keys := make([]K, 0)
	c.mu.RLock()
	for key, value := range c.data {
		if c.isPassiveExpired(value, nowNano) {
			continue
		}
		keys = append(keys, key)
	}
	c.mu.RUnlock()
	return keys
}

// UpdateWhilePending replaces the memory value of a resident item
// WITHOUT clearing pending or incrementing generation. This allows
// content updates during in-flight save without breaking the save
// (SnapshotForPersist checks generation match). If the item does not
// exist or is not pending, this is a no-op.
func (c *residencyCacheCore[K, T]) UpdateWhilePending(key K, value T) {
	if c == nil {
		return
	}
	c.mu.Lock()
	if item, ok := c.data[key]; ok && item.pending {
		item.memoryItem = value
		if item.persisting && item.persistSnapshotSet {
			item.updatedWhilePersisting = !reflect.DeepEqual(item.persistSnapshot, value)
		}
	}
	c.mu.Unlock()
}

func (c *residencyCacheCore[K, T]) Delete(key K) {
	c.DeleteWithoutSave(key)
}

func (c *residencyCacheCore[K, T]) DeleteWithoutSave(key K) {
	if c == nil {
		return
	}
	c.mu.Lock()
	if item, ok := c.data[key]; ok {
		c.removePassiveElemLocked(item)
		delete(c.data, key)
	}
	c.mu.Unlock()
	if c.evictionCache != nil {
		c.evictionCache.Delete(key)
	}
}

// DeleteIfSettled drops a clean resident copy without starting another DB
// write. A pending item may contain an update that has not reached the saver,
// so it must be left for FinishPersist instead.
func (c *residencyCacheCore[K, T]) DeleteIfSettled(key K) bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	item, ok := c.data[key]
	if !ok || item.pending {
		c.mu.Unlock()
		return false
	}
	c.removePassiveElemLocked(item)
	delete(c.data, key)
	c.mu.Unlock()
	if c.evictionCache != nil {
		c.evictionCache.Delete(key)
	}
	return true
}

func (c *residencyCacheCore[K, T]) ForEach(f func(K, T) bool) {
	if c == nil || f == nil {
		return
	}

	nowNano := time.Now().UnixNano()
	c.mu.RLock()
	defer c.mu.RUnlock()
	for key, value := range c.data {
		if c.isPassiveExpired(value, nowNano) {
			continue
		}
		if !f(key, value.memoryItem) {
			return
		}
	}
}

func (c *residencyCacheCore[K, T]) Close() error {
	if c == nil {
		return nil
	}
	c.closed.Store(true)
	c.EnableSave()
	c.QueueAll(utils.EvictionReasonDeleted)
	c.Wait()
	remaining := c.Count()
	c.DisableSave()
	if c.evictionCache != nil {
		c.evictionCache.Close()
	}
	if remaining > 0 {
		return utils.Errorf("dbcache: %d resident items were not persisted on close", remaining)
	}
	return nil
}

func (c *residencyCacheCore[K, T]) CloseWithoutSave() {
	if c == nil {
		return
	}
	c.closed.Store(true)
	c.DisableSave()

	c.mu.Lock()
	c.data = make(map[K]*residentItem[K, T])
	if c.lru != nil {
		c.lru.Init()
	}
	c.mu.Unlock()

	if c.evictionCache != nil {
		c.evictionCache.Close()
	}
}

func (c *residencyCacheCore[K, T]) EnableSave() {
	if c == nil {
		return
	}
	if !c.saveDisabled.Swap(false) {
		return
	}
	c.restoreEvictionTracking()
}

func (c *residencyCacheCore[K, T]) DisableSave() {
	if c == nil {
		return
	}
	c.saveDisabled.Store(true)
}

func (c *residencyCacheCore[K, T]) IsSaveDisabled() bool {
	if c == nil {
		return false
	}
	return c.saveDisabled.Load()
}

func (c *residencyCacheCore[K, T]) IsClosed() bool {
	if c == nil {
		return false
	}
	return c.closed.Load()
}

func (c *residencyCacheCore[K, T]) MarkClosed() {
	if c == nil {
		return
	}
	c.closed.Store(true)
}

func (c *residencyCacheCore[K, T]) restoreEvictionTracking() {
	if c == nil || !c.hasEvictionTracking() || c.IsSaveDisabled() {
		return
	}

	type residentSnap struct {
		key   K
		value T
	}
	c.mu.RLock()
	snaps := make([]residentSnap, 0, len(c.data))
	for key, item := range c.data {
		if item.pending {
			continue
		}
		snaps = append(snaps, residentSnap{key: key, value: item.memoryItem})
	}
	c.mu.RUnlock()

	for _, snap := range snaps {
		if c.shouldSkipEviction(snap.value) {
			continue
		}
		c.trackKey(snap.key, 0)
	}
}

func (c *residencyCacheCore[K, T]) handleEviction(key K, reason utils.EvictionReason) {
	if c == nil || !c.hasEvictionTracking() || c.IsSaveDisabled() {
		return
	}
	for {
		c.mu.Lock()
		item, ok := c.data[key]
		if !ok {
			c.mu.Unlock()
			return
		}
		value := item.memoryItem
		generation := item.generation
		pending := item.pending
		c.mu.Unlock()

		// Re-read after the predicate. Set increments generation, so a
		// concurrent replacement is not judged by the value we just saw.
		if c.shouldSkipEviction(value) {
			c.mu.Lock()
			item, ok = c.data[key]
			stale := !ok || item.generation != generation
			c.mu.Unlock()
			if stale {
				continue
			}
			c.untrackKey(key)
			return
		}
		if pending {
			return
		}

		c.mu.Lock()
		item, ok = c.data[key]
		if !ok || item.pending || item.generation != generation {
			c.mu.Unlock()
			if !ok {
				return
			}
			continue
		}
		item.pending = true
		item.persisting = false
		item.updatedWhilePersisting = false
		item.persistSnapshot = *new(T)
		item.persistSnapshotSet = false
		item.generation++
		item.reason = reason
		generation = item.generation
		c.persistWG.Add(1)
		c.pendingCount.Add(1)
		c.mu.Unlock()

		if c.enqueuePersist == nil {
			c.FinishPersist(key, generation, true)
			return
		}
		if !c.enqueuePersist(key, generation, reason) {
			c.RejectPersist(key, generation)
		}
		return
	}
}

// ShrinkMap rebuilds the internal data map with a right-sized bucket
// array. Go's map delete() marks slots as empty but never shrinks the
// underlying bucket allocation, so after bulk eviction (e.g. FlushKeys
// removing 100K+ entries) the map retains its peak memory footprint.
// This method creates a new map sized to the current entry count and
// copies all remaining entries, allowing GC to reclaim the old buckets.
func (c *residencyCacheCore[K, T]) ShrinkMap() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.data) == 0 {
		c.data = make(map[K]*residentItem[K, T])
		return
	}
	newData := make(map[K]*residentItem[K, T], len(c.data))
	for k, v := range c.data {
		newData[k] = v
	}
	c.data = newData
}
