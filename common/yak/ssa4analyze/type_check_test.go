package ssa4analyze

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestVariadicCallParameterSlots(t *testing.T) {
	number := ssa.CreateNumberType()
	typed := []ssa.Type{number, ssa.NewSliceType(number)}
	for _, tc := range []struct {
		name      string
		formals   []ssa.Type
		args      []any
		want      string
		unhandled bool
	}{
		{name: "open without arguments"},
		{name: "open with one argument", args: []any{1}},
		{name: "open with multiple arguments", args: []any{1, "text"}},
		{name: "open with unhandled error result", args: []any{1}, unhandled: true},
		{name: "typed empty tail", formals: typed, args: []any{1}},
		{name: "typed nonempty tail", formals: typed, args: []any{1, 2, 3}},
		{name: "missing fixed argument", formals: typed, want: NotEnoughArgument("collect", "", "number, ...number")},
		{name: "wrong tail type", formals: typed, args: []any{1, 2, "text"}, want: ArgumentTypeError(3, "string", "number", "collect")},
		{name: "unresolved slot before wrong type", formals: typed, args: []any{1, nil, "text"}, want: ArgumentTypeError(3, "string", "number", "collect")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName("variadic"))
			require.NoError(t, err)
			prog := ssa.NewProgram(cfg, ssa.ProgramCacheMemory, ssa.Application, filesys.NewVirtualFs(), "/", 0)
			b := prog.GetAndCreateFunctionBuilder("", string(ssa.MainFunctionName))
			b.CurrentRange = memedit.NewMemEditor("collect()").GetFullRange()
			fn := b.EmitUndefined("collect")
			result := number
			if tc.unhandled {
				result = ssa.CalculateType([]ssa.Type{number, ssa.CreateErrorType()})
			}
			fn.SetType(ssa.NewFunctionType("collect", tc.formals, result, true))
			args := make([]ssa.Value, len(tc.args))
			for i, v := range tc.args {
				args[i] = b.EmitConstInst(v)
			}
			call := b.EmitCall(b.NewCall(fn, args))
			want := tc.want
			if tc.unhandled {
				b.AssignVariable(b.CreateVariable("result"), call)
				want = ErrorUnhandledWithType(call.GetType().String())
			}
			for i, v := range tc.args {
				if v == nil {
					call.Args[i] = -1
				}
			}
			(&TypeCheck{}).TypeCheckCall(call)
			errs := prog.GetErrors()
			if want == "" {
				require.Empty(t, errs)
			} else {
				require.Len(t, errs, 1)
				require.Equal(t, want, errs[0].Message)
			}
		})
	}
}
