package csource

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestFallbackSignaturesByTarget(t *testing.T) {
	for _, size := range []int64{4, 8} {
		p := &platform{pointerSize: size}
		m := &Model{Externs: make(map[string]*Function)}
		m.loadFallback(&core.LowIR{}, p)
		m.Externs["memcpy"].Params[0].Name = "modified"
		m.Externs["memcpy"].Params[2].Type = unsignedType(1)
		args := p.fallbackExterns()["memcpy"]
		if args[0].Name != "dst" || args[0].Type.Size != size || !sameCType(args[2].Type, unsignedType(size)) {
			t.Fatalf("unexpected fallback on a %d-byte target: %+v", size, args)
		}
		if a, ok := p.fallbackExterns()["abort"]; !ok || len(a) != 0 {
			t.Fatal("missing zero-argument signature")
		}
		if _, ok := p.fallbackExterns()["not_libc"]; ok {
			t.Fatal("invented signature")
		}
	}
}
