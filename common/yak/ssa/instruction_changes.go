package ssa

import "sync"

// instructionChanges holds the sparse mutations to a persisted instruction
// table. It is read on the lookup path, including misses between two writes.
// A sync.Map repeatedly copies its read table in this workload as misses
// promote the dirty map. A typed map can grow in place. Never hold the lock
// while invoking an instruction or a database callback.
type instructionChanges[V any] struct {
	mu      sync.RWMutex
	entries map[int64]V
}

func (c *instructionChanges[V]) Load(id int64) (V, bool) {
	c.mu.RLock()
	v, ok := c.entries[id]
	c.mu.RUnlock()
	return v, ok
}

// The first changed owner wins until deletion or the final flush.
func (c *instructionChanges[V]) remember(id int64, value V) V {
	c.mu.Lock()
	defer c.mu.Unlock()
	if current, ok := c.entries[id]; ok {
		return current
	}
	if c.entries == nil {
		c.entries = make(map[int64]V)
	}
	c.entries[id] = value
	return value
}

func (c *instructionChanges[V]) Delete(id int64) {
	c.mu.Lock()
	delete(c.entries, id)
	c.mu.Unlock()
}

func (c *instructionChanges[V]) ids() []int64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]int64, 0, len(c.entries))
	for id := range c.entries {
		out = append(out, id)
	}
	return out
}
func (c *instructionChanges[V]) clear() {
	c.mu.Lock()
	c.entries = nil
	c.mu.Unlock()
}
