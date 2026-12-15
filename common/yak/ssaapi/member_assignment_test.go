package ssaapi_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestFrontendMemberStoresAcrossUnits(t *testing.T) {
	t.Setenv("YAK_SSA_COMPILE_UNIT_BATCH_MIN_FILES", "1")
	t.Setenv("YAK_SSA_COMPILE_UNIT_BATCH_MIN_BYTES", "0")
	t.Setenv("YAK_SSA_COMPILE_UNIT_BATCH_MIN_UNITS", "1")
	t.Setenv("YAK_SSA_COMPILE_UNIT_BATCH_MAX_FILES", "1")
	for _, tc := range []struct{ name, body, call string }{
		{"ctor", `public Row(int data){ this.X=data; this.Y=data; }`, `new Row(value)`},
		{"method", `public void Set(int data){ this.Y=data; this.X=data; }`, `new Row().Set(value)`},
		{"static", `public static int A,B; public static void Save(int data){ A=data;B=data; }`, `Row.Save(value)`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := map[string]string{
				"Row.cs": `public class Row { public int X,Y; ` + tc.body + ` }`,
				"Use.cs": `public class Use { public void Run(int value){ ` + tc.call + `; } }`,
			}
			checkStoredInstructions(t, ssaconfig.CSHARP, files, func(t *testing.T, p *ssa.Program) {
				fields := map[string]bool{}
				for _, inst := range ssa.MatchInstructionByOpcodes(context.Background(), p, ssa.SSAOpcodeParameter) {
					v, ok := ssa.ToParameter(inst)
					if !ok || v.GetName() != "data" {
						continue
					}
					for _, binding := range v.GetAllVariables() {
						obj, key, ok := binding.MemberAssignment()
						if !ok {
							continue
						}
						require.NotNil(t, obj)
						fields[ssa.GetKeyString(key)] = true
					}
				}
				if tc.name == "static" {
					require.Equal(t, map[string]bool{"A": true, "B": true}, fields)
				} else {
					require.Equal(t, map[string]bool{"X": true, "Y": true}, fields)
				}
			})
		})
	}
}
