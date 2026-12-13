package lowir2ssa

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
)

const callerPart = `function caller @ 0x1000
block b1 @ 0x1000
  0x1000  call @later [call]
  0x1001  return
`
const calleePart = `function later @ 0x1100
block b1 @ 0x1100
  0x1100  v1:ptr64 = constant 0x8000
  0x1101  return v1
`

func partIR(t *testing.T, body string) *core.LowIR {
	t.Helper()
	ir, err := lowirtext.Parse(x86Header + body)
	require.NoError(t, err)
	return ir
}

func TestPreparedPartForwardCall(t *testing.T) {
	ctx := context.Background()
	options := []Option{WithConsumeIR(), WithMachineModel()}
	want, err := Convert(ctx, partIR(t, callerPart+calleePart), options...)
	require.NoError(t, err)
	defer want.Program.Cache.CloseWithoutSave()
	a, b := partIR(t, callerPart), partIR(t, calleePart)
	b.Functions[0].ID = 2
	first, err := PreparePart(ctx, a, options...)
	require.NoError(t, err)
	calls := 0
	got, err := first.Convert(ctx, func() (*PreparedPart, error) {
		calls++
		if calls == 1 {
			require.Nil(t, a.Functions[0].Blocks)
			return PreparePart(ctx, b, options...)
		}
		return nil, nil
	})
	require.NoError(t, err)
	defer got.Program.Cache.CloseWithoutSave()
	require.Equal(t, 2, calls)
	require.Nil(t, b.Functions[0].Blocks)
	require.Equal(t, Text(want.Program), Text(got.Program))
	require.Equal(t, want.Machine.Functions, got.Machine.Functions)
	require.Equal(t, want.Diagnostics, got.Diagnostics)
}

func TestPreparedPartFailure(t *testing.T) {
	stop := errors.New("decode failed")
	for _, tc := range []string{"decode", "cancel", "target", "passes", "empty"} {
		t.Run(tc, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			first, err := PreparePart(ctx, partIR(t, callerPart))
			require.NoError(t, err)
			got, err := first.Convert(ctx, func() (*PreparedPart, error) {
				switch tc {
				case "decode":
					return nil, stop
				case "cancel":
					cancel()
					return nil, nil
				case "passes":
					return PreparePart(ctx, partIR(t, calleePart), WithLowIRPasses("fold-constants"))
				case "empty":
					return &PreparedPart{}, nil
				default:
					ir := partIR(t, calleePart)
					ir.Target.Bits = 32
					return PreparePart(ctx, ir)
				}
			})
			require.Nil(t, got)
			switch tc {
			case "decode":
				require.ErrorIs(t, err, stop)
			case "cancel":
				require.ErrorIs(t, err, context.Canceled)
			default:
				require.ErrorContains(t, err, "incompatible batch part")
			}
		})
	}
}
