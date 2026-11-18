package utils

import (
	"math/bits"
	"sort"
	"sync/atomic"
)

// BitVector is a sparse bit set addressed by arbitrary non-negative indices.
//
// Anchor vectors use one bit per scope slot, and the slot index is a running
// base across nested scopes: on a large scan the highest index reaches millions
// while a single vector holds one or two bits. A dense []uint64 therefore
// allocated hundreds of kilobytes per vector, which made anchor bits a large
// heap consumer. One page (64 indices) is stored inline so the common
// single-page vector needs no map at all; further pages go into a map.
//
// Copy-on-write: Clone() shares the page map instead of copying it. The inline
// word lives in the struct itself, so each clone owns its own copy of it. The
// shared flag marks a vector whose map may be aliased by at least one other
// vector; any mutation of the map detaches by copying it first. Read-only
// operations (Has / Contains / IsEmpty / ForEach) never detach.
//
// The anchor-bits invariant ("anchor bits are NEVER mutated in place") is what
// makes COW safe in practice: the hot shared paths all Clone before Or/Set, so
// a shared source's pages are never written through the alias.
//
// The shared flag is atomic so a single source vector can be Clone()d from
// multiple goroutines without a data race. COW does not make concurrent
// mutation of ONE vector safe; callers must serialize writes to a single
// vector (or clone per writer).
type BitVector struct {
	firstPage int
	firstWord uint64
	extra     map[int]uint64
	shared    atomic.Bool
}

func NewBitVector() *BitVector {
	return &BitVector{}
}

// Clone returns a copy of b. The inline page is copied by value; the page map is
// shared and both vectors are marked shared, so the first map mutation detaches.
func (b *BitVector) Clone() *BitVector {
	if b == nil {
		return nil
	}
	if b.firstWord == 0 && len(b.extra) == 0 {
		return &BitVector{}
	}
	c := &BitVector{firstPage: b.firstPage, firstWord: b.firstWord, extra: b.extra}
	if len(b.extra) > 0 {
		b.shared.Store(true)
		c.shared.Store(true)
	}
	return c
}

// detach makes the page map private to b before a map mutation.
func (b *BitVector) detach() {
	if !b.shared.Load() {
		return
	}
	if b.extra != nil {
		dup := make(map[int]uint64, len(b.extra))
		for page, word := range b.extra {
			dup[page] = word
		}
		b.extra = dup
	}
	b.shared.Store(false)
}

// Set sets bit index.
func (b *BitVector) Set(index int) {
	if b == nil || index < 0 {
		return
	}
	page := index >> 6
	bit := uint64(1) << uint(index&63)
	if b.firstWord == 0 {
		b.firstPage, b.firstWord = page, bit
		return
	}
	if page == b.firstPage {
		b.firstWord |= bit
		return
	}
	b.detach()
	if b.extra == nil {
		b.extra = make(map[int]uint64, 2)
	}
	b.extra[page] |= bit
}

func (b *BitVector) Has(index int) bool {
	if b == nil || index < 0 {
		return false
	}
	page := index >> 6
	bit := uint64(1) << uint(index&63)
	if b.firstWord != 0 && page == b.firstPage {
		return b.firstWord&bit != 0
	}
	return b.extra[page]&bit != 0
}

// Or merges other into b.
func (b *BitVector) Or(other *BitVector) {
	if b == nil || other == nil || b == other {
		return
	}
	if other.firstWord != 0 {
		if b.firstWord == 0 {
			b.firstPage, b.firstWord = other.firstPage, other.firstWord
		} else if b.firstPage == other.firstPage {
			b.firstWord |= other.firstWord
		} else {
			b.detach()
			if b.extra == nil {
				b.extra = make(map[int]uint64, 2)
			}
			b.extra[other.firstPage] |= other.firstWord
		}
	}
	if len(other.extra) == 0 {
		return
	}
	b.detach()
	if b.extra == nil {
		b.extra = make(map[int]uint64, len(other.extra))
	}
	for page, word := range other.extra {
		if word == 0 {
			continue
		}
		// A page must have exactly one representation. The source's extra
		// page can be this vector's inline page if insertion orders differ.
		if page == b.firstPage {
			b.firstWord |= word
		} else {
			b.extra[page] |= word
		}
	}
}

// Contains reports whether every bit set in other is also set in b.
func (b *BitVector) Contains(other *BitVector) bool {
	if other == nil || (other.firstWord == 0 && len(other.extra) == 0) {
		return true
	}
	if b == nil {
		return false
	}
	if other.firstWord != 0 {
		if b.firstWord == 0 || b.firstPage != other.firstPage {
			if b.extra[other.firstPage]&other.firstWord != other.firstWord {
				return false
			}
		} else if b.firstWord&other.firstWord != other.firstWord {
			return false
		}
	}
	for page, word := range other.extra {
		if word == 0 {
			continue
		}
		if page == b.firstPage && b.firstWord != 0 {
			if b.firstWord&word != word {
				return false
			}
			continue
		}
		if b.extra[page]&word != word {
			return false
		}
	}
	return true
}

func (b *BitVector) IsEmpty() bool {
	if b == nil {
		return true
	}
	if b.firstWord != 0 {
		return false
	}
	for _, word := range b.extra {
		if word != 0 {
			return false
		}
	}
	return true
}

// ForEach visits set bits in ascending index order.
func (b *BitVector) ForEach(handler func(index int)) {
	if b == nil || handler == nil {
		return
	}
	if b.firstWord == 0 && len(b.extra) == 0 {
		return
	}
	pages := make([]int, 0, len(b.extra)+1)
	for page, word := range b.extra {
		if word != 0 {
			pages = append(pages, page)
		}
	}
	if b.firstWord != 0 {
		pages = append(pages, b.firstPage)
	}
	sort.Ints(pages)
	for _, page := range pages {
		word := b.extra[page]
		if b.firstWord != 0 && page == b.firstPage {
			word = b.firstWord
		}
		for word != 0 {
			lsb := bits.TrailingZeros64(word)
			handler((page << 6) + lsb)
			word &= word - 1
		}
	}
}

// Len reports the number of set bits.
func (b *BitVector) Len() int {
	if b == nil {
		return 0
	}
	total := bits.OnesCount64(b.firstWord)
	for _, word := range b.extra {
		total += bits.OnesCount64(word)
	}
	return total
}
