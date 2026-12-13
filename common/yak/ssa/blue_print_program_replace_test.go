package ssa

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/omap"
)

func TestProgramBlueprintReplacement(t *testing.T) {
	prog := &Program{Blueprint: omap.NewEmptyOrderedMap[string, *Blueprint](), GlobalVariablesBlueprint: NewBlueprint("globals")}
	bp := NewBlueprint("fields")
	prog.Blueprint.Set("fields", bp)
	prog.Blueprint.Set("alias", bp)
	prog.Blueprint.Set("empty", nil)

	from, to := blueprintTestValue(9), blueprintTestValue(10)
	late := blueprintTestValue(-1)
	collision := blueprintTestValue(73)
	bp.NormalMember.Set("a", []Value{collision, from, nil, from})
	bp.StaticMember.Set("b", []Value{late})
	bp.ConstValue.Set("c", []Value{blueprintTestValue(9)})
	prog.GlobalVariablesBlueprint.StaticMember.Set("global", []Value{from})
	late.SetId(9)

	replaceProgramBlueprintReference(prog, from, to)
	got, _ := bp.NormalMember.Get("a")
	require.Equal(t, []Value{collision, to, nil, to}, got)
	for fields, name := range map[*blueprintMemberMap]string{
		bp.StaticMember: "b", bp.ConstValue: "c", prog.GlobalVariablesBlueprint.StaticMember: "global",
	} {
		got, _ := fields.Get(name)
		require.Equal(t, []Value{to}, got)
	}

	rebound := NewBlueprint("new")
	prog.Blueprint.Set("fields", rebound)
	prog.Blueprint.Delete("alias")
	rebound.NormalMember.Set("d", []Value{to})
	replaceProgramBlueprintReference(prog, to, from)
	require.Equal(t, from, rebound.GetNormalMember("d"))
	require.Equal(t, to, bp.GetStaticMember("b"))
}

func TestProgramBlueprintReplacementReadsSourceIDOnce(t *testing.T) {
	p := &Program{Blueprint: omap.NewEmptyOrderedMap[string, *Blueprint]()}
	for i := 0; i < 128; i++ {
		bp := NewBlueprint(fmt.Sprint(i))
		bp.NormalMember.Set("field", []Value{blueprintTestValue(int64(i + 1))})
		p.Blueprint.Set(bp.Name, bp)
	}
	from := &blueprintIDProbe{Value: blueprintTestValue(200)}
	replaceProgramBlueprintReference(p, from, blueprintTestValue(201))
	require.Equal(t, int64(1), from.reads.Load(), "the source ID should not be fetched for each member table")
}

func BenchmarkProgramBlueprintReplacement(b *testing.B) {
	for _, count := range []int{32, 512, 4096} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			p := &Program{Blueprint: omap.NewEmptyOrderedMap[string, *Blueprint]()}
			for i := 0; i < count; i++ {
				name := fmt.Sprintf("class%d", i)
				bp := NewBlueprint(name)
				p.Blueprint.Set(name, bp)
				bp.NormalMember.Set("field", []Value{blueprintTestValue(int64(i + 1))})
			}
			from, to := blueprintTestValue(1), blueprintTestValue(int64(count+1))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				replaceProgramBlueprintReference(p, from, to)
				from, to = to, from
			}
		})
	}
}
