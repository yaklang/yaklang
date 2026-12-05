package ssa

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

func newRelationBudgetFixture(t *testing.T) (*Program, *FunctionBuilder) {
	t.Helper()
	prog := newSplitWriteProgram(t)
	prog.Cache.DisableInstructionSpill()
	t.Cleanup(closeUnsavedFlushFixture(t, prog))
	return prog, prog.GetAndCreateFunctionBuilder("", string(MainFunctionName))
}

func relationRecord(t *testing.T, store *instructionStore, inst Instruction) *instructionPersistRecord {
	t.Helper()
	record, err := store.marshalInstructionRecord(inst, utils.EvictionReasonDeleted)
	require.NoError(t, err)
	require.NotNil(t, record)
	return record
}

// A new leaf must not serialize a saved, resident object graph again just
// because its reverse edge points into it. Check rows, not timing or GC.
func TestRelationPersistSkipsSavedClosure(t *testing.T) {
	prog, builder := newRelationBudgetFixture(t)
	store := prog.Cache.instructions
	owner := builder.EmitEmptyContainer()
	for i := 0; i < 32; i++ {
		key := builder.EmitConstInst(fmt.Sprintf("field%d", i))
		member := builder.EmitUndefined(fmt.Sprintf("value%d", i))
		setMemberCallRelationship(owner, key, member)
	}
	require.NoError(t, store.saveInstructionPersistRecords([]*instructionPersistRecord{relationRecord(t, store, owner)}))
	require.True(t, store.isPersisted(owner.GetId()))
	lateKey := builder.EmitConstInst("late")
	late := builder.EmitUndefined("late-value")
	setMemberCallRelationship(owner, lateKey, late)
	root := relationRecord(t, store, late)
	defer releaseIrCode(root.IrCode)
	var ids []int64
	err := store.walkInstructionRecords([]*instructionPersistRecord{root}, func(batch []*instructionPersistRecord) error {
		for _, r := range batch {
			require.False(t, store.isPersisted(r.CodeID), "relation-only expansion must not re-marshal a settled graph")
			ids = append(ids, r.CodeID)
		}
		return nil
	})
	require.NoError(t, err)
	require.ElementsMatch(t, []int64{late.GetId(), lateKey.GetId()}, ids)
}

// The explicit dirty snapshot must win over the insert-only snapshot discovered
// from another root. Otherwise filtering settled INSERTs drops the real update.
func TestRelationPersistKeepsExplicitUpdate(t *testing.T) {
	for _, ownerFirst := range []bool{false, true} {
		t.Run(fmt.Sprintf("owner-first-%v", ownerFirst), func(t *testing.T) {
			prog, builder := newRelationBudgetFixture(t)
			store := prog.Cache.instructions
			store.flushRowLimit = 1
			owner := builder.EmitEmptyContainer()
			require.NoError(t, store.saveInstructionPersistRecords([]*instructionPersistRecord{relationRecord(t, store, owner)}))
			key := builder.EmitConstInst("late")
			leaf := builder.EmitUndefined("new-member")
			setMemberCallRelationship(owner, key, leaf)
			owner.SetExtern(true)
			update := relationRecord(t, store, owner)
			require.True(t, update.UpdateExisting)
			insert := relationRecord(t, store, leaf)
			records := []*instructionPersistRecord{insert, update}
			if ownerFirst {
				records = []*instructionPersistRecord{update, insert}
			}
			require.NoError(t, store.saveInstructionPersistRecords(records))
			row := ssadb.GetIrCodeItemById(ssadb.GetDB(), prog.Name, owner.GetId())
			require.NotNil(t, row)
			require.True(t, row.IsExternal, "relation expansion must preserve the explicit UPDATE")
			require.Len(t, row.ObjectMemberPairs, 1)
			memberRow := ssadb.GetIrCodeItemById(ssadb.GetDB(), prog.Name, leaf.GetId())
			require.NotNil(t, memberRow)
			require.Len(t, memberRow.ObjectOwnerPairs, 1, "keep both relation directions")
			require.NotNil(t, ssadb.GetIrCodeItemById(ssadb.GetDB(), prog.Name, key.GetId()))
		})
	}
}

func TestRelationPersistStreamsWideAndTransitiveGraphs(t *testing.T) {
	prog, builder := newRelationBudgetFixture(t)
	store := prog.Cache.instructions
	store.flushRowLimit = 5
	owner := builder.EmitEmptyContainer()
	type edge struct{ from, key, to int64 }
	var edges []edge
	link := func(from, to Value, key string) {
		k := builder.EmitConstInst(key)
		setMemberCallRelationship(from, k, to)
		edges = append(edges, edge{from.GetId(), k.GetId(), to.GetId()})
	}
	for i := 0; i < 17; i++ {
		member := builder.EmitEmptyContainer()
		link(owner, member, fmt.Sprintf("level-1-%d", i))
		link(member, builder.EmitUndefined("leaf"), fmt.Sprintf("level-2-%d", i))
	}
	root := relationRecord(t, store, owner)
	batches, rowCount := 0, 0
	err := store.walkInstructionRecords([]*instructionPersistRecord{root}, func(records []*instructionPersistRecord) error {
		batches++
		rowCount += len(records)
		require.LessOrEqual(t, len(records), store.flushRowLimit)
		return nil
	})
	require.NoError(t, err)
	require.Greater(t, batches, 1)
	require.Equal(t, 1+2*len(edges), rowCount)
	require.NoError(t, store.saveInstructionPersistRecords([]*instructionPersistRecord{root}))
	require.EqualValues(t, batches, store.batchSaveCount.Load())
	require.EqualValues(t, rowCount, store.PersistedCount())
	for _, e := range edges {
		from := ssadb.GetIrCodeItemById(store.db, prog.Name, e.from)
		to := ssadb.GetIrCodeItemById(store.db, prog.Name, e.to)
		key := ssadb.GetIrCodeItemById(store.db, prog.Name, e.key)
		require.NotNil(t, from)
		require.NotNil(t, to)
		require.NotNil(t, key)
		var member, owner ssadb.Int64Map
		member.Append(e.key, e.to)
		owner.Append(e.from, e.key)
		require.Contains(t, from.ObjectMemberPairs, member[0])
		require.Contains(t, to.ObjectOwnerPairs, owner[0])
	}
}

func TestRelationPersistRetriesAfterContinuationRollback(t *testing.T) {
	prog, builder := newRelationBudgetFixture(t)
	store := prog.Cache.instructions
	store.flushRowLimit = 1
	owner := builder.EmitEmptyContainer()
	member := builder.EmitEmptyContainer()
	firstKey := builder.EmitConstInst("first key")
	lastKey := builder.EmitConstInst("retry key")
	setMemberCallRelationship(owner, firstKey, member)
	setMemberCallRelationship(member, lastKey, builder.EmitUndefined("leaf"))

	trigger := fmt.Sprintf(`CREATE TRIGGER fail_relation_%d BEFORE INSERT ON %s
		WHEN NEW.program_name = '%s' AND NEW.code_id = %d
		BEGIN SELECT RAISE(ABORT, 'injected relation write failure'); END`, lastKey.GetId(), ssadb.TableIrCodes, prog.Name, lastKey.GetId())
	drop := fmt.Sprintf("DROP TRIGGER IF EXISTS fail_relation_%d", lastKey.GetId())
	require.NoError(t, store.db.Exec(trigger).Error)
	t.Cleanup(func() { require.NoError(t, store.db.Exec(drop).Error) })

	root := relationRecord(t, store, owner)
	require.ErrorContains(t, store.saveInstructionPersistRecords([]*instructionPersistRecord{root}), "injected relation write failure")
	require.NotNil(t, ssadb.GetIrCodeItemById(store.db, prog.Name, owner.GetId()))
	require.False(t, store.isPersisted(owner.GetId()))
	require.NoError(t, store.db.Exec(drop).Error)
	require.NoError(t, store.saveInstructionPersistRecords([]*instructionPersistRecord{root}))
	require.True(t, store.isPersisted(owner.GetId()))
	row := ssadb.GetIrCodeItemById(store.db, prog.Name, lastKey.GetId())
	require.NotNil(t, row)
	value := ssadb.GetIrConstValue(store.db, prog.Name, row.ConstID)
	require.NotNil(t, value)
	require.Equal(t, "retry key", value.Text)
	require.Empty(t, store.incompleteWriteIDs)
}

func TestRelationPersistDefersQueuedNeighborsToTheirOwnBatch(t *testing.T) {
	prog, builder := newRelationBudgetFixture(t)
	store := prog.Cache.instructions
	owner := builder.EmitEmptyContainer()
	ids := []int64{owner.GetId()}
	for i := 0; i < 250; i++ {
		key := builder.EmitConstInst(fmt.Sprintf("member-%d", i))
		value := builder.EmitUndefined(fmt.Sprintf("value-%d", i))
		setMemberCallRelationship(owner, key, value)
		ids = append(ids, key.GetId(), value.GetId())
	}
	store.writer.MarkDirtyAsync(ids, utils.EvictionReasonCapacityReached)
	require.NoError(t, store.writer.Barrier())
	require.EqualValues(t, len(ids), store.PersistedCount())
	require.EqualValues(t, len(ids), store.writeOperations.Load(), "queued neighbors must not require an additional upsert")
	row := ssadb.GetIrCodeItemById(store.db, prog.Name, owner.GetId())
	require.NotNil(t, row)
	require.Len(t, row.ObjectMemberPairs, 250)
	row.ObjectMemberPairs.ForEach(func(key, member int64) {
		require.NotNil(t, ssadb.GetIrCodeItemById(store.db, prog.Name, key))
		memberRow := ssadb.GetIrCodeItemById(store.db, prog.Name, member)
		require.NotNil(t, memberRow)
		var ownerPair ssadb.Int64Map
		ownerPair.Append(owner.GetId(), key)
		require.Contains(t, memberRow.ObjectOwnerPairs, ownerPair[0])
	})
}
