package structrecover

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// nestedDiamondLowIR builds one function whose store targets are the merge phis
// of depth diamonds. Resolving such a phi used to re-walk every path of the phi
// tree, which is 2^depth walks; one memoized walk per value is enough.
func nestedDiamondLowIR(depth int) string {
	var b strings.Builder
	address := uint64(0x1000)
	value := 0
	next := func() uint64 {
		current := address
		address++
		return current
	}
	name := func() string {
		value++
		return fmt.Sprintf("v%d", value)
	}
	line := func(format string, args ...any) {
		fmt.Fprintf(&b, "  %#x  %s\n", next(), fmt.Sprintf(format, args...))
	}
	b.WriteString("target: linux/amd64 (64-bit, little-endian)\n")
	b.WriteString("frame: sp=rsp fp=rbp flags=rflags saved=rbp growth=-1\n")
	b.WriteString("registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi,rsi,rdx,rcx,r8,r9 return=rax\n")
	b.WriteString("function diamond @ 0x1000\n")
	b.WriteString("block b1 @ 0x1000\n")
	line("v2:i64 = constant 0x1")
	entry := name()
	line("%s:ptr64 = read_register %%rdi [read_register]", entry)
	line("write_register %%rax, %s [write_register]", entry)
	line("branch %s -> b2, b3", entry)
	for level := 1; level <= depth; level++ {
		for arm := 0; arm < 2; arm++ {
			block := 3*level - 1 + arm
			merge := 3*level + 1
			fmt.Fprintf(&b, "block b%d @ %#x\n", block, next())
			read, constant, sum := name(), name(), name()
			line("%s:ptr64 = read_register %%rax [read_register]", read)
			line("%s:i64 = constant %#x", constant, 8+8*arm)
			line("%s:ptr64 = add %s, %s", sum, read, constant)
			line("write_register %%rax, %s [write_register]", sum)
			line("jump -> b%d", merge)
		}
		fmt.Fprintf(&b, "block b%d @ %#x\n", 3*level+1, next())
		merged := name()
		line("%s:ptr64 = read_register %%rax [read_register]", merged)
		// The store keeps the merge block alive: a block whose only
		// instruction is a return is folded into its predecessors before
		// conversion, and the phi would never reach the memory facts.
		line("store %s, v2 [write_memory]", merged)
		if level < depth {
			line("write_register %%rax, %s [write_register]", merged)
			line("branch %s -> b%d, b%d", merged, 3*(level+1)-1, 3*(level+1))
		} else {
			line("return %s", merged)
		}
	}
	return b.String()
}

func loadDiamondFixture(t *testing.T, depth int) *ssa.Program {
	t.Helper()
	ir, err := lowirtext.Parse(nestedDiamondLowIR(depth))
	require.NoError(t, err)
	converted, err := lowir2ssa.Convert(context.Background(), ir)
	require.NoError(t, err)
	return converted.Program
}

// TestDiamondFixtureHasMergePhis keeps the fixture honest: without the merge
// phis the resolution test would pass for the wrong reason.
func TestDiamondFixtureHasMergePhis(t *testing.T) {
	program := loadDiamondFixture(t, 4)
	phis := 0
	program.Funcs.ForEach(func(_ string, function *ssa.Function) bool {
		for _, id := range function.Blocks {
			block, ok := function.GetBasicBlockByID(id)
			if !ok || block == nil {
				continue
			}
			for _, phiID := range block.Phis {
				if _, ok := program.GetInstructionById(phiID); ok {
					phis++
				}
			}
		}
		return true
	})
	require.GreaterOrEqual(t, phis, 3)
}

// TestRecoverDetailedDoesNotReWalkSharedPhiPaths pins the store-index blowup:
// curl's 15 KiB function spent minutes in index because every store target
// re-walked the same phi subtree. The resolve budget counts graph steps, so a
// memoized run stays far below it.
func TestRecoverDetailedDoesNotReWalkSharedPhiPaths(t *testing.T) {
	program := loadDiamondFixture(t, 24)
	result, err := RecoverDetailed(program, WithBudget(Budget{MaxResolves: 20000}))
	require.NoError(t, err)
	require.NotNil(t, result)
	require.False(t, result.Partial, "a memoized walk must fit the resolution budget: %v", result.Diagnostics)
}

func TestRecoverDetailedResolveBudgetReturnsPartialResult(t *testing.T) {
	program := loadDiamondFixture(t, 24)
	result, err := RecoverDetailed(program, WithBudget(Budget{MaxResolves: 8}))
	require.NoError(t, err)
	require.NotNil(t, result)
	require.True(t, result.Partial, "an exhausted resolution budget must say it is partial")
	require.NotEmpty(t, result.Diagnostics)
	require.Equal(t, "structs_resolve_budget", result.Diagnostics[0].Code)
}
