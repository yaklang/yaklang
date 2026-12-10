package ssa

import "sync"

// conditionMetaShards shards BasicBlock.ConditionMeta by block id.
//
// The compile DAG builds function bodies in parallel. A body that is enqueued
// twice (a lazy builder drained while the same declaration is also built
// inline) reaches SetConditionFromValue on the same block from two goroutines,
// and the condition map has no other owner. Writes and reads therefore take the
// shard lock: the lock is per block, so parallel builds of different blocks do
// not contend.
var conditionMetaShards [64]sync.Mutex

func conditionMetaLock(id int64) *sync.Mutex {
	return &conditionMetaShards[uint64(id)%uint64(len(conditionMetaShards))]
}
