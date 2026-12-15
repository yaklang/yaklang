package ssaapi_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestLexicalEffectAcrossUnits(t *testing.T) {
	t.Setenv("YAK_SSA_COMPILE_UNIT_BATCH_MIN_FILES", "1")
	t.Setenv("YAK_SSA_COMPILE_UNIT_BATCH_MIN_BYTES", "0")
	t.Setenv("YAK_SSA_COMPILE_UNIT_BATCH_MIN_UNITS", "1")
	t.Setenv("YAK_SSA_COMPILE_UNIT_BATCH_MAX_FILES", "1")
	for _, tc := range []struct {
		name, owner string
		lang        ssaconfig.Language
		files       map[string]string
	}{
		{"script", "next", ssaconfig.TS, map[string]string{"one.js": `function create(seed) { return function bump() { seed+=1; return seed } }
 const inc=create(1);function next(){return inc()} function quiet(){let seed=4;return seed}`}},
		{"modules", "read", ssaconfig.TS, map[string]string{"a.ts": `export function make(x:number){return function inc(){x=x+2;return x}} export const count=make(3);`,
			"b.ts": `import {count} from "./a";export function read(){return count()}export function quiet(){let x=1;return x}`}},
		{"nested", "read", ssaconfig.PYTHON, map[string]string{"counter.py": `def create(seed):
    def step():
        nonlocal seed
        seed += 1
        return seed
    return step
counter = create(1)
def read():
    return counter()
def quiet():
    seed = 5
    return seed
`}},
		{"local", "next", ssaconfig.GO, map[string]string{"use.go": `package main
func next(x int)int {inc:=func(){x++}; inc();return x}
func quiet()int{x:=9;return x}`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkStoredInstructions(t, tc.lang, tc.files, func(t *testing.T, p *ssa.Program) {
				counts := map[string]int{}
				for _, inst := range ssa.MatchInstructionByOpcodes(context.Background(), p, ssa.SSAOpcodeSideEffect) {
					f := inst.GetFunc()
					require.NotNil(t, f)
					counts[f.GetName()]++
					effect, ok := ssa.ToSideEffect(inst)
					require.True(t, ok)
					_, ok = p.GetInstructionById(effect.CallSite)
					require.True(t, ok)
					_, ok = p.GetInstructionById(effect.Value)
					require.True(t, ok)
				}
				require.Equal(t, map[string]int{tc.owner: 1}, counts)
			})
		})
	}
}
