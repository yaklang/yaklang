package ssa

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

func TestValueConcurrentOptionalStorage(t *testing.T) {
	v := NewValue()
	require.Nil(t, v.getVariablesMap())
	require.Nil(t, v.getMaskMap())
	require.Empty(t, v.snapshotLinks())
	require.Nil(t, v.links)
	var wg sync.WaitGroup
	var masks [16]*valueMaskMap
	var variables [16]*valueVariableMap
	for i := range masks {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			peer := &Call{}
			peer.initValue()
			peer.SetId(int64(i + 1))
			_ = v.getVariablesMap()
			_ = v.getMaskMap()
			masks[i] = v.getMaskMap(true)
			variables[i] = v.getVariablesMap(true)
			v.SetReference(peer)
			v.AddPointer(peer)
			v.AddOccultation(peer)
			_ = v.snapshotLinks()
		}(i)
	}
	wg.Wait()
	for i := range masks {
		require.Same(t, masks[0], masks[i])
		require.Same(t, variables[0], variables[i])
	}
	before := v.snapshotLinks()
	require.Len(t, before.pointer, len(masks))
	require.ElementsMatch(t, before.pointer, before.occultation)
	require.Contains(t, before.pointer, before.reference)
	peer := &Call{}
	peer.initValue()
	peer.SetId(42)
	v.AddPointer(peer)
	v.AddOccultation(peer)
	v.SetReference(peer)
	require.NotContains(t, before.pointer, int64(42))
	require.NotContains(t, before.occultation, int64(42))
	require.NotEqual(t, int64(42), before.reference)
}

func TestValueLinksPersistAfterRelease(t *testing.T) {
	prog := newResidentDeltaProgram(t)
	b := prog.GetAndCreateFunctionBuilder("", "links")
	left, right := b.EmitUndefined("left"), b.EmitUndefined("right")
	value := b.EmitBinOp(OpAdd, left, right)
	b.Finish()
	store := prog.Cache.instructions
	require.NoError(t, store.residentCache.Flush(false))
	value.SetReference(left)
	value.AddPointer(right)
	value.AddOccultation(right)
	value.AddOccultation(left)
	require.NoError(t, store.Close(nil))
	row := ssadb.GetIrCodeItemById(ssadb.GetDB(), prog.Name, value.GetId())
	require.NotNil(t, row)
	require.Equal(t, left.GetId(), row.Point)
	require.Equal(t, []int64{right.GetId()}, []int64(row.Pointer))
	require.Equal(t, []int64{right.GetId(), left.GetId()}, []int64(row.Occulatation))
	loaded, err := NewLazyInstructionFromIrCode(row, prog)
	require.NoError(t, err)
	bin, ok := ToBinOp(loaded)
	require.True(t, ok)
	require.Equal(t, value.getAnValue().snapshotLinks(), bin.snapshotLinks())
}

func TestDeferGuardStartsEmptyAndPreservesFirstInstruction(t *testing.T) {
	var v anInstruction
	_, _, ok := v.DeferGuard()
	require.False(t, ok)
	v.MarkDeferGuard(7, 0)
	v.MarkDeferGuard(-1, 9)
	block, after, ok := v.DeferGuard()
	require.True(t, ok)
	require.EqualValues(t, 7, block)
	require.Zero(t, after)
	v.MarkDeferGuard(8, 20)
	block, after, ok = v.DeferGuard()
	require.True(t, ok)
	require.EqualValues(t, 8, block)
	require.EqualValues(t, 20, after)
}

func TestFullTypeNamesEmptyStoreAndRewrite(t *testing.T) {
	var n orderedTypeNames
	require.Nil(t, n.list())
	require.False(t, n.set(nil))
	require.False(t, n.add(""))
	require.Nil(t, n.store.Load())
	n.rewrite(func(before []string) []string {
		require.Empty(t, before)
		return []string{"first"}
	})
	require.Equal(t, []string{"first"}, n.list())
	require.EqualValues(t, 1, n.generation())
	require.True(t, n.set(nil))
	require.Empty(t, n.list())
	require.EqualValues(t, 2, n.generation())
}

func TestLazyInstructionSharedRelations(t *testing.T) {
	_, b := newTestBuilder(t)
	value := b.EmitUndefined("row")
	row := &LazyInstruction{id: value.GetId(), Instruction: value, ir: &ssadb.IrCode{}}
	require.False(t, row.ShouldSave())
	require.False(t, row.HasUsers())
	require.False(t, row.IsMember())
	require.False(t, row.IsObject())
	require.False(t, row.materialized.Load())

	member := b.EmitUndefined("column")
	owner := b.EmitUndefined("owner")
	key := b.EmitConstInstPlaceholder("key")
	var wg sync.WaitGroup
	const workers = 12
	for i := 0; i < workers; i++ {
		user := &Call{}
		user.initValue()
		user.SetId(int64(1000 + i))
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 32; j++ {
				row.AddUser(user)
				_ = row.ShouldSave()
				_ = row.HasUsers()
			}
		}()
	}
	wg.Wait()
	require.True(t, row.ShouldSave())
	require.True(t, row.HasUsers())
	require.Len(t, value.getAnValue().snapshotUserIDs(), workers)
	require.False(t, row.IsMember())
	row.AddObjectKeyPair(owner, key)
	require.True(t, row.IsMember())
	require.False(t, row.IsObject())
	row.AddMember(key, member)
	require.True(t, row.IsObject())
	require.Empty(t, row.ir.Users)
	require.False(t, row.ir.IsObjectMember)
	require.False(t, row.ir.IsObject)
}

func TestLazyInstructionLoadsBeforeRelationUpdates(t *testing.T) {
	_, b := newTestBuilder(t)
	v := b.EmitUndefined("source")
	peer := b.EmitUndefined("peer")
	user := b.EmitBinOp(OpAdd, v, peer)
	lazy := func() *LazyInstruction {
		return &LazyInstruction{id: v.GetId(), Instruction: v, ir: &ssadb.IrCode{}}
	}
	removed := lazy()
	removed.RemoveUser(user.(User))
	require.False(t, removed.HasUsers())
	require.True(t, removed.ShouldSave())
	read := lazy()
	require.Empty(t, read.GetOccultation())
	require.False(t, read.ShouldSave())
	written := lazy()
	written.AddOccultation(peer)
	require.True(t, written.ShouldSave())
	links := written.GetOccultation()
	require.Len(t, links, 1)
	require.Equal(t, peer.GetId(), links[0].GetId())
	require.Len(t, written.FlatOccultation(), 1)
	require.Same(t, v.getAnInstruction(), lazy().getAnInstruction())
	require.NotPanics(t, func() { lazy().LazySaveType() })
}
