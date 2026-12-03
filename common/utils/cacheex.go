package utils

import (
	"context"
	"fmt"
	"runtime"
	"sync"
	"time"

	"github.com/jellydator/ttlcache/v3"
)

// Available eviction reasons.
const (
	EvictionReasonDeleted EvictionReason = iota + 1
	EvictionReasonCapacityReached
	EvictionReasonExpired
)

// EvictionReason is used to specify why a certain item was
// evicted/deleted.
type EvictionReason int

// ExpireCallback is used as a callback on item expiration or when notifying of an item new to the cache
type expireCallback[U comparable, T any] func(key U, value T, reason EvictionReason)

// NewItemCallback is used as a callback on item expiration or when notifying of an item new to the cache
type itemCallback[U comparable, T any] func(key U, value T)

// cacheExCore holds the non-generic implementation shared by every
// CacheExWithKey[U, T] instantiation. Keeping ttlcache.Cache[any, any] and the
// single-flight state machine non-generic prevents hundreds of generic
// instantiations and promoted ttlcache method wrappers from being retained by
// dynamic reflection (reflect.MethodByName).
type cacheExCore struct {
	items                  *ttlcache.Cache[any, any]
	config                 *cacheExConfig
	evictionCallbackClear  func()
	insertionCallbackClear func()
	stopOnce               *sync.Once

	cleanerMu      sync.Mutex
	cleanerStarted bool
	closedCleaner  bool
	finalizerSet   bool

	// configMu protects the mutable configuration fields below. These fields
	// are read by the background insertion/eviction callback goroutines and by
	// Get/Set, while being written by the Set* methods, so they must be
	// synchronized to avoid data races and heap corruption.
	configMu         sync.RWMutex
	closedConfig     bool
	expireCallback   func(key, value any, reason EvictionReason)
	newItemCallback  func(key, value any)
	ttl              time.Duration
	skipTTLExtension bool

	// Single-flight functionality
	flightEntries map[any]*cacheFlightEntry
	flightMu      sync.RWMutex // Protects access to the 'flightEntries' map
}

type cacheFlightEntry struct {
	data      any
	err       error
	preparing bool
	cond      *sync.Cond
}

func newCacheExCore(opt ...cacheExOption) *cacheExCore {
	config := &cacheExConfig{}
	for _, o := range opt {
		o(config)
	}
	core := &cacheExCore{
		config:   config,
		ttl:      config.ttl,
		stopOnce: &sync.Once{},
	}
	core.reset()
	return core
}

func (c *cacheExCore) ensureCleaner(ttl time.Duration) bool {
	if c == nil || ttl <= 0 {
		return false
	}
	c.cleanerMu.Lock()
	defer c.cleanerMu.Unlock()
	if c.closedCleaner {
		return false
	}
	if !c.cleanerStarted {
		c.cleanerStarted = true
		go c.items.Start()
	}
	return true
}

func ensureCacheFinalizer[W any](core *cacheExCore, wrapper *W, fn func(*W)) {
	if core == nil || wrapper == nil {
		return
	}
	core.cleanerMu.Lock()
	if !core.closedCleaner && core.cleanerStarted && !core.finalizerSet {
		core.finalizerSet = true
		runtime.SetFinalizer(wrapper, fn)
	}
	core.cleanerMu.Unlock()
}

func clearCacheFinalizer[W any](core *cacheExCore, wrapper *W) {
	if wrapper == nil {
		return
	}
	if core != nil {
		core.cleanerMu.Lock()
		core.finalizerSet = false
		core.cleanerMu.Unlock()
	}
	runtime.SetFinalizer(wrapper, nil)
}

func (c *cacheExCore) getTTL() time.Duration {
	c.configMu.RLock()
	ttl := c.ttl
	c.configMu.RUnlock()
	return ttl
}

func (c *cacheExCore) close() {
	if c == nil {
		return
	}
	if c.stopOnce == nil {
		c.stopOnce = &sync.Once{}
	}
	c.stopOnce.Do(func() {
		c.cleanerMu.Lock()
		c.closedCleaner = true
		wasRunning := c.cleanerStarted
		c.cleanerStarted = false
		c.cleanerMu.Unlock()

		c.configMu.Lock()
		c.closedConfig = true
		hasExpireCb := c.expireCallback != nil
		evictClear := c.evictionCallbackClear
		insertClear := c.insertionCallbackClear
		c.evictionCallbackClear = nil
		c.insertionCallbackClear = nil
		c.configMu.Unlock()

		if wasRunning {
			c.items.Stop()
		}
		if !hasExpireCb {
			if evictClear != nil {
				evictClear()
			}
			c.items.DeleteAll()
		} else {
			c.items.DeleteAll()
			if evictClear != nil {
				evictClear()
			}
		}
		if insertClear != nil {
			insertClear()
		}

		c.flightMu.Lock()
		c.flightEntries = make(map[any]*cacheFlightEntry)
		c.flightMu.Unlock()
	})
}

func (c *cacheExCore) set(key, value any) {
	ttl := c.getTTL()
	c.ensureCleaner(ttl)
	c.items.Set(key, value, ttl)
}

func (c *cacheExCore) setWithTTL(key, value any, ttl time.Duration) {
	c.ensureCleaner(ttl)
	c.items.Set(key, value, ttl)
}

func (c *cacheExCore) get(key any) (any, bool) {
	c.configMu.RLock()
	skipTTLExtension := c.skipTTLExtension
	c.configMu.RUnlock()
	var item *ttlcache.Item[any, any]
	if skipTTLExtension {
		item = c.items.Get(key, ttlcache.WithDisableTouchOnHit[any, any]())
	} else {
		item = c.items.Get(key)
	}
	if item == nil {
		return nil, false
	}
	return item.Value(), true
}

func (c *cacheExCore) remove(key any) bool {
	_, ok := c.items.GetAndDelete(key)
	return ok
}

func (c *cacheExCore) deleteKey(key any) {
	c.items.Delete(key)
}

func (c *cacheExCore) deleteAll() {
	c.items.DeleteAll()
}

func (c *cacheExCore) count() int {
	return c.items.Len()
}

func (c *cacheExCore) setTTL(ttl time.Duration) {
	c.configMu.Lock()
	c.ttl = ttl
	c.configMu.Unlock()
	c.ensureCleaner(ttl)
}

func (c *cacheExCore) setExpirationCallback(cb func(key, value any, reason EvictionReason)) {
	var clearFn func()
	c.configMu.Lock()
	c.expireCallback = cb
	if cb == nil {
		clearFn = c.evictionCallbackClear
		c.evictionCallbackClear = nil
	} else if !c.closedConfig && c.evictionCallbackClear == nil {
		c.evictionCallbackClear = c.items.OnEviction(func(ctx context.Context, rawReason ttlcache.EvictionReason, i *ttlcache.Item[any, any]) {
			reason := EvictionReason(rawReason)
			c.configMu.RLock()
			expireCallback := c.expireCallback
			c.configMu.RUnlock()
			if expireCallback != nil {
				expireCallback(i.Key(), i.Value(), reason)
			}

			c.flightMu.Lock()
			delete(c.flightEntries, i.Key())
			c.flightMu.Unlock()
		})
	}
	c.configMu.Unlock()
	if clearFn != nil {
		clearFn()
	}
}

func (c *cacheExCore) setNewItemCallback(cb func(key, value any)) {
	var clearFn func()
	c.configMu.Lock()
	c.newItemCallback = cb
	if cb == nil {
		clearFn = c.insertionCallbackClear
		c.insertionCallbackClear = nil
	} else if !c.closedConfig && c.insertionCallbackClear == nil {
		c.insertionCallbackClear = c.items.OnInsertion(func(ctx context.Context, i *ttlcache.Item[any, any]) {
			c.configMu.RLock()
			newItemCallback := c.newItemCallback
			c.configMu.RUnlock()
			if newItemCallback != nil {
				newItemCallback(i.Key(), i.Value())
			}
		})
	}
	c.configMu.Unlock()
	if clearFn != nil {
		clearFn()
	}
}

func (c *cacheExCore) skipTtlExtensionOnHit(value bool) {
	c.configMu.Lock()
	c.skipTTLExtension = value
	c.configMu.Unlock()
}

func (c *cacheExCore) purge() {
	c.items.DeleteAll()

	c.flightMu.Lock()
	c.flightEntries = make(map[any]*cacheFlightEntry)
	c.flightMu.Unlock()
}

func (c *cacheExCore) getOrLoad(key any, dataLoader func() (any, error)) (any, error) {
	if item := c.items.Get(key); item != nil {
		return item.Value(), nil
	}

	c.flightMu.RLock()
	entry, found := c.flightEntries[key]
	c.flightMu.RUnlock()

	if found {
		entry.cond.L.Lock()
		for entry.preparing {
			entry.cond.Wait()
		}
		data, err := entry.data, entry.err
		entry.cond.L.Unlock()

		if err == nil {
			c.set(key, data)
		}
		return data, err
	}

	c.flightMu.Lock()
	entry, found = c.flightEntries[key]
	if !found {
		entry = &cacheFlightEntry{
			preparing: true,
			cond:      sync.NewCond(&sync.Mutex{}),
		}
		c.flightEntries[key] = entry
	}
	c.flightMu.Unlock()

	entry.cond.L.Lock()
	if !entry.preparing {
		data, err := entry.data, entry.err
		entry.cond.L.Unlock()

		if err == nil {
			c.set(key, data)
		}
		return data, err
	}

	var data any
	var err error
	completed := false
	defer func() {
		if !completed {
			entry.data = nil
			entry.err = fmt.Errorf("cache dataLoader panicked")
			entry.preparing = false
			entry.cond.Broadcast()
			entry.cond.L.Unlock()

			c.flightMu.Lock()
			delete(c.flightEntries, key)
			c.flightMu.Unlock()
		}
	}()
	data, err = dataLoader()
	completed = true

	entry.data = data
	entry.err = err
	entry.preparing = false
	entry.cond.Broadcast()
	entry.cond.L.Unlock()

	if err == nil {
		c.set(key, data)
	}

	c.flightMu.Lock()
	delete(c.flightEntries, key)
	c.flightMu.Unlock()

	return data, err
}

func (c *cacheExCore) reset() {
	c.items = ttlcache.New[any, any](
		ttlcache.WithCapacity[any, any](c.config.capacity),
	)
	if c.stopOnce == nil {
		c.stopOnce = &sync.Once{}
	}

	c.flightEntries = make(map[any]*cacheFlightEntry)
	c.ensureCleaner(c.ttl)
}

func castCacheValue[T any](v any) T {
	if v == nil {
		var zero T
		return zero
	}
	return v.(T)
}

type CacheEx[T any] struct {
	core *cacheExCore
}

func (cache *CacheEx[T]) finalize() {
	if cache != nil && cache.core != nil {
		go cache.core.close()
	}
}

func (cache *CacheEx[T]) Close() {
	if cache == nil || cache.core == nil {
		return
	}
	clearCacheFinalizer(cache.core, cache)
	cache.core.close()
}

func (cache *CacheEx[T]) Set(key string, value T) {
	cache.core.set(key, value)
	runtime.KeepAlive(cache)
}

func (cache *CacheEx[T]) SetWithTTL(k string, v T, d time.Duration) {
	cache.core.setWithTTL(k, v, d)
	ensureCacheFinalizer(cache.core, cache, (*CacheEx[T]).finalize)
	runtime.KeepAlive(cache)
}

func (cache *CacheEx[T]) Remove(key string) bool {
	ok := cache.core.remove(key)
	runtime.KeepAlive(cache)
	return ok
}

func (cache *CacheEx[T]) Delete(key string) {
	cache.core.deleteKey(key)
	runtime.KeepAlive(cache)
}

func (cache *CacheEx[T]) DeleteAll() {
	cache.core.deleteAll()
	runtime.KeepAlive(cache)
}

func (cache *CacheEx[T]) Count() int {
	n := cache.core.count()
	runtime.KeepAlive(cache)
	return n
}

func (cache *CacheEx[T]) SetTTL(ttl time.Duration) {
	cache.core.setTTL(ttl)
	ensureCacheFinalizer(cache.core, cache, (*CacheEx[T]).finalize)
	runtime.KeepAlive(cache)
}

func (cache *CacheEx[T]) SkipTtlExtensionOnHit(value bool) {
	cache.core.skipTtlExtensionOnHit(value)
	runtime.KeepAlive(cache)
}

func (cache *CacheEx[T]) Purge() {
	cache.core.purge()
	runtime.KeepAlive(cache)
}

func (cache *CacheEx[T]) Get(key string) (value T, exists bool) {
	raw, ok := cache.core.get(key)
	runtime.KeepAlive(cache)
	if !ok {
		return value, false
	}
	return castCacheValue[T](raw), true
}

func (cache *CacheEx[T]) GetAll() map[string]T {
	items := cache.core.items.Items()
	out := make(map[string]T, len(items))
	for k, item := range items {
		out[castCacheValue[string](k)] = castCacheValue[T](item.Value())
	}
	runtime.KeepAlive(cache)
	return out
}

func (cache *CacheEx[T]) ForEach(handler func(string, T)) {
	cache.core.items.Range(func(item *ttlcache.Item[any, any]) bool {
		handler(castCacheValue[string](item.Key()), castCacheValue[T](item.Value()))
		return true
	})
	runtime.KeepAlive(cache)
}

func (cache *CacheEx[T]) SetExpirationCallback(callback expireCallback[string, T]) {
	if callback == nil {
		cache.core.setExpirationCallback(nil)
		runtime.KeepAlive(cache)
		return
	}
	cache.core.setExpirationCallback(func(key, value any, reason EvictionReason) {
		callback(castCacheValue[string](key), castCacheValue[T](value), reason)
	})
	runtime.KeepAlive(cache)
}

func (cache *CacheEx[T]) SetNewItemCallback(callback itemCallback[string, T]) {
	if callback == nil {
		cache.core.setNewItemCallback(nil)
		runtime.KeepAlive(cache)
		return
	}
	cache.core.setNewItemCallback(func(key, value any) {
		callback(castCacheValue[string](key), castCacheValue[T](value))
	})
	runtime.KeepAlive(cache)
}

func (cache *CacheEx[T]) GetOrLoad(key string, dataLoader func() (T, error)) (T, error) {
	raw, err := cache.core.getOrLoad(key, func() (any, error) {
		return dataLoader()
	})
	runtime.KeepAlive(cache)
	return castCacheValue[T](raw), err
}

// CacheExWithKey is a synchronized map of items that can auto-expire once stale
type CacheExWithKey[U comparable, T any] struct {
	core *cacheExCore
}

func (cache *CacheExWithKey[U, T]) finalize() {
	if cache != nil && cache.core != nil {
		go cache.core.close()
	}
}

// Close stops the cache's background workers. It is safe to call more than
// once: ttlcache.Stop sends on an unbuffered channel that nothing reads after
// the first stop, so a second call would block the caller forever. Callers
// reach this from both an explicit close and the owning parent's eviction
// callback, so idempotency is required, not optional.
func (cache *CacheExWithKey[U, T]) Close() {
	if cache == nil || cache.core == nil {
		return
	}
	clearCacheFinalizer(cache.core, cache)
	cache.core.close()
}

// Set is a thread-safe way to add new items to the map
func (cache *CacheExWithKey[U, T]) Set(key U, value T) {
	cache.core.set(key, value)
	runtime.KeepAlive(cache)
}

// SetWithTTL is a thread-safe way to add new items to the map with individual ttl
func (cache *CacheExWithKey[U, T]) SetWithTTL(key U, value T, ttl time.Duration) {
	cache.core.setWithTTL(key, value, ttl)
	ensureCacheFinalizer(cache.core, cache, (*CacheExWithKey[U, T]).finalize)
	runtime.KeepAlive(cache)
}

// Get is a thread-safe way to lookup items
// Every lookup, also touches the item, hence extending it's life
func (cache *CacheExWithKey[U, T]) Get(key U) (value T, exists bool) {
	raw, ok := cache.core.get(key)
	runtime.KeepAlive(cache)
	if !ok {
		return value, false
	}
	return castCacheValue[T](raw), true
}

func (cache *CacheExWithKey[U, T]) GetAll() map[U]T {
	items := cache.core.items.Items()
	out := make(map[U]T, len(items))
	for k, item := range items {
		out[castCacheValue[U](k)] = castCacheValue[T](item.Value())
	}
	runtime.KeepAlive(cache)
	return out
}

func (cache *CacheExWithKey[U, T]) ForEach(handler func(U, T)) {
	cache.core.items.Range(func(item *ttlcache.Item[any, any]) bool {
		handler(castCacheValue[U](item.Key()), castCacheValue[T](item.Value()))
		return true
	})
	runtime.KeepAlive(cache)
}

func (cache *CacheExWithKey[U, T]) Remove(key U) bool {
	ok := cache.core.remove(key)
	runtime.KeepAlive(cache)
	return ok
}

// Delete removes key without touching or returning the item.
func (cache *CacheExWithKey[U, T]) Delete(key U) {
	cache.core.deleteKey(key)
	runtime.KeepAlive(cache)
}

// DeleteAll removes all items from the underlying cache.
func (cache *CacheExWithKey[U, T]) DeleteAll() {
	cache.core.deleteAll()
	runtime.KeepAlive(cache)
}

// Count returns the number of items in the cache
func (cache *CacheExWithKey[U, T]) Count() int {
	n := cache.core.count()
	runtime.KeepAlive(cache)
	return n
}

func (cache *CacheExWithKey[U, T]) SetTTL(ttl time.Duration) {
	cache.core.setTTL(ttl)
	ensureCacheFinalizer(cache.core, cache, (*CacheExWithKey[U, T]).finalize)
	runtime.KeepAlive(cache)
}

// SetExpirationCallback sets a callback that will be called when an item expires
func (cache *CacheExWithKey[U, T]) SetExpirationCallback(callback expireCallback[U, T]) {
	if callback == nil {
		cache.core.setExpirationCallback(nil)
		runtime.KeepAlive(cache)
		return
	}
	cache.core.setExpirationCallback(func(key, value any, reason EvictionReason) {
		callback(castCacheValue[U](key), castCacheValue[T](value), reason)
	})
	runtime.KeepAlive(cache)
}

// SetNewItemCallback sets a callback that will be called when a new item is added to the cache
func (cache *CacheExWithKey[U, T]) SetNewItemCallback(callback itemCallback[U, T]) {
	if callback == nil {
		cache.core.setNewItemCallback(nil)
		runtime.KeepAlive(cache)
		return
	}
	cache.core.setNewItemCallback(func(key, value any) {
		callback(castCacheValue[U](key), castCacheValue[T](value))
	})
	runtime.KeepAlive(cache)
}

// SkipTtlExtensionOnHit allows the user to change the cache behaviour. When this flag is set to true it will
// no longer extend TTL of items when they are retrieved using Get, or when their expiration condition is evaluated
// using SetCheckExpirationCallback.
func (cache *CacheExWithKey[U, T]) SkipTtlExtensionOnHit(value bool) {
	cache.core.skipTtlExtensionOnHit(value)
	runtime.KeepAlive(cache)
}

// Purge will remove all entries
func (cache *CacheExWithKey[U, T]) Purge() {
	cache.core.purge()
	runtime.KeepAlive(cache)
}

// GetOrLoad attempts to retrieve data from the cache for the given key.
// If the data is not present, or is currently being prepared by another goroutine,
// it will wait for the data to become ready. If no preparation is in progress,
// it initiates the data preparation using the provided dataLoader function.
//
// This method provides single-flight behavior: for a given key, the dataLoader function
// is executed only once concurrently. Multiple concurrent requests for the same key
// will wait for the single loading operation to complete and then receive its result.
//
// The dataLoader function should be idempotent and thread-safe if it's external,
// as it will be executed by only one goroutine for a given key at a time.
func (c *CacheExWithKey[U, T]) GetOrLoad(key U, dataLoader func() (T, error)) (T, error) {
	raw, err := c.core.getOrLoad(key, func() (any, error) {
		return dataLoader()
	})
	runtime.KeepAlive(c)
	return castCacheValue[T](raw), err
}

func min(duration time.Duration, second time.Duration) time.Duration {
	if duration < second {
		return duration
	}
	return second
}

type cacheExConfig struct {
	capacity uint64
	ttl      time.Duration
}
type cacheExOption func(*cacheExConfig)

func WithCacheCapacity(capacity uint64) cacheExOption {
	return func(c *cacheExConfig) {
		c.capacity = capacity
	}
}

func WithCacheTTL(ttl ...time.Duration) cacheExOption {
	return func(c *cacheExConfig) {
		if len(ttl) > 0 {
			c.ttl = ttl[0]
		}
	}
}

func NewCacheEx[T any](opt ...cacheExOption) *CacheEx[T] {
	c := &CacheEx[T]{
		core: newCacheExCore(opt...),
	}
	ensureCacheFinalizer(c.core, c, (*CacheEx[T]).finalize)
	return c
}

func NewCacheExWithKey[U comparable, T any](opt ...cacheExOption) *CacheExWithKey[U, T] {
	c := &CacheExWithKey[U, T]{
		core: newCacheExCore(opt...),
	}
	ensureCacheFinalizer(c.core, c, (*CacheExWithKey[U, T]).finalize)
	return c
}
