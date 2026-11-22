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
	failed atomic.Bool
	queued atomic.Int64

	// suspended stops the periodic and size-triggered saves while a caller
	// holds the database write lock itself. Without it a timer tick can start
	// a batch transaction in the middle of that caller's own multi-statement
	// write, and both writers lose: whichever waits longer than busy_timeout
	// aborts with "database is locked". Flush still saves: it runs in the
	// saver goroutine, so it cannot overlap another batch.
	suspended atomic.Bool
}

// SuspendSaver stops background saves (timer and batch-size triggers) until
// ResumeSaver. Items keep buffering; nothing is dropped. Flush still drains.
func (s *Save[T]) SuspendSaver() {
	if s == nil {
		return
	}
	s.suspended.Store(true)
}

// ResumeSaver re-enables background saves after SuspendSaver.
func (s *Save[T]) ResumeSaver() {
	if s == nil {
		return
	}
	s.suspended.Store(false)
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
}

func (s SaveStats) AvgBatchSize() float64 {
	if s.BatchCount == 0 {
		return 0
	}
	return float64(s.BatchItemsTotal) / float64(s.BatchCount)
}

func (s SaveStats) String() string {
	return fmt.Sprintf(
		"pending=%d pending_max=%d batch_count=%d avg_batch=%.2f max_batch=%d enqueue_block_total=%s enqueue_block_max=%s save_loop_time=%s save_loop_max=%s",
		s.Pending,
		s.MaxPending,
		s.BatchCount,
		s.AvgBatchSize(),
		s.MaxBatchSize,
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
// it closes done once all queued items have been handed to the save function.
// err is a pointer so the goroutine can write the result back to the caller's
// flushRequest copy (the channel passes a struct value, so a non-pointer field
// would be isolated to the receiver's copy).
type flushRequest struct {
	done chan struct{}
	err  *error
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
	for {
		saveSize := s.config.saveSize
		clearBatch := func() {
			items = make([]T, 0, currentSaveSize)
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
			if !s.suspended.Load() && (len(items) >= currentSaveSize || (byteBudget > 0 && bytes >= byteBudget)) {
				save(items)
				// Stay at the configured size. Growing the batch (x5/x10) turned one
				// SQLite transaction into 1e5 rows and held the write lock longer than
				// busy_timeout, so the index flush failed with "database is locked".
				currentSaveSize = saveSize
				clearBatch()
				resetTimer(timer, saveTime)
			}
		}
		select {
		case <-s.ctx.Done():
			save(items)
			return
		case req := <-s.flush:
			// Synchronous flush: save the current batch, then drain
			// everything still buffered before acking. Callers MUST NOT
			// call Save concurrently with Flush.
			save(items)
			clearBatch()
			for s.queued.Load() > 0 {
				item, ok := <-s.buffer.OutputChannel()
				if !ok {
					break
				}
				s.queued.Add(-1)
				appendItem(item)
			}
			save(items)
			clearBatch()
			resetTimer(timer, saveTime)
			s.saveWG.Wait()
			if req.err != nil {
				*req.err = s.recordedErr()
			}
			close(req.done)
		case item, ok := <-s.buffer.OutputChannel():
			if !ok {
				save(items)
				return
			}
			s.queued.Add(-1)
			appendItem(item)
		case <-timer.C:
			// Time's up, save whatever we have. A suspended saver keeps the
			// items buffered: the caller that suspended it owns the write lock
			// and will drain them through Flush.
			if !s.suspended.Load() {
				save(items)
				clearBatch()
			}
			resetTimer(timer, saveTime)
		}
	}
}

// Save adds an item to the buffer for saving.
// It will be processed by the background goroutine.
func (s *Save[T]) Save(item T) {
	if !utils.IsNil(item) {
		queued := false
		start := time.Now()
		s.queued.Add(1)
		func() {
			defer func() {
				if r := recover(); r != nil {
					s.queued.Add(-1)
					utils.Errorf("Save item panic: %v", r)
					utils.PrintCurrentGoroutineRuntimeStack()
				}
			}()
			// FeedWithDone keeps backpressure while the saver runs, but it stops
			// waiting once the saver context is cancelled. FeedBlock alone hangs
			// forever in that case: the buffer reader exits on cancellation and
			// nothing ever frees a slot. A rule that exceeds its budget cancels
			// the context and then still walks its result graph, so that hang was
			// reachable from any timed-out scan rule.
			queued = s.buffer.FeedWithDone(item, s.ctx.Done())
		}()
		if !queued {
			s.queued.Add(-1)
			// The saver context ended while a writer still had items. Report it:
			// silently losing rows hides a producer that outlives its saver.
			log.Errorf("dbcache save dropped item (%s): saver context done, buf=%d queued=%d",
				s.config.name, s.buffer.BufLen(), s.queued.Load())
			return
		}
		blockCost := time.Since(start)
		s.metrics.recordEnqueue(blockCost)
		if blockCost > time.Second {
			log.Errorf("dbcache save blocked %s: item(%v) cost:%v",
				s.config.name, item, blockCost,
			)
		}
	}
}

// Flush synchronously persists all items queued so far and returns once they
// have been handed to the save function. The caller MUST NOT call Save
// concurrently with Flush. Flush is safe to call after Close returns (it is a
// no-op once the context is cancelled). It returns the first error recorded by
// any save callback, or nil if all batches succeeded.
func (s *Save[T]) Flush() error {
	if s == nil {
		return nil
	}
	var flushErr error
	req := flushRequest{done: make(chan struct{}), err: &flushErr}
	select {
	case s.flush <- req:
		<-req.done
		return flushErr
	case <-s.ctx.Done():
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
	s.buffer.Close() // Close the buffer
	s.wg.Wait()      // Wait for the background goroutine to finish
	s.saveWG.Wait()
	if s.cancel != nil {
		s.cancel()
	}
	return s.recordedErr()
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
