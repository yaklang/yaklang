package ssa

import "sync"

// Readers retain a snapshot while they resolve instructions outside the lock.
// Replacing an ID in a common name used to copy the full list on every
// removal, then grow the new list on every append. Buffer removals for long
// lists until a reader needs them or a write burst would double its size.
type residentIndex struct {
	mu      sync.RWMutex
	ids     map[string][]int64
	pending map[string]*residentRemovals
}

// A release barrier can discard deduplication keys while IDs are still
// resident. One removal drops all previous occurrences, but must preserve
// a subsequent append of the same ID, including its position in the list.
type residentRemovals struct {
	through map[int64]int
	changes int
}

func newResidentIndex() *residentIndex {
	return &residentIndex{ids: make(map[string][]int64)}
}

func appendResidentIndex(index *residentIndex, key string, id int64) {
	if index == nil || id <= 0 {
		return
	}
	index.mu.Lock()
	index.ids[key] = append(index.ids[key], id)
	index.mu.Unlock()
}

func removeResidentIndex(index *residentIndex, key string, id int64) {
	if index == nil || id <= 0 {
		return
	}
	index.mu.Lock()
	defer index.mu.Unlock()
	ids := index.ids[key]
	// Short lists cost less to filter immediately than to index by ID.
	const batchThreshold = 64
	if len(ids) < batchThreshold {
		if len(ids) > 0 {
			index.ids[key] = filterResidentIDs(ids, func(_ int, x int64) bool { return x == id })
		}
		return
	}
	drop := index.pending[key]
	if drop == nil {
		if index.pending == nil {
			index.pending = make(map[string]*residentRemovals)
		}
		drop = &residentRemovals{through: make(map[int64]int)}
		index.pending[key] = drop
	}
	if drop.through[id] == len(ids) {
		return
	}
	drop.through[id] = len(ids)
	drop.changes++
	if drop.changes*2 >= len(ids) {
		index.settle(key, drop)
	}
}

// Publish a fresh slice only on a real removal. The spare slot avoids
// another allocation when the removed ID is immediately replaced.
func filterResidentIDs(ids []int64, drop func(int, int64) bool) []int64 {
	for i, id := range ids {
		if !drop(i, id) {
			continue
		}
		if len(ids) == 1 {
			return nil
		}
		next := make([]int64, i, len(ids))
		copy(next, ids[:i])
		for j := i + 1; j < len(ids); j++ {
			if !drop(j, ids[j]) {
				next = append(next, ids[j])
			}
		}
		if len(next) == 0 {
			return nil
		}
		return next
	}
	return ids
}

// Caller holds mu. Cutoffs are exclusive, so a re-add at the old length
// survives even if no reader observed the intermediate removal.
func (index *residentIndex) settle(key string, drop *residentRemovals) {
	delete(index.pending, key)
	index.ids[key] = filterResidentIDs(index.ids[key], func(i int, id int64) bool { return i < drop.through[id] })
}

func (index *residentIndex) Get(key string) ([]int64, bool) {
	if index == nil {
		return nil, false
	}
	index.mu.RLock()
	if index.pending[key] == nil {
		ids, ok := index.ids[key]
		index.mu.RUnlock()
		return ids[:len(ids):len(ids)], ok
	}
	index.mu.RUnlock()
	index.mu.Lock()
	if drop := index.pending[key]; drop != nil {
		index.settle(key, drop)
	}
	ids, ok := index.ids[key]
	index.mu.Unlock()
	return ids[:len(ids):len(ids)], ok
}

// The predicate is a pure key test. Resolving an instruction can write to
// these indexes, so it must happen after releasing the lock.
func (index *residentIndex) ValuesMatching(match func(string) bool) [][]int64 {
	if index == nil || match == nil {
		return nil
	}
	index.mu.RLock()
	if len(index.pending) != 0 {
		index.mu.RUnlock()
		index.mu.Lock()
		defer index.mu.Unlock()
		for key, drop := range index.pending {
			index.settle(key, drop)
		}
	} else {
		defer index.mu.RUnlock()
	}
	var values [][]int64
	for key, ids := range index.ids {
		if match(key) {
			values = append(values, ids[:len(ids):len(ids)])
		}
	}
	return values
}
