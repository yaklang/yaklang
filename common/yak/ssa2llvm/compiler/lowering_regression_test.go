package compiler

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// A member read keyed by a loop index must be emitted at the use site. The
// read used to be anchored in the entry block, so `values[mid]` indexed with a
// slot the loop had not written yet and every probe returned the default.
func TestMemberCallLowering_LoopIndexedMemberReadUsesUseSite(t *testing.T) {
	code := `
func search(values, target) {
    lo = 0
    hi = len(values) - 1
    for lo <= hi {
        mid = lo + (hi-lo)/2
        if values[mid] == target { return mid }
        if values[mid] < target {
            lo = mid + 1
        } else {
            hi = mid - 1
        }
    }
    return -1
}
`
	_, _, ir, err := compileToIRFromCodeWithExternBindings(code, "yak", nil)
	require.NoError(t, err)
	require.GreaterOrEqual(t, strings.Count(ir, "call i64 @yak_runtime_get_field"), 2,
		"both values[mid] reads need their own field read")
	require.GreaterOrEqual(t, strings.Count(ir, "call ptr @yak_runtime_to_cstring"), 2,
		"each read needs its own dynamic key conversion")
	requireIRContainsSlotLowering(t, ir)
}

// A loop-carried string accumulator is typed `any` at the merge, so `+` used to
// lower to integer addition of two words. Any string-like operand must select
// concatenation.
func TestBinOpLowering_LoopStringAccumulatorConcatenates(t *testing.T) {
	code := `
func join(words) {
    out = ""
    for i = 0; i < len(words); i++ {
        if out != "" { out = out + "-" }
        out = out + words[i]
    }
    return out
}
`
	_, _, ir, err := compileToIRFromCodeWithExternBindings(code, "yak", nil)
	require.NoError(t, err)
	require.GreaterOrEqual(t, strings.Count(ir, "call ptr @yak_runtime_concat"), 2,
		"loop-carried string accumulation must concatenate")
}

// A member read after a loop (`a[2]` following append) is a phi of member
// placeholders; it must read the container at the use site instead of merging
// the placeholders (one of which indexes the pre-loop slice).
func TestMemberCallLowering_MemberReadPhiReadsContainer(t *testing.T) {
	code := `
a = [1]
for i = 0; i < 2; i++ {
    a = append(a, i+10)
}
println(len(a))
println(a[2])
`
	_, _, ir, err := compileToIRFromCodeWithExternBindings(code, "yak", nil)
	require.NoError(t, err)
	require.Contains(t, ir, "call i64 @yak_runtime_get_field")
}
