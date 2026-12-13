package csource

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
)

func TestLvalueScaledIndexPlusAbsoluteTableDoesNotDoubleScale(t *testing.T) {
	// Emulate jump-table / static-table load: *(int32_t *)(0x140003090 + (p0 * 4)).
	lowir := strings.Join([]string{
		"target: windows/amd64 (64-bit, little-endian)",
		"frame: sp=rsp fp=rbp flags=rflags saved=rbp growth=-1",
		"registers: naming=x86 width=64 flags=rflags flags_width=64 args=rcx,rdx,r8,r9 return=rax",
		"function dispatch @ 0x140001000",
		"block b1 @ 0x140001000",
		"  0x140001000  v1:i64 = read_register %rcx [read_register]",
		"  0x140001001  v2:i64 = constant 0x4",
		"  0x140001002  v3:i64 = mul v1, v2",
		"  0x140001003  v4:i64 = constant 0x140003090",
		"  0x140001004  v5:ptr64 = add v3, v4",
		"  0x140001005  v6:i32 = load v5 [read_memory]",
		"  0x140001006  v7:i64 = sext v6",
		"  0x140001007  return v7",
	}, "\n")
	ir, err := lowirtext.Parse(lowir)
	require.NoError(t, err)
	converted, err := lowir2ssa.Convert(context.Background(), ir, lowir2ssa.WithMachineModel())
	require.NoError(t, err)
	artifact := &core.Artifact{
		Format: core.FormatPE,
		Target: core.Target{OS: core.OSWindows, Architecture: core.ArchAMD64, Bits: 64},
	}
	res, err := RenderSSAWithOptions(context.Background(), converted.Program, artifact, converted.Machine, RenderOptions{})
	require.NoError(t, err)
	require.NotNil(t, res)

	// The load must NOT add the already-scaled temporary (e.g. v3) to (p0 * 4).
	require.Contains(t, res.Text, "0x140003090")
	require.Contains(t, res.Text, "* 4")
	for _, line := range strings.Split(res.Text, "\n") {
		if strings.Contains(line, "0x140003090") && strings.Contains(line, "*(int32_t *)") {
			// Verify no double scaling of the form "(vN + ((... * 4)))".
			require.NotRegexp(t, `\(v\d+\s*\+\s*\(`, line, "scaled index was added twice: %s", line)
		}
	}
}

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
