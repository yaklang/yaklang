package ssa

import (
	"fmt"
	"strings"

	"github.com/yaklang/yaklang/common/yak/ssa/alias"
	"github.com/yaklang/yaklang/common/yak/ssa/memory"
)

// HeapAllocVerbosePrefix marks pointer values created by heap allocation
// wrappers. It survives database reload, where in-memory facts are gone.
const HeapAllocVerbosePrefix = "__HeapAlloc__"

// Memory returns the memory fact store for this program.
func (p *Program) Memory() *memory.Store {
	if p == nil {
		return nil
	}
	p.memOnce.Do(func() {
		p.memStore = memory.NewStore()
	})
	return p.memStore
}

// Alias returns the alias fact store for this program.
func (p *Program) Alias() *alias.Store {
	if p == nil {
		return nil
	}
	p.aliasOnce.Do(func() {
		p.aliasStore = alias.NewStore()
	})
	return p.aliasStore
}

// MarkHeapAlloc records v as a heap allocation. Frontends call this while
// converting an allocation expression; no analysis runs here.
func MarkHeapAlloc(v Value) {
	if v == nil || v.GetId() <= 0 {
		return
	}
	prog := v.GetProgram()
	if prog == nil {
		return
	}
	typeName := ""
	if typ := v.GetType(); typ != nil {
		typeName = typ.String()
	}
	prog.Memory().NewObject(v.GetId(), memory.ObjectHeap, 0, typeName)
	prog.Memory().MarkAlloc(v.GetId(), v.GetId())
	if vn := v.GetVerboseName(); vn == "" || !strings.HasPrefix(vn, HeapAllocVerbosePrefix) {
		v.SetVerboseName(HeapAllocVerbosePrefix + fmt.Sprintf("%d", v.GetId()))
	}
}

// MarkFree records that call releases the given pointer arguments.
func MarkFree(call Value, args ...Value) {
	if call == nil || call.GetId() <= 0 {
		return
	}
	prog := call.GetProgram()
	if prog == nil {
		return
	}
	ids := make([]int64, 0, len(args))
	for _, arg := range args {
		if arg != nil && arg.GetId() > 0 {
			ids = append(ids, arg.GetId())
		}
	}
	prog.Memory().MarkFree(call.GetId(), ids...)
}

// MarkDeref records an explicit pointer dereference site.
func MarkDeref(site, ptr Value) {
	if site == nil || ptr == nil || site.GetId() <= 0 || ptr.GetId() <= 0 {
		return
	}
	prog := site.GetProgram()
	if prog == nil {
		prog = ptr.GetProgram()
	}
	if prog == nil {
		return
	}
	prog.Memory().MarkDeref(site.GetId(), ptr.GetId())
}
