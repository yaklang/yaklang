package ssaapi

import (
	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/lifetime"
)

// NativeCall_OOB finds out-of-bounds memory accesses whose offset and object
// capacity are both statically known.
//
// Usage:
//   - *<oob()> as $hit
//   - $buf<oob()> / <oob(target=$buf)>
const NativeCall_OOB = "oob"

func nativeCallOOB(vs sfvm.Values, frame *sfvm.SFFrame, params *sfvm.NativeCallActualParams) (bool, sfvm.Values, error) {
	return runLifetimeNativeCall(vs, frame, params, NativeCall_OOB,
		func(prog *ssa.Program, seeds []ssa.Value, full bool) []*lifetime.Finding {
			if full {
				return lifetime.FindOOB(prog)
			}
			return lifetime.FindOOBRelated(prog, seeds)
		},
		func(kind string) bool {
			return kind == lifetime.KindOOB
		},
	)
}
