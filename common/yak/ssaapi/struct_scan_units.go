package ssaapi

import (
	"sync"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

// scanStructUnits reads a completed batch before any of its IR is spilled.
// Each unit owns its target and each rule owns its frame and scope. Only the
// immutable opcode index is shared. The caller retains the batch barrier.
func (s *structScanState) scanStructUnits(prog *Program, units []*ssa.CompileUnit, workers int, before func(*ssa.CompileUnit)) error {
	if workers < 1 {
		workers = 1
	}
	if workers > len(units) {
		workers = len(units)
	}

	index := &structResidentOpcodeIndex{prog: prog.Program}
	jobs := make(chan *ssa.CompileUnit)
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			for unit := range jobs {
				if !prog.config.isStop() {
					s.scanStructWithOpcodeIndex(prog, unit, index)
				}
			}
		}()
	}
	for _, unit := range units {
		if unit == nil {
			continue
		}
		if prog.config.isStop() {
			break
		}
		if before != nil {
			before(unit)
		}
		jobs <- unit
	}
	close(jobs)
	wg.Wait()
	s.WaitSaves()
	// Never clear another running query's Value caches. Reset once all unit
	// queries and their persistence callbacks have left the barrier.
	prog.ResetInterRuleState()
	if prog.config.isStop() {
		return ErrContextCancel
	}
	return nil
}
