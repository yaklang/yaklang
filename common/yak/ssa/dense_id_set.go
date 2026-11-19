package ssa

import "sync"

// denseIDSet is a paged bitmap for instruction IDs.
//
// The compiler keeps two sets of every instruction id: the ids it has already
// persisted and the ids still in flight. Both used to be map[int64]struct{},
// which costs about 50 bytes per entry: on the 3.3M-line yaklang self-scan the
// persisted set alone reached ~270MB, and every insert paid a map hash plus a
// bucket growth.
//
// Instruction ids are dense and positive, so one bit per id is enough. A page
// holds 16k ids in 256 bytes, which makes the same set about 4MB and the
// membership test a shift and an AND. Pages are allocated on first use, so a
// sparse id range costs only the pages that exist.
const denseIDPageShift = 14 // 16384 ids per page

const (
	denseIDWordsPerPage = 1 << (denseIDPageShift - 6) // 256 uint64 words
	denseIDWordShift    = 6
	denseIDWordMask     = 1<<denseIDWordShift - 1
)

type denseIDSet struct {
	mu    sync.RWMutex
	pages map[int64]*[denseIDWordsPerPage]uint64
	count int
}

func newDenseIDSet() *denseIDSet {
	return &denseIDSet{pages: make(map[int64]*[denseIDWordsPerPage]uint64)}
}

// add inserts id and reports whether it was absent. ids below 1 are ignored and
// report false, matching the callers' guard.
func (s *denseIDSet) add(id int64) bool {
	if s == nil || id < 1 {
		return false
	}
	pageIndex := id >> denseIDPageShift
	offset := id & (1<<denseIDPageShift - 1)
	word := offset >> denseIDWordShift
	bit := uint64(1) << (offset & denseIDWordMask)

	s.mu.Lock()
	defer s.mu.Unlock()
	page := s.pages[pageIndex]
	if page == nil {
		page = new([denseIDWordsPerPage]uint64)
		s.pages[pageIndex] = page
	}
	if page[word]&bit != 0 {
		return false
	}
	page[word] |= bit
	s.count++
	return true
}

// has reports membership.
func (s *denseIDSet) has(id int64) bool {
	if s == nil || id < 1 {
		return false
	}
	pageIndex := id >> denseIDPageShift
	offset := id & (1<<denseIDPageShift - 1)
	word := offset >> denseIDWordShift
	bit := uint64(1) << (offset & denseIDWordMask)

	s.mu.RLock()
	page := s.pages[pageIndex]
	if page == nil {
		s.mu.RUnlock()
		return false
	}
	set := page[word]&bit != 0
	s.mu.RUnlock()
	return set
}

// remove clears id. An empty page is dropped so a set used as an in-flight
// window does not keep memory after its ids are done.
func (s *denseIDSet) remove(id int64) {
	if s == nil || id < 1 {
		return
	}
	pageIndex := id >> denseIDPageShift
	offset := id & (1<<denseIDPageShift - 1)
	word := offset >> denseIDWordShift
	bit := uint64(1) << (offset & denseIDWordMask)

	s.mu.Lock()
	defer s.mu.Unlock()
	page := s.pages[pageIndex]
	if page == nil || page[word]&bit == 0 {
		return
	}
	page[word] &^= bit
	s.count--
	if page[word] == 0 {
		if emptyDenseIDPage(page) {
			delete(s.pages, pageIndex)
		}
	}
}

// Len is the number of ids in the set.
func (s *denseIDSet) Len() int {
	if s == nil {
		return 0
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.count
}

// Bytes is the memory held by the pages, for diagnostics and tests.
func (s *denseIDSet) Bytes() int64 {
	if s == nil {
		return 0
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return int64(len(s.pages)) * int64(denseIDWordsPerPage) * 8
}

func emptyDenseIDPage(page *[denseIDWordsPerPage]uint64) bool {
	for _, word := range page {
		if word != 0 {
			return false
		}
	}
	return true
}