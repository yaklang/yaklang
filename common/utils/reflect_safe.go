package utils

import (
	"reflect"
	"runtime"
	"sync/atomic"
)

// This file contains panic-free reflection helpers used by the Yak script
// runtime, the yak2ssa extern type inspection and the documentation generator.
//
// Release binaries may be linked with `tools/reflect-prune-link` (PR #5488),
// which removes unused reflect-only exported methods from the binary. A pruned
// method can fail in two different ways:
//
//  1. Its runtime type metadata loses the method type offset (Mtyp). Calling
//     reflect.Type.Method(i) then dereferences a nil *abi.FuncType inside
//     internal/abi.(*FuncType).NumIn and panics:
//
//         panic: runtime error: invalid memory address or nil pointer dereference
//
//  2. The method type offset survives (e.g. the signature is shared with a kept
//     method) but the method body is redirected to runtime.unreachableMethod.
//     In that case reflect.Value.Method(i) returns a callable value, and
//     *calling* it throws the unrecoverable:
//
//         fatal error: unreachable method called. linker bug?
//
// SafeReflectMethod detects BOTH cases and reports the method as unavailable,
// so callers degrade gracefully (skip the method) instead of crashing the whole
// script engine. Struct field access, non-pruned methods and interface dispatch
// keep working exactly as before.

// unreachableMethodPC caches the code address of runtime.unreachableMethod, the
// sentinel the Go linker redirects pruned method bodies to. It is discovered
// lazily from the first pruned method we see (runtime.FuncForPC is only used
// until then; afterwards the check is a single atomic load + compare).
var unreachableMethodPC atomic.Uintptr

const prunedMethodSentinelName = "runtime.unreachableMethod"

// reflectPrunedText reports whether pc belongs to the linker's
// runtime.unreachableMethod sentinel.
func reflectPrunedText(pc uintptr) bool {
	if pc == 0 {
		return false
	}
	if sentinel := unreachableMethodPC.Load(); sentinel != 0 {
		return pc == sentinel
	}
	fn := runtime.FuncForPC(pc)
	if fn == nil || fn.Name() != prunedMethodSentinelName {
		return false
	}
	unreachableMethodPC.Store(pc)
	return true
}

// SafeReflectMethod returns typ.Method(i) safely. When a binary is linked with
// reflect-pruning enabled, unretained non-allowlisted methods have nil Mtyp
// while NumMethod() retains Mcount; calling typ.Method(i) would otherwise panic
// inside internal/abi.(*FuncType).NumIn. Methods whose body was redirected to
// runtime.unreachableMethod are also reported as unavailable. SafeReflectMethod
// recovers the panic and returns (reflect.Method{}, false) so callers degrade
// gracefully.
//
// It also returns false for nil types and out-of-range indices, so callers never
// have to guard typ first.
func SafeReflectMethod(typ reflect.Type, i int) (m reflect.Method, ok bool) {
	if typ == nil || i < 0 {
		return reflect.Method{}, false
	}
	defer func() {
		if r := recover(); r != nil {
			m = reflect.Method{}
			ok = false
		}
	}()
	if i >= typ.NumMethod() {
		return reflect.Method{}, false
	}
	m = typ.Method(i)
	// Defensive: a pruned method may surface with an empty name or a nil
	// signature on future Go versions instead of panicking.
	if m.Name == "" || m.Type == nil {
		return reflect.Method{}, false
	}
	// Interface methods have no Func value (they are dispatched dynamically);
	// concrete methods may point at the linker's unreachable sentinel.
	if m.Func.IsValid() && reflectPrunedText(m.Func.Pointer()) {
		return reflect.Method{}, false
	}
	return m, true
}

// SafeReflectTypeMethodByName returns the method metadata named `name` on typ
// without panicking on, or returning, reflect-pruned methods.
func SafeReflectTypeMethodByName(typ reflect.Type, name string) (m reflect.Method, ok bool) {
	if typ == nil || name == "" {
		return reflect.Method{}, false
	}
	n, ok := SafeReflectNumMethod(typ)
	if !ok {
		return reflect.Method{}, false
	}
	for i := 0; i < n; i++ {
		candidate, available := SafeReflectMethod(typ, i)
		if !available {
			continue
		}
		if candidate.Name == name {
			return candidate, true
		}
	}
	return reflect.Method{}, false
}

// SafeReflectNumMethod returns typ.NumMethod() safely. NumMethod itself only
// reads the (retained) method count, but the recover guard keeps the helper
// usable for types produced by pruned binaries on future Go versions.
func SafeReflectNumMethod(typ reflect.Type) (n int, ok bool) {
	if typ == nil {
		return 0, false
	}
	defer func() {
		if r := recover(); r != nil {
			n = 0
			ok = false
		}
	}()
	return typ.NumMethod(), true
}

// SafeReflectValueMethod returns val.Method(index) safely. Method values that
// were redirected to the linker's unreachable sentinel are reported as
// unavailable instead of being returned (calling them would abort the process
// with "unreachable method called"). The check is performed on the type-level
// method metadata because a bound method value's Pointer() is always the
// reflect.methodValueCall trampoline.
func SafeReflectValueMethod(val reflect.Value, index int) (mv reflect.Value, ok bool) {
	if !val.IsValid() || index < 0 {
		return reflect.Value{}, false
	}
	typ := val.Type()
	if typ == nil || index >= typ.NumMethod() {
		return reflect.Value{}, false
	}
	if _, available := SafeReflectMethod(typ, index); !available {
		return reflect.Value{}, false
	}
	defer func() {
		if r := recover(); r != nil {
			mv = reflect.Value{}
			ok = false
		}
	}()
	return val.Method(index), true
}

// SafeReflectMethodByName returns the bound method named `name` on val without
// panicking on, or returning, reflect-pruned methods. Unlike
// reflect.Value.MethodByName it never returns a method whose body was pruned.
func SafeReflectMethodByName(val reflect.Value, name string) (reflect.Value, bool) {
	if !val.IsValid() || name == "" {
		return reflect.Value{}, false
	}
	typ := val.Type()
	n, ok := SafeReflectNumMethod(typ)
	if !ok {
		return reflect.Value{}, false
	}
	for i := 0; i < n; i++ {
		method, available := SafeReflectMethod(typ, i)
		if !available || method.Name != name {
			continue
		}
		return SafeReflectValueMethod(val, method.Index)
	}
	return reflect.Value{}, false
}
