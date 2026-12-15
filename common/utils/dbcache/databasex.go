package dbcache

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/pipeline"
)

type evictionRequest struct {
	key        int64
	generation uint64
	reason     utils.EvictionReason
}

type saveTask[D any] struct {
	request evictionRequest
	data    D
}

// PersistOutcome represents the terminal state of a persist request.
type PersistOutcome int

const (
	PersistSuccess       PersistOutcome = iota // save succeeded, item deleted from resident
	PersistFailed                              // save returned error
	PersistStale                               // SnapshotForPersist returned false (generation mismatch)
	PersistRejected                            // enqueuePersist rejected (queue full)
	PersistMarshalFailed                       // marshal callback returned error
)

// PersistSettlement is a single settlement event.
type PersistSettlement struct {
	Key        int64
	Generation uint64
	Outcome    PersistOutcome
}

// SettlementCallback is called when an item leaves the persist pipeline.
type SettlementCallback func(key int64, generation uint64, outcome PersistOutcome)

// SetSettlementCallback registers a callback called on every persist
// terminal event (success, failure, stale, rejected).
func (c *Cache[T, D]) SetSettlementCallback(cb SettlementCallback) {
	if c == nil {
		return
	}
	c.settlementMu.Lock()
	if cb == nil {
		c.settlementCallback = nil
	} else {
		// A failing observer must not strand the rest of the batch. Surface
		// the first panic even if every write itself succeeded.
		c.settlementCallback = func(key int64, generation uint64, outcome PersistOutcome) {
			defer func() {
				if r := recover(); r != nil {
					err := fmt.Errorf("dbcache settlement panic: %v", r)
					c.settlementErr.CompareAndSwap(nil, &err)
				}
			}()
			cb(key, generation, outcome)
		}
	}
	c.settlementMu.Unlock()
}

func (c *Cache[T, D]) getSettlementCallback() SettlementCallback {
	if c == nil {
		return nil
	}
	c.settlementMu.RLock()
	cb := c.settlementCallback
	c.settlementMu.RUnlock()
	return cb
}

// settle calls the settlement callback if registered.
func (c *Cache[T, D]) settle(key int64, generation uint64, outcome PersistOutcome) {
	if cb := c.getSettlementCallback(); cb != nil {
		cb(key, generation, outcome)
	}
}

// CacheStats is a compact debug snapshot of the residency cache and saver.
type CacheStats struct {
	ResidentCount int
	Saver         SaveStats
}

func (s CacheStats) String() string {
	return fmt.Sprintf("resident=%d %s", s.ResidentCount, s.Saver)
}

// Cache combines the residency cache with the marshal/save pipeline used by
// database-backed modes.
type Cache[T MemoryItem, D any] struct {
	resident     *ResidencyCacheWithKey[int64, T]
	marshalErr   atomic.Pointer[error]
	marshalPipe  *pipeline.Pipe[evictionRequest, *saveTask[D]]
	saver        *Save[*saveTask[D]]
	marshal      MarshalFunc[T, D]
	save         SaveFunc[D]
	persistLimit int64

	closing atomic.Bool
	// finalDraining is set true by BeginFinalDrain to bypass persistLimit
	// backpressure during SaveToDatabase/final close. When true, enqueuePersist
	// accepts all items regardless of PendingCount, and MarkDirty's backpressure
	// loop is skipped. This ensures all remaining instructions are persisted
	// without PersistRejected during the final drain.
	finalDraining atomic.Bool
	// persistLimitBypass is set true by MarkDirtyAsync to bypass the
	// persistLimit PersistRejected check. Mid-compile flush must never
	// reject keys (rejected keys stay resident unsaved). The saver
	// goroutine drains in the background and evicts on success.
	persistLimitBypass atomic.Bool
	ctx                context.Context
	cancel             context.CancelFunc
	transportCancel    context.CancelFunc
	stopCancelFlush    func() bool
	wg                 sync.WaitGroup

	// asyncDrainWG tracks the background drain/shrink callbacks started by
	// AsyncDrainAndShrink. A normal Barrier/Close waits for these callbacks so
	// they cannot observe a resident cache after it has been closed. The
	// cancellation channel is used by CloseWithoutSave and failed-save cleanup
	// to stop a drain that can no longer reach pendingCount == 0.
	asyncDrainMu         sync.Mutex
	asyncDrainWG         sync.WaitGroup
	asyncDrainClosed     bool
	asyncDrainCancel     chan struct{}
	asyncDrainCancelOnce sync.Once

	// settlementCallback is called whenever an item leaves the persist
	// pipeline (FinishPersist or RejectPersist).
	settlementMu       sync.RWMutex
	settlementErr      atomic.Pointer[error]
	settlementCallback SettlementCallback
	closeOnce          sync.Once
	closeErr           error

	flushMu                   sync.Mutex
	flushRequestCount         int64
	flushDedupSkipped         int64
	flushEnqueueCount         int64
	flushSavedDelta           int64
	flushResidentBefore       int
	flushResidentAfter        int
	flushEnqueueDuration      time.Duration
	flushBackpressureDuration time.Duration
}

func NewCache[T MemoryItem, D any](
	ttl time.Duration,
	maxEntries int,
	marshal MarshalFunc[T, D],
	save SaveFunc[D],
	load LoadFunc[T],
	opt ...Option,
) *Cache[T, D] {
	cfg := NewConfig(opt...)
	ctx, cancel := context.WithCancel(cfg.ctx)
	// The option closed over the caller's element type, so the erased callback
	// is adapted back to T here, once, instead of on every eviction check.
	var skipEviction func(T) bool
	if eraser := cfg.skipEviction; eraser != nil {
		skipEviction = func(value T) bool { return eraser(value) }
	}

	cache := &Cache[T, D]{
		ctx:              ctx,
		cancel:           cancel,
		marshal:          marshal,
		save:             save,
		persistLimit:     int64(resolvePersistLimit(maxEntries, cfg.saveSize, cfg.persistLimit)),
		asyncDrainCancel: make(chan struct{}),
	}

	var resident *ResidencyCacheWithKey[int64, T]

	enqueuePersist := func(key int64, generation uint64, reason utils.EvictionReason) bool {
		if cache.marshalPipe == nil {
			resident.FinishPersist(key, generation, true)
			return true
		}
		if ctx.Err() != nil {
			cache.settle(key, generation, PersistFailed)
			return false
		}
		if !cache.closing.Load() && !cache.finalDraining.Load() && !cache.persistLimitBypass.Load() && cache.persistLimit > 0 && resident.PendingCount() > cache.persistLimit {
			cache.settle(key, generation, PersistRejected)
			return false
		}
		if !cache.marshalPipe.FeedWithResult(evictionRequest{
			key:        key,
			generation: generation,
			reason:     reason,
		}) {
			outcome := PersistRejected
			if ctx.Err() != nil {
				outcome = PersistFailed
			}
			cache.settle(key, generation, outcome)
			return false
		}
		return true
	}

	resident = NewResidencyCacheWithKey[int64, T](
		ttl,
		maxEntries,
		enqueuePersist,
		func(id int64) (T, error) {
			if load == nil {
				return *new(T), utils.Errorf("load function is not set")
			}
			return load(id)
		},
		skipEviction,
	)
	cache.resident = resident

	if marshal != nil || save != nil {
		// Decouple internal channel transport lifetime from external ctx
		// cancellation so already-enqueued items in marshalPipe and saver are
		// drained and settled (releasing PendingCount, persistWG, and
		// marshalSlots) instead of being silently abandoned on ctx.Done().
		// Channels are explicitly torn down by Close() / CloseWithoutSave(),
		// which cancels transportCtx once all in-flight items have drained.
		transportCtx, transportCancel := context.WithCancel(context.Background())
		cache.transportCancel = transportCancel

		var marshalSlots chan struct{}
		if cfg.marshalLimit > 0 && marshal != nil {
			marshalSlots = make(chan struct{}, cfg.marshalLimit)
		}
		// A malformed snapshot must not spin in a TTL eviction loop. It stays
		// resident and can still be explicitly flushed or replaced.
		settleUnwritten := func(request evictionRequest, outcome PersistOutcome) {
			resident.residencyCacheCore.finishPersist(request.key, request.generation, false, outcome != PersistMarshalFailed, func() {
				cache.settle(request.key, request.generation, outcome)
			})
		}
		settleDroppedTask := func(task *saveTask[D]) {
			if task == nil {
				return
			}
			if marshalSlots != nil {
				<-marshalSlots
			}
			settleUnwritten(task.request, PersistFailed)
		}
		cache.marshalPipe = pipeline.NewPipeWithOutputDropHandler(transportCtx, cfg.saveSize, func(request evictionRequest) (*saveTask[D], error) {
			if ctx.Err() != nil {
				settleUnwritten(request, PersistFailed)
				return nil, nil
			}
			if marshalSlots != nil {
				select {
				case marshalSlots <- struct{}{}:
				case <-ctx.Done():
					settleUnwritten(request, PersistFailed)
					return nil, nil
				}
			}
			if ctx.Err() != nil {
				if marshalSlots != nil {
					<-marshalSlots
				}
				settleUnwritten(request, PersistFailed)
				return nil, nil
			}

			value, ok := resident.SnapshotForPersist(request.key, request.generation)
			if !ok {
				if marshalSlots != nil {
					<-marshalSlots
				}
				settleUnwritten(request, PersistStale)
				return nil, nil
			}

			if marshal == nil {
				var zero D
				return &saveTask[D]{
					request: request,
					data:    zero,
				}, nil
			}

			data, err := invokeMarshal(marshal, value, request.reason)
			if err != nil {
				if marshalSlots != nil {
					<-marshalSlots
				}
				// The pipeline records the error only after this handler returns.
				// Publish it before Barrier can observe the last settlement.
				cache.marshalErr.CompareAndSwap(nil, &err)
				settleUnwritten(request, PersistMarshalFailed)
				return nil, err
			}

			return &saveTask[D]{
				request: request,
				data:    data,
			}, nil
		}, settleDroppedTask)

		// Save stores *saveTask[D], so the caller's size function has to
		// measure task.data. Dropping it here makes the row-count limit the
		// only batch boundary.
		saveOpts := []Option{
			WithContext(transportCtx),
			WithSaveSize(cfg.saveSize),
			WithSaveTimeout(cfg.saveTimeout),
			WithName(cfg.name),
		}
		if sizeOf := cfg.saveByteSize; sizeOf != nil && cfg.saveByteBudget > 0 {
			saveOpts = append(saveOpts, WithSaveByteBudget(cfg.saveByteBudget, func(task *saveTask[D]) int {
				if task == nil {
					return 1
				}
				return sizeOf(task.data)
			}))
		}
		cache.saver = NewSave(func(tasks []*saveTask[D]) error {
			if marshalSlots != nil {
				defer func() {
					for range tasks {
						<-marshalSlots
					}
				}()
			}
			return cache.handleSaveBatch(tasks, save)
		}, saveOpts...)

		cache.stopCancelFlush = context.AfterFunc(ctx, func() {
			// Wake the saver on external cancellation so already-buffered tasks
			// settle promptly even when saveTimeout is long.
			_ = cache.saver.Flush()
		})

		cache.wg.Add(1)
		go func() {
			defer cache.wg.Done()
			for task := range cache.marshalPipe.Out() {
				if task == nil {
					continue
				}
				if ctx.Err() != nil || cache.saver == nil || cache.saver.failed.Load() {
					settleDroppedTask(task)
					continue
				}
				if !cache.saver.SaveWithResult(task) {
					settleDroppedTask(task)
					continue
				}
				if ctx.Err() != nil {
					// If ctx was canceled concurrently after the check above,
					// wake the saver so this task is settled instead of sitting
					// behind a long saveTimeout.
					_ = cache.saver.Flush()
				}
			}
		}()
	}

	return cache
}

func (c *Cache[T, D]) Set(item T) {
	if c == nil || utils.IsNil(item) {
		return
	}
	if item.GetId() <= 0 {
		log.Errorf("dbcache got item without valid id")
		return
	}
	c.resident.Set(item.GetId(), item)
}

// UpdateWhilePending updates a resident item's value without
// clearing pending or incrementing generation. See ResidencyCacheWithKey.
func (c *Cache[T, D]) UpdateWhilePending(id int64, item T) {
	if c == nil || c.resident == nil {
		return
	}
	c.resident.UpdateWhilePending(id, item)
}

func (c *Cache[T, D]) Get(id int64) (T, bool) {
	if c == nil || c.resident == nil {
		return *new(T), false
	}
	return c.resident.Get(id)
}

// GetResident returns a value only if it is still in the resident cache; it
// never triggers a DB load. Save-path relation expansion uses this to avoid
// copying the entire resident map per batch.
func (c *Cache[T, D]) GetResident(id int64) (T, bool) {
	if c == nil || c.resident == nil {
		return *new(T), false
	}
	return c.resident.GetResident(id)
}

// PeekResident reads the resident value without cancelling a queued flush.
func (c *Cache[T, D]) PeekResident(id int64) (T, bool) {
	if c == nil || c.resident == nil {
		return *new(T), false
	}
	return c.resident.PeekResident(id)
}

// HasPendingKey reports whether an explicit persist request already owns the
// resident key. Reading this state leaves the request and its generation intact.
func (c *Cache[T, D]) HasPendingKey(id int64) bool {
	if c == nil || c.resident == nil {
		return false
	}
	core := c.resident.residencyCacheCore
	core.mu.RLock()
	defer core.mu.RUnlock()
	item, ok := core.data[id]
	return ok && item.pending
}

func (c *Cache[T, D]) Delete(id int64) {
	if c == nil || c.resident == nil {
		return
	}
	c.resident.DeleteWithoutSave(id)
}

// DeleteIfSettled evicts a resident value only when no write is in flight.
func (c *Cache[T, D]) DeleteIfSettled(id int64) bool {
	if c == nil || c.resident == nil {
		return false
	}
	return c.resident.DeleteIfSettled(id)
}

func (c *Cache[T, D]) Count() int {
	if c == nil || c.resident == nil {
		return 0
	}
	return c.resident.Count()
}

func (c *Cache[T, D]) Stats() CacheStats {
	if c == nil {
		return CacheStats{}
	}
	stats := CacheStats{}
	if c.resident != nil {
		stats.ResidentCount = c.resident.Count()
	}
	if c.saver != nil {
		stats.Saver = c.saver.Stats()
	}
	return stats
}

func (c *Cache[T, D]) Evict(ids []int64, reason utils.EvictionReason) {
	if c == nil || c.resident == nil || len(ids) == 0 {
		return
	}
	c.resident.QueueKeys(ids, reason)
}

// Flush persists and evicts all currently resident items without closing the
// cache. It is intended for compile-unit boundaries where callers want DB
// backed data durable before moving to the next unit.
func (c *Cache[T, D]) Flush(reason utils.EvictionReason) {
	if c == nil || c.resident == nil {
		return
	}
	keys := c.resident.Keys()
	c.FlushKeys(keys, reason)
}

func (c *Cache[T, D]) FlushKeys(keys []int64, reason utils.EvictionReason) {
	if c == nil || c.resident == nil {
		return
	}
	start := time.Now()

	if len(keys) == 0 {
		if c.saver != nil {
			_ = c.saver.FlushWithDone(c.ctxDone())
		}
		// Track empty flush (drain request)
		c.flushMu.Lock()
		c.flushRequestCount++
		c.flushEnqueueDuration += time.Since(start)
		c.flushMu.Unlock()
		return
	}

	// Track resident before
	residentBefore := c.resident.Count()

	// Queue keys for persistence and collect dedup stats in one pass.
	enqueueCount, dedupSkipped := c.resident.queueKeysWithStats(keys, reason)

	// Save stats before waiting
	savedBefore := int64(0)
	if c.saver != nil {
		savedBefore = int64(c.saver.Stats().BatchItemsTotal)
	}

	ctxDone := c.ctxDone()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		if c.ctxErr() != nil {
			return
		}
		if c.saver != nil {
			_ = c.saver.FlushWithDone(ctxDone)
		}
		if c.resident.PendingCount() == 0 {
			if c.ctxErr() != nil {
				return
			}
			// Calculate saved delta
			savedAfter := int64(0)
			if c.saver != nil {
				savedAfter = int64(c.saver.Stats().BatchItemsTotal)
			}
			savedDelta := savedAfter - savedBefore

			// Reclaim map memory after bulk eviction.
			// Go's map delete() does not shrink the underlying bucket
			// array, so flushing 100K+ keys leaves a large empty map.
			// If more than half the keys were deleted, rebuild the map
			// with a right-sized bucket array to let GC reclaim memory.
			residentAfter := c.resident.Count()
			deleted := residentBefore - residentAfter
			if deleted > 0 && deleted > residentAfter {
				c.resident.ShrinkMap()
			}

			// Track metrics
			c.flushMu.Lock()
			c.flushRequestCount++
			c.flushDedupSkipped += dedupSkipped
			c.flushEnqueueCount += enqueueCount
			c.flushSavedDelta += savedDelta
			c.flushResidentBefore = residentBefore
			c.flushResidentAfter = residentAfter
			c.flushEnqueueDuration += time.Since(start)
			c.flushMu.Unlock()
			return
		}
		select {
		case <-ctxDone:
			return
		case <-ticker.C:
		}
	}
}

func (c *Cache[T, D]) CoolDown(ids []int64, ttl time.Duration) {
	if c == nil || c.resident == nil || len(ids) == 0 || ttl <= 0 {
		return
	}
	c.resident.CoolDownKeys(ids, ttl)
}

func (c *Cache[T, D]) Track(ids []int64) {
	if c == nil || c.resident == nil || len(ids) == 0 {
		return
	}
	c.resident.TrackKeys(ids)
}

func (c *Cache[T, D]) GetAll() map[int64]T {
	if c == nil || c.resident == nil {
		return nil
	}
	return c.resident.GetAll()
}

func (c *Cache[T, D]) ForEach(f func(int64, T) bool) {
	if c == nil || c.resident == nil {
		return
	}
	c.resident.ForEach(f)
}

func (c *Cache[T, D]) Close() error {
	if c == nil {
		return nil
	}
	c.closeOnce.Do(func() {
		c.closeErr = c.closeInternal()
		if err := c.settlementErr.Load(); err != nil {
			c.closeErr = utils.JoinErrors(c.closeErr, *err)
		}
	})
	return c.closeErr
}

func (c *Cache[T, D]) closeInternal() error {
	var closeErr error

	c.closing.Store(true)
	abortTeardown := func() error {
		// Stop and wait for background drains BEFORE clearing resident state so
		// canceled AsyncDrain* callbacks can never observe an emptied map and
		// mistakenly invoke onComplete.
		c.stopAsyncDrains(true, true)
		// Stop eviction tracking before closing marshalPipe so background TTL
		// eviction callbacks cannot race with close(marshalPipe.in).
		if c.resident != nil {
			c.resident.MarkClosed()
			c.resident.DisableSave()
			c.resident.CloseWithoutSave()
		}
		if c.stopCancelFlush != nil {
			c.stopCancelFlush()
		}
		if c.cancel != nil {
			c.cancel()
		}
		if c.marshalPipe != nil {
			c.marshalPipe.Close()
		}
		c.wg.Wait()
		if c.saver != nil {
			_ = c.saver.Close()
		}
		if c.transportCancel != nil {
			c.transportCancel()
		}
		if c.resident != nil {
			c.resident.Wait()
		}
		if c.saver != nil && c.saver.recordedErr() != nil {
			return c.saver.recordedErr()
		}
		return c.ctxErr()
	}

	if (c.saver != nil && c.saver.failed.Load()) || c.ctxErr() != nil {
		return abortTeardown()
	}

	// Forbid new async drain registrations without waiting yet: an existing
	// AsyncDrain* may be waiting for a partial tail batch still sitting in the
	// saver buffer until drainResidentForClose flushes it.
	c.stopAsyncDrains(false, false)
	if c.resident != nil {
		c.drainResidentForClose()
	}
	if (c.saver != nil && c.saver.failed.Load()) || c.ctxErr() != nil {
		return abortTeardown()
	}
	// Normal close must let already-registered completion callbacks observe the
	// final drained resident state before the resident map is closed/cleared.
	c.waitAsyncDrains()
	if c.resident != nil {
		c.resident.MarkClosed()
		c.resident.DisableSave()
	}

	if c.marshalPipe != nil {
		c.marshalPipe.Close()
		closeErr = utils.JoinErrors(closeErr, c.marshalPipe.Error())
	}
	c.wg.Wait()
	if c.saver != nil {
		closeErr = utils.JoinErrors(closeErr, c.saver.Close())
	}
	if c.transportCancel != nil {
		c.transportCancel()
	}
	remaining := 0
	if c.resident != nil {
		c.resident.Wait()
		remaining = c.resident.Count()
		c.resident.CloseWithoutSave()
	}
	if c.stopCancelFlush != nil {
		c.stopCancelFlush()
	}
	if c.cancel != nil {
		c.cancel()
	}
	if remaining > 0 {
		closeErr = utils.JoinErrors(closeErr, utils.Errorf("dbcache: %d resident items were not persisted on close", remaining))
	}
	return closeErr
}

func (c *Cache[T, D]) IsClosed() bool {
	if c == nil {
		return false
	}
	if c.closing.Load() {
		return true
	}
	return c.resident != nil && c.resident.IsClosed()
}

func (c *Cache[T, D]) drainResidentForClose() {
	if c == nil || c.resident == nil {
		return
	}
	const maxPasses = 8
	for pass := 0; pass < maxPasses; pass++ {
		if c.ctxErr() != nil {
			return
		}
		remaining := c.resident.Count()
		pending := c.resident.PendingCount()
		if remaining == 0 && pending == 0 {
			return
		}
		log.Infof("[dbcache-close] pass %d/%d: resident=%d items remaining", pass+1, maxPasses, remaining)
		c.Flush(utils.EvictionReasonDeleted)
		after := c.resident.Count()
		afterPending := c.resident.PendingCount()
		log.Infof("[dbcache-close] pass %d/%d: after flush resident=%d items remaining (evicted=%d)", pass+1, maxPasses, after, remaining-after)
		if c.ctxErr() != nil {
			return
		}
		if c.marshalPipe != nil && c.marshalPipe.Error() != nil {
			return
		}
		if c.saver != nil && c.saver.failed.Load() {
			return
		}
		if after == 0 && afterPending == 0 {
			return
		}
	}
	log.Warnf("[dbcache-close] maxPasses=%d exhausted, %d items still resident", maxPasses, c.resident.Count())
}

func (c *Cache[T, D]) enqueueCloseRequests() {
	if c == nil || c.resident == nil {
		return
	}
	keys := c.resident.Keys()
	if len(keys) == 0 {
		return
	}
	if c.marshalPipe == nil {
		c.resident.QueueKeys(keys, utils.EvictionReasonDeleted)
		return
	}

	limit := len(keys)
	if c.persistLimit > 0 && int(c.persistLimit) < limit {
		limit = int(c.persistLimit)
	}
	if limit <= 0 {
		limit = len(keys)
	}
	if c.persistLimit <= 0 || len(keys) <= limit {
		c.resident.QueueKeys(keys, utils.EvictionReasonDeleted)
		return
	}
	lowWatermark := limit / 2
	if lowWatermark <= 0 {
		lowWatermark = 1
	}

	for start := 0; start < len(keys); start += limit {
		end := start + limit
		if end > len(keys) {
			end = len(keys)
		}
		c.resident.QueueKeys(keys[start:end], utils.EvictionReasonDeleted)
		if end < len(keys) {
			c.waitPendingBelow(int64(lowWatermark))
		}
	}
}

func (c *Cache[T, D]) waitPendingBelow(limit int64) {
	if c == nil || c.resident == nil || limit <= 0 {
		return
	}
	for c.resident.PendingCount() > limit {
		if c.sleepOrCancel(5*time.Millisecond) != nil {
			return
		}
	}
}

func resolvePersistLimit(maxEntries, saveSize, override int) int {
	if override > 0 {
		return override
	}
	if maxEntries <= 0 && saveSize <= 0 {
		return 0
	}
	limit := maxEntries
	if limit <= 0 {
		limit = saveSize * 4
	}
	minLimit := saveSize * 4
	if minLimit > limit {
		limit = minLimit
	}
	if limit <= 0 {
		limit = saveSize
	}
	return max(limit, 512)
}

func (c *Cache[T, D]) CloseWithoutSave() {
	if c == nil {
		return
	}
	// Both close modes share one lifecycle. The first caller chooses whether
	// to drain residents; every later caller waits for that close to finish.
	c.closeOnce.Do(func() {
		c.closeErr = c.closeWithoutSaveInternal()
	})
}

func (c *Cache[T, D]) closeWithoutSaveInternal() error {
	var closeErr error
	c.closing.Store(true)
	// This path is only safe after the caller has persisted what it needs, but
	// cancel any still-running observation so it cannot outlive the cache.
	c.stopAsyncDrains(true, true)
	if c.resident != nil {
		c.resident.CloseWithoutSave()
	}
	if c.stopCancelFlush != nil {
		c.stopCancelFlush()
	}
	if c.cancel != nil {
		c.cancel()
	}
	if c.marshalPipe != nil {
		c.marshalPipe.Close()
		closeErr = utils.JoinErrors(closeErr, c.marshalPipe.Error())
	}
	c.wg.Wait()
	if c.saver != nil {
		closeErr = utils.JoinErrors(closeErr, c.saver.Close())
	}
	if c.transportCancel != nil {
		c.transportCancel()
	}
	return closeErr
}

func (c *Cache[T, D]) EnableSave() {
	if c == nil || c.resident == nil {
		return
	}
	if c.saver.Failed() {
		return
	}
	c.resident.EnableSave()
	if c.saver.Failed() {
		c.resident.DisableSave()
	}
}

func (c *Cache[T, D]) DisableSave() {
	if c == nil || c.resident == nil {
		return
	}
	c.resident.DisableSave()
}

func (c *Cache[T, D]) IsSaveDisabled() bool {
	if c == nil || c.resident == nil {
		return false
	}
	return c.resident.IsSaveDisabled()
}

// Catch callback panics inside the settlement boundary. Recovering only
// in the outer worker would strand its current requests and marshal slots.
func invokeMarshal[T MemoryItem, D any](marshal MarshalFunc[T, D], value T, reason utils.EvictionReason) (data D, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("dbcache marshal panic: %v", r)
		}
	}()
	return marshal(value, reason)
}

func invokeSave[D any](save SaveFunc[D], items []D) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("dbcache batch save panic: %v", r)
		}
	}()
	return save(items)
}

func (c *Cache[T, D]) handleSaveBatch(tasks []*saveTask[D], save SaveFunc[D]) error {
	if c == nil || c.resident == nil {
		return nil
	}

	saveTasks := make([]*saveTask[D], 0, len(tasks))
	saveData := make([]D, 0, len(tasks))

	for _, task := range tasks {
		if task == nil {
			continue
		}
		if utils.IsNil(task.data) {
			c.resident.FinishPersist(task.request.key, task.request.generation, true)
			c.settle(task.request.key, task.request.generation, PersistSuccess)
			continue
		}
		saveTasks = append(saveTasks, task)
		saveData = append(saveData, task.data)
	}

	if len(saveTasks) == 0 {
		return nil
	}
	// Once the saver has failed, later batches must still be settled (the
	// resident persist WaitGroup was incremented when they were enqueued),
	// but they must not re-enter the real save callback. The marshal worker
	// also settles tasks after failure, so removing these entries here would
	// leave persistWG with unmatched Adds and Barrier/FlushKeys would hang.
	if c.ctxErr() != nil || (c.saver != nil && c.saver.failed.Load()) {
		cb := c.getSettlementCallback()
		for _, task := range saveTasks {
			c.resident.FinishPersist(task.request.key, task.request.generation, false)
			if cb != nil {
				cb(task.request.key, task.request.generation, PersistFailed)
			}
		}
		return nil
	}
	if save == nil {
		for _, task := range saveTasks {
			c.resident.FinishPersist(task.request.key, task.request.generation, false)
			c.settle(task.request.key, task.request.generation, PersistFailed)
		}
		return nil
	}

	if err := invokeSave(save, saveData); err != nil {
		// This saver never retries a failed write. Stop automatic eviction before
		// returning failed entries to residency or a short TTL can requeue them
		// forever. Already accepted requests must still settle exactly once.
		c.saver.recordErr(err)
		c.saver.failed.Store(true)
		c.resident.DisableSave()
		log.Errorf("dbcache save failed: %v", err)
		cb := c.getSettlementCallback()
		for _, task := range saveTasks {
			c.resident.FinishPersist(task.request.key, task.request.generation, false)
			if cb != nil {
				cb(task.request.key, task.request.generation, PersistFailed)
			}
		}
		return err
	}
	reqs := make([]PersistRequest[int64], len(saveTasks))
	for i, task := range saveTasks {
		reqs[i] = PersistRequest[int64]{
			Key:        task.request.key,
			Generation: task.request.generation,
			Reason:     task.request.reason,
		}
	}
	c.resident.finishPersistBatchSuccess(reqs)
	if cb := c.getSettlementCallback(); cb != nil {
		for _, req := range reqs {
			cb(req.Key, req.Generation, PersistSuccess)
		}
	}
	return nil
}

// FlushStats is a per-flush observability snapshot. Currently a stub
// with zero values — will be populated by the async persist pipeline.
// This is a minimal test hook, not production observability.
type FlushStats struct {
	FlushRequestCount    int64
	DedupSkipped         int64
	EnqueueCount         int64
	SavedDelta           int64
	ResidentBefore       int
	ResidentAfter        int
	EnqueueDuration      time.Duration
	BackpressureDuration time.Duration
}

// FlushKeysStats returns flush observability metrics accumulated since
// cache creation. This is a minimal test hook; the async persist pipeline
// will replace this with per-flush structured stats.
func (c *Cache[T, D]) FlushKeysStats() FlushStats {
	c.flushMu.Lock()
	defer c.flushMu.Unlock()
	return FlushStats{
		FlushRequestCount:    c.flushRequestCount,
		DedupSkipped:         c.flushDedupSkipped,
		EnqueueCount:         c.flushEnqueueCount,
		SavedDelta:           c.flushSavedDelta,
		ResidentBefore:       c.flushResidentBefore,
		ResidentAfter:        c.flushResidentAfter,
		EnqueueDuration:      c.flushEnqueueDuration,
		BackpressureDuration: c.flushBackpressureDuration,
	}
}

// MarkDirtyForTest marks keys as pending without waiting for the writer.
// This is a test-only method to verify dedup tracking. It does NOT block.
func (c *Cache[T, D]) MarkDirtyForTest(keys []int64, reason utils.EvictionReason) {
	if c == nil || c.resident == nil || len(keys) == 0 {
		return
	}

	// Queue keys (non-blocking — MarkPending + enqueue) and collect dedup stats in one pass.
	enqueueCount, dedupSkipped := c.resident.queueKeysWithStats(keys, reason)

	c.flushMu.Lock()
	c.flushRequestCount++
	c.flushDedupSkipped += dedupSkipped
	c.flushEnqueueCount += enqueueCount
	c.flushMu.Unlock()
}

// MarkDirty marks keys as dirty for asynchronous persistence without blocking.
// The compile thread calls this and immediately continues — the writer goroutine
// handles serialization + DB writes in the background. Same keys already pending
// are deduped (generation/dirty bit). When the queue depth exceeds the backpressure
// threshold, MarkDirty blocks until the writer catches up.
//
// This is the non-blocking replacement for FlushKeys in the compile hot path.
func (c *Cache[T, D]) MarkDirty(keys []int64, reason utils.EvictionReason) {
	if c == nil || c.resident == nil || len(keys) == 0 {
		return
	}
	start := time.Now()

	// Backpressure: if too many items pending, wait for writer to catch up.
	// Do NOT call saver.Flush() here — it would block the compile thread.
	// Just poll until pending drops below the limit.
	backpressureStart := time.Now()
	if c.persistLimit > 0 && !c.finalDraining.Load() {
		for c.resident.PendingCount() > c.persistLimit && !c.closing.Load() {
			if c.sleepOrCancel(time.Millisecond) != nil {
				return
			}
		}
	}
	backpressureDuration := time.Since(backpressureStart)

	// Queue keys for persistence (non-blocking — MarkPending + enqueue) in one pass.
	enqueueCount, dedupSkipped := c.resident.queueKeysWithStats(keys, reason)

	// Track metrics
	c.flushMu.Lock()
	c.flushRequestCount++
	c.flushDedupSkipped += dedupSkipped
	c.flushEnqueueCount += enqueueCount
	c.flushResidentBefore = c.resident.Count()
	c.flushEnqueueDuration += time.Since(start)
	c.flushBackpressureDuration += backpressureDuration
	c.flushMu.Unlock()
}

// MarkDirtyAsync marks keys as dirty for asynchronous persistence without
// blocking. Unlike MarkDirty it has NO persistLimit backpressure loop — the
// compile thread enqueues keys and returns immediately. The saver goroutine
// drains the pipeline in the background and evicts each saved entry via
// FinishPersist -> delete(c.data, key). Used by mid-compile flush so
// serialization + DB writes never block compilation.
func (c *Cache[T, D]) registerAsyncDrain() bool {
	if c == nil {
		return false
	}
	c.asyncDrainMu.Lock()
	defer c.asyncDrainMu.Unlock()
	if c.asyncDrainClosed || c.closing.Load() {
		return false
	}
	if c.asyncDrainCancel == nil {
		c.asyncDrainCancel = make(chan struct{})
	}
	c.asyncDrainWG.Add(1)
	return true
}

func (c *Cache[T, D]) stopAsyncDrains(cancel bool, wait bool) {
	if c == nil {
		return
	}
	c.asyncDrainMu.Lock()
	c.asyncDrainClosed = true
	if cancel && c.asyncDrainCancel != nil {
		c.asyncDrainCancelOnce.Do(func() {
			close(c.asyncDrainCancel)
		})
	}
	c.asyncDrainMu.Unlock()
	if wait {
		c.asyncDrainWG.Wait()
	}
}

func (c *Cache[T, D]) waitAsyncDrains() {
	if c == nil {
		return
	}
	c.asyncDrainWG.Wait()
}

// AsyncDrainAndShrink waits for all currently pending persistence to
// complete, then shrinks the resident map to reclaim memory. It runs in a
// background goroutine so compilation is never blocked. The optional callback
// is invoked only after persistence, eviction, and map shrinking complete;
// callers can use it to publish a truthful post-flush observation.
func (c *Cache[T, D]) AsyncDrainAndShrink(onComplete ...func()) {
	if c == nil || c.resident == nil || !c.registerAsyncDrain() {
		return
	}
	var callback func()
	if len(onComplete) > 0 {
		callback = onComplete[0]
	}
	c.asyncDrainMu.Lock()
	cancel := c.asyncDrainCancel
	c.asyncDrainMu.Unlock()
	go func() {
		defer c.asyncDrainWG.Done()
		// Wait for all pending saves to complete (evict via FinishPersist).
		if !c.resident.waitWithCancel2(cancel, c.ctxDone()) {
			return
		}
		// Reclaim map memory after bulk eviction.
		c.resident.ShrinkMap()
		if callback != nil {
			callback()
		}
	}()
}

// AsyncDrainKeysAndShrink is the batch-scoped variant of AsyncDrainAndShrink:
// it waits only for the supplied keys to settle (persist/reject/remove), then
// shrinks the resident map and runs the callback. Mid-compile flushes use this
// so a later unit's flush cannot delay the previous unit's memory reclamation
// or its post-flush observability callback.
func (c *Cache[T, D]) AsyncDrainKeysAndShrink(keys []int64, onComplete ...func()) {
	if c == nil || c.resident == nil || len(keys) == 0 || !c.registerAsyncDrain() {
		return
	}
	var callback func()
	if len(onComplete) > 0 {
		callback = onComplete[0]
	}
	c.asyncDrainMu.Lock()
	cancel := c.asyncDrainCancel
	c.asyncDrainMu.Unlock()
	go func() {
		defer c.asyncDrainWG.Done()
		if !c.resident.waitForKeysWithCancel2(keys, cancel, c.ctxDone()) {
			return
		}
		c.resident.ShrinkMap()
		if callback != nil {
			callback()
		}
	}()
}

func (c *Cache[T, D]) MarkDirtyAsync(keys []int64, reason utils.EvictionReason) {
	if c == nil || c.resident == nil || len(keys) == 0 {
		return
	}
	start := time.Now()
	c.persistLimitBypass.Store(true)

	// Queue keys (non-blocking — MarkPending + enqueue) and collect dedup stats in one pass.
	enqueueCount, dedupSkipped := c.resident.queueKeysWithStats(keys, reason)

	c.flushMu.Lock()
	c.flushRequestCount++
	c.flushDedupSkipped += dedupSkipped
	c.flushEnqueueCount += enqueueCount
	c.flushResidentBefore = c.resident.Count()
	c.flushEnqueueDuration += time.Since(start)
	c.flushMu.Unlock()
}

var barrierSlowLogInterval = 30 * time.Second

func (c *Cache[T, D]) ctxDone() <-chan struct{} {
	if c == nil || c.ctx == nil {
		return nil
	}
	return c.ctx.Done()
}

func (c *Cache[T, D]) ctxErr() error {
	if c == nil || c.ctx == nil {
		return nil
	}
	return c.ctx.Err()
}

func (c *Cache[T, D]) sleepOrCancel(d time.Duration) error {
	if err := c.ctxErr(); err != nil {
		return err
	}
	timer := time.NewTimer(d)
	defer func() {
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
	}()
	select {
	case <-c.ctxDone():
		return c.ctxErr()
	case <-timer.C:
		return nil
	}
}

// Barrier waits for all pending persistence operations to complete.
// This is the synchronous wait point used by SaveToDatabase (final barrier)
// and other close/checkpoint operations. Returns the first write error if any,
// or the cache context error if canceled while pending work remains.
//
// Barrier does NOT flush resident items — it only waits for items already
// enqueued via MarkDirty to be persisted. Use Flush for full flush.
func (c *Cache[T, D]) Barrier() error {
	if c == nil || c.resident == nil {
		return nil
	}

	// A marshal request becomes a persistWG entry before it reaches the saver.
	// Draining the saver only after resident.Wait creates a cycle for a partial
	// batch: the wait needs FinishPersist, while FinishPersist needs a saver
	// flush. Keep flushing until all currently pending requests settle; this
	// also covers requests that cross marshalPipe just after an earlier flush.
	// A recorded save error must not shortcut this drain: batches already in
	// the saver buffer (and requests still crossing the marshal pipe) settle
	// as PersistFailed without re-entering the save callback, so Barrier can
	// wait for every pending request and still return the error to the caller.
	var firstErr error
	if c.saver != nil {
		const (
			initialWait = time.Millisecond
			maxWait     = 50 * time.Millisecond
		)
		wait := initialWait
		waitStart := time.Now()
		lastLog := waitStart
		lastPending := c.resident.PendingCount()
		for pending := lastPending; pending > 0; pending = c.resident.PendingCount() {
			if err := c.ctxErr(); err != nil {
				if firstErr != nil {
					return firstErr
				}
				return err
			}
			if err := c.saver.FlushWithDone(c.ctxDone()); err != nil && firstErr == nil {
				firstErr = err
			}
			pending = c.resident.PendingCount()
			if pending == 0 {
				break
			}
			if pending < lastPending {
				wait = initialWait
			} else if wait < maxWait {
				wait = min(wait*2, maxWait)
			}
			lastPending = pending
			if barrierSlowLogInterval > 0 {
				if now := time.Now(); now.Sub(lastLog) >= barrierSlowLogInterval {
					lastLog = now
					log.Warnf("dbcache barrier waiting %s: pending=%d resident=%d saver{%s}",
						now.Sub(waitStart).Round(time.Second), pending, c.resident.Count(), c.saver.Stats())
				}
			}
			if err := c.sleepOrCancel(wait); err != nil {
				if firstErr != nil {
					return firstErr
				}
				return err
			}
		}
	}

	if err := c.ctxErr(); err != nil {
		if firstErr != nil {
			return firstErr
		}
		return err
	}

	// Preserve the WaitGroup boundary after observing pendingCount == 0.
	// Because in-flight channel items are drained and settled even when ctx is
	// canceled, only enter the final WaitGroup join when ctx is still active.
	if !c.resident.waitWithCancel2(c.ctxDone(), nil) {
		if firstErr != nil {
			return firstErr
		}
		return c.ctxErr()
	}
	if err := c.ctxErr(); err != nil {
		if firstErr != nil {
			return firstErr
		}
		return err
	}
	c.waitAsyncDrains()

	// FinishPersist releases pendingCount before the saver callback returns.
	// Join the last callback even if an earlier flush already reported failure.
	var saveErr error
	if c.saver != nil {
		saveErr = c.saver.FlushWithDone(c.ctxDone())
	}
	if firstErr != nil {
		return firstErr
	}
	if c.marshalPipe != nil {
		if err := c.marshalPipe.Error(); err != nil {
			return err
		}
		if err := c.marshalErr.Load(); err != nil {
			return *err
		}
	}
	if saveErr == nil {
		if err := c.settlementErr.Load(); err != nil {
			return *err
		}
	}
	return saveErr
}

// BeginFinalDrain transitions the cache into final-draining mode.
// After this call, enqueuePersist bypasses the persistLimit backpressure
// check, and MarkDirty's backpressure loop is skipped. This ensures that
// all remaining resident items can be enqueued for persistence without
// PersistRejected during SaveToDatabase/final close.
//
// This does NOT disable persistLimit globally — compile-time MarkDirty
// calls before BeginFinalDrain still respect the limit. Only the final
// drain phase is exempt.
//
// Caller must call this before the final flush/Barrier sequence in the
// close path. It is idempotent.
func (c *Cache[T, D]) BeginFinalDrain() {
	if c == nil {
		return
	}
	c.finalDraining.Store(true)
}

// IsFinalDraining returns true if BeginFinalDrain has been called.
func (c *Cache[T, D]) IsFinalDraining() bool {
	if c == nil {
		return false
	}
	return c.finalDraining.Load()
}
