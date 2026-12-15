package ssa

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValueConcurrentMemberRelations(t *testing.T) {
	value := NewValue()
	var wg sync.WaitGroup
	for worker := 0; worker < 16; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < 64; i++ {
				id := int64(worker*64 + i + 1)
				value.appendMemberPairIDs(id, id)
				value.appendOwnerPairIDs(id, id)
				_ = value.IsMember()
				_ = value.IsObject()
			}
		}(worker)
	}
	wg.Wait()
	require.Len(t, value.snapshotMemberPairs(), 1024)
	require.Len(t, value.snapshotOwnerPairs(), 1024)
	seen := make(map[int64]bool)
	for _, pair := range value.snapshotMemberPairs() {
		require.False(t, seen[pair.key])
		seen[pair.key] = true
	}
}

func TestMemberReplacementPreservesReaderSnapshot(t *testing.T) {
	lib := &ExternLib{}
	lib.initValue()
	from, to := &Call{}, &Call{}
	from.initValue()
	to.initValue()
	from.SetId(1)
	to.SetId(2)
	lib.appendMemberPairIDs(3, 1)
	before := lib.snapshotMemberPairs()
	lib.ReplaceValue(from, to)
	require.Equal(t, int64(1), before[0].member)
	require.Equal(t, int64(2), lib.snapshotMemberPairs()[0].member)
	SetMemberPairs(lib, nil)
	require.Len(t, before, 1)
	require.Empty(t, lib.snapshotMemberPairs())
}

func TestMemberHistoryAfterRewrite(t *testing.T) {
	// A repeated write to the same key is significant if another write
	// intervenes. Consecutive identical pairs only occupy a single slot.
	for _, test := range []struct {
		name    string
		initial []memberPairRecord
		apply   func(*ExternLib)
	}{
		{"member", []memberPairRecord{{1, 10}, {1, 11}}, func(e *ExternLib) { e.rewriteMember(11, 10) }},
		{"key", []memberPairRecord{{1, 10}, {2, 10}}, func(e *ExternLib) { require.True(t, e.rebindKey(2, 1)) }},
		{"removed member", []memberPairRecord{{1, 10}, {1, 11}, {1, 10}}, func(e *ExternLib) { e.rewriteMember(11, 0) }},
		{"removed key", []memberPairRecord{{1, 10}, {2, 11}, {1, 10}}, func(e *ExternLib) { key := &Call{}; key.initValue(); key.SetId(2); e.DeleteMember(key) }},
		{"library", []memberPairRecord{{1, 10}, {1, 11}}, func(e *ExternLib) {
			from, to := &Call{}, &Call{}
			from.initValue()
			to.initValue()
			from.SetId(11)
			to.SetId(10)
			e.ReplaceValue(from, to)
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			lib := &ExternLib{}
			lib.initValue()
			before := append(test.initial, memberPairRecord{1, 12}, memberPairRecord{1, 10}, memberPairRecord{3, 10})
			for _, p := range before {
				lib.appendMemberPairIDs(p.key, p.member)
			}
			snapshot := lib.snapshotMemberPairs()
			test.apply(lib)
			require.Equal(t, before, snapshot)
			actual := lib.snapshotMemberPairs()
			require.Equal(t, []memberPairRecord{{1, 10}, {1, 12}, {1, 10}, {3, 10}}, actual)
			restored := NewValue()
			for _, p := range actual {
				restored.appendMemberPairIDs(p.key, p.member)
			}
			require.Equal(t, actual, restored.snapshotMemberPairs())
		})
	}
}
