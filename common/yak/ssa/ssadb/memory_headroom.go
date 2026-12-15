package ssadb

import (
	"runtime/debug"

	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/yak/ssa/ssautil"
)

// indexSortMemoryFloorBytes is the free memory the host must still have before
// an index build is allowed to sort in memory. One index build for a large
// project needs a few hundred megabytes; the floor leaves room for the compile
// program that is still resident.
const indexSortMemoryFloorBytes int64 = 6 << 30

// memoryHeadroomForIndexSort reports whether the host can afford an in-memory
// index sort. An unknown host reports no headroom, so the caller keeps the
// safer on-disk sorter.
func memoryHeadroomForIndexSort() bool {
	// The SQLite sorter allocates outside the Go heap. When the caller
	// requests a smaller process budget, host capacity alone is insufficient
	// evidence that this native allocation will fit.
	return debug.SetMemoryLimit(-1) >= indexSortMemoryFloorBytes && ssautil.HasMemoryHeadroom(indexSortMemoryFloorBytes)
}

// A private SQLite writer can otherwise fill the budget with mapped pages
// or a sort buffer that is invisible to the Go heap pacer.
func constrainedWriter() bool { return consts.ConstrainedSSAShardMemory() }
