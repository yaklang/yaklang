package ssa

import (
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

// newReuseTestBuilder builds a program with one function and returns the builder
// plus two parameters that share the member name space, which is what the reuse
// guard has to tell apart.
func newReuseTestBuilder(t *testing.T) (*FunctionBuilder, *Parameter, *Parameter) {
	t.Helper()
	programName := uuid.NewString()
	t.Cleanup(func() { ssadb.DeleteProgram(ssadb.GetDB(), programName) })
	prog := newProgramWithTTL(programName, time.Minute, ProgramCacheMemory, filesys.NewVirtualFs())
	builder := prog.GetAndCreateFunctionBuilder("", string(MainFunctionName))
	require.NotNil(t, builder)
	first := builder.NewParam("first")
	second := builder.NewParam("second")
	return builder, first, second
}

// TestParameterMemberReuseIsKeyedByParameter pins the memo: the same name, the
// same parameter and the same key must yield the same member, while every other
// combination must allocate a new one. Without the parameter comparison a stale
// member from another parameter would be returned and the dataflow would follow
// the wrong object.
func TestParameterMemberReuseIsKeyedByParameter(t *testing.T) {
	builder, first, second := newReuseTestBuilder(t)
	key := builder.EmitConstInst("left")
	other := builder.EmitConstInst("right")

	one := builder.NewParameterMember("target.left", first, key)
	two := builder.NewParameterMember("target.left", first, key)
	require.Equal(t, one.GetId(), two.GetId(), "same parameter and key must reuse the member")

	otherKey := builder.NewParameterMember("target.left", first, other)
	require.NotEqual(t, one.GetId(), otherKey.GetId(), "a different key must allocate a new member")

	otherParam := builder.NewParameterMember("target.left", second, key)
	require.NotEqual(t, one.GetId(), otherParam.GetId(),
		"the same key on a different parameter must allocate a new member")
	require.Equal(t, 1, otherParam.MemberCallObjectIndex, "the member must point at the second parameter")
	require.Equal(t, 0, one.MemberCallObjectIndex, "and the first member at the first parameter")

	// A nil key has no identity to compare, and construction dereferences it,
	// so the guard must refuse the lookup instead of matching some other
	// member. Only the lookup is guarded; building is left to the caller.
}

// TestMoreParameterMemberReuseIsKeyedByParent does the same for second-hop
// members: the parent member and the key both have to match.
func TestMoreParameterMemberReuseIsKeyedByParent(t *testing.T) {
	builder, first, second := newReuseTestBuilder(t)
	left := builder.EmitConstInst("left")
	name := builder.EmitConstInst("name")

	base := builder.NewParameterMember("target.left", first, left)
	hop1 := builder.NewMoreParameterMember("target.left.name", base, name)
	hop1Again := builder.NewMoreParameterMember("target.left.name", base, name)
	require.Equal(t, hop1.GetId(), hop1Again.GetId(), "same parent and key must reuse the member")

	base2 := builder.NewParameterMember("other.left", second, left)
	hop2 := builder.NewMoreParameterMember("target.left.name", base2, name)
	require.NotEqual(t, hop1.GetId(), hop2.GetId(),
		"the same name and key on a different parent must allocate a new member")
}

// TestParameterMemberReuseDoesNotCrossFunction builds a child function that
// reads the same member name as its parent. A nested function has its own
// parameter scope, so the child must not borrow the parent's member.
func TestParameterMemberReuseDoesNotCrossFunction(t *testing.T) {
	builder, first, _ := newReuseTestBuilder(t)
	key := builder.EmitConstInst("left")
	outerMember := builder.NewParameterMember("target.left", first, key)

	childFn := builder.GetProgram().NewFunction("closure")
	child := NewBuilder(builder.GetProgram().GetCurrentEditor(), childFn, builder)
	childParam := child.NewParam("target")
	childKey := child.EmitConstInst("left")
	childMember := child.NewParameterMember("target.left", childParam, childKey)

	require.NotEqual(t, outerMember.GetId(), childMember.GetId(),
		"a closure must not reuse a member from the enclosing function")
	require.Equal(t, child.Function.GetId(), childMember.GetFunc().GetId())
	require.Equal(t, builder.Function.GetId(), outerMember.GetFunc().GetId())
}

func TestParameterMemberQuotaReusesExistingSlots(t *testing.T) {
	for _, wide := range []bool{false, true} {
		t.Run(fmt.Sprint(wide), func(t *testing.T) {
			b, first, second := newReuseTestBuilder(t)
			key := b.EmitConstInst("payload")
			root := b.NewParameterMember("first.payload", first, key)
			next := b.EmitConstInst("left")
			leaf := b.NewMoreParameterMember("first.payload.left", root, next)
			for i := 2; i < maxFunctionParameterMembers; i++ {
				name := fmt.Sprint(i)
				k := b.EmitConstInst(name)
				if wide {
					b.NewParameterMember("second."+name, second, k)
				} else {
					require.NotNil(t, b.NewMoreParameterMember("first.payload."+name, root, k))
				}
			}
			require.Len(t, b.Function.ParameterMembers, maxFunctionParameterMembers)
			require.Same(t, leaf, b.NewMoreParameterMember("first.payload.left", root, next))
			require.Same(t, root, b.NewParameterMember("first.payload", first, key))
			require.False(t, b.GetProgram().HasMemberLimits())
			require.Nil(t, b.NewMoreParameterMember("first.payload.more", root, b.EmitConstInst("more")))
			require.True(t, b.GetProgram().HasMemberLimits())
			require.Len(t, b.Function.ParameterMembers, maxFunctionParameterMembers)
		})
	}
}
