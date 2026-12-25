package lowir2ssa

import (
	"math"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// memPerfStats collects PERF-03 search, copy, tree-allocation, and dataflow
// worklist counters for benchmarking and asymptotic growth verification.
type memPerfStats struct {
	IndexNodeVisits int64
	ActualOverlaps  int64
	CopiedSlots     int64
	NewTreeNodes    int64
	WorklistPops    int64
}

// memBucketSmallLimit is the slice-to-tree promotion threshold per independent
// address bucket. Small buckets stay flat slices to avoid pointer chasing.
const memBucketSmallLimit = 16

type memBucketKey struct {
	space       addrSpace
	objectID    string
	baseVersion int64
}

type ivItem struct {
	start   uint64
	last    uint64
	regID   int    // >= 0 for dataflow region index; -1 for runtime slot index
	slotKey string // non-empty for runtime slot index
}

func int64OrderKey(v int64) uint64 {
	return uint64(v) ^ (uint64(1) << 63)
}

// intervalKeyOf maps a known, non-wrapping addrDesc into a bucket key and an
// order-preserving inclusive [start, last] uint64 interval. Returns ok=false
// for unknown width, unknown base, or wraparound (which conservatively MayAlias).
func intervalKeyOf(d addrDesc) (memBucketKey, uint64, uint64, bool) {
	if !d.Known || d.Bytes <= 0 || d.Space == addrSpaceUnknown || d.ObjectID == "" {
		return memBucketKey{}, 0, 0, false
	}
	bk := memBucketKey{space: d.Space, objectID: d.ObjectID, baseVersion: d.BaseVersion}
	if d.Space == addrSpaceConstant {
		maxAddr := ptrSpaceMax(d.PtrBits)
		span := uint64(d.Bytes - 1)
		if d.UOffset > maxAddr || span > maxAddr-d.UOffset {
			return memBucketKey{}, 0, 0, false
		}
		return bk, d.UOffset, d.UOffset + span, true
	}
	span := d.Bytes - 1
	if d.Offset > 0 && span > math.MaxInt64-d.Offset {
		return memBucketKey{}, 0, 0, false
	}
	return bk, int64OrderKey(d.Offset), int64OrderKey(d.Offset + span), true
}

func compareIVItem(a, b ivItem) int {
	if a.start != b.start {
		if a.start < b.start {
			return -1
		}
		return 1
	}
	if a.last != b.last {
		if a.last < b.last {
			return -1
		}
		return 1
	}
	if a.regID != b.regID {
		if a.regID < b.regID {
			return -1
		}
		return 1
	}
	if a.slotKey != b.slotKey {
		if a.slotKey < b.slotKey {
			return -1
		}
		return 1
	}
	return 0
}

// ---------------------------------------------------------------------------
// Persistent Augmented AVL Interval Tree (immutable path-copying)
// ---------------------------------------------------------------------------

type pIntervalNode struct {
	item    ivItem
	maxLast uint64
	height  int8
	left    *pIntervalNode
	right   *pIntervalNode
}

func ivHeight(n *pIntervalNode) int8 {
	if n == nil {
		return 0
	}
	return n.height
}

func makeIVNode(item ivItem, left, right *pIntervalNode, stats *memPerfStats) *pIntervalNode {
	if stats != nil {
		stats.NewTreeNodes++
	}
	maxL := item.last
	lh := int8(0)
	if left != nil {
		if left.maxLast > maxL {
			maxL = left.maxLast
		}
		lh = left.height
	}
	rh := int8(0)
	if right != nil {
		if right.maxLast > maxL {
			maxL = right.maxLast
		}
		rh = right.height
	}
	h := lh
	if rh > h {
		h = rh
	}
	return &pIntervalNode{
		item:    item,
		maxLast: maxL,
		height:  h + 1,
		left:    left,
		right:   right,
	}
}

func ivBalance(item ivItem, left, right *pIntervalNode, stats *memPerfStats) *pIntervalNode {
	bf := int(ivHeight(left)) - int(ivHeight(right))
	if bf > 1 {
		if ivHeight(left.left) >= ivHeight(left.right) {
			return makeIVNode(left.item, left.left, makeIVNode(item, left.right, right, stats), stats)
		}
		lr := left.right
		return makeIVNode(
			lr.item,
			makeIVNode(left.item, left.left, lr.left, stats),
			makeIVNode(item, lr.right, right, stats),
			stats,
		)
	}
	if bf < -1 {
		if ivHeight(right.right) >= ivHeight(right.left) {
			return makeIVNode(right.item, makeIVNode(item, left, right.left, stats), right.right, stats)
		}
		rl := right.left
		return makeIVNode(
			rl.item,
			makeIVNode(item, left, rl.left, stats),
			makeIVNode(right.item, rl.right, right.right, stats),
			stats,
		)
	}
	return makeIVNode(item, left, right, stats)
}

func ivInsert(n *pIntervalNode, item ivItem, stats *memPerfStats) (*pIntervalNode, bool) {
	if n == nil {
		return makeIVNode(item, nil, nil, stats), true
	}
	cmp := compareIVItem(item, n.item)
	if cmp == 0 {
		return n, false
	}
	if cmp < 0 {
		nl, added := ivInsert(n.left, item, stats)
		if !added {
			return n, false
		}
		return ivBalance(n.item, nl, n.right, stats), true
	}
	nr, added := ivInsert(n.right, item, stats)
	if !added {
		return n, false
	}
	return ivBalance(n.item, n.left, nr, stats), true
}

func ivPopMin(n *pIntervalNode, stats *memPerfStats) (ivItem, *pIntervalNode) {
	if n.left == nil {
		return n.item, n.right
	}
	minItem, nl := ivPopMin(n.left, stats)
	return minItem, ivBalance(n.item, nl, n.right, stats)
}

func ivDelete(n *pIntervalNode, item ivItem, stats *memPerfStats) (*pIntervalNode, bool) {
	if n == nil {
		return nil, false
	}
	cmp := compareIVItem(item, n.item)
	if cmp < 0 {
		nl, removed := ivDelete(n.left, item, stats)
		if !removed {
			return n, false
		}
		return ivBalance(n.item, nl, n.right, stats), true
	}
	if cmp > 0 {
		nr, removed := ivDelete(n.right, item, stats)
		if !removed {
			return n, false
		}
		return ivBalance(n.item, n.left, nr, stats), true
	}
	if n.left == nil {
		return n.right, true
	}
	if n.right == nil {
		return n.left, true
	}
	succ, nr := ivPopMin(n.right, stats)
	return ivBalance(succ, n.left, nr, stats), true
}

func ivQueryOverlap(n *pIntervalNode, qStart, qLast uint64, stats *memPerfStats, visit func(ivItem)) {
	if n == nil {
		return
	}
	if stats != nil {
		stats.IndexNodeVisits++
	}
	if n.maxLast < qStart {
		return
	}
	if n.left != nil && n.left.maxLast >= qStart {
		ivQueryOverlap(n.left, qStart, qLast, stats, visit)
	}
	if n.item.start <= qLast && n.item.last >= qStart {
		if stats != nil {
			stats.ActualOverlaps++
		}
		visit(n.item)
	}
	if n.right != nil && n.item.start <= qLast {
		ivQueryOverlap(n.right, qStart, qLast, stats, visit)
	}
}

func ivForEach(n *pIntervalNode, visit func(ivItem)) {
	if n == nil {
		return
	}
	ivForEach(n.left, visit)
	visit(n.item)
	ivForEach(n.right, visit)
}

// pIntervalBucket holds intervals sharing one (space, objectID, baseVersion).
// Buckets with <= memBucketSmallLimit items stay as flat slices; larger buckets
// promote to a persistent augmented AVL tree.
type pIntervalBucket struct {
	small []ivItem
	root  *pIntervalNode
	size  int
}

func (b *pIntervalBucket) insert(item ivItem, stats *memPerfStats) *pIntervalBucket {
	if b == nil {
		return &pIntervalBucket{small: []ivItem{item}, size: 1}
	}
	if b.root != nil {
		nr, added := ivInsert(b.root, item, stats)
		if !added {
			return b
		}
		return &pIntervalBucket{root: nr, size: b.size + 1}
	}
	for _, ex := range b.small {
		if compareIVItem(ex, item) == 0 {
			return b
		}
	}
	if len(b.small) < memBucketSmallLimit {
		cp := make([]ivItem, len(b.small)+1)
		copy(cp, b.small)
		cp[len(b.small)] = item
		if stats != nil {
			stats.CopiedSlots += int64(len(b.small))
		}
		return &pIntervalBucket{small: cp, size: len(cp)}
	}
	var root *pIntervalNode
	for _, ex := range b.small {
		root, _ = ivInsert(root, ex, stats)
	}
	root, _ = ivInsert(root, item, stats)
	return &pIntervalBucket{root: root, size: len(b.small) + 1}
}

func (b *pIntervalBucket) delete(item ivItem, stats *memPerfStats) *pIntervalBucket {
	if b == nil || b.size == 0 {
		return b
	}
	if b.root != nil {
		nr, removed := ivDelete(b.root, item, stats)
		if !removed {
			return b
		}
		if nr == nil {
			return nil
		}
		return &pIntervalBucket{root: nr, size: b.size - 1}
	}
	idx := -1
	for i, ex := range b.small {
		if compareIVItem(ex, item) == 0 {
			idx = i
			break
		}
	}
	if idx < 0 {
		return b
	}
	if len(b.small) == 1 {
		return nil
	}
	cp := make([]ivItem, 0, len(b.small)-1)
	cp = append(cp, b.small[:idx]...)
	cp = append(cp, b.small[idx+1:]...)
	if stats != nil {
		stats.CopiedSlots += int64(len(cp))
	}
	return &pIntervalBucket{small: cp, size: len(cp)}
}

func (b *pIntervalBucket) queryOverlap(qStart, qLast uint64, stats *memPerfStats, visit func(ivItem)) {
	if b == nil || b.size == 0 {
		return
	}
	if b.root != nil {
		ivQueryOverlap(b.root, qStart, qLast, stats, visit)
		return
	}
	for _, it := range b.small {
		if stats != nil {
			stats.IndexNodeVisits++
		}
		if it.start <= qLast && it.last >= qStart {
			if stats != nil {
				stats.ActualOverlaps++
			}
			visit(it)
		}
	}
}

func (b *pIntervalBucket) forEach(stats *memPerfStats, visit func(ivItem)) {
	if b == nil || b.size == 0 {
		return
	}
	if b.root != nil {
		ivForEach(b.root, func(it ivItem) {
			if stats != nil {
				stats.IndexNodeVisits++
				stats.ActualOverlaps++
			}
			visit(it)
		})
		return
	}
	for _, it := range b.small {
		if stats != nil {
			stats.IndexNodeVisits++
			stats.ActualOverlaps++
		}
		visit(it)
	}
}

// Persistent treaps keyed by bucket or unindexed slot key. Snapshot updates
// path-copy O(log B) nodes instead of cloning the whole bucket map per store.
type pBucketNode struct {
	key    memBucketKey
	bucket *pIntervalBucket
	prio   uint64
	left   *pBucketNode
	right  *pBucketNode
}

type pUnidxNode struct {
	key   string
	item  ivItem
	prio  uint64
	left  *pUnidxNode
	right *pUnidxNode
}

func mixPriority(v uint64) uint64 {
	v += 0x9e3779b97f4a7c15
	v = (v ^ (v >> 30)) * 0xbf58476d1ce4e5b9
	v = (v ^ (v >> 27)) * 0x94d049bb133111eb
	return v ^ (v >> 31)
}

func bucketPriority(k memBucketKey) uint64 {
	h := uint64(1469598103934665603)
	for i := 0; i < len(k.objectID); i++ {
		h ^= uint64(k.objectID[i])
		h *= 1099511628211
	}
	h ^= uint64(k.space)
	h *= 1099511628211
	h ^= uint64(k.baseVersion)
	return mixPriority(h)
}

func stringPriority(k string) uint64 {
	h := uint64(1469598103934665603)
	for i := 0; i < len(k); i++ {
		h ^= uint64(k[i])
		h *= 1099511628211
	}
	return mixPriority(h)
}

func compareBucketKey(a, b memBucketKey) int {
	if a.space != b.space {
		if a.space < b.space {
			return -1
		}
		return 1
	}
	if a.objectID != b.objectID {
		if a.objectID < b.objectID {
			return -1
		}
		return 1
	}
	if a.baseVersion < b.baseVersion {
		return -1
	}
	if a.baseVersion > b.baseVersion {
		return 1
	}
	return 0
}

func newBucketNode(key memBucketKey, b *pIntervalBucket, l, r *pBucketNode) *pBucketNode {
	return &pBucketNode{key: key, bucket: b, prio: bucketPriority(key), left: l, right: r}
}

func bucketSplit(n *pBucketNode, key memBucketKey) (l, r *pBucketNode) {
	if n == nil {
		return nil, nil
	}
	if compareBucketKey(n.key, key) < 0 {
		nl, nr := bucketSplit(n.right, key)
		return newBucketNode(n.key, n.bucket, n.left, nl), nr
	}
	nl, nr := bucketSplit(n.left, key)
	return nl, newBucketNode(n.key, n.bucket, nr, n.right)
}

func bucketMerge(a, b *pBucketNode) *pBucketNode {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	if a.prio >= b.prio {
		return newBucketNode(a.key, a.bucket, a.left, bucketMerge(a.right, b))
	}
	return newBucketNode(b.key, b.bucket, bucketMerge(a, b.left), b.right)
}

func bucketSet(n *pBucketNode, key memBucketKey, b *pIntervalBucket) *pBucketNode {
	if b == nil {
		return bucketDelete(n, key)
	}
	prio := bucketPriority(key)
	if n == nil {
		return &pBucketNode{key: key, bucket: b, prio: prio}
	}
	cmp := compareBucketKey(key, n.key)
	if cmp == 0 {
		return &pBucketNode{key: key, bucket: b, prio: n.prio, left: n.left, right: n.right}
	}
	if prio > n.prio {
		l, r := bucketSplit(n, key)
		return &pBucketNode{key: key, bucket: b, prio: prio, left: l, right: r}
	}
	if cmp < 0 {
		nl := bucketSet(n.left, key, b)
		if nl == n.left {
			return n
		}
		return &pBucketNode{key: n.key, bucket: n.bucket, prio: n.prio, left: nl, right: n.right}
	}
	nr := bucketSet(n.right, key, b)
	if nr == n.right {
		return n
	}
	return &pBucketNode{key: n.key, bucket: n.bucket, prio: n.prio, left: n.left, right: nr}
}

func bucketDelete(n *pBucketNode, key memBucketKey) *pBucketNode {
	if n == nil {
		return nil
	}
	cmp := compareBucketKey(key, n.key)
	if cmp == 0 {
		return bucketMerge(n.left, n.right)
	}
	if cmp < 0 {
		nl := bucketDelete(n.left, key)
		if nl == n.left {
			return n
		}
		if nl == nil && n.right == nil {
			return nil
		}
		return &pBucketNode{key: n.key, bucket: n.bucket, prio: n.prio, left: nl, right: n.right}
	}
	nr := bucketDelete(n.right, key)
	if nr == n.right {
		return n
	}
	if nr == nil && n.left == nil {
		return nil
	}
	return &pBucketNode{key: n.key, bucket: n.bucket, prio: n.prio, left: n.left, right: nr}
}

func bucketGet(n *pBucketNode, key memBucketKey) *pIntervalBucket {
	for n != nil {
		cmp := compareBucketKey(key, n.key)
		if cmp == 0 {
			return n.bucket
		}
		if cmp < 0 {
			n = n.left
		} else {
			n = n.right
		}
	}
	return nil
}

func bucketForEachNode(n *pBucketNode, visit func(memBucketKey, *pIntervalBucket)) {
	if n == nil {
		return
	}
	bucketForEachNode(n.left, visit)
	visit(n.key, n.bucket)
	bucketForEachNode(n.right, visit)
}

func newUnidxNode(key string, item ivItem, l, r *pUnidxNode) *pUnidxNode {
	return &pUnidxNode{key: key, item: item, prio: stringPriority(key), left: l, right: r}
}

func unidxSplit(n *pUnidxNode, key string) (l, r *pUnidxNode) {
	if n == nil {
		return nil, nil
	}
	if n.key < key {
		nl, nr := unidxSplit(n.right, key)
		return newUnidxNode(n.key, n.item, n.left, nl), nr
	}
	nl, nr := unidxSplit(n.left, key)
	return nl, newUnidxNode(n.key, n.item, nr, n.right)
}

func unidxMerge(a, b *pUnidxNode) *pUnidxNode {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	if a.prio >= b.prio {
		return newUnidxNode(a.key, a.item, a.left, unidxMerge(a.right, b))
	}
	return newUnidxNode(b.key, b.item, unidxMerge(a, b.left), b.right)
}

func unidxSet(n *pUnidxNode, key string, item ivItem) *pUnidxNode {
	prio := stringPriority(key)
	if n == nil {
		return &pUnidxNode{key: key, item: item, prio: prio}
	}
	if key == n.key {
		return &pUnidxNode{key: key, item: item, prio: n.prio, left: n.left, right: n.right}
	}
	if prio > n.prio {
		l, r := unidxSplit(n, key)
		return &pUnidxNode{key: key, item: item, prio: prio, left: l, right: r}
	}
	if key < n.key {
		nl := unidxSet(n.left, key, item)
		if nl == n.left {
			return n
		}
		return &pUnidxNode{key: n.key, item: n.item, prio: n.prio, left: nl, right: n.right}
	}
	nr := unidxSet(n.right, key, item)
	if nr == n.right {
		return n
	}
	return &pUnidxNode{key: n.key, item: n.item, prio: n.prio, left: n.left, right: nr}
}

func unidxDelete(n *pUnidxNode, key string) *pUnidxNode {
	if n == nil {
		return nil
	}
	if key == n.key {
		return unidxMerge(n.left, n.right)
	}
	if key < n.key {
		nl := unidxDelete(n.left, key)
		if nl == n.left {
			return n
		}
		if nl == nil && n.right == nil {
			return nil
		}
		return &pUnidxNode{key: n.key, item: n.item, prio: n.prio, left: nl, right: n.right}
	}
	nr := unidxDelete(n.right, key)
	if nr == n.right {
		return n
	}
	if nr == nil && n.left == nil {
		return nil
	}
	return &pUnidxNode{key: n.key, item: n.item, prio: n.prio, left: n.left, right: nr}
}

func unidxForEachNode(n *pUnidxNode, visit func(ivItem)) {
	if n == nil {
		return
	}
	unidxForEachNode(n.left, visit)
	visit(n.item)
	unidxForEachNode(n.right, visit)
}

// pPartitionIndex indexes all valid slots in one address-space partition
// (frame, constant, or other). Buckets with distinct (objectID, baseVersion)
// within the same space conservatively MayAlias each other per addrIntervalsAlias.
type pPartitionIndex struct {
	buckets   *pBucketNode
	unindexed *pUnidxNode
}

func (pi *pPartitionIndex) insert(desc addrDesc, regID int, slotKey string, stats *memPerfStats) *pPartitionIndex {
	bk, start, last, ok := intervalKeyOf(desc)
	var nextBuckets *pBucketNode
	var nextUnidx *pUnidxNode
	if pi != nil {
		nextBuckets = pi.buckets
		nextUnidx = pi.unindexed
	}
	if !ok {
		uk := slotKey
		if uk == "" {
			uk = canonicalRegionKey(desc)
		}
		item := ivItem{regID: regID, slotKey: slotKey}
		nextUnidx = unidxSet(nextUnidx, uk, item)
		return &pPartitionIndex{buckets: nextBuckets, unindexed: nextUnidx}
	}
	old := bucketGet(nextBuckets, bk)
	nextBuckets = bucketSet(nextBuckets, bk, old.insert(ivItem{start: start, last: last, regID: regID, slotKey: slotKey}, stats))
	return &pPartitionIndex{buckets: nextBuckets, unindexed: nextUnidx}
}

func (pi *pPartitionIndex) delete(desc addrDesc, regID int, slotKey string, stats *memPerfStats) *pPartitionIndex {
	if pi == nil {
		return nil
	}
	bk, start, last, ok := intervalKeyOf(desc)
	if !ok {
		if pi.unindexed == nil {
			return pi
		}
		uk := slotKey
		if uk == "" {
			uk = canonicalRegionKey(desc)
		}
		nu := unidxDelete(pi.unindexed, uk)
		if nu == pi.unindexed {
			return pi
		}
		if nu == nil && pi.buckets == nil {
			return nil
		}
		return &pPartitionIndex{buckets: pi.buckets, unindexed: nu}
	}
	oldB := bucketGet(pi.buckets, bk)
	if oldB == nil {
		return pi
	}
	newB := oldB.delete(ivItem{start: start, last: last, regID: regID, slotKey: slotKey}, stats)
	if newB == oldB {
		return pi
	}
	nb := bucketSet(pi.buckets, bk, newB)
	if nb == nil && pi.unindexed == nil {
		return nil
	}
	return &pPartitionIndex{buckets: nb, unindexed: pi.unindexed}
}

func (pi *pPartitionIndex) queryMayOverlap(desc addrDesc, stats *memPerfStats, visit func(ivItem)) {
	if pi == nil {
		return
	}
	unidxForEachNode(pi.unindexed, func(it ivItem) {
		if stats != nil {
			stats.IndexNodeVisits++
			stats.ActualOverlaps++
		}
		visit(it)
	})
	bk, qStart, qLast, ok := intervalKeyOf(desc)
	if !ok {
		bucketForEachNode(pi.buckets, func(_ memBucketKey, b *pIntervalBucket) {
			b.forEach(stats, visit)
		})
		return
	}
	bucketForEachNode(pi.buckets, func(obk memBucketKey, b *pIntervalBucket) {
		if obk == bk {
			b.queryOverlap(qStart, qLast, stats, visit)
		} else {
			// Distinct objectID or baseVersion in the same space conservatively MayAlias.
			b.forEach(stats, visit)
		}
	})
}

// ---------------------------------------------------------------------------
// Persistent String-Keyed AVL Map for Runtime Slot Snapshots (memSnapV2)
// ---------------------------------------------------------------------------

type pSlotEntry struct {
	key      string
	valid    bool
	gen      uint32
	kind     memorySlotKind
	val      ssa.Value
	width    int64
	interval slotInterval
}

type pSlotNode struct {
	key    string
	entry  pSlotEntry
	height int8
	left   *pSlotNode
	right  *pSlotNode
}

func slotHeight(n *pSlotNode) int8 {
	if n == nil {
		return 0
	}
	return n.height
}

func makeSlotNode(key string, entry pSlotEntry, left, right *pSlotNode, stats *memPerfStats) *pSlotNode {
	if stats != nil {
		stats.NewTreeNodes++
	}
	h := slotHeight(left)
	if rh := slotHeight(right); rh > h {
		h = rh
	}
	return &pSlotNode{key: key, entry: entry, height: h + 1, left: left, right: right}
}

func slotBalance(key string, entry pSlotEntry, left, right *pSlotNode, stats *memPerfStats) *pSlotNode {
	bf := int(slotHeight(left)) - int(slotHeight(right))
	if bf > 1 {
		if slotHeight(left.left) >= slotHeight(left.right) {
			return makeSlotNode(left.key, left.entry, left.left, makeSlotNode(key, entry, left.right, right, stats), stats)
		}
		lr := left.right
		return makeSlotNode(
			lr.key, lr.entry,
			makeSlotNode(left.key, left.entry, left.left, lr.left, stats),
			makeSlotNode(key, entry, lr.right, right, stats),
			stats,
		)
	}
	if bf < -1 {
		if slotHeight(right.right) >= slotHeight(right.left) {
			return makeSlotNode(right.key, right.entry, makeSlotNode(key, entry, left, right.left, stats), right.right, stats)
		}
		rl := right.left
		return makeSlotNode(
			rl.key, rl.entry,
			makeSlotNode(key, entry, left, rl.left, stats),
			makeSlotNode(right.key, right.entry, rl.right, right.right, stats),
			stats,
		)
	}
	return makeSlotNode(key, entry, left, right, stats)
}

func slotGet(n *pSlotNode, key string) (pSlotEntry, bool) {
	for n != nil {
		if key == n.key {
			return n.entry, true
		}
		if key < n.key {
			n = n.left
		} else {
			n = n.right
		}
	}
	return pSlotEntry{}, false
}

func slotPut(n *pSlotNode, entry pSlotEntry, stats *memPerfStats) *pSlotNode {
	if n == nil {
		return makeSlotNode(entry.key, entry, nil, nil, stats)
	}
	if entry.key == n.key {
		return makeSlotNode(entry.key, entry, n.left, n.right, stats)
	}
	if entry.key < n.key {
		return slotBalance(n.key, n.entry, slotPut(n.left, entry, stats), n.right, stats)
	}
	return slotBalance(n.key, n.entry, n.left, slotPut(n.right, entry, stats), stats)
}

// memSnapV2 is an immutable, path-copied per-block memory forwarding snapshot.
// Partition epochs allow O(1) partition invalidation without scanning byKey, and
// persistent interval indices allow O(log S + k) overlap detection.
type memSnapV2 struct {
	byKey    *pSlotNode
	frameIdx *pPartitionIndex
	constIdx *pPartitionIndex
	frameGen uint32
	constGen uint32
	otherGen uint32
}

func (s memSnapV2) genFor(kind memorySlotKind) uint32 {
	switch kind {
	case memorySlotFrame:
		return s.frameGen
	case memorySlotConstant:
		return s.constGen
	default:
		return s.otherGen
	}
}

func (s memSnapV2) isEntryValid(e pSlotEntry) bool {
	return e.valid && e.gen == s.genFor(e.kind)
}

func (s memSnapV2) lookup(key string) (pSlotEntry, bool) {
	e, ok := slotGet(s.byKey, key)
	if !ok {
		return pSlotEntry{}, false
	}
	if !s.isEntryValid(e) {
		e.valid = false
		e.val = nil
		e.width = 0
		e.interval = slotInterval{}
	}
	return e, true
}

func (s memSnapV2) invalidatePartition(kind memorySlotKind) memSnapV2 {
	switch kind {
	case memorySlotFrame:
		s.frameGen++
		s.frameIdx = nil
	case memorySlotConstant:
		s.constGen++
		s.constIdx = nil
	default:
		s.otherGen++
	}
	return s
}

func (s memSnapV2) invalidateSlot(key string, stats *memPerfStats) memSnapV2 {
	old, ok := slotGet(s.byKey, key)
	if ok && s.isEntryValid(old) {
		switch old.kind {
		case memorySlotFrame:
			s.frameIdx = s.frameIdx.delete(old.interval.toAddrDesc(), -1, key, stats)
		case memorySlotConstant:
			s.constIdx = s.constIdx.delete(old.interval.toAddrDesc(), -1, key, stats)
		}
	}
	kind := memorySlotOther
	if ok {
		kind = old.kind
	}
	s.byKey = slotPut(s.byKey, pSlotEntry{key: key, valid: false, gen: s.genFor(kind), kind: kind}, stats)
	return s
}

func (s memSnapV2) setSlot(key string, kind memorySlotKind, val ssa.Value, width int64, iv slotInterval, stats *memPerfStats) memSnapV2 {
	if old, ok := slotGet(s.byKey, key); ok && s.isEntryValid(old) {
		switch old.kind {
		case memorySlotFrame:
			s.frameIdx = s.frameIdx.delete(old.interval.toAddrDesc(), -1, key, stats)
		case memorySlotConstant:
			s.constIdx = s.constIdx.delete(old.interval.toAddrDesc(), -1, key, stats)
		}
	}
	entry := pSlotEntry{
		key:      key,
		valid:    true,
		gen:      s.genFor(kind),
		kind:     kind,
		val:      val,
		width:    width,
		interval: iv,
	}
	s.byKey = slotPut(s.byKey, entry, stats)
	switch kind {
	case memorySlotFrame:
		s.frameIdx = s.frameIdx.insert(iv.toAddrDesc(), -1, key, stats)
	case memorySlotConstant:
		s.constIdx = s.constIdx.insert(iv.toAddrDesc(), -1, key, stats)
	}
	return s
}

func (s memSnapV2) setSlotValue(key string, val ssa.Value, stats *memPerfStats) memSnapV2 {
	old, ok := slotGet(s.byKey, key)
	if !ok {
		return s
	}
	if !s.isEntryValid(old) {
		return s
	}
	old.val = val
	s.byKey = slotPut(s.byKey, old, stats)
	return s
}

// ---------------------------------------------------------------------------
// Persistent Int-Keyed AVL Map for Indexed Dataflow States (pRegMap)
// ---------------------------------------------------------------------------

type pRegNode struct {
	regID       int
	state       memRegState
	anchorBlock core.BlockID // deepest dominating StoreVer.BlockID on a single chain, or 0 if mixed
	height      int8
	left        *pRegNode
	right       *pRegNode
}

type pRegMap struct {
	defaultKind memLatKind
	root        *pRegNode
}

func regHeight(n *pRegNode) int8 {
	if n == nil {
		return 0
	}
	return n.height
}

func combineAnchorBlock(a, b core.BlockID, dominates func(core.BlockID, core.BlockID) bool) core.BlockID {
	if a == 0 || b == 0 {
		return 0
	}
	if a == b {
		return a
	}
	if dominates != nil {
		if dominates(a, b) {
			return b
		}
		if dominates(b, a) {
			return a
		}
	}
	return 0
}

func stateAnchorBlock(st memRegState, entry core.BlockID) core.BlockID {
	if st.Kind == memLatKnown && st.HasSingle && st.StoreVer.BlockID != 0 {
		return st.StoreVer.BlockID
	}
	return entry
}

func makeRegNode(id int, st memRegState, left, right *pRegNode, entry core.BlockID, dom func(core.BlockID, core.BlockID) bool, stats *memPerfStats) *pRegNode {
	if stats != nil {
		stats.NewTreeNodes++
	}
	h := regHeight(left)
	if rh := regHeight(right); rh > h {
		h = rh
	}
	anc := stateAnchorBlock(st, entry)
	if left != nil {
		anc = combineAnchorBlock(anc, left.anchorBlock, dom)
	}
	if right != nil {
		anc = combineAnchorBlock(anc, right.anchorBlock, dom)
	}
	return &pRegNode{regID: id, state: st, anchorBlock: anc, height: h + 1, left: left, right: right}
}

func regBalance(id int, st memRegState, left, right *pRegNode, entry core.BlockID, dom func(core.BlockID, core.BlockID) bool, stats *memPerfStats) *pRegNode {
	bf := int(regHeight(left)) - int(regHeight(right))
	if bf > 1 {
		if regHeight(left.left) >= regHeight(left.right) {
			return makeRegNode(left.regID, left.state, left.left, makeRegNode(id, st, left.right, right, entry, dom, stats), entry, dom, stats)
		}
		lr := left.right
		return makeRegNode(
			lr.regID, lr.state,
			makeRegNode(left.regID, left.state, left.left, lr.left, entry, dom, stats),
			makeRegNode(id, st, lr.right, right, entry, dom, stats),
			entry, dom, stats,
		)
	}
	if bf < -1 {
		if regHeight(right.right) >= regHeight(right.left) {
			return makeRegNode(right.regID, right.state, makeRegNode(id, st, left, right.left, entry, dom, stats), right.right, entry, dom, stats)
		}
		rl := right.left
		return makeRegNode(
			rl.regID, rl.state,
			makeRegNode(id, st, left, rl.left, entry, dom, stats),
			makeRegNode(right.regID, right.state, rl.right, right.right, entry, dom, stats),
			entry, dom, stats,
		)
	}
	return makeRegNode(id, st, left, right, entry, dom, stats)
}

func regGet(n *pRegNode, id int) (memRegState, bool) {
	for n != nil {
		if id == n.regID {
			return n.state, true
		}
		if id < n.regID {
			n = n.left
		} else {
			n = n.right
		}
	}
	return memRegState{}, false
}

func regPut(n *pRegNode, id int, st memRegState, entry core.BlockID, dom func(core.BlockID, core.BlockID) bool, stats *memPerfStats) *pRegNode {
	if n == nil {
		return makeRegNode(id, st, nil, nil, entry, dom, stats)
	}
	if id == n.regID {
		if equalMemRegState(n.state, st) {
			return n
		}
		return makeRegNode(id, st, n.left, n.right, entry, dom, stats)
	}
	if id < n.regID {
		nl := regPut(n.left, id, st, entry, dom, stats)
		if nl == n.left {
			return n
		}
		return regBalance(n.regID, n.state, nl, n.right, entry, dom, stats)
	}
	nr := regPut(n.right, id, st, entry, dom, stats)
	if nr == n.right {
		return n
	}
	return regBalance(n.regID, n.state, n.left, nr, entry, dom, stats)
}

func regPopMin(n *pRegNode, entry core.BlockID, dom func(core.BlockID, core.BlockID) bool, stats *memPerfStats) (int, memRegState, *pRegNode) {
	if n.left == nil {
		return n.regID, n.state, n.right
	}
	id, st, nl := regPopMin(n.left, entry, dom, stats)
	return id, st, regBalance(n.regID, n.state, nl, n.right, entry, dom, stats)
}

func regDelete(n *pRegNode, id int, entry core.BlockID, dom func(core.BlockID, core.BlockID) bool, stats *memPerfStats) *pRegNode {
	if n == nil {
		return nil
	}
	if id < n.regID {
		nl := regDelete(n.left, id, entry, dom, stats)
		if nl == n.left {
			return n
		}
		return regBalance(n.regID, n.state, nl, n.right, entry, dom, stats)
	}
	if id > n.regID {
		nr := regDelete(n.right, id, entry, dom, stats)
		if nr == n.right {
			return n
		}
		return regBalance(n.regID, n.state, n.left, nr, entry, dom, stats)
	}
	if n.left == nil {
		return n.right
	}
	if n.right == nil {
		return n.left
	}
	sid, sst, nr := regPopMin(n.right, entry, dom, stats)
	return regBalance(sid, sst, n.left, nr, entry, dom, stats)
}

func (m pRegMap) get(id int) memRegState {
	if st, ok := regGet(m.root, id); ok {
		return st
	}
	return memRegState{Kind: m.defaultKind}
}

func (m pRegMap) set(id int, st memRegState, entry core.BlockID, dom func(core.BlockID, core.BlockID) bool, stats *memPerfStats) pRegMap {
	if st.Kind == m.defaultKind && st.Kind != memLatKnown {
		return pRegMap{defaultKind: m.defaultKind, root: regDelete(m.root, id, entry, dom, stats)}
	}
	return pRegMap{defaultKind: m.defaultKind, root: regPut(m.root, id, st, entry, dom, stats)}
}

func regForEach(n *pRegNode, visit func(int, memRegState)) {
	if n == nil {
		return
	}
	regForEach(n.left, visit)
	visit(n.regID, n.state)
	regForEach(n.right, visit)
}

// equalPRegMap checks exact semantic equality between two persistent dataflow
// maps, short-circuiting immediately when both share the same root pointer.
type regCursor struct {
	stack   [256]*pRegNode
	n       int
	cur     *pRegNode
	def     memLatKind
	started bool
}

func (c *regCursor) pushLeft(n *pRegNode) {
	for n != nil && c.n < len(c.stack) {
		c.stack[c.n] = n
		c.n++
		n = n.left
	}
}

func (c *regCursor) next(root *pRegNode) (int, memRegState, bool) {
	if !c.started {
		c.started = true
		c.pushLeft(root)
	}
	for c.n > 0 {
		c.n--
		n := c.stack[c.n]
		c.cur = n.right
		if !(n.state.Kind != c.def || n.state.Kind == memLatKnown) {
			if c.cur != nil {
				c.pushLeft(c.cur)
			}
			continue
		}
		if c.cur != nil {
			c.pushLeft(c.cur)
		}
		return n.regID, n.state, true
	}
	return 0, memRegState{}, false
}

func equalPRegMap(a, b pRegMap) bool {
	if a.defaultKind == b.defaultKind && a.root == b.root {
		return true
	}
	if a.defaultKind != b.defaultKind {
		return false
	}
	var equalNodes func(x, y *pRegNode) bool
	equalNodes = func(x, y *pRegNode) bool {
		if x == y {
			return true
		}
		if x == nil || y == nil {
			return false
		}
		if x.regID != y.regID || !equalMemRegState(x.state, y.state) {
			return false
		}
		return equalNodes(x.left, y.left) && equalNodes(x.right, y.right)
	}
	if equalNodes(a.root, b.root) {
		return true
	}
	// Structurally different AVL shapes can still represent the same key->state map.
	// Compare ordered entries with stack cursors and no slice allocations.
	var sa, sb regCursor
	sa.def, sb.def = a.defaultKind, b.defaultKind
	for {
		ida, sta, oka := sa.next(a.root)
		idb, stb, okb := sb.next(b.root)
		if !oka || !okb {
			return oka == okb
		}
		if ida != idb || !equalMemRegState(sta, stb) {
			return false
		}
	}
}

// meetPRegMap computes the exact lattice meet of two persistent dataflow maps.
// Identical shared subtrees whose anchorBlock dominates blockID are reused in
// O(1); never uses hashes or idom-value equality shortcuts.
func meetPRegMap(a, b pRegMap, entry, blockID core.BlockID, dominates func(core.BlockID, core.BlockID) bool, stats *memPerfStats) pRegMap {
	if a.defaultKind == memLatBottom && a.root == nil {
		return b
	}
	if b.defaultKind == memLatBottom && b.root == nil {
		return a
	}
	if a.defaultKind == memLatTop && a.root == nil {
		return a
	}
	if b.defaultKind == memLatTop && b.root == nil {
		return b
	}
	if a.defaultKind == b.defaultKind && a.root == b.root {
		if a.root == nil {
			return a
		}
		if a.root.anchorBlock != 0 && dominates(a.root.anchorBlock, blockID) {
			return a
		}
	}
	// When both maps have defaultKind == memLatTop, any key absent from either
	// map meets to Top. Re-use identical subtrees via recursive meet when shapes
	// overlap; split on differing keys.
	if a.defaultKind == memLatTop && b.defaultKind == memLatTop {
		var split func(n *pRegNode, key int) (left *pRegNode, mid *pRegNode, right *pRegNode)
		var join func(l, r *pRegNode) *pRegNode
		var joinWith func(l *pRegNode, id int, st memRegState, r *pRegNode) *pRegNode

		joinWith = func(l *pRegNode, id int, st memRegState, r *pRegNode) *pRegNode {
			lh, rh := int(regHeight(l)), int(regHeight(r))
			if lh > rh+1 {
				return regBalance(l.regID, l.state, l.left, joinWith(l.right, id, st, r), entry, dominates, stats)
			}
			if rh > lh+1 {
				return regBalance(r.regID, r.state, joinWith(l, id, st, r.left), r.right, entry, dominates, stats)
			}
			return makeRegNode(id, st, l, r, entry, dominates, stats)
		}
		join = func(l, r *pRegNode) *pRegNode {
			if l == nil {
				return r
			}
			if r == nil {
				return l
			}
			minID, minSt, rr := regPopMin(r, entry, dominates, stats)
			return joinWith(l, minID, minSt, rr)
		}
		split = func(n *pRegNode, key int) (*pRegNode, *pRegNode, *pRegNode) {
			if n == nil {
				return nil, nil, nil
			}
			if key == n.regID {
				return n.left, n, n.right
			}
			if key < n.regID {
				ll, mid, lr := split(n.left, key)
				return ll, mid, joinWith(lr, n.regID, n.state, n.right)
			}
			rl, mid, rr := split(n.right, key)
			return joinWith(n.left, n.regID, n.state, rl), mid, rr
		}

		var meetTrees func(x, y *pRegNode) *pRegNode
		meetTrees = func(x, y *pRegNode) *pRegNode {
			if x == nil || y == nil {
				return nil
			}
			if x == y && x.anchorBlock != 0 && dominates(x.anchorBlock, blockID) {
				// Exact O(1) reuse of unchanged dominating subtree!
				return x
			}
			yl, ymid, yr := split(y, x.regID)
			nl := meetTrees(x.left, yl)
			nr := meetTrees(x.right, yr)
			if ymid != nil {
				m := meetMemRegState(x.state, ymid.state, blockID, dominates)
				if m.Kind == memLatKnown {
					return joinWith(nl, x.regID, m, nr)
				}
			}
			return join(nl, nr)
		}
		return pRegMap{defaultKind: memLatTop, root: meetTrees(a.root, b.root)}
	}

	// General fallback (different default kinds): union explicit keys from both maps.
	defKind := memLatTop
	if a.defaultKind == memLatBottom {
		defKind = b.defaultKind
	} else if b.defaultKind == memLatBottom {
		defKind = a.defaultKind
	}
	out := pRegMap{defaultKind: defKind}
	seen := make(map[int]bool)
	visit := func(id int) {
		if seen[id] {
			return
		}
		seen[id] = true
		m := meetMemRegState(a.get(id), b.get(id), blockID, dominates)
		out = out.set(id, m, entry, dominates, stats)
	}
	regForEach(a.root, func(id int, _ memRegState) { visit(id) })
	regForEach(b.root, func(id int, _ memRegState) { visit(id) })
	return out
}

// staticRegionIndex indexes all discovered dataflow regions[0..R-1] once by
// address space and bucket so each store/vecStore queries only overlapping
// regions in O(log R + k) instead of scanning all R regions.
type staticRegionIndex struct {
	frameIdx *pPartitionIndex
	constIdx *pPartitionIndex
	otherIdx *pPartitionIndex
	nonFrame []int // indices of all regions with Space != addrSpaceFrame
}

func buildStaticRegionIndex(regions []addrDesc, stats *memPerfStats) *staticRegionIndex {
	idx := &staticRegionIndex{}
	for r, d := range regions {
		switch d.Space {
		case addrSpaceFrame:
			idx.frameIdx = idx.frameIdx.insert(d, r, "", stats)
		case addrSpaceConstant:
			idx.constIdx = idx.constIdx.insert(d, r, "", stats)
			idx.nonFrame = append(idx.nonFrame, r)
		default:
			idx.otherIdx = idx.otherIdx.insert(d, r, "", stats)
			idx.nonFrame = append(idx.nonFrame, r)
		}
	}
	return idx
}

func (idx *staticRegionIndex) queryMayAlias(desc addrDesc, stats *memPerfStats, visit func(r int)) {
	if idx == nil {
		return
	}
	emit := func(it ivItem) {
		if it.regID >= 0 {
			visit(it.regID)
		}
	}
	if !desc.Known || desc.Bytes <= 0 || desc.Space == addrSpaceUnknown || desc.Space == addrSpacePointer {
		// Pointer or unknown address may alias frame, constant, and other regions.
		idx.frameIdx.queryMayOverlap(addrDesc{}, stats, emit)
		idx.constIdx.queryMayOverlap(addrDesc{}, stats, emit)
		idx.otherIdx.queryMayOverlap(desc, stats, emit)
		return
	}
	switch desc.Space {
	case addrSpaceFrame:
		idx.frameIdx.queryMayOverlap(desc, stats, emit)
		// Frame and constant are disjoint; pointer/other may alias frame.
		idx.otherIdx.queryMayOverlap(addrDesc{}, stats, emit)
	case addrSpaceConstant:
		idx.constIdx.queryMayOverlap(desc, stats, emit)
		idx.otherIdx.queryMayOverlap(addrDesc{}, stats, emit)
	}
}

// extractAddrBaseRegs walks the LowIR definition DAG of an address operand and
// collects every canonical register name it depends on (avoiding substring
// matching bugs such as "r1" matching "r10").
func (c *converter) extractAddrBaseRegs(operand core.Operand) []string {
	if operand.Kind == core.OperandRegister {
		if canon := c.registerView(operand.Name, operand.Type.Bits).canonical; canon != "" {
			return []string{canon}
		}
		return nil
	}
	if operand.Kind != core.OperandValue {
		return nil
	}
	var out []string
	seenReg := make(map[string]bool, 4)
	visited := make(map[core.ValueID]bool, 8)
	var walk func(id core.ValueID, depth int)
	walk = func(id core.ValueID, depth int) {
		if depth > 24 || visited[id] {
			return
		}
		visited[id] = true
		def, ok := c.defOf(id)
		if !ok {
			return
		}
		if def.Kind == core.OpReadRegister && len(def.Operands) > 0 {
			if canon := c.registerView(def.Operands[0].Name, def.Operands[0].Type.Bits).canonical; canon != "" && !seenReg[canon] {
				seenReg[canon] = true
				out = append(out, canon)
			}
			return
		}
		for _, op := range def.Operands {
			if op.Kind == core.OperandRegister {
				if canon := c.registerView(op.Name, op.Type.Bits).canonical; canon != "" && !seenReg[canon] {
					seenReg[canon] = true
					out = append(out, canon)
				}
			} else if op.Kind == core.OperandValue {
				walk(op.Value, depth+1)
			}
		}
	}
	walk(operand.Value, 0)
	return out
}
