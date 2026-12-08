package yakvm

import (
	"reflect"
	"sync"
	"sync/atomic"

	"github.com/yaklang/yaklang/common/utils"
)

const nativeMethodTypeLimit = 256

// Cache only immutable exported method indices, never bound receivers or
// values. All names for an admitted type are recorded at once: arbitrary
// member names cannot grow the cache. New types beyond the budget retain the
// ordinary reflection path, including its visibility and nil semantics.
var nativeMethodTypes sync.Map // reflect.Type -> map[string]int
var nativeMethodTypeCount atomic.Uint32

func nativeMethodByName(receiver reflect.Value, name string) reflect.Value {
	typ := receiver.Type()
	if typ.NumMethod() == 0 {
		return reflect.Value{}
	}
	indices, found := nativeMethodTypes.Load(typ)
	if !found {
		for {
			n := nativeMethodTypeCount.Load()
			if n >= nativeMethodTypeLimit {
				// MethodByName panics for reflect-pruned methods, so use the
				// recover-guarded helper and degrade to "method unavailable".
				mv, _ := utils.SafeReflectMethodByName(receiver, name)
				return mv
			}
			if nativeMethodTypeCount.CompareAndSwap(n, n+1) {
				break
			}
		}
		methods := make(map[string]int, typ.NumMethod())
		for i := 0; i < typ.NumMethod(); i++ {
			// A release binary linked with reflect-pruning retains the method
			// count but removes non-allowlisted method bodies. Skip those
			// gracefully: struct fields and retained methods keep working.
			method, ok := utils.SafeReflectMethod(typ, i)
			if !ok {
				continue
			}
			methods[method.Name] = method.Index
		}
		var loaded bool
		indices, loaded = nativeMethodTypes.LoadOrStore(typ, methods)
		if loaded {
			nativeMethodTypeCount.Add(^uint32(0))
		}
	}
	if index, ok := indices.(map[string]int)[name]; ok {
		return receiver.Method(index)
	}
	return reflect.Value{}
}
