package ssa

import (
	"strings"
	"sync"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/utils/omap"
	"golang.org/x/exp/maps"
)

type importDeclareItem struct {
	pkgName      string
	aliasPkgName string

	// mu guards typ and val. Prehandler goroutines import into one item while
	// queries read it, so the maps need their own lock on top of the ordered
	// index that stores the item.
	mu sync.RWMutex
	// all          bool
	typ map[string]Type
	val map[string]Value
}

func (i *importDeclareItem) getType(name string) (Type, bool) {
	if i == nil {
		return nil, false
	}
	i.mu.RLock()
	defer i.mu.RUnlock()
	t, ok := i.typ[name]
	return t, ok
}

func (i *importDeclareItem) setType(name string, t Type) {
	if i == nil {
		return
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	i.typ[name] = t
}

func (i *importDeclareItem) getValue(name string) (Value, bool) {
	if i == nil {
		return nil, false
	}
	i.mu.RLock()
	defer i.mu.RUnlock()
	v, ok := i.val[name]
	return v, ok
}

func (i *importDeclareItem) setValue(name string, v Value) {
	if i == nil {
		return
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	i.val[name] = v
}

func (i *importDeclareItem) copyTypesFrom(src map[string]Type) {
	if i == nil {
		return
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	maps.Copy(i.typ, src)
}

func (i *importDeclareItem) copyValuesFrom(src map[string]Value) {
	if i == nil {
		return
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	maps.Copy(i.val, src)
}

// importRepair is one deferred repair of an imported placeholder. It returns
// true once the repair is settled, and false when the imported library has not
// published its export yet: in that case the repair stays queued and the next
// drain retries it, because the export may only appear when the upstream
// library's own deferred work runs.
type importRepair func() bool

// appendFixImportCallback registers one deferred repair. Callbacks are
// appended by import functions on prehandler goroutines and drained later.
func (p *Program) appendFixImportCallback(fn importRepair) {
	if p == nil || fn == nil {
		return
	}
	p.fixImportMu.Lock()
	defer p.fixImportMu.Unlock()
	p.fixImportCallback = append(p.fixImportCallback, fn)
}

// takeFixImportCallbacks removes and returns the pending repair callbacks so a
// drain never holds the lock while callbacks run. Taking the list, rather than
// copying it, also makes each repair run exactly once per attempt: a snapshot
// lets two drains execute the same callback and replace the same fake import
// value concurrently. Callbacks that report "not ready" are re-queued by the
// drain.
func (p *Program) takeFixImportCallbacks() []importRepair {
	if p == nil {
		return nil
	}
	p.fixImportMu.Lock()
	defer p.fixImportMu.Unlock()
	callbacks := p.fixImportCallback
	p.fixImportCallback = nil
	return callbacks
}

// requeueFixImportCallbacks puts repairs whose export was not ready back in
// front of the queue, so they run again in declaration order before any repair
// registered after them.
func (p *Program) requeueFixImportCallbacks(callbacks []importRepair) {
	if p == nil || len(callbacks) == 0 {
		return
	}
	p.fixImportMu.Lock()
	defer p.fixImportMu.Unlock()
	merged := make([]importRepair, 0, len(callbacks)+len(p.fixImportCallback))
	merged = append(merged, callbacks...)
	merged = append(merged, p.fixImportCallback...)
	p.fixImportCallback = merged
}

func readImportDecl(p *Program, get func(*importDeclareItem) bool) {

	len := p.importDeclares.Len()
	idecl := p.importDeclares
	if p.importCoverInner {
		// read from last to first
		for i := len - 1; i >= 0; i-- {
			item, ok := omap.GetByIndex(idecl, i)
			if ok && get(item) {
				return // stop
			}
		}
	} else {
		// read from first to last
		for i := 0; i < len; i++ {
			item, ok := omap.GetByIndex(idecl, i)
			if ok && get(item) {
				return // stop
			}
		}
	}

}

/// ===================================== read import

func (p *Program) ReadImportType(name string) (Type, bool) {
	var ret Type = nil
	readImportDecl(p, func(idi *importDeclareItem) bool {
		t, ok := idi.getType(name)
		ret = t
		return ok
	})
	return ret, ret != nil
}

func (p *Program) TryReadImportDeclare(name string) (Type, bool) {
	var ret Type = nil
	readImportDecl(p, func(idi *importDeclareItem) bool {
		t, ok := idi.getType(name)
		ret = t
		if ret == nil {
			for libName := range omap.SnapshotMap(p.importDeclares) {
				lib, exist := p.GetLibrary(libName)
				if lib != nil && exist {
					ret, ok = lib.GetExportType(name)
				}
				if ok && ret != nil {
					break
				}
				lib.GlobalVariablesBlueprint.Build()
				if _, ok = lib.GetGlobalVariable(name); ok {
					ret = lib.GlobalVariablesBlueprint
					return true
				}
			}

		}
		return ok
	})
	return ret, ret != nil
}

func (p *Program) ReadImportValue(name string) (Value, bool) {
	var ret Value = nil
	readImportDecl(p, func(idi *importDeclareItem) bool {
		v, ok := idi.getValue(name)
		ret = v
		return ok
	})
	return ret, ret != nil
}

func (p *Program) ReadImportTypeWithPkg(pkgName, name string) (Type, bool) {
	if imp, ok := p.importDeclares.Get(pkgName); ok {
		return imp.getType(name)
	}
	return nil, false
}

func (p *Program) ReadImportValueWithPkg(pkgName, name string) (Value, bool) {
	if imp, ok := p.importDeclares.Get(pkgName); ok {
		return imp.getValue(name)
	}
	return nil, false
}

/// ===================================== import

func (p *Program) checkImportRelationship(lib *Program) (*importDeclareItem, error) {
	currentLib, ok := p.UpStream.Get(lib.Name)
	if ok {
		if currentLib != lib {
			return nil, utils.Errorf("program library not contain this program")
		}
	} else {
		p.UpStream.Set(lib.Name, lib)
	}
	importDecl := p.importDeclares
	if importDecl == nil {
		importDecl = omap.NewOrderedMap[string, *importDeclareItem](nil)
		p.importDeclares = importDecl
	}
	pkg, ok := importDecl.Get(lib.Name)
	if !ok {
		pkg = omap.GetOrSet(importDecl, lib.Name, &importDeclareItem{
			pkgName: lib.Name,
			typ:     make(map[string]Type),
			val:     make(map[string]Value),
		})
	}
	return pkg, nil
}

func (p *Program) ImportTypeFromLib(lib *Program, name string, token CanStartStopToken) error {
	return p.ImportTypeFromLibWithEditor(lib, name, token, nil)
}

// ImportTypeFromLibWithEditor resolves an import token against its own source.
// A provider may be compiling another file concurrently. Only that worker
// may push or pop its editor stack.
func (p *Program) ImportTypeFromLibWithEditor(lib *Program, name string, token CanStartStopToken, editor *memedit.MemEditor) error {
	pkg, err := p.checkImportRelationship(lib)
	if err != nil {
		return err
	}
	importType := fakeImportType(lib, name, token, editor)
	pkg.setType(name, importType)
	if idx := strings.LastIndex(name, "."); idx >= 0 && idx+1 < len(name) {
		pkg.setType(name[idx+1:], importType)
	}
	return err
}

func (p *Program) ImportValueFromLib(lib *Program, names ...string) error {
	pkg, err := p.checkImportRelationship(lib)
	if err != nil {
		return err
	}
	for _, name := range names {
		value := fakeImportValue(lib, name)
		pkg.setValue(name, value)
		p.appendFixImportCallback(func() bool {
			real := lib.GetExportValue(name)
			if real == nil {
				// The library has not published this export yet. Keep the
				// placeholder and let the next drain retry: publishing may
				// happen when the upstream library's deferred work runs, which
				// can be after this importer was drained.
				return false
			}
			if real == value {
				// The export is still the value this import bound. A concrete
				// export needs no repair; an Undefined placeholder (the one
				// fakeImportValue materialized, or a frontend's unresolved
				// symbol) may still be overwritten by the real export later, so
				// keep watching it instead of dropping the repair.
				return !value.IsUndefined()
			}
			if value != nil {
				ReplaceAllValue(value, real)
			}
			pkg.setValue(name, real)
			return true
		})
	}
	return err
}
func getBlueprintForImportType(lib *Program, className string) (*Blueprint, error) {
	if lib == nil {
		return nil, utils.Errorf("library is nil")
	}
	t := fakeImportType(lib, className, nil, nil)
	if t == nil {
		return nil, utils.Errorf("library %s not contain type: %s", lib.Name, className)
	}
	blueprint, ok := ToClassBluePrintType(t)
	if !ok {
		return nil, utils.Errorf("no support to blueprint")
	}
	return blueprint, nil
}

func (p *Program) ImportTypeStaticAll(lib *Program, classname string) error {
	pkg, err := p.checkImportRelationship(lib)
	if err != nil {
		return err
	}
	blueprint, err := getBlueprintForImportType(lib, classname)
	if err != nil {
		return err
	}
	blueprint.Build()
	p.appendFixImportCallback(func() bool {
		//fix
		blueprint.StaticMember.ForEach(func(s string, values []Value) bool {
			if len(values) > 0 {
				pkg.setValue(s, values[len(values)-1])
			}
			return true
		})
		for s, function := range blueprint.StaticMethod {
			pkg.setValue(s, function)
		}
		// The blueprint is already built, so the static members are final.
		return true
	})
	blueprint.StaticMember.ForEach(func(s string, values []Value) bool {
		if len(values) > 0 {
			pkg.setValue(s, values[len(values)-1])
		}
		return true
	})
	for s, function := range blueprint.StaticMethod {
		pkg.setValue(s, function)
	}
	return nil
}
func (p *Program) ImportTypeStaticMemberFromLib(lib *Program, clsName string, names ...string) error {
	pkg, err := p.checkImportRelationship(lib)
	if err != nil {
		return err
	}
	build := func(blueprint *Blueprint, name string) {
		p.appendFixImportCallback(func() bool {
			blueprint.StaticMember.ForEach(func(s string, values []Value) bool {
				if name == s && len(values) > 0 {
					pkg.setValue(s, values[len(values)-1])
				}
				return true
			})
			for s, function := range blueprint.StaticMethod {
				if name == s {
					pkg.setValue(s, function)
				}
			}
			// The blueprint is already built, so the static members are final.
			return true
		})
		blueprint.StaticMember.ForEach(func(s string, values []Value) bool {
			if name == s && len(values) > 0 {
				pkg.setValue(s, values[len(values)-1])
			}
			return true
		})
		for s, function := range blueprint.StaticMethod {
			if name == s {
				pkg.setValue(s, function)
			}
		}
	}
	blueprint, err := getBlueprintForImportType(lib, clsName)
	if err != nil {
		return utils.JoinErrors(err)
	}
	blueprint.Build()
	for _, name := range names {
		build(blueprint, name)
	}
	return nil
}

func (p *Program) ImportAll(lib *Program) error {
	pkg, err := p.checkImportRelationship(lib)
	if err != nil {
		return err
	}
	lib.initConcurrentMaps()
	pkg.copyTypesFrom(lib.snapshotExternTypes())
	pkg.copyValuesFrom(lib.ExportValue.GetAll())
	return nil
}
