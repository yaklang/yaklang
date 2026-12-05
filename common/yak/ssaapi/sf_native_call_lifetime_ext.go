package ssaapi

import (
	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/lifetime"
)

// NativeCall_MemLeak finds heap allocations that may leak at function exit.
// Usage:
//   - *<memLeak()> as $leak
//   - $ptr<memLeak()> / <memLeak(target=$ptr)>
const NativeCall_MemLeak = "memLeak"

// NativeCall_NullCheck returns null/non-null branch conditions (if (p), p==NULL, …).
// Usage:
//   - *<nullCheck()> as $chk
//   - $ptr<nullCheck()> / <nullCheck(target=$ptr)>
const NativeCall_NullCheck = "nullCheck"

// NativeCall_UninitializedRead finds reachable uses of declarations that the
// frontend explicitly marks as uninitialized.
const NativeCall_UninitializedRead = "uninitializedRead"

func nativeCallUninitializedRead(vs sfvm.Values, frame *sfvm.SFFrame, params *sfvm.NativeCallActualParams) (bool, sfvm.Values, error) {
	return runLifetimeNativeCall(vs, frame, params, NativeCall_UninitializedRead,
		func(prog *ssa.Program, seeds []ssa.Value, full bool) []*lifetime.Finding {
			if full {
				return lifetime.FindUninitializedReads(prog)
			}
			return lifetime.FindUninitializedReadsRelated(prog, seeds)
		},
		func(kind string) bool {
			return kind == lifetime.KindUninitializedRead
		},
	)
}

func nativeCallMemLeak(vs sfvm.Values, frame *sfvm.SFFrame, params *sfvm.NativeCallActualParams) (bool, sfvm.Values, error) {
	return runLifetimeNativeCall(vs, frame, params, NativeCall_MemLeak,
		func(prog *ssa.Program, seeds []ssa.Value, full bool) []*lifetime.Finding {
			if full {
				return lifetime.FindMemLeaks(prog)
			}
			return lifetime.FindMemLeaksRelated(prog, seeds)
		},
		func(kind string) bool {
			return kind == lifetime.KindLeak
		},
	)
}

func nativeCallNullCheck(vs sfvm.Values, frame *sfvm.SFFrame, params *sfvm.NativeCallActualParams) (bool, sfvm.Values, error) {
	return runLifetimeQueryNativeCall(vs, frame, params, NativeCall_NullCheck, false,
		lifetime.FindNullChecks, lifetime.FindNullChecksRelated)
}
