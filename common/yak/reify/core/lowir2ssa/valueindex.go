package lowir2ssa

import "github.com/yaklang/yaklang/common/yak/reify/core"

// A lifted function usually numbers its values consecutively from one.
// Passes leave holes and imported IR can use arbitrary uint64 IDs. Size the
// dense part from the instruction count, never from an untrusted ID.
// Definitions and SSA values are never stored as nil, so zero means absent.
type valueIndex[T any] struct {
	dense  []T
	sparse map[core.ValueID]T
}

func (x *valueIndex[T]) get(id core.ValueID) T {
	if id < core.ValueID(len(x.dense)) {
		return x.dense[id]
	}
	return x.sparse[id]
}

func (x *valueIndex[T]) set(id core.ValueID, v T) {
	if id < core.ValueID(len(x.dense)) {
		x.dense[id] = v
		return
	}
	if x.sparse == nil {
		x.sparse = make(map[core.ValueID]T)
	}
	x.sparse[id] = v
}

func (x *valueIndex[T]) reset() {
	if cap(x.dense) > maxRetainedConverterMap {
		x.dense = nil
	} else {
		clear(x.dense)
		x.dense = x.dense[:0]
	}
	if len(x.sparse) > maxRetainedConverterMap {
		x.sparse = nil
	} else {
		clear(x.sparse)
	}
}

func (x *valueIndex[T]) reserve(size int) {
	if cap(x.dense) < size {
		x.dense = make([]T, size)
	} else {
		x.dense = x.dense[:size]
	}
}
