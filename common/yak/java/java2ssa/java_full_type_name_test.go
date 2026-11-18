package java2ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Value-flow hints must not rewrite a shared class declaration. Otherwise
// assigning a Connection to an Object (or calling a method with inferred names)
// teaches every unrelated value of that class the Connection name too.
func TestMergeFullTypeNameForTypePreservesBlueprintIdentity(t *testing.T) {
	builder := &singleFileBuilder{}
	declared := ssa.NewBlueprint("User")
	declared.SetFullTypeNames([]string{"example.User", "example.Principal"})
	merged := builder.MergeFullTypeNameForType([]string{"java.sql.Connection", "null", "example.getUser"}, declared)
	view, ok := merged.(*ssa.Blueprint)
	require.True(t, ok)
	require.NotSame(t, declared, view, "expression metadata has its own lifetime")
	require.Same(t, declared, view.Declaration(), "overloads still use the declared class")
	require.Contains(t, merged.GetFullTypeNames(), "java.sql.Connection", "do not discard value-flow evidence")
	require.Equal(t, []string{"example.User", "example.Principal"}, declared.GetFullTypeNames(),
		"an inferred value's names cannot mutate the declared class or its ancestors")
	other := builder.MergeFullTypeNameForType([]string{"example.Other"}, declared)
	require.NotContains(t, other.GetFullTypeNames(), "java.sql.Connection")
	require.NotContains(t, merged.GetFullTypeNames(), "example.Other")
}

// Merging a name that is already present must keep the list unchanged and in
// order. The implementation now relies on AddFullTypeName's deduplication
// instead of snapshotting the whole list for every candidate name.
func TestMergeFullTypeNameForTypeIsIdempotent(t *testing.T) {
	builder := &singleFileBuilder{}
	typ := ssa.NewBasicType(ssa.StringTypeKind, "String")
	typ.SetFullTypeNames([]string{"java.lang.String", "java.io.Serializable"})

	merged := builder.MergeFullTypeNameForType(
		[]string{"java.lang.String", "java.lang.Object", "java.lang.Object"}, typ)
	require.Equal(t, []string{"java.lang.String", "java.io.Serializable", "java.lang.Object"},
		merged.GetFullTypeNames())

	again := builder.MergeFullTypeNameForType([]string{"java.lang.Object"}, merged)
	require.Equal(t, merged.GetFullTypeNames(), again.GetFullTypeNames())
}
