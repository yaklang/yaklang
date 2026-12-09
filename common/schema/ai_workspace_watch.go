package schema

import (
	"sync"

	"github.com/yaklang/gorm"
)

// AI workspace writes wake process-local monitors after GORM commits. Monitors
// reload the row, so events never carry authoritative workspace state.
type aiWorkSpaceChangeHub struct {
	mu        sync.Mutex
	nextID    uint64
	listeners map[uint64]chan struct{}
}

var aiWorkSpaceChanges = &aiWorkSpaceChangeHub{listeners: make(map[uint64]chan struct{})}

func (h *aiWorkSpaceChangeHub) subscribe() (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	h.mu.Lock()
	h.nextID++
	id := h.nextID
	h.listeners[id] = ch
	h.mu.Unlock()

	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			h.mu.Lock()
			delete(h.listeners, id)
			h.mu.Unlock()
		})
	}
	return ch, unsubscribe
}

func (h *aiWorkSpaceChangeHub) publish() {
	h.mu.Lock()
	listeners := make([]chan struct{}, 0, len(h.listeners))
	for _, ch := range h.listeners {
		listeners = append(listeners, ch)
	}
	h.mu.Unlock()
	for _, ch := range listeners {
		select {
		case ch <- struct{}{}:
		default:
			// Coalesce: a pending wakeup is enough because readers reload the row.
		}
	}
}

// SubscribeAIWorkSpaceChanges returns a coalescing wakeup channel for committed
// AI workspace writes. Callers must reload the workspace row.
func SubscribeAIWorkSpaceChanges() (<-chan struct{}, func()) {
	return aiWorkSpaceChanges.subscribe()
}

// NotifyAIWorkSpaceChanged publishes a committed change. Callers using an
// explicit outer transaction must call this after that transaction commits:
// GORM's per-statement callback cannot observe the outer Commit/Rollback.
func NotifyAIWorkSpaceChanged() {
	aiWorkSpaceChanges.publish()
}

func publishAIWorkSpaceAfterCommit(scope *gorm.Scope) {
	if _, ok := scope.Value.(*AIWorkSpace); !ok || scope.HasError() || scope.DB().RowsAffected == 0 {
		return
	}
	if _, inTransaction := scope.SQLDB().(interface{ Commit() error }); inTransaction {
		return
	}
	NotifyAIWorkSpaceChanged()
}

func init() {
	// AfterCreate/AfterUpdate/AfterDelete run before the implicit transaction is
	// committed. A monitor can consume that wakeup and read the old row forever.
	const name = "schema:ai_workspace_after_commit"
	gorm.DefaultCallback.Create().After("gorm:commit_or_rollback_transaction").Register(name, publishAIWorkSpaceAfterCommit)
	gorm.DefaultCallback.Update().After("gorm:commit_or_rollback_transaction").Register(name, publishAIWorkSpaceAfterCommit)
	gorm.DefaultCallback.Delete().After("gorm:commit_or_rollback_transaction").Register(name, publishAIWorkSpaceAfterCommit)
}

// NotifyAIWorkSpaceBindingChanged wakes monitors after a session acquires its
// dedicated workspace. The workspace create hook ran before the binding write.
func NotifyAIWorkSpaceBindingChanged() {
	NotifyAIWorkSpaceChanged()
}
