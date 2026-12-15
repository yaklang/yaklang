package ssa

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

func TestVariableIndexResolvesEachInstructionOnce(t *testing.T) {
	for _, constants := range []bool{false, true} {
		s := &indexStore{
			variable: newResidentIndex(),
			member:   newResidentIndex(),
			class:    newResidentIndex(),
			consts:   newResidentIndex(),
		}
		s.variable.setFixture("a", []int64{1, 1, 2, 0, -1})
		s.member.setFixture("b", []int64{1, 3})
		s.class.setFixture("c", []int64{2, 3})
		s.consts.setFixture("x", []int64{1, 1, 2, 0, -1})
		s.consts.setFixture("y", []int64{1, 2, 3})
		mode := ssadb.NameMatch | ssadb.KeyMatch
		if constants {
			mode = ssadb.ConstType
		}
		calls := make(map[int64]int)
		result := s.FindByVariableEx(mode, func(string) bool { return true }, func(id int64) Instruction {
			calls[id]++
			if id == 3 {
				return nil
			}
			return NewConst(id)
		})
		require.Equal(t, map[int64]int{1: 1, 2: 1, 3: 1}, calls)
		require.Len(t, result, 2)
	}
}

func TestVariableIndexExactNameMatchesOnlyThatKey(t *testing.T) {
	s := &indexStore{
		variable: newResidentIndex(),
		member:   newResidentIndex(),
		class:    newResidentIndex(),
	}
	for i := 0; i < 1000; i++ {
		s.variable.setFixture(fmt.Sprintf("other-%d", i), []int64{int64(1000 + i)})
	}
	s.variable.setFixture("keep", []int64{1, 1, 0})
	s.member.setFixture("keep", []int64{4})
	s.class.setFixture("keep", []int64{1})
	var ids []int64
	got := s.FindByVariableName(ssadb.NameMatch|ssadb.KeyMatch, "keep", func(id int64) Instruction {
		ids = append(ids, id)
		return NewConst(id)
	})
	require.ElementsMatch(t, []int64{1, 4}, ids)
	require.Len(t, got, 2)
}

func TestVariableIndexFiltersBeforeResolvingOutsideLock(t *testing.T) {
	s := &indexStore{
		variable: newResidentIndex(),
		member:   newResidentIndex(),
		class:    newResidentIndex(),
	}
	s.variable.setFixture("keep", []int64{1})
	s.variable.setFixture("drop", []int64{2})
	var calls []int64
	got := s.FindByVariableEx(ssadb.NameMatch, func(k string) bool { return k == "keep" }, func(id int64) Instruction {
		calls = append(calls, id)
		// IR resolution may populate indexes. Holding the map lock here deadlocks.
		s.variable.setFixture("loaded", []int64{3})
		return NewConst(id)
	})
	require.Equal(t, []int64{1}, calls)
	require.Len(t, got, 1)
}

// Seed raw lists, including duplicates and invalid IDs that the public
// writer filters. The resolver re-entry test needs a real write lock.
func (index *residentIndex) setFixture(key string, ids []int64) {
	index.mu.Lock()
	defer index.mu.Unlock()
	delete(index.pending, key)
	index.ids[key] = ids
}
