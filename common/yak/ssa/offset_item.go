package ssa

import (
	"fmt"
	"sort"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"golang.org/x/exp/slices"
)

type OffsetItem struct {
	variable    *Variable // maybe nil
	value       Value
	valueID     int64
	program     *Program
	rangeLength int
}

// OffsetRLock/OffsetRUnlock expose the offset-map read lock so cross-package
// readers (e.g. ssaapi) can hold it while inspecting OffsetMap/
// OffsetSortedSlice, which are otherwise unsafe under concurrent scan-time lazy
// reloads. Write-path mutations stay in-package (SetOffsetValue etc.) so no
// public write-lock wrapper is needed.
func (prog *Program) OffsetRLock() {
	for {
		prog.offsetMu.RLock()
		if !prog.offsetsUnsorted {
			return
		}
		prog.offsetMu.RUnlock()
		prog.offsetMu.Lock()
		if prog.offsetsUnsorted {
			sort.Ints(prog.OffsetSortedSlice)
			prog.offsetsUnsorted = false
		}
		prog.offsetMu.Unlock()
	}
}

func (prog *Program) OffsetRUnlock() { prog.offsetMu.RUnlock() }

func (item *OffsetItem) GetVariable() *Variable {
	return item.variable
}

func (item *OffsetItem) GetValue() Value {
	if item == nil {
		return nil
	}
	if !utils.IsNil(item.value) {
		return item.value
	}
	if item.variable != nil {
		if value := item.variable.GetValue(); !utils.IsNil(value) {
			return value
		}
	}
	if item.valueID <= 0 || item.program == nil || item.program.Cache == nil || item.program.Cache.instructions == nil {
		return nil
	}
	inst := item.program.Cache.instructions.reloadPersistedInstruction(item.valueID)
	value, ok := ToValue(inst)
	if !ok || utils.IsNil(value) {
		return nil
	}
	return value
}

func InsertSortedIntSlice(ts []int, t int) []int {
	i, found := sort.Find(len(ts), func(i int) int {
		return t - ts[i]
	})

	// if found, return the original slice
	if found {
		return ts
	}
	return slices.Insert(ts, i, t)
}

func (prog *Program) ShowOffsetMap() {
	prog.OffsetRLock()
	defer prog.OffsetRUnlock()
	for i := 0; i < len(prog.OffsetSortedSlice); i++ {
		offset := prog.OffsetSortedSlice[i]
		value := prog.OffsetMap[offset].GetValue()
		if value == nil {
		}
		fmt.Printf("%d: %s\n", offset, value.String())
	}
}

func (prog *Program) SetOffsetVariable(v *Variable, r *memedit.Range) {
	if r == nil {
		return
	}
	endOffset := r.GetEndOffset()

	// A spilled variable may reload an IR row and update this same table.
	// Resolve it outside offsetMu and recheck precedence under the lock.
	value := v.GetValue()
	prog.offsetMu.Lock()
	defer prog.offsetMu.Unlock()
	// If it already exists, then the trust range is smaller
	if item, ok := prog.OffsetMap[endOffset]; ok && item.rangeLength <= r.Len() {
		return
	}

	prog.appendOffsetLocked(endOffset)

	prog.OffsetMap[endOffset] = &OffsetItem{
		variable:    v,
		value:       value,
		valueID:     offsetValueID(value),
		program:     prog,
		rangeLength: r.Len(),
	}
}

func (prog *Program) ForceSetOffsetValue(v Value, r *memedit.Range) {
	prog.SetOffsetValueEx(v, r, true)
}

func (prog *Program) SetOffsetValue(v Value, r *memedit.Range) {
	prog.SetOffsetValueEx(v, r, false)
}

func (prog *Program) SetOffsetValueEx(v Value, r *memedit.Range, force bool) {
	if r == nil {
		return
	}
	endOffset := r.GetEndOffset()

	prog.offsetMu.Lock()
	defer prog.offsetMu.Unlock()
	// If it already exists, then the trust range is smaller
	if item, ok := prog.OffsetMap[endOffset]; !force && ok && item.rangeLength <= r.Len() {
		return
	}

	prog.appendOffsetLocked(endOffset)
	prog.OffsetMap[endOffset] = &OffsetItem{
		variable:    nil,
		value:       v,
		valueID:     offsetValueID(v),
		program:     prog,
		rangeLength: r.Len(),
	}
}

func (prog *Program) appendOffsetLocked(offset int) {
	if _, exists := prog.OffsetMap[offset]; exists {
		return
	}
	offsets := prog.OffsetSortedSlice
	if len(offsets) > 0 && offsets[len(offsets)-1] > offset {
		prog.offsetsUnsorted = true
	}
	prog.OffsetSortedSlice = append(offsets, offset)
}

func offsetValueID(value Value) int64 {
	if utils.IsNil(value) {
		return 0
	}
	return value.GetId()
}

// TrimPersistedOffsetMap drops offset items whose value and variable were both
// released. The item keeps only its offset key, its value id and its program, so
// the map shell and the sorted offset slice are pure overhead once both pointers
// are gone: 1.95M items on a yaklang scan held the map entries and the slice.
//
// Items that still hold a value or a variable stay, as does anything outside a
// DBWrite compile: the IDE path reads GetValueByOffset off this map.
func (prog *Program) TrimPersistedOffsetMap() int {
	if prog == nil || prog.Cache == nil || prog.Cache.instructions == nil || prog.Cache.instructions.mode != ProgramCacheDBWrite {
		return 0
	}
	trimmed := 0
	prog.visitCompilationGraph(func(p *Program) { trimmed += p.trimReleasedOffsets() })
	return trimmed
}

func (prog *Program) trimReleasedOffsets() int {
	prog.offsetMu.Lock()
	defer prog.offsetMu.Unlock()
	if len(prog.OffsetMap) == 0 {
		return 0
	}
	trimmed := 0
	for offset, item := range prog.OffsetMap {
		if item == nil {
			delete(prog.OffsetMap, offset)
			trimmed++
			continue
		}
		if utils.IsNil(item.value) && item.variable == nil {
			delete(prog.OffsetMap, offset)
			trimmed++
		}
	}
	if trimmed == 0 {
		return 0
	}
	// Deleting a map entry does not release its bucket array. Compact it
	// when most offsets are gone, then defer sorting until a reader asks.
	if trimmed >= len(prog.OffsetMap) {
		offsets := make(map[int]*OffsetItem, len(prog.OffsetMap))
		for pos, item := range prog.OffsetMap {
			offsets[pos] = item
		}
		prog.OffsetMap = offsets
		prog.OffsetSortedSlice = make([]int, 0, len(offsets))
	} else {
		prog.OffsetSortedSlice = prog.OffsetSortedSlice[:0]
	}
	for pos := range prog.OffsetMap {
		prog.OffsetSortedSlice = append(prog.OffsetSortedSlice, pos)
	}
	prog.offsetsUnsorted = len(prog.OffsetSortedSlice) > 1
	return trimmed
}
