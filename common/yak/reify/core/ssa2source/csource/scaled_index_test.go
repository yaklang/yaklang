package csource

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLvalueBasePlusScaledIndexKeepsBase(t *testing.T) {
	// Ensure a real base pointer (e.g. parameter p1) + (p0 * 4) still keeps both
	// the base and the scaled index.
	emitter := &ssaEmitter{
		model: &Model{},
	}
	info := addressInfo{
		raw:    "v10",
		index:  "p0",
		stride: 4,
		disp:   16,
	}
	got := emitter.lvalue(info, &CType{Kind: TypeInt, Bits: 32, Signed: true})
	require.Contains(t, got, "v10")
	require.Contains(t, got, "(p0) * 4")
	require.Contains(t, got, "0x10")

	// When base and raw are both empty (scaled index alone + disp), do not emit
	// any bogus extra base term.
	indexOnly := addressInfo{
		index:  "p0",
		stride: 4,
		disp:   0x140003090,
	}
	gotOnly := emitter.lvalue(indexOnly, &CType{Kind: TypeInt, Bits: 32, Signed: true})
	require.Equal(t, "(*(int32_t *)(uintptr_t)(((p0) * 4) + 0x140003090))", gotOnly)
}
