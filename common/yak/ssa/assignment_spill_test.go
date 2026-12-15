package ssa

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

func TestStoredMemberWrites(t *testing.T) {
	for _, n := range []int{1, 3, 40} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			p := newSplitWriteProgram(t)
			b := p.NewFunction("define").GetOrCreateBuilder()
			value := b.EmitBinOp(OpAdd, b.EmitUndefined("x"), b.EmitConstInst(1))
			want := map[string][2]int64{}
			// Sharing the same value with a local and an owner added by a read
			// must not turn either of them into a field assignment.
			b.AssignVariable(b.CreateVariable("copy"), value)
			value.AddObjectKeyPair(b.EmitEmptyContainer(), b.EmitConstInst("read"))
			for i := 0; i < n; i++ {
				obj := b.EmitEmptyContainer()
				key := b.EmitConstInst(fmt.Sprintf("column,%d", i))
				variable := b.CreateMemberCallVariable(obj, key)
				b.AssignVariable(variable, value)
				want[variable.GetName()] = [2]int64{obj.GetId(), key.GetId()}
			}
			check := func(v Value) {
				require.Len(t, v.GetAllVariables(), n+1)
				for name, binding := range v.GetAllVariables() {
					object, key, ok := binding.MemberAssignment()
					if name == "copy" {
						require.False(t, ok)
						continue
					}
					require.True(t, ok, name)
					require.Equal(t, want[name], [2]int64{object.GetId(), key.GetId()})
					require.Same(t, binding, v.GetVariable(name))
				}
			}
			check(value)
			b.Finish()
			require.NoError(t, p.Cache.SaveToDatabase())
			check(committedOperand(t, p, value.GetId()))
		})
	}
}

func TestVerboseSpillUsesOneOwner(t *testing.T) {
	for _, alias := range []string{"current", "alternate", ""} {
		t.Run("name-"+alias, func(t *testing.T) {
			p := newResidentDeltaProgram(t)
			b := p.GetAndCreateFunctionBuilder("", "owner")
			v := b.EmitUndefined("original")
			unrelated := b.EmitUndefined("other")
			b.Finish()
			store := p.Cache.instructions
			require.NoError(t, store.residentCache.Flush(false))
			row := ssadb.GetIrCodeItemById(ssadb.GetDB(), p.Name, v.GetId())
			require.NotNil(t, row)
			load := func() *LazyInstruction {
				raw, err := NewLazyInstructionFromIrCode(row, p, true)
				require.NoError(t, err)
				lazy, ok := ToLazyInstruction(raw)
				require.True(t, ok)
				return lazy
			}
			hydrated, cold := load(), load()
			require.NotNil(t, hydrated.GetType())
			require.True(t, SameValue(v, hydrated))
			require.False(t, SameValue(v, unrelated))
			require.False(t, SameValue(v, nil))
			hydrated.SetVerboseName("first")
			require.Equal(t, "first", v.GetVerboseName())
			v.SetVerboseName(alias)
			for _, other := range []Value{v, hydrated, cold} {
				expected := alias
				if expected == "" {
					expected = v.GetName()
				}
				require.Equal(t, expected, other.GetVerboseName())
			}
			require.Equal(t, "other", unrelated.GetVerboseName())
			require.NoError(t, p.Cache.SaveToDatabase())
			saved := ssadb.GetIrCodeItemById(ssadb.GetDB(), p.Name, v.GetId())
			require.NotNil(t, saved)
			require.Equal(t, v.GetVerboseName(), saved.VerboseName)
		})
	}
}

func TestLazyFieldUsesDeclarationRange(t *testing.T) {
	for _, detached := range []bool{false, true} {
		t.Run(fmt.Sprint(detached), func(t *testing.T) {
			p, _ := newTestBuilder(t)
			b := p.NewFunction("scope").GetOrCreateBuilder()
			ed := memedit.NewMemEditor("container\nfieldA\nfieldB")
			b.CurrentRange = memedit.NewRangeFromOffsets(ed, 0, 9)
			bp := NewBlueprint("Record")
			require.NoError(t, bp.InitializeWithContainer(b.EmitEmptyContainer()))
			a := b.EmitUndefined("a")
			z := b.EmitUndefined("z")
			a.SetRange(memedit.NewRangeFromOffsets(ed, 10, 16))
			z.SetRange(memedit.NewRangeFromOffsets(ed, 17, 23))
			old := b.CurrentRange
			b.Finish()
			if detached {
				b.Function.builder = nil
			}
			for _, v := range []Value{a, z} {
				bp.RegisterNormalMember(v.GetName(), v)
				key := GetLatestKey(v)
				require.NotNil(t, key)
				require.NotNil(t, key.GetRange())
				require.Equal(t, v.GetRange().GetStartOffset(), key.GetRange().GetStartOffset())
			}
			require.Same(t, old, b.CurrentRange)
		})
	}
}
