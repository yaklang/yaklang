package reify_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/core"
	lowpass "github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa/pass"
)

func TestCancelDuringSSAConstruction(t *testing.T) {
	bin := buildMultiFunctionTestBinary(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	name := t.TempDir()
	lowpass.Register(lowpass.Pass{Name: name, Apply: func(*core.Function, core.ArchFacts) error { cancel(); return nil }})
	_, err := reify.Lift(ctx, bin, reify.WithFunction("combine"), reify.WithMode(reify.ModeSource), reify.WithLowIRPasses(name, "must-not-start"))
	require.ErrorIs(t, err, context.Canceled)
}

// The focused C renderer must keep the program and its machine semantics;
// the streaming inspection renderer emits pseudocode, not the source contract.
func TestFocusedSourceKeepsSingleCompileUnit(t *testing.T) {
	bin := buildMultiFunctionTestBinary(t)
	ctx := context.Background()
	options := []reify.Option{reify.WithMode(reify.ModeSource), reify.WithFunction("combine"), reify.WithProgramName("focused-source")}
	full, err := reify.Lift(ctx, bin, options...)
	require.NoError(t, err)
	defer full.Close()
	require.Equal(t, 1, full.Functions)
	require.Len(t, full.IR.Functions, 1)
	require.NotNil(t, full.Program.GetFunction("combine", ""))
	require.Equal(t, "focused-source", full.ProgramName)
	require.Contains(t, full.Source, "#include <stdint.h>")
	require.Contains(t, full.Source, "leaf_mul(")

	fast, err := reify.Lift(ctx, bin, append(options, reify.WithFast(), reify.WithDiscardIR())...)
	require.NoError(t, err)
	defer fast.Close()
	require.Nil(t, fast.IR)
	require.Equal(t, full.Source, fast.Source)
	require.Equal(t, full.Diagnostics, fast.Diagnostics)
}

func TestSourceMachineInstructionBudget(t *testing.T) {
	bin := buildMultiFunctionTestBinary(t)
	ctx := context.Background()
	lift := func(mode reify.Mode, opts ...reify.Option) (*reify.Result, error) {
		return reify.Lift(ctx, bin, append([]reify.Option{reify.WithMode(mode), reify.WithFunction("combine")}, opts...)...)
	}
	asm, err := lift(reify.ModeASM)
	require.NoError(t, err)
	defer asm.Close()
	n := asm.Instructions
	require.Greater(t, n, 1)
	r, err := lift(reify.ModeSource, reify.WithMaxInstructions(n-1))
	require.Nil(t, r)
	var lim *reify.InstructionLimitError
	require.True(t, errors.As(err, &lim))
	require.Equal(t, n, lim.Count)
	require.Equal(t, 6, lim.ExitCode())
	require.Contains(t, err.Error(), "disasm")
	r, err = lift(reify.ModeSource, reify.WithMaxInstructions(n-1), reify.WithSourceSummary(), reify.WithLowIRPasses("must-not-start"))
	require.NoError(t, err)
	defer r.Close()
	require.Nil(t, r.Program)
	require.Nil(t, r.IR)
	require.Empty(t, r.Source)
	require.Equal(t, n, r.Instructions)
	require.Len(t, r.Summary.Boundaries, 1)
	require.NotEmpty(t, r.Summary.Calls)
	r, err = lift(reify.ModeSource, reify.WithMaxInstructions(n), reify.WithSourceSummary())
	require.NoError(t, err)
	defer r.Close()
	require.Nil(t, r.Summary)
	require.True(t, strings.Contains(r.Source, "combine"))
}

// TestSourceCodeOnlyDropsInlineData keeps the recovered C but replaces every
// data initializer with a one-line note. Inline data dominates the output of a
// large function and hides the code a reader wants.
func TestSourceCodeOnlyDropsInlineData(t *testing.T) {
	bin := buildMultiFunctionTestBinary(t)
	ctx := context.Background()
	full, err := reify.Lift(ctx, bin, reify.WithMode(reify.ModeSource), reify.WithFunction("combine"))
	require.NoError(t, err)
	defer full.Close()
	require.Contains(t, full.Source, "__reify_data_")
	require.Contains(t, full.Source, "0x", "the inline form carries byte rows")
	code, err := reify.Lift(ctx, bin, reify.WithMode(reify.ModeSource), reify.WithFunction("combine"), reify.WithCodeOnly())
	require.NoError(t, err)
	defer code.Close()
	require.Contains(t, code.Source, "data omitted")
	// A byte row of an inline initializer starts with an indented 0xNN,
	// field. A numeric call argument may also follow a comma, so the check
	// only rejects the row itself.
	require.NotRegexp(t, `(?m)^\s+0x[0-9a-fA-F]{2},`, code.Source)
	// Round-5 G8: the note replaces the declaration. A code-only unit must not
	// carry the array, only a comment naming its address and size.
	require.NotContains(t, code.Source, "static uint8_t __reify_data_")
	require.NotContains(t, code.Source, "__reify_data_", "a code-only unit names no data symbol")
	require.Contains(t, code.Source, "combine", "the code body is still rendered")
	require.Less(t, len(code.Source), len(full.Source))
}
