package ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

func extraExamples() []Instruction {
	return []Instruction{
		&Call{Method: 17, Args: []int64{21, 22}, Binding: map[string]int64{"key": 31},
			deferredMembers: []int64{23}, IsNonVirtual: true, IsSequenceFactory: true},
		&ExternLib{},
		&BasicBlock{Condition: 51, ConditionMeta: map[string]any{"kind": "if"}, ConditionValues: []int64{2, 5}},
		&Jump{To: 55},
		&SideEffect{CallSite: 33, Value: 34},
		NewConst(int32(-12)),
		NewConst("x\x00\xff", true),
		&Return{Results: []int64{}},
		&Return{Results: nil},
		&Call{},
	}
}

func TestInstructionExtraIsolation(t *testing.T) {
	for i := 0; i < 4; i++ {
		t.Run("writer", func(t *testing.T) {
			t.Parallel()
			examples := extraExamples()
			var row ssadb.IrCode
			for j := 0; j < 32; j++ {
				for k, inst := range examples {
					expected := marshalExtraInformation(inst)
					var bindings []int64
					withNames := (j+k)%3 == 0
					row.Variable = ssadb.StringSlice{"x,y", "b"}
					if withNames {
						expected["variable_names"] = []string(row.Variable)
					}
					if (j+k)%2 == 0 {
						bindings = []int64{11, 22}
						expected["member_bindings"] = bindings
					}
					var ref ssadb.IrCode
					ref.SetExtraInfo(expected)
					storeInstructionExtra(inst, &row, bindings, withNames)
					require.Equal(t, ref.ExtraInformation, row.ExtraInformation, "%T", inst)
				}
			}
		})
	}
}

func BenchmarkInstructionExtra(b *testing.B) {
	examples := extraExamples()
	for _, reuse := range []bool{false, true} {
		name := "fresh"
		if reuse {
			name = "reuse"
		}
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			var row ssadb.IrCode
			for i := 0; i < b.N; i++ {
				inst := examples[i%len(examples)]
				if reuse {
					storeInstructionExtra(inst, &row, nil, false)
				} else {
					row.SetExtraInfo(marshalExtraInformation(inst))
				}
			}
		})
	}
}
