package schema

import "sync"

// AI workspace writes use model hooks, matching HTTPFlow/Risk/YakScript. The
// hooks only wake process-local monitors; monitors reload the row so events
// never carry authoritative workspace state.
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
// or in-flight AI workspace writes. Callers must reload the workspace row.
func SubscribeAIWorkSpaceChanges() (<-chan struct{}, func()) {
	return aiWorkSpaceChanges.subscribe()
}

func notifyAIWorkSpaceChanged() {
	aiWorkSpaceChanges.publish()
}

// NotifyAIWorkSpaceBindingChanged wakes monitors after a session acquires its
// dedicated workspace. The workspace create hook ran before the binding write.
func NotifyAIWorkSpaceBindingChanged() {
	aiWorkSpaceChanges.publish()
}
