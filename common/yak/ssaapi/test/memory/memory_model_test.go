// Memory tests: object-member, layout, access and escape facts.

package memtest

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/memory"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func ssaValue(t *testing.T, value *ssaapi.Value) ssa.Value {
	t.Helper()
	require.NotNil(t, value)
	inst, ok := value.GetSSAInst().(ssa.Value)
	require.True(t, ok)
	return inst
}

func loadText(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(raw)
}

func TestMemoryObjectMembersAndAccesses(t *testing.T) {
	code := loadText(t, "c/samples/normal-struct-fields.c")
	_ = Parse(t, code, ssaconfig.C)
	result := Query(t, code, `pair as $pair
$pair<getMemberByKey(key="x")> as $x
$pair<getMemberByKey(key="y")> as $y`, ssaconfig.C)
	pair := ssaValue(t, result.GetValues("pair").Get(0))
	store := pair.GetProgram().Memory()
	members := store.Members(pair.GetId())
	require.Len(t, members, 2)
	require.Equal(t, "x", members[0].Key)
	require.True(t, members[0].Initialized)
	require.Equal(t, "y", members[1].Key)
	require.True(t, members[1].Initialized)

	layout, ok := store.TypeLayout(pair.GetType().String())
	require.True(t, ok)
	require.Len(t, layout.Fields, 2)
	require.Greater(t, layout.Fields[1].Offset, layout.Fields[0].Offset)

	accesses := store.AccessesForObject(pair.GetId())
	require.NotEmpty(t, accesses)
	var stores, loads int
	for _, access := range accesses {
		switch access.Kind {
		case memory.AccessStore:
			stores++
		case memory.AccessLoad:
			loads++
		}
	}
	require.NotZero(t, stores)
	require.NotZero(t, loads)
}

func TestMemoryEscapeFacts(t *testing.T) {
	code := loadText(t, "golang/samples/normal-escape.go")
	_ = Parse(t, code, ssaconfig.GO)
	result := Query(t, code, `b as $b`, ssaconfig.GO)
	build := ssaValue(t, result.GetValues("b").Get(0))
	store := build.GetProgram().Memory()
	points := build.GetProgram().Alias().PointsTo(store, build.GetId())
	require.NotEmpty(t, points)
	escaped := false
	for objectID := range points {
		if store.EscapeOf(objectID) > memory.EscapeNone {
			escaped = true
		}
	}
	require.True(t, escaped, "returned or passed objects must escape")
}

func TestMemoryJavaObjectMembers(t *testing.T) {
	code := loadText(t, "java/samples/normal-heap-object.java")
	_ = Parse(t, code, ssaconfig.JAVA)
	result := Query(t, code, `head as $head`, ssaconfig.JAVA)
	head := ssaValue(t, result.GetValues("head").Get(0))
	store := head.GetProgram().Memory()
	members := store.Members(head.GetId())
	require.NotEmpty(t, members)
	keys := make(map[string]bool)
	for _, member := range members {
		keys[member.Key] = true
	}
	require.True(t, keys["value"])
	require.True(t, keys["next"])
	layout, ok := store.TypeLayout(head.GetType().String())
	require.True(t, ok)
	require.NotEmpty(t, layout.Fields)
}

func TestMemoryGoNestedMembers(t *testing.T) {
	code := loadText(t, "golang/samples/normal-stack-struct.go")
	_ = Parse(t, code, ssaconfig.GO)
	result := Query(t, code, `o as $o
$o<getMemberByKey(key="in")> as $in`, ssaconfig.GO)
	outer := ssaValue(t, result.GetValues("o").Get(0))
	inner := ssaValue(t, result.GetValues("in").Get(0))
	store := outer.GetProgram().Memory()
	outerMembers := store.Members(outer.GetId())
	require.Len(t, outerMembers, 2)
	require.Equal(t, "in", outerMembers[0].Key)
	require.Equal(t, "tag", outerMembers[1].Key)

	innerMembers := store.Members(inner.GetId())
	require.Len(t, innerMembers, 2)
	require.Equal(t, "a", innerMembers[0].Key)
	require.Equal(t, "b", innerMembers[1].Key)
}

func TestMemoryPointerMemberLayout(t *testing.T) {
	code := loadText(t, "c/samples/normal-struct-pointer.c")
	_ = Parse(t, code, ssaconfig.C)
	result := Query(t, code, `p as $p`, ssaconfig.C)
	pointer := ssaValue(t, result.GetValues("p").Get(0))
	store := pointer.GetProgram().Memory()
	if payload, ok := pointer.GetStringMember("@value"); ok && payload != nil {
		payloadMembers := store.Members(payload.GetId())
		require.Len(t, payloadMembers, 2)
		require.Equal(t, "x", payloadMembers[0].Key)
		require.Equal(t, "y", payloadMembers[1].Key)
		require.Greater(t, payloadMembers[1].Field.Offset, payloadMembers[0].Field.Offset)
		require.True(t, payloadMembers[0].Initialized)
		require.True(t, payloadMembers[1].Initialized)
		return
	}
	members := store.Members(pointer.GetId())
	require.Len(t, members, 2)
	require.Equal(t, "x", members[0].Key)
	require.Equal(t, "y", members[1].Key)
	require.Greater(t, members[1].Field.Offset, members[0].Field.Offset)
	require.True(t, members[0].Initialized)
	require.True(t, members[1].Initialized)
}
