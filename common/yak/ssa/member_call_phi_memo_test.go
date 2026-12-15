package ssa

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

// emitPhiDiamond builds depth nested diamonds that reconverge on the same
// previous phi:
//
//	prev <- phi(left, right); left = phi(prev, a); right = phi(prev, b)
//
// Reading a member of the top phi expands prev once per path, so a
// depth-only recursion guard costs 2^depth reads of the same node.
func emitPhiDiamond(builder *FunctionBuilder, depth int, a, b Value) Value {
	prev := builder.EmitPhi("diamond-0", Values{a, b})
	for i := 1; i <= depth; i++ {
		left := builder.EmitPhi(fmt.Sprintf("diamond-%d-left", i), Values{prev, a})
		right := builder.EmitPhi(fmt.Sprintf("diamond-%d-right", i), Values{prev, b})
		prev = builder.EmitPhi(fmt.Sprintf("diamond-%d", i), Values{left, right})
	}
	return prev
}

func countBlockPhis(builder *FunctionBuilder) int {
	return len(builder.CurrentBlock.Phis)
}

// A member read of a reconverging phi DAG must stay linear in the number of
// distinct nodes. Before per-read result reuse it emitted one phi per path,
// which is 2^depth for the diamond above and made minified JS bundles spin for
// tens of minutes.
func TestReadPhiMemberDAGKeepsLinearWork(t *testing.T) {
	const depth = 12

	_, builder := newTestBuilder(t)
	key := builder.EmitConstInst("field")
	a := emitObject(builder, "a")
	b := emitObject(builder, "b")
	aMember := builder.EmitConstInst("from-a")
	bMember := builder.EmitConstInst("from-b")
	setMemberCallRelationship(a, key, aMember)
	setMemberCallRelationship(b, key, bMember)

	top := emitPhiDiamond(builder, depth, a, b)
	before := countBlockPhis(builder)

	read := builder.ReadMemberCallValue(top, key)
	require.NotNil(t, read)

	emitted := countBlockPhis(builder) - before
	// With result reuse each distinct phi node is read once and contributes a
	// bounded number of emitted phis. 2^depth (4096) does not fit.
	require.LessOrEqual(t, emitted, 4*depth,
		"reading a reconverging phi DAG must not emit one phi per path; depth=%d emitted=%d", depth, emitted)

	// The result must still reach both leaf members.
	seen := map[int64]struct{}{}
	var walk func(value Value, visit map[int64]struct{})
	walk = func(value Value, visit map[int64]struct{}) {
		if value == nil {
			return
		}
		if _, ok := visit[value.GetId()]; ok {
			return
		}
		visit[value.GetId()] = struct{}{}
		seen[value.GetId()] = struct{}{}
		if phi, ok := ToPhi(value); ok {
			for _, edge := range phi.GetValues() {
				walk(edge, visit)
			}
		}
	}
	walk(read, map[int64]struct{}{})
	_, hasA := seen[aMember.GetId()]
	_, hasB := seen[bMember.GetId()]
	require.True(t, hasA, "read result must reach the member of the first leaf")
	require.True(t, hasB, "read result must reach the member of the second leaf")
}

// Result reuse is scoped to a single read. A later write that changes a member
// must be visible to the next read; caching across writes would resurrect a
// stale value.
func TestReadPhiMemberSeesMemberWritesBetweenReads(t *testing.T) {
	_, builder := newTestBuilder(t)
	key := builder.EmitConstInst("field")
	a := emitObject(builder, "a")
	b := emitObject(builder, "b")
	oldMember := builder.EmitConstInst("old")
	newMember := builder.EmitConstInst("new")
	setMemberCallRelationship(a, key, oldMember)
	setMemberCallRelationship(b, key, oldMember)

	top := emitPhiDiamond(builder, 2, a, b)
	first := builder.ReadMemberCallValue(top, key)
	require.NotNil(t, first)

	replaced := emitObject(builder, "replaced-a")
	setMemberCallRelationship(replaced, key, newMember)
	setMemberCallRelationship(a, key, newMember)

	second := builder.ReadMemberCallValue(top, key)
	require.NotNil(t, second)

	seen := map[int64]struct{}{}
	var walk func(value Value, visit map[int64]struct{})
	walk = func(value Value, visit map[int64]struct{}) {
		if value == nil {
			return
		}
		if _, ok := visit[value.GetId()]; ok {
			return
		}
		visit[value.GetId()] = struct{}{}
		seen[value.GetId()] = struct{}{}
		if phi, ok := ToPhi(value); ok {
			for _, edge := range phi.GetValues() {
				walk(edge, visit)
			}
		}
	}
	walk(second, map[int64]struct{}{})
	_, hasNew := seen[newMember.GetId()]
	require.True(t, hasNew, "second read must observe the replaced member")
}

// emitPhiBinaryTree builds a tree of distinct phi nodes: every internal node
// merges two fresh subtrees, so no node repeats and neither the cycle guard nor
// the per-read result cache can cut the walk. A member read used to expand the
// whole tree, which is 2^depth emitted phis for depth d.
func emitPhiBinaryTree(builder *FunctionBuilder, depth int, a, b Value) Value {
	if depth <= 0 {
		return builder.EmitPhi("tree-leaf", Values{a, b})
	}
	left := emitPhiBinaryTree(builder, depth-1, a, b)
	right := emitPhiBinaryTree(builder, depth-1, a, b)
	return builder.EmitPhi("tree-node", Values{left, right})
}

// A phi chain that never repeats a node must stop at the per-read node budget
// instead of expanding the full tree. php-src Zend hit this shape and one member
// read never finished.
func TestReadPhiMemberTreeStopsAtNodeBudget(t *testing.T) {
	for _, depth := range []int{1, 10, 11, 12} {

		_, builder := newTestBuilder(t)
		key := builder.EmitConstInst("field")
		a := emitObject(builder, "a")
		b := emitObject(builder, "b")
		setMemberCallRelationship(a, key, builder.EmitConstInst("from-a"))
		setMemberCallRelationship(b, key, builder.EmitConstInst("from-b"))

		top := emitPhiBinaryTree(builder, depth, a, b)
		before := countBlockPhis(builder)
		require.NotNil(t, builder.ReadMemberCallValue(top, key))
		emitted := countBlockPhis(builder) - before
		require.LessOrEqual(t, emitted, memberCallReadMaxNodes+32,
			"member read must stop at the node budget, emitted %d phis", emitted)
		require.Equal(t, 1<<(depth+1)-1 > memberCallReadMaxNodes, builder.GetProgram().HasMemberLimits(), "depth %d", depth)
	}
}

func TestMemberCallReadVisitSetNodeBudget(t *testing.T) {
	var v memberCallReadVisitSet
	key := memberCallReadVisitKey{objectID: 1, keyID: 2}
	for i := 0; i < memberCallReadMaxNodes; i++ {
		v.push(memberCallReadVisitKey{objectID: int64(i + 10)})
	}
	require.False(t, v.exhausted)
	v.push(key)
	require.True(t, v.exhausted)
	v.remember(key, nil)
	_, ok := v.lookup(key)
	require.False(t, ok, "a truncated read must not cache its result")
}

func TestCyclicMemberDiamond(t *testing.T) {
	for _, depth := range []int{1, 4, 12, 20} {
		for _, nested := range []bool{false, true} {
			t.Run(fmt.Sprintf("depth_%d_nested_%v", depth, nested), func(t *testing.T) {
				_, b := newTestBuilder(t)
				left, right, exit := emitObject(b, "left"), emitObject(b, "right"), emitObject(b, "exit")
				field, other := b.EmitConstInst("field"), b.EmitConstInst("other")
				a, c, d := b.EmitConstInst("entry"), b.EmitConstInst("update"), b.EmitConstInst("unrelated")
				setMemberCallRelationship(left, field, a)
				setMemberCallRelationship(right, field, c)
				setMemberCallRelationship(left, other, d)
				setMemberCallRelationship(right, other, d)
				loop := b.EmitPhi("loop", Values{left, exit})
				join := emitPhiDiamond(b, depth, loop, right)
				loop.ReplaceValue(exit, join)
				var root Value = loop
				if nested {
					root = b.EmitPhi("root", Values{right, loop})
				}
				read := func(key Value) map[int64]bool {
					var trace memberCallReadVisitSet
					value := b.readMemberCallValueExWithVisited(root, key, false, &trace)
					require.NotNil(t, value)
					require.False(t, trace.exhausted)
					require.LessOrEqual(t, trace.nodes, 3*depth+3)
					require.Nil(t, trace.cycle)
					seen := map[int64]bool{}
					var walk func(Value)
					walk = func(v Value) {
						if v == nil || seen[v.GetId()] {
							return
						}
						seen[v.GetId()] = true
						if phi, ok := ToPhi(v); ok {
							for _, edge := range phi.GetValues() {
								walk(edge)
							}
						}
					}
					walk(value)
					return seen
				}
				reached := read(field)
				require.True(t, reached[a.GetId()])
				require.True(t, reached[c.GetId()])
				require.False(t, reached[d.GetId()])
				sibling := read(other)
				require.False(t, sibling[a.GetId()] || sibling[c.GetId()])
				require.True(t, sibling[d.GetId()])
			})
		}
	}
}

func TestMemberReadCycleScope(t *testing.T) {
	_, b := newTestBuilder(t)
	value := b.EmitConstInst(42)
	for _, extra := range []int{0, memberCallReadVisitStackDepth + 1} {
		var trace memberCallReadVisitSet
		for j := 0; j < extra; j++ {
			trace.push(memberCallReadVisitKey{objectID: int64(100 + j)})
		}
		outer, inner := memberCallReadVisitKey{objectID: 1}, memberCallReadVisitKey{objectID: 2}
		shared, parent := memberCallReadVisitKey{objectID: 3}, memberCallReadVisitKey{objectID: 4}
		off := trace.push(outer)
		trace.backEdge(outer)
		trace.complete(shared, value, 0)
		start := trace.fallbacks
		v, ok := trace.lookup(shared)
		require.True(t, ok)
		require.Equal(t, value, v)
		trace.complete(parent, value, start)
		// A second active cycle invalidates the first even if the first
		// ancestor is still on the stack. A parent that observed both
		// cycles cannot be retained under either one.
		off2 := trace.push(inner)
		trace.backEdge(inner)
		trace.complete(parent, value, start)
		_, ok = trace.lookup(shared)
		require.False(t, ok)
		_, ok = trace.lookup(parent)
		require.False(t, ok)
		trace.backEdge(outer)
		_, ok = trace.lookup(shared)
		require.False(t, ok)
		trace.complete(shared, value, trace.fallbacks-1)
		trace.pop(inner, off2)
		_, ok = trace.lookup(shared)
		require.True(t, ok)
		trace.pop(outer, off)
		_, ok = trace.lookup(shared)
		require.False(t, ok)
	}
}

// Each diamond refers to two active loop headers. Switching between those
// headers used to evict every cached branch before its sibling could use it.
func TestMemberReadInterleavedBackEdges(t *testing.T) {
	_, b := newTestBuilder(t)
	left, right, exit := emitObject(b, "left"), emitObject(b, "right"), emitObject(b, "exit")
	field := b.EmitConstInst("field")
	first, second := b.EmitConstInst("first"), b.EmitConstInst("second")
	setMemberCallRelationship(left, field, first)
	setMemberCallRelationship(right, field, second)
	outer := b.EmitPhi("outer", Values{left, exit})
	inner := b.EmitPhi("inner", Values{right, exit})
	outer.ReplaceValue(exit, inner)
	join := emitPhiDiamond(b, 28, outer, inner)
	inner.ReplaceValue(exit, join)
	var trace memberCallReadVisitSet
	result := b.readMemberCallValueExWithVisited(outer, field, false, &trace)
	require.False(t, trace.exhausted)
	require.False(t, b.GetProgram().HasMemberLimits())
	require.Less(t, trace.nodes, 300)
	require.True(t, trace.isEmpty())

	reached := make(map[int64]bool)
	work := Values{result}
	for len(work) > 0 {
		v := work[len(work)-1]
		work = work[:len(work)-1]
		if reached[v.GetId()] {
			continue
		}
		reached[v.GetId()] = true
		if phi, ok := ToPhi(v); ok {
			work = append(work, phi.GetValues()...)
		}
	}
	require.True(t, reached[first.GetId()])
	require.True(t, reached[second.GetId()])
}

func TestMemberReadPathConditions(t *testing.T) {
	_, b := newTestBuilder(t)
	value := b.EmitConstInst(42)
	var s memberCallReadVisitSet
	s.startPaths()
	p := s.paths
	key := func(n int64) memberCallReadVisitKey { return memberCallReadVisitKey{objectID: n} }
	for i := int64(1); i < 80; i++ {
		p.slot(key(i))
	}
	// A descendant reaching an active header and an inactive node
	// across two bitset words records both decisions.
	header, child, extra := key(2), key(70), key(71)
	p.activate(header)
	p.visit(header)
	p.visit(child)
	slot := p.slot(key(1))
	p.complete(slot, nil, value)
	p.activate(extra)
	p.frame = nil
	v, ok := p.lookup(slot)
	require.True(t, ok)
	require.Same(t, value, v)
	parent := p.slot(key(4))
	p.complete(parent, nil, value)
	p.activate(child)
	_, ok = p.lookup(slot)
	require.False(t, ok, "a formerly expanded child would now be a back edge")
	_, ok = p.lookup(parent)
	require.False(t, ok, "a cache hit must propagate the child's dependencies")
	p.active[1] = 0
	p.active[0] = 0
	_, ok = p.lookup(slot)
	require.False(t, ok, "a former back edge would now expand")
}
