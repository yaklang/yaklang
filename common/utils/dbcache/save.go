package dbcache

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/chanx"
)

// Save provides a way to collect items and save them in batches using a background goroutine.
// It buffers items and periodically passes them to a save function for processing.
//
// Errors returned by the save callback are accumulated and surfaced via Close/Flush.
// The saver records only the first error (set-once semantics); subsequent errors are
// logged but do not overwrite the recorded one. This ensures that a batch write failure
// (e.g. PG rejects a value, connection drop) is not silently swallowed — callers can
// check the return value of Close/Flush and abort the overall operation.
type Save[T any] struct {
	saveToDB func([]T) error // Function to save items to the database

	buffer *chanx.UnlimitedChan[T] // Channel for buffering items
	flush  chan flushRequest

	config *config

	wg      *sync.WaitGroup
	saveWG  *sync.WaitGroup
	done    chan struct{}
	saveSem chan struct{}
	ctx     context.Context    // Context for cancellation
	cancel  context.CancelFunc // Function to cancel the context

	metrics saveMetrics

	// firstErr holds the first error returned by a save callback. Set-once via
	// CompareAndSwap; subsequent errors are logged but not stored. Read by
	// Close/Flush to report failures to the caller.
	firstErr atomic.Pointer[error]

	// failed is set to true after the first save error. It does not stop
	// already-queued batches from reaching saveToDB: Cache.handleSaveBatch
	// uses it to settle those requests without re-entering the save callback,
	// so every pending persist still settles exactly once.
	failed    atomic.Bool
	discard   atomic.Bool
	closeOnce sync.Once
	queued    atomic.Int64
}

// SaveStats is a compact debug snapshot of the async saver state.
type SaveStats struct {
	Pending           int64
	MaxPending        int64
	BatchCount        uint64
	BatchItemsTotal   uint64
	MaxBatchSize      int64
	EnqueueBlockTotal time.Duration
	MaxEnqueueBlock   time.Duration
	SaveTimeTotal     time.Duration
	MaxSaveTime       time.Duration
	// Dropped counts items accepted by Save that never reached a batch because
	// the saver context had ended. Pending excludes them, so Dropped explains a
	// Pending that fell back to zero after cancellation.
	Dropped int64
	// DropLogEvents counts the rate-limited drop log lines. It is bounded by the
	// log interval, never by the number of dropped items.
	DropLogEvents int64
}

func (s SaveStats) AvgBatchSize() float64 {
	if s.BatchCount == 0 {
		return 0
	}
	return float64(s.BatchItemsTotal) / float64(s.BatchCount)
}

func (s SaveStats) String() string {
	return fmt.Sprintf(
		"pending=%d pending_max=%d batch_count=%d avg_batch=%.2f max_batch=%d dropped=%d drop_logs=%d enqueue_block_total=%s enqueue_block_max=%s save_loop_time=%s save_loop_max=%s",
		s.Pending,
		s.MaxPending,
		s.BatchCount,
		s.AvgBatchSize(),
		s.MaxBatchSize,
		s.Dropped,
		s.DropLogEvents,
		s.EnqueueBlockTotal,
		s.MaxEnqueueBlock,
		s.SaveTimeTotal,
		s.MaxSaveTime,
	)
}

type saveMetrics struct {
	pending           atomic.Int64
	maxPending        atomic.Int64
	batchCount        atomic.Uint64
	batchItemsTotal   atomic.Uint64
	maxBatchSize      atomic.Int64
	enqueueBlockTotal atomic.Int64
	maxEnqueueBlock   atomic.Int64
	saveTimeTotal     atomic.Int64
	maxSaveTime       atomic.Int64

	dropped         atomic.Int64
	dropLogEvents   atomic.Int64
	dropLogMark     atomic.Int64
	lastDropLogNano atomic.Int64
}

// dropLogInterval bounds the drop log rate. A closed saver can reject millions
// of items; one line per second keeps the total visible without flooding.
var dropLogInterval = time.Second

// recordDrop counts an item that will never be persisted. Pending is not
// touched: an item rejected before it entered the buffer was never counted
// there.
func (m *saveMetrics) recordDrop(count int64) {
	if count > 0 {
		m.dropped.Add(count)
	}
}

// settleDropped counts items that already passed recordEnqueue, so Pending
// counted them, but will never reach a batch. Pending is clamped at zero
// because a batch can settle the same item concurrently.
func (m *saveMetrics) settleDropped(count int64) {
	if count <= 0 {
		return
	}
	m.dropped.Add(count)
	for {
		pending := m.pending.Load()
		if pending <= 0 {
			return
		}
		delta := count
		if delta > pending {
			delta = pending
		}
		if m.pending.CompareAndSwap(pending, pending-delta) {
			return
		}
	}
}

// beginDropLogWindow admits one drop log per interval and reports how many
// items were dropped since the previously admitted line.
func (m *saveMetrics) beginDropLogWindow(nowNano int64) (int64, bool) {
	last := m.lastDropLogNano.Load()
	if last != 0 && nowNano-last < int64(dropLogInterval) {
		return 0, false
	}
	if !m.lastDropLogNano.CompareAndSwap(last, nowNano) {
		return 0, false
	}
	total := m.dropped.Load()
	mark := m.dropLogMark.Load()
	m.dropLogMark.Store(total)
	m.dropLogEvents.Add(1)
	delta := total - mark
	if delta < 0 {
		delta = total
	}
	return delta, true
}

func (m *saveMetrics) recordEnqueue(blockCost time.Duration) {
	pending := m.pending.Add(1)
	setAtomicMaxIfGreater(&m.maxPending, pending)
	if blockCost > 0 {
		m.enqueueBlockTotal.Add(int64(blockCost))
		setAtomicMaxIfGreater(&m.maxEnqueueBlock, int64(blockCost))
	}
}

func (m *saveMetrics) recordBatch(size int, saveCost time.Duration) {
	if size <= 0 {
		return
	}
	m.pending.Add(-int64(size))
	m.batchCount.Add(1)
	m.batchItemsTotal.Add(uint64(size))
	setAtomicMaxIfGreater(&m.maxBatchSize, int64(size))
	if saveCost > 0 {
		m.saveTimeTotal.Add(int64(saveCost))
		setAtomicMaxIfGreater(&m.maxSaveTime, int64(saveCost))
	}
}

func (m *saveMetrics) snapshot() SaveStats {
	return SaveStats{
		Pending:           m.pending.Load(),
		MaxPending:        m.maxPending.Load(),
		BatchCount:        m.batchCount.Load(),
		BatchItemsTotal:   m.batchItemsTotal.Load(),
		MaxBatchSize:      m.maxBatchSize.Load(),
		EnqueueBlockTotal: time.Duration(m.enqueueBlockTotal.Load()),
		MaxEnqueueBlock:   time.Duration(m.maxEnqueueBlock.Load()),
		SaveTimeTotal:     time.Duration(m.saveTimeTotal.Load()),
		MaxSaveTime:       time.Duration(m.maxSaveTime.Load()),
		Dropped:           m.dropped.Load(),
		DropLogEvents:     m.dropLogEvents.Load(),
	}
}

// setAtomicMaxIfGreater updates the atomic counter only when the new value is
// larger than the current one.
func setAtomicMaxIfGreater(target *atomic.Int64, value int64) {
	for {
		current := target.Load()
		if value <= current {
			return
		}
		if target.CompareAndSwap(current, value) {
			return
		}
	}
}

func resetTimer(timer *time.Timer, duration time.Duration) {
	if !timer.Stop() {
		select {
		case <-timer.C:
		default:
		}
	}
	timer.Reset(duration)
}

// flushRequest asks the saver goroutine to synchronously drain buffered items;
// errCh is buffered (cap 1) so the saver goroutine can always deliver the final
// recorded error without racing if the caller stops waiting on context cancel.
type flushRequest struct {
	errCh chan error
}

// NewSave creates a new Saver with the specified buffer size and save function.
// It starts a background goroutine to process items from the buffer.
// The saveToDB callback must return an error if the batch write fails; this
// error is accumulated and surfaced via Close/Flush.
func NewSave[T any](
	saveToDB func([]T) error,
	opt ...Option,
) *Save[T] {
	cfg := NewConfig(opt...)
	return NewSaveWithConfig(saveToDB, cfg)
}

func NewSaveWithConfig[T any](
	saveToDB func([]T) error,
	cfg *config,
) *Save[T] {
	if utils.IsNil(saveToDB) {
		return nil
	}
	ctx, cancel := context.WithCancel(cfg.ctx)
	s := &Save[T]{
		saveToDB: saveToDB,
		buffer:   chanx.NewUnlimitedChan[T](ctx, cfg.bufferSize),
		flush:    make(chan flushRequest),
		ctx:      ctx,
		cancel:   cancel,
		done:     make(chan struct{}),
		config:   cfg,
		wg:       &sync.WaitGroup{},
		saveWG:   &sync.WaitGroup{},
	}
	if cfg.saveParallelism > 1 {
		s.saveSem = make(chan struct{}, cfg.saveParallelism)
	}

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.processBuffer()
	}()

	return s
}

// const SaveSize = 2000
// const SaveTime = 1 * time.Second

// processBuffer runs in a background goroutine and periodically processes items from the buffer.
func (s *Save[T]) processBuffer() {
	defer close(s.done)
	saveTime := s.config.saveTimeout
	timer := time.NewTimer(saveTime)
	defer timer.Stop()

	save := func(ts []T) {
		if len(ts) == 0 {
			return
		}
		s.dispatchSave(ts)
	}

	currentSaveSize := s.config.saveSize
	items := make([]T, 0, currentSaveSize)
	byteBudget := s.config.saveByteBudget
	sizeOf := s.config.saveByteSize
	if byteBudget <= 0 || sizeOf == nil {
		byteBudget = 0
		sizeOf = nil
	}
	bytes := 0
	saveSize := s.config.saveSize
	clearBatch := func() {
		if len(items) > 0 {
			items = make([]T, 0, currentSaveSize)
		}
		bytes = 0
	}
	itemBytes := func(item T) int {
		if sizeOf == nil {
			return 1
		}
		n := sizeOf(any(item))
		if n < 1 {
			return 1
		}
		return n
	}
	appendItem := func(item T) {
		n := itemBytes(item)
		if byteBudget > 0 && len(items) > 0 && bytes+n > byteBudget {
			save(items)
			currentSaveSize = saveSize
			clearBatch()
		}
		items = append(items, item)
		bytes += n
		if len(items) >= currentSaveSize || (byteBudget > 0 && bytes >= byteBudget) {
			save(items)
			// Stay at the configured size. Growing the batch (x5/x10) turned one
			// SQLite transaction into 1e5 rows and held the write lock longer than
			// busy_timeout, so the index flush failed with "database is locked".
			currentSaveSize = saveSize
			clearBatch()
			resetTimer(timer, saveTime)
		}
	}
	for {
		select {
		case <-s.ctx.Done():
			if !s.discard.Load() {
				save(items)
			}
			return
		case req := <-s.flush:
			// Synchronous flush: save the current batch, then drain
			// everything still buffered before acking. Callers MUST NOT
			// call Save concurrently with Flush.
			save(items)
			clearBatch()
			drained := false
			for !drained && s.queued.Load() > 0 {
				select {
				case item, ok := <-s.buffer.OutputChannel():
					if !ok {
						drained = true
						break
					}
					s.queued.Add(-1)
					appendItem(item)
				case <-s.ctx.Done():
					if !s.discard.Load() {
						save(items)
					}
					req.errCh <- s.recordedErr()
					return
				}
			}
			save(items)
			clearBatch()
			resetTimer(timer, saveTime)
			s.saveWG.Wait()
			req.errCh <- s.recordedErr()
		case item, ok := <-s.buffer.OutputChannel():
			if !ok {
				if !s.discard.Load() {
					save(items)
				}
				return
			}
			s.queued.Add(-1)
			if s.discard.Load() {
				continue
			}
			appendItem(item)
		case <-timer.C:
			// Time's up, save whatever we have
			save(items)
			clearBatch()
			resetTimer(timer, saveTime)
		}
	}
}

// Save adds an item to the buffer for saving.
// It will be processed by the background goroutine.
func (s *Save[T]) Save(item T) {
	_ = s.SaveWithResult(item)
}

// SaveWithResult enqueues item for batched persistence and reports whether the
// saver accepted it. It returns false when the saver has been closed or its
// context was canceled before enqueue completed.
func (s *Save[T]) SaveWithResult(item T) bool {
	if utils.IsNil(item) {
		return true
	}
	// Reject items for a closed saver before touching the buffer. Close closes
	// the input channel; checking the context first makes the drop path
	// deterministic instead of leaving it to a random select between a free
	// slot and a cancelled context.
	select {
	case <-s.ctx.Done():
		s.dropItem()
		return false
	default:
	}
	start := time.Now()
	if maxQ := s.config.maxQueued; maxQ > 0 && !s.failed.Load() && s.queued.Load() >= maxQ {
		lowWater := maxQ / 2
		ticker := time.NewTicker(2 * time.Millisecond)
		for s.queued.Load() > lowWater && !s.failed.Load() {
			select {
			case <-s.ctx.Done():
				ticker.Stop()
				s.dropItem()
				return false
			case <-s.done:
				ticker.Stop()
				s.dropItem()
				return false
			case <-ticker.C:
			}
		}
		ticker.Stop()
	}
	s.queued.Add(1)
	if !s.buffer.FeedWithDone(item, s.ctx.Done()) {
		s.queued.Add(-1)
		// A producer outlived its saver. Report the dropped row.
		s.dropItem()
		return false
	}
	blockCost := time.Since(start)
	s.metrics.recordEnqueue(blockCost)
	if blockCost > time.Second {
		log.Errorf("dbcache save blocked %s: item(%v) cost:%v",
			s.config.name, item, blockCost,
		)
	}
	return true
}

// dropItem counts one rejected item and logs at most once per
// dropLogInterval. Without the rate limit a cancelled saver logs one line per
// doomed item, which on a large scan is millions of lines.
func (s *Save[T]) dropItem() {
	s.metrics.recordDrop(1)
	dropped, ok := s.metrics.beginDropLogWindow(time.Now().UnixNano())
	if !ok {
		return
	}
	log.Errorf("dbcache save dropped %d items (%s): saver context done, dropped_total=%d buf=%d queued=%d",
		dropped, s.config.name, s.metrics.dropped.Load(), s.buffer.BufLen(), s.queued.Load())
}

// Flush synchronously persists all items queued so far and returns once they
// have been handed to the save function. The caller MUST NOT call Save
// concurrently with Flush. Flush is safe to call after Close returns (it is a
// no-op once the context is cancelled). It returns the first error recorded by
// any save callback, or nil if all batches succeeded.
func (s *Save[T]) Flush() error {
	return s.FlushWithDone(nil)
}

// FlushWithDone is Flush bounded by an optional done channel. When done is
// closed before the flush finishes, FlushWithDone returns immediately with any
// error already recorded by the saver.
func (s *Save[T]) FlushWithDone(done <-chan struct{}) error {
	if s == nil {
		return nil
	}
	select {
	case <-done:
		return s.recordedErr()
	case <-s.ctx.Done():
		return s.recordedErr()
	default:
	}
	req := flushRequest{errCh: make(chan error, 1)}
	select {
	case s.flush <- req:
		select {
		case err := <-req.errCh:
			return err
		case <-done:
			return s.recordedErr()
		case <-s.ctx.Done():
			return s.recordedErr()
		}
	case <-done:
		return s.recordedErr()
	case <-s.ctx.Done():
		return s.recordedErr()
	case <-s.done:
		// The buffer was closed and the worker exited before it could serve
		// this request. Return instead of waiting for a context cancellation
		// that Close has not performed yet.
		return s.recordedErr()
	}
}

// Close stops the background goroutine and waits for it to finish.
// It also processes any remaining items in the buffer before returning.
// It returns the first error recorded by any save callback, or nil if all
// batches succeeded.
func (s *Save[T]) Close() error {
	if s == nil {
		return nil
	}
	s.closeOnce.Do(func() {
		s.buffer.Close() // Close the buffer
		s.wg.Wait()      // Wait for the background goroutine to finish
		s.saveWG.Wait()
		if s.cancel != nil {
			s.cancel()
		}
	})
	return s.recordedErr()
}

// CloseWithoutSave stops the background saver goroutine immediately without
// persisting buffered items. Safe to call multiple times or concurrently with Close.
func (s *Save[T]) CloseWithoutSave() {
	if s == nil {
		return
	}
	s.discard.Store(true)
	s.closeOnce.Do(func() {
		// Close the unlimited channel BEFORE canceling ctx so processBuffer
		// drains and discards any buffered items, letting chanx's forwarder
		// goroutine exit cleanly without blocking forever on OutputChannel.
		s.buffer.Close()
		s.wg.Wait()
		s.saveWG.Wait()
		if s.cancel != nil {
			s.cancel()
		}
	})
}

func (s *Save[T]) Stats() SaveStats {
	if s == nil {
		return SaveStats{}
	}
	return s.metrics.snapshot()
}

func (s *Save[T]) dispatchSave(ts []T) {
	if len(ts) == 0 {
		return
	}
	if s.saveSem == nil {
		s.runSave(ts)
		return
	}

	s.saveSem <- struct{}{}
	s.saveWG.Add(1)
	go func(items []T) {
		defer func() {
			<-s.saveSem
			s.saveWG.Done()
		}()
		s.runSave(items)
	}(ts)
}

func (s *Save[T]) runSave(ts []T) {
	start := time.Now()
	defer func() {
		if r := recover(); r != nil {
			log.Errorf("dbcache batch save panic: %v", r)
			utils.PrintCurrentGoroutineRuntimeStack()
			s.recordErr(fmt.Errorf("dbcache batch save panic: %v", r))
		}
		s.metrics.recordBatch(len(ts), time.Since(start))
	}()
	if err := s.saveToDB(ts); err != nil {
		log.Errorf("dbcache batch save failed (%s): %v", s.config.name, err)
		s.recordErr(err)
		s.failed.Store(true) // Stop processing new batches after first error
	}
}

// recordErr stores the first error using set-once semantics. Subsequent calls
// are no-ops so the earliest failure is preserved.
func (s *Save[T]) recordErr(err error) {
	if err == nil {
		return
	}
	// Don't overwrite if we already have a recorded error.
	if s.firstErr.Load() != nil {
		return
	}
	s.firstErr.CompareAndSwap(nil, &err)
}

// recordedErr returns the first recorded error, or nil.
func (s *Save[T]) recordedErr() error {
	if p := s.firstErr.Load(); p != nil {
		return *p
	}
	return nil
}

// Failed reports whether the first save callback already failed. Once set, the
// saver settles new requests without re-entering the callback, so a barrier
// that keeps waiting for pending work after a failure can never make progress.
func (s *Save[T]) Failed() bool {
	return s != nil && s.failed.Load()
}

// Err returns the first save error, or nil.
func (s *Save[T]) Err() error {
	if s == nil {
		return nil
	}
	return s.recordedErr()
}
