package ssa

import "github.com/yaklang/yaklang/common/utils"

func (p *Program) GetType(name string) Type {
	return p.getTypeEx(name, "")
}
func (p *Program) GetTypeWithPkgName(name, pkg string) Type {
	return p.getTypeEx(name, pkg)
}
func (prog *Program) getTypeEx(name, pkg string) Type {
	getType := func() (Type, bool) {
		if typ, ok := prog.getExternType(name); ok {
			return typ, true
		}
		return nil, false
	}
	if typ, ok := readDeclareWithImport[Type](
		prog, pkg, name,
		prog.ReadImportTypeWithPkg,
		prog.ReadImportType,
		getType,
	); ok {
		return typ
	}
	return nil
}

func (p *Program) GetClassBlueprintEx(name string, pkg string, token ...CanStartStopToken) *Blueprint {
	if p == nil {
		return nil
	}

	getInCurrent := func() (Type, bool) {
		if blueprint, exit := p.Blueprint.Get(name); exit {
			if p.shouldBuildOnLookup() {
				blueprint.Build()
			}
			return blueprint, true
		}
		return nil, false
	}

	// //TODO:  merge  this to getType
	if typ, ok := readDeclareWithImport[Type](
		p, pkg, name,
		p.ReadImportTypeWithPkg,
		p.ReadImportType,
		getInCurrent,
	); ok {
		if c, ok := typ.(*Blueprint); ok {
			if p.shouldBuildOnLookup() {
				c.Build()
			}
			return c
		}
	}
	//if p.IsVirtualImport() {
	//	fakeType := fakeGetType(p, name, token...)
	//	blueprint, ok := ToBluePrintType(fakeType)
	//	if ok {
	//		return blueprint
	//	}
	//}
	return nil

}

func (prog *Program) GetFunctionEx(name, pkg string) *Function {
	getFunc := func() (Value, bool) {
		if fun, ok := prog.Funcs.Get(name); ok && fun != nil {
			if prog.shouldBuildOnLookup() {
				fun.Build()
			}
			return fun, true
		}
		// A sealed unit may have dropped the *Function object. Its id was
		// recorded at creation time, so resolve the name by reloading the
		// persisted row instead of rebuilding the body.
		if id, ok := prog.funcIDs.Load(name); ok {
			if fn := prog.reloadSealedFunction(id.(int64)); fn != nil {
				prog.Funcs.Set(name, fn)
				return fn, true
			}
		}
		return nil, false
	}

	if val, ok := readDeclareWithImport[Value](prog, pkg, name,
		prog.ReadImportValueWithPkg,
		prog.ReadImportValue,
		getFunc,
	); ok {
		if fun, ok := ToFunction(val); ok {
			//todo: fix se
			if prog.shouldBuildOnLookup() {
				fun.Build()
			}
			return fun
		}
	}
	return nil
}

// reloadSealedFunction materializes a top-level function from its persisted
// row. A sealed unit drops the *Function object; the id, name and signature
// stay in the database, so a later import rebuilds only that skeleton and never
// the body.
func (prog *Program) reloadSealedFunction(id int64) *Function {
	if prog == nil || id <= 0 || prog.Cache == nil || prog.Cache.instructions == nil {
		return nil
	}
	inst := prog.Cache.instructions.reloadPersistedInstruction(id)
	if utils.IsNil(inst) {
		return nil
	}
	fn, ok := ToFunction(inst)
	if !ok || fn == nil {
		return nil
	}
	return fn
}

func (p *Program) GetFunction(name string, pkg string) *Function {
	return p.GetFunctionEx(name, pkg)
}

func readDeclareWithImport[T any](
	prog *Program,
	pkg, name string,
	getImportWithPkg func(string, string) (T, bool),
	getImport func(string) (T, bool),
	getCurrent func() (T, bool),
) (T, bool) {
	var empty T
	//search lib
	if pkg != "" && pkg != prog.PkgName {
		if t, ok := getImportWithPkg(pkg, name); ok {
			return t, true
		}
		return empty, false
	}

	// search name
	if prog.importCoverCurrent {
		// first import then current
		if t, ok := getImport(name); ok {
			return t, true
		}
		if t, ok := getCurrent(); ok {
			return t, true
		}
	} else {
		// first current then import
		if t, ok := getCurrent(); ok {
			return t, true
		}
		if t, ok := getImport(name); ok {
			return t, true
		}
	}
	return empty, false
}
