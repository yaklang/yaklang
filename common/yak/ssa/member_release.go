package ssa

import (
	"sync"

	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

// releaseMemberTablesThreshold is the smallest table worth dropping. Every
// non-empty table costs a map header plus buckets; after the batch is saved the
// names are in ir_offsets, so the table is pure duplication.
const releaseMemberTablesThreshold = 1

// registerMemberTable tracks a value that owns a member table so a batch
// barrier can drop the table once the value is persisted. The slice holds one
// pointer per value with members; it is emptied on every release.
func (prog *Program) registerMemberTable(v *anValue) {
	if prog == nil || v == nil {
		return
	}
	prog.memberTablesMu.Lock()
	prog.memberTables = append(prog.memberTables, v)
	prog.memberTablesMu.Unlock()
}

// ReleaseFinishedMemberTables drops the per-value member tables (variables) of
// values whose rows are already in the database. The table is what keeps an
// instruction graph alive after a batch: on the yaklang self-scan the tables
// alone were ~3.9GB of a 27GB heap, and GetVariable/GetAllVariables can rebuild
// it from ir_offsets.
//
// A value that is not persisted yet stays queued for the next barrier, so a
// value being built in this batch never loses its members. Callers must invoke
// this between batches, when no builder is writing.
func (prog *Program) ReleaseFinishedMemberTables() int {
	if prog == nil {
		return 0
	}
	app := prog.GetApplication()
	if app == nil {
		app = prog
	}
	seen := map[*Program]struct{}{}
	released := 0
	var store *instructionStore
	var findStore func(*Program)
	findStore = func(p *Program) {
		if p == nil || store != nil {
			return
		}
		if p.Cache != nil && p.Cache.instructions != nil {
			store = p.Cache.instructions
			return
		}
		if p.UpStream == nil {
			return
		}
		p.UpStream.ForEach(func(_ string, child *Program) bool {
			findStore(child)
			return true
		})
	}
	findStore(app)
	if store == nil {
		return 0
	}
	var visit func(*Program)
	visit = func(p *Program) {
		if p == nil {
			return
		}
		if _, ok := seen[p]; ok {
			return
		}
		seen[p] = struct{}{}
		released += p.releaseOwnMemberTables(store)
		if p.UpStream == nil {
			return
		}
		p.UpStream.ForEach(func(_ string, child *Program) bool {
			visit(child)
			return true
		})
	}
	visit(app)
	return released
}

// releaseOwnMemberTables drains this program's queue. Children of a project
// each own their values, so the caller walks the tree.
func (p *Program) releaseOwnMemberTables(store *instructionStore) int {
	if p == nil {
		return 0
	}
	p.memberTablesMu.Lock()
	pending := p.memberTables
	p.memberTables = nil
	p.memberTablesMu.Unlock()
	if len(pending) == 0 {
		return 0
	}
	released := 0
	for _, an := range pending {
		if an == nil {
			continue
		}
		// Only a value that is already in the database can lose its table:
		// everything else is still being built in this batch.
		if store == nil || !store.isPersisted(an.GetId()) {
			p.registerMemberTable(an)
			continue
		}
		if an.releaseMemberTable() {
			released++
		}
	}
	return released
}

// releaseMemberTable nils the member map without marking the value dirty and
// makes the value database-backed, so lookups rebuild from ir_offsets.
func (n *anValue) releaseMemberTable() bool {
	if n == nil {
		return false
	}
	n.relationsMu.Lock()
	defer n.relationsMu.Unlock()
	table := n.variables
	if table == nil || table.Len() < releaseMemberTablesThreshold {
		return false
	}
	n.variables = nil
	n.variablesOnce = sync.Once{}
	n.isFromDB = true
	return true
}

// variableNamesFromDB lists the member names persisted for this value.
func (n *anValue) variableNamesFromDB() []string {
	if n == nil {
		return nil
	}
	return ssadb.GetOffsetVariableNames(n.GetId(), n.getProgramNameForVariables())
}
